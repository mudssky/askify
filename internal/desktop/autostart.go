package desktop

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

const (
	windowsAutoStartRegKey    = `Software\Microsoft\Windows\CurrentVersion\Run`
	windowsAutoStartValueName = "AskifyDesktop"
	macOSLaunchAgentLabel     = "io.askify.desktop"
	macOSLaunchAgentFilename  = "io.askify.desktop.plist"
	autoStartMinimizedFlag    = "--minimized"
)

// AutoStartStatus 描述当前操作系统的开机自启动注册状态（以真实系统注册表或 LaunchAgent 为准）。
type AutoStartStatus struct {
	Supported bool   `json:"supported"`
	Enabled   bool   `json:"enabled"`
	Command   string `json:"command,omitempty"`
	PathStale bool   `json:"path_stale,omitempty"`
	Error     string `json:"error,omitempty"`
}

type autoStartBackend interface {
	Supported() bool
	Status(exePath string) AutoStartStatus
	SetEnabled(exePath string, enabled bool) error
}

// AutoStartStatus 返回当前缓存的开机自启动状态快照。
func (c *Controller) AutoStartStatus() AutoStartStatus {
	if c == nil {
		return AutoStartStatus{}
	}
	c.mu.RLock()
	st := c.autoStartState
	c.mu.RUnlock()
	return st
}

// RefreshAutoStart 主动探测操作系统真实自启动注册状态并刷新内部快照。
func (c *Controller) RefreshAutoStart() AutoStartStatus {
	if c == nil {
		return AutoStartStatus{}
	}
	backend, exePath := c.autoStartContext()
	if backend == nil || !backend.Supported() {
		st := AutoStartStatus{Supported: false}
		c.setAutoStartState(st)
		return st
	}
	st := backend.Status(exePath)
	c.setAutoStartState(st)
	return st
}

// syncAutoStartPathIfEnabled 在启动时检测真实自启状态；
// 若已开启但注册路径已过时（如用户移动了可执行文件或 .app 目录），则自动重写为当前路径。
func (c *Controller) syncAutoStartPathIfEnabled() {
	if c == nil {
		return
	}
	backend, exePath := c.autoStartContext()
	if backend == nil || !backend.Supported() {
		c.setAutoStartState(AutoStartStatus{Supported: false})
		return
	}
	st := backend.Status(exePath)
	if st.Supported && st.Enabled && st.PathStale && exePath != "" {
		if err := backend.SetEnabled(exePath, true); err == nil {
			st = backend.Status(exePath)
		} else {
			st.Error = err.Error()
		}
	}
	c.setAutoStartState(st)
}

// SetAutoStart 启用或禁用当前用户的操作系统开机自启动，并立即刷新快照与通知托盘。
func (c *Controller) SetAutoStart(enabled bool) (AutoStartStatus, error) {
	if c == nil {
		return AutoStartStatus{}, errors.New("desktop controller is nil")
	}
	backend, exePath := c.autoStartContext()
	if backend == nil || !backend.Supported() {
		st := AutoStartStatus{Supported: false}
		c.setAutoStartState(st)
		return st, errors.New("当前平台暂不支持开机自启动设置")
	}
	if enabled && strings.TrimSpace(exePath) == "" {
		return c.AutoStartStatus(), errors.New("无法定位当前桌面端可执行文件路径")
	}
	if err := backend.SetEnabled(exePath, enabled); err != nil {
		st := backend.Status(exePath)
		st.Error = err.Error()
		c.setAutoStartState(st)
		return st, err
	}
	st := backend.Status(exePath)
	c.setAutoStartState(st)
	c.emitStateChange()
	return st, nil
}

func (c *Controller) autoStartContext() (autoStartBackend, string) {
	c.mu.RLock()
	backend := c.autoStartBackend
	exePath := strings.TrimSpace(c.selfExePath)
	c.mu.RUnlock()
	if backend == nil {
		backend = defaultAutoStartBackend()
	}
	if exePath == "" {
		if detected, err := os.Executable(); err == nil {
			if resolved, rerr := filepath.EvalSymlinks(detected); rerr == nil && strings.TrimSpace(resolved) != "" {
				exePath = resolved
			} else {
				exePath = detected
			}
		}
	}
	return backend, strings.TrimSpace(exePath)
}

