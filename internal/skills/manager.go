package skills

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
)

// Scope 描述 Skill 的安装作用域（全局用户级或当前项目级）。
type Scope string

const (
	// ScopeGlobal 安装到用户全局目录（~/.agents/skills/<name> 及宿主软链）。
	ScopeGlobal Scope = "global"
	// ScopeProject 安装到当前工作目录（./.agents/skills/<name> 及项目内宿主软链）。
	ScopeProject Scope = "project"
)

// InstallState 描述单个官方 Skill 在目标环境中的安装与漂移状态。
type InstallState string

const (
	// StateNotInstalled 表示尚未安装。
	StateNotInstalled InstallState = "not_installed"
	// StateInstalled 表示已安装且与当前二进制内嵌版本完全一致。
	StateInstalled InstallState = "installed"
	// StateOutdated 表示已安装、本地未篡改，但二进制内置版本已更新。
	StateOutdated InstallState = "outdated"
	// StateModified 表示受管安装副本在本地被手动修改，默认拒绝覆盖。
	StateModified InstallState = "modified"
	// StateUnmanaged 表示目录已存在但非 askify skill 写入且内容不同，默认拒绝覆盖。
	StateUnmanaged InstallState = "unmanaged"
)

const (
	actionInstalled   = "installed"
	actionUpdated     = "updated"
	actionUnchanged   = "unchanged"
	actionUninstalled = "uninstalled"
	actionSkipped     = "skipped"
)

// Options 控制 Manager 的路径解析、宿主软链与安全覆盖行为。
type Options struct {
	FS        fs.FS
	Scope     Scope
	BaseDir   string
	HomeDir   string
	WorkDir   string
	Version   string
	LinkHosts bool
	Force     bool
}

// SkillStatus 描述单个 Skill 在目标作用域下的详细检查结果。
type SkillStatus struct {
	Name             string       `json:"name"`
	Tier             Tier         `json:"tier"`
	Default          bool         `json:"default"`
	Summary          string       `json:"summary"`
	State            InstallState `json:"state"`
	Path             string       `json:"path"`
	Links            []string     `json:"links,omitempty"`
	InstalledVersion string       `json:"installed_version,omitempty"`
	EmbeddedHash     string       `json:"embedded_hash"`
	FileCount        int          `json:"file_count"`
	LocalChanges     []string     `json:"local_changes,omitempty"`
}

// ActionResult 描述一次安装、更新或卸载操作的执行结果。
type ActionResult struct {
	Name    string       `json:"name"`
	Action  string       `json:"action"`
	State   InstallState `json:"state"`
	Path    string       `json:"path"`
	Links   []string     `json:"links,omitempty"`
	Skipped bool         `json:"skipped,omitempty"`
	Reason  string       `json:"reason,omitempty"`
}

type managedMeta struct {
	Schema     int               `json:"schema"`
	Name       string            `json:"name"`
	Version    string            `json:"version,omitempty"`
	BundleHash string            `json:"bundle_hash"`
	Files      map[string]string `json:"files"`
}

// Manager 负责管理内置官方 Skill 的发现、安装、多宿主软链、安全更新与卸载。
type Manager struct {
	fsys         fs.FS
	scope        Scope
	baseDir      string
	hostRoot     string
	version      string
	linkHosts    bool
	force        bool
	customDirSet bool
}

// NewManager 创建经过路径规范化的 Skill 管理器实例。
func NewManager(opts Options) (*Manager, error) {
	scope := opts.Scope
	if scope == "" {
		scope = ScopeGlobal
	}
	if scope != ScopeGlobal && scope != ScopeProject {
		return nil, fmt.Errorf("invalid scope %q (want %q or %q)", scope, ScopeGlobal, ScopeProject)
	}

	fsys := opts.FS
	if fsys == nil {
		fsys = DefaultFS()
	}

	var (
		baseDir      string
		hostRoot     string
		customDirSet bool
	)

	if trimmed := strings.TrimSpace(opts.BaseDir); trimmed != "" {
		abs, err := filepath.Abs(trimmed)
		if err != nil {
			return nil, fmt.Errorf("resolve --dir: %w", err)
		}
		baseDir = abs
		customDirSet = true
	} else {
		root, err := resolveScopeRoot(scope, opts.HomeDir, opts.WorkDir)
		if err != nil {
			return nil, err
		}
		hostRoot = root
		baseDir = filepath.Join(root, ".agents", "skills")
	}

	return &Manager{
		fsys:         fsys,
		scope:        scope,
		baseDir:      baseDir,
		hostRoot:     hostRoot,
		version:      strings.TrimSpace(opts.Version),
		linkHosts:    opts.LinkHosts && !customDirSet,
		force:        opts.Force,
		customDirSet: customDirSet,
	}, nil
}