func (c *Controller) setAutoStartState(st AutoStartStatus) {
	c.mu.Lock()
	c.autoStartState = st
	c.mu.Unlock()
}

// formatWindowsAutoStartCommand 构造写入 HKCU Run 注册表的启动命令行，带引号兼容含空格路径并附带 --minimized。
func formatWindowsAutoStartCommand(exePath string) string {
	clean := strings.TrimSpace(exePath)
	if clean == "" {
		return ""
	}
	return `"` + clean + `" ` + autoStartMinimizedFlag
}

// parseWindowsAutoStartExecutable 从 Windows Run 注册表命令行中提取可执行文件路径。
func parseWindowsAutoStartExecutable(cmdLine string) string {
	s := strings.TrimSpace(cmdLine)
	if s == "" {
		return ""
	}
	if strings.HasPrefix(s, `"`) {
		rest := s[1:]
		if before, _, found := strings.Cut(rest, `"`); found {
			return strings.TrimSpace(before)
		}
		return strings.TrimSpace(rest)
	}
	fields := strings.Fields(s)
	if len(fields) == 0 {
		return ""
	}
	return strings.TrimSpace(fields[0])
}

// sameExecutablePath 判断两条可执行文件路径是否等价（Windows 下忽略大小写与正反斜杠差异）。
func sameExecutablePath(a, b string, caseInsensitive bool) bool {
	na := normalizeExecutablePath(a, caseInsensitive)
	nb := normalizeExecutablePath(b, caseInsensitive)
	if na == "" || nb == "" {
		return false
	}
	if caseInsensitive {
		return strings.EqualFold(na, nb)
	}
	return na == nb
}

func normalizeExecutablePath(p string, windowsStyle bool) string {
	s := strings.TrimSpace(p)
	if s == "" {
		return ""
	}
	if windowsStyle {
		s = strings.ReplaceAll(s, "/", `\`)
		for strings.Contains(s, `\\`) && !strings.HasPrefix(s, `\\`) {
			s = strings.ReplaceAll(s, `\\`, `\`)
		}
		if len(s) > 3 {
			s = strings.TrimRight(s, `\`)
		}
		return s
	}
	return filepath.Clean(s)
}

// renderMacOSLaunchAgentPlist 生成符合 macOS LaunchAgents 规范的 XML plist 内容。
func renderMacOSLaunchAgentPlist(exePath string) string {
	var escaped bytes.Buffer
	_ = xml.EscapeText(&escaped, []byte(strings.TrimSpace(exePath)))
	return fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>Label</key>
	<string>%s</string>
	<key>ProgramArguments</key>
	<array>
		<string>%s</string>
		<string>%s</string>
	</array>
	<key>RunAtLoad</key>
	<true/>
	<key>ProcessType</key>
	<string>Interactive</string>
</dict>
</plist>
`, macOSLaunchAgentLabel, escaped.String(), autoStartMinimizedFlag)
}

// parseMacOSLaunchAgentProgram 解析 LaunchAgent plist 中 ProgramArguments 的首个可执行文件路径。
func parseMacOSLaunchAgentProgram(plistContent string) string {
	dec := xml.NewDecoder(strings.NewReader(plistContent))
	var (
		expectProgramArgs bool
		inProgramArray    bool
	)
	for {
		tok, err := dec.Token()
		if err != nil {
			if errors.Is(err, io.EOF) {
				return ""
			}
			return ""
		}
		start, ok := tok.(xml.StartElement)
		if !ok {
			if end, isEnd := tok.(xml.EndElement); isEnd && inProgramArray && end.Name.Local == "array" {
				return ""
			}
			continue
		}
		switch start.Name.Local {
		case "key":
			var keyName string
			if err := dec.DecodeElement(&keyName, &start); err != nil {
				return ""
			}
			expectProgramArgs = strings.TrimSpace(keyName) == "ProgramArguments"
		case "array":
			if expectProgramArgs {
				inProgramArray = true
				expectProgramArgs = false
			}
		case "string":
			if inProgramArray {
				var first string
				if err := dec.DecodeElement(&first, &start); err != nil {
					return ""
				}
				return strings.TrimSpace(first)
			}
			expectProgramArgs = false
		default:
			if !inProgramArray {
				expectProgramArgs = false
			}
		}
	}
}