func resolveScopeRoot(scope Scope, homeDir, workDir string) (string, error) {
	if scope == ScopeProject {
		if trimmed := strings.TrimSpace(workDir); trimmed != "" {
			return filepath.Abs(trimmed)
		}
		return os.Getwd()
	}
	if trimmed := strings.TrimSpace(homeDir); trimmed != "" {
		return filepath.Abs(trimmed)
	}
	return os.UserHomeDir()
}

// BaseDir 返回当前管理器落盘 Skill 实体的根目录。
func (m *Manager) BaseDir() string {
	return m.baseDir
}

// Scope 返回当前生效的作用域。
func (m *Manager) Scope() Scope {
	return m.scope
}

// List 返回全部内置官方 Skill 及其在当前环境的安装状态。
func (m *Manager) List() ([]SkillStatus, error) {
	catalog, err := LoadCatalog(m.fsys)
	if err != nil {
		return nil, err
	}
	statuses := make([]SkillStatus, 0, len(catalog))
	for _, entry := range catalog {
		st, err := m.inspectEntry(entry)
		if err != nil {
			return nil, err
		}
		statuses = append(statuses, st)
	}
	return statuses, nil
}

// Install 安装指定 Skill：
// - names 非空时按名称精确安装；
// - installAll 为 true 时安装全部官方 Skill；
// - 两者都未指定时仅安装 catalog 中 default=true 的核心 Skill。
func (m *Manager) Install(names []string, installAll bool) ([]ActionResult, error) {
	targets, err := m.resolveTargets(names, installAll, false)
	if err != nil {
		return nil, err
	}
	results := make([]ActionResult, 0, len(targets))
	for _, entry := range targets {
		res, err := m.installEntry(entry)
		if err != nil {
			return results, err
		}
		results = append(results, res)
	}
	return results, nil
}

// Update 升级 Skill：
// - names 为空时仅升级当前已安装（非 not_installed）的官方 Skill，不自动塞入未选装的可选 Skill；
// - names 非空时只更新指定 Skill（若尚未安装则跳过提示使用 install）。
func (m *Manager) Update(names []string) ([]ActionResult, error) {
	targets, err := m.resolveTargets(names, false, true)
	if err != nil {
		return nil, err
	}
	results := make([]ActionResult, 0, len(targets))
	for _, entry := range targets {
		st, err := m.inspectEntry(entry)
		if err != nil {
			return results, err
		}
		if st.State == StateNotInstalled {
			if len(names) > 0 {
				results = append(results, ActionResult{
					Name:    entry.Name,
					Action:  actionSkipped,
					State:   StateNotInstalled,
					Path:    st.Path,
					Skipped: true,
					Reason:  "尚未安装，请改用 askify skill install " + entry.Name,
				})
			}
			continue
		}
		res, err := m.installEntry(entry)
		if err != nil {
			return results, err
		}
		results = append(results, res)
	}
	return results, nil
}

// Uninstall 卸载指定官方 Skill，移除实体目录并清理指向该目录的宿主软链。
func (m *Manager) Uninstall(names []string) ([]ActionResult, error) {
	if len(names) == 0 {
		return nil, errors.New("请指定至少一个要卸载的 Skill 名称")
	}
	targets, err := m.resolveTargets(names, false, false)
	if err != nil {
		return nil, err
	}
	results := make([]ActionResult, 0, len(targets))
	for _, entry := range targets {
		res, err := m.uninstallEntry(entry)
		if err != nil {
			return results, err
		}
		results = append(results, res)
	}
	return results, nil
}

func (m *Manager) resolveTargets(names []string, installAll, allInstalledDefault bool) ([]Entry, error) {
	catalog, err := LoadCatalog(m.fsys)
	if err != nil {
		return nil, err
	}
	if len(names) > 0 {
		byName := make(map[string]Entry, len(catalog))
		for _, entry := range catalog {
			byName[entry.Name] = entry
		}
		seen := make(map[string]struct{}, len(names))
		out := make([]Entry, 0, len(names))
		for _, raw := range names {
			name := strings.TrimSpace(raw)
			if name == "" {
				continue
			}
			entry, ok := byName[name]
			if !ok {
				return nil, fmt.Errorf("%w: %q（可运行 askify skill list 查看内置列表）", ErrSkillNotFound, name)
			}
			if _, dup := seen[name]; dup {
				continue
			}
			seen[name] = struct{}{}
			out = append(out, entry)
		}
		return out, nil
	}
	if installAll || allInstalledDefault {
		return catalog, nil
	}
	defaults := make([]Entry, 0, len(catalog))
	for _, entry := range catalog {
		if entry.Default {
			defaults = append(defaults, entry)
		}
	}
	return defaults, nil
}

func (m *Manager) skillDir(name string) string {
	return filepath.Join(m.baseDir, name)
}

func (m *Manager) inspectEntry(entry Entry) (SkillStatus, error) {
	bundle, err := LoadBundle(m.fsys, entry)
	if err != nil {
		return SkillStatus{}, err
	}
	targetDir := m.skillDir(entry.Name)
	st := SkillStatus{
		Name:         entry.Name,
		Tier:         entry.Tier,
		Default:      entry.Default,
		Summary:      entry.Summary,
		State:        StateNotInstalled,
		Path:         targetDir,
		EmbeddedHash: bundle.BundleHash[:12],
		FileCount:    len(bundle.Files),
		Links:        m.activeHostLinks(entry.Name, targetDir),
	}

	info, err := os.Stat(targetDir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return st, nil
		}
		return SkillStatus{}, fmt.Errorf("stat %s: %w", targetDir, err)
	}
	if !info.IsDir() {
		st.State = StateUnmanaged
		return st, nil
	}

	meta, metaState := readManagedMeta(targetDir)
	switch metaState {
	case metaCorrupt:
		st.State = StateUnmanaged
		return st, nil
	case metaMissing:
		diffs := diffDiskAgainstHashes(targetDir, bundle.FileHashes)
		if len(diffs) == 0 {
			st.State = StateInstalled
		} else {
			st.State = StateUnmanaged
			st.LocalChanges = diffs
		}
		return st, nil
	case metaValid:
		// 继续校验受管元数据与当前磁盘哈希。
	}

	st.InstalledVersion = meta.Version
	localDiffs := diffDiskAgainstHashes(targetDir, meta.Files)
	if len(localDiffs) > 0 {
		st.State = StateModified
		st.LocalChanges = localDiffs
		return st, nil
	}
	if meta.BundleHash == bundle.BundleHash {
		st.State = StateInstalled
		return st, nil
	}
	st.State = StateOutdated
	return st, nil
}

func (m *Manager) installEntry(entry Entry) (ActionResult, error) {
	st, err := m.inspectEntry(entry)
	if err != nil {
		return ActionResult{}, err
	}
	bundle, err := LoadBundle(m.fsys, entry)
	if err != nil {
		return ActionResult{}, err
	}
	targetDir := st.Path

	if (st.State == StateModified || st.State == StateUnmanaged) && !m.force {
		return ActionResult{}, fmt.Errorf(
			"skill %q 当前状态为 %s（%s），检测到本地差异 %v；如需覆盖请附加 --force",
			entry.Name, st.State, targetDir, st.LocalChanges,
		)
	}

	_, metaState := readManagedMeta(targetDir)
	if st.State == StateInstalled && metaState == metaValid && !m.force {
		links := m.ensureHostLinks(entry.Name, targetDir)
		return ActionResult{
			Name:   entry.Name,
			Action: actionUnchanged,
			State:  StateInstalled,
			Path:   targetDir,
			Links:  links,
		}, nil
	}

	if err := writeSkillBundle(targetDir, bundle, m.version); err != nil {
		return ActionResult{}, err
	}
	links := m.ensureHostLinks(entry.Name, targetDir)

	action := actionInstalled
	if st.State != StateNotInstalled {
		action = actionUpdated
	}
	return ActionResult{
		Name:   entry.Name,
		Action: action,
		State:  StateInstalled,
		Path:   targetDir,
		Links:  links,
	}, nil
}

func (m *Manager) uninstallEntry(entry Entry) (ActionResult, error) {
	st, err := m.inspectEntry(entry)
	if err != nil {
		return ActionResult{}, err
	}
	removedLinks := m.removeHostLinks(entry.Name, st.Path)
	if st.State == StateNotInstalled {
		return ActionResult{
			Name:    entry.Name,
			Action:  actionSkipped,
			State:   StateNotInstalled,
			Path:    st.Path,
			Links:   removedLinks,
			Skipped: true,
			Reason:  "尚未安装",
		}, nil
	}
	if err := os.RemoveAll(st.Path); err != nil {
		return ActionResult{}, fmt.Errorf("remove skill dir %s: %w", st.Path, err)
	}
	return ActionResult{
		Name:   entry.Name,
		Action: actionUninstalled,
		State:  StateNotInstalled,
		Path:   st.Path,
		Links:  removedLinks,
	}, nil
}

func writeSkillBundle(targetDir string, bundle *Bundle, version string) error {
	if err := os.MkdirAll(filepath.Dir(targetDir), 0o750); err != nil {
		return fmt.Errorf("create skills parent dir: %w", err)
	}

	// 清理旧受管目录中被新版本删除的文件，避免残留过期脚本或资源。
	if oldMeta, metaState := readManagedMeta(targetDir); metaState == metaValid {
		for oldRel := range oldMeta.Files {
			if _, stillPresent := bundle.Files[oldRel]; !stillPresent {
				_ = os.Remove(filepath.Join(targetDir, filepath.FromSlash(oldRel)))
			}
		}
	}

	if err := os.MkdirAll(targetDir, 0o750); err != nil {
		return fmt.Errorf("create skill dir %s: %w", targetDir, err)
	}

	relPaths := make([]string, 0, len(bundle.Files))
	for rel := range bundle.Files {
		relPaths = append(relPaths, rel)
	}
	sort.Strings(relPaths)

	for _, rel := range relPaths {
		dst := filepath.Join(targetDir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(dst), 0o750); err != nil {
			return fmt.Errorf("mkdir %s: %w", filepath.Dir(dst), err)
		}
		perm := os.FileMode(0o600)
		if strings.HasPrefix(rel, "scripts/") {
			perm = 0o700
		}
		if err := os.WriteFile(dst, bundle.Files[rel], perm); err != nil { // #nosec G703 -- dst is constrained to targetDir + validated embedded rel path
			return fmt.Errorf("write %s: %w", dst, err)
		}
	}

	meta := managedMeta{
		Schema:     1,
		Name:       bundle.Entry.Name,
		Version:    version,
		BundleHash: bundle.BundleHash,
		Files:      bundle.FileHashes,
	}
	metaBytes, err := json.MarshalIndent(meta, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal skill meta: %w", err)
	}
	metaBytes = append(metaBytes, '\n')
	metaPath := filepath.Join(targetDir, metaFilename)
	if err := os.WriteFile(metaPath, metaBytes, 0o600); err != nil { // #nosec G703 -- fixed metadata filename under targetDir
		return fmt.Errorf("write %s: %w", metaPath, err)
	}
	return nil
}

type metaStatus uint8

const (
	metaMissing metaStatus = iota
	metaValid
	metaCorrupt
)

func readManagedMeta(targetDir string) (*managedMeta, metaStatus) {
	metaPath := filepath.Join(targetDir, metaFilename)
	raw, err := os.ReadFile(metaPath) // #nosec G304,G703 -- fixed metadata filename inside managed skill dir
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, metaMissing
		}
		return nil, metaCorrupt
	}
	var meta managedMeta
	if err := json.Unmarshal(raw, &meta); err != nil {
		return nil, metaCorrupt
	}
	return &meta, metaValid
}

func diffDiskAgainstHashes(targetDir string, expected map[string]string) []string {
	keys := make([]string, 0, len(expected))
	for k := range expected {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	var diffs []string
	for _, rel := range keys {
		full := filepath.Join(targetDir, filepath.FromSlash(rel))
		raw, err := os.ReadFile(full) // #nosec G304,G703 -- rel comes from validated catalog/meta file list under targetDir
		if err != nil {
			diffs = append(diffs, rel)
			continue
		}
		if sha256Hex(raw) != expected[rel] {
			diffs = append(diffs, rel)
		}
	}
	return diffs
}

// hostSkillLinkPaths 返回当前作用域下需要维护软链的宿主 Skill 路径（目前针对 Claude Code 的 .claude/skills）。
// Codex / Cursor / Pi 等现代宿主原生直读 .agents/skills，无需额外软链。
func (m *Manager) hostSkillLinkPaths(name string) []string {
	if !m.linkHosts || m.hostRoot == "" {
		return nil
	}
	claudeRoot := filepath.Join(m.hostRoot, ".claude")
	info, err := os.Stat(claudeRoot)
	if err != nil || !info.IsDir() {
		return nil
	}
	return []string{filepath.Join(claudeRoot, "skills", name)}
}

func (m *Manager) ensureHostLinks(name, targetDir string) []string {
	linkPaths := m.hostSkillLinkPaths(name)
	if len(linkPaths) == 0 {
		return nil
	}
	var created []string
	for _, linkPath := range linkPaths {
		if err := os.MkdirAll(filepath.Dir(linkPath), 0o750); err != nil {
			continue
		}
		relTarget, err := filepath.Rel(filepath.Dir(linkPath), targetDir)
		if err != nil {
			relTarget = targetDir
		}
		if fi, err := os.Lstat(linkPath); err == nil {
			if fi.Mode()&os.ModeSymlink != 0 {
				if cur, rErr := os.Readlink(linkPath); rErr == nil && cur == relTarget {
					created = append(created, linkPath)
					continue
				}
				_ = os.Remove(linkPath)
			} else {
				// 不覆盖用户已手工建立的真实目录
				continue
			}
		}
		if err := os.Symlink(relTarget, linkPath); err == nil {
			created = append(created, linkPath)
		} else if runtime.GOOS != "windows" {
			continue
		}
	}
	return created
}

func (m *Manager) activeHostLinks(name, targetDir string) []string {
	linkPaths := m.hostSkillLinkPaths(name)
	var active []string
	for _, linkPath := range linkPaths {
		if symlinkPointsTo(linkPath, targetDir) {
			active = append(active, linkPath)
		}
	}
	return active
}

func (m *Manager) removeHostLinks(name, targetDir string) []string {
	linkPaths := m.hostSkillLinkPaths(name)
	var removed []string
	for _, linkPath := range linkPaths {
		if symlinkPointsTo(linkPath, targetDir) {
			if err := os.Remove(linkPath); err == nil {
				removed = append(removed, linkPath)
			}
		}
	}
	return removed
}

func symlinkPointsTo(linkPath, targetDir string) bool {
	fi, err := os.Lstat(linkPath)
	if err != nil || fi.Mode()&os.ModeSymlink == 0 {
		return false
	}
	dest, err := os.Readlink(linkPath)
	if err != nil {
		return false
	}
	resolved := dest
	if !filepath.IsAbs(resolved) {
		resolved = filepath.Join(filepath.Dir(linkPath), dest)
	}
	return filepath.Clean(resolved) == filepath.Clean(targetDir)
}
