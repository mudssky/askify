# 桌面端与 CLI 更新链路系统代理自动感知（PRD）

## 1. 问题背景与根因

当前 Askify 桌面端（`internal/desktop/updater.go`）与 CLI 自更新（`cmd/askify/update.go`）均直接使用 Go 标准库默认的 `&http.Client{}`，其底层 `http.DefaultTransport` 仅依赖 `http.ProxyFromEnvironment`（只读取 `HTTPS_PROXY` / `HTTP_PROXY` / `ALL_PROXY` / `NO_PROXY` 环境变量），**不会读取操作系统 GUI 配置的系统代理**：

1. **桌面端体验割裂**：
   - Windows 开始菜单/开机自启或 macOS Finder/LaunchAgent 启动的 GUI 进程通常无法继承终端 shell 的 `HTTPS_PROXY` 环境变量；
   - 许多代理工具（如 Clash / Mihomo / FlClash / Surge / v2rayN）默认仅开启「系统代理」而非 TUN 模式；
   - 结果是桌面端内置 WebView2 / WKWebView 本身原生跟随系统代理能正常上网，而 Go 后端更新器却直连 GitHub Releases 导致检查更新或下载安装包超时失败。
2. **CLI 场景同样受限**：
   - 在 Windows PowerShell / CMD、macOS 新终端或非交互式远端环境中，若用户只开了系统代理而未手动 export 环境变量，`askify update` 同样会直连 GitHub 443 超时。

---

## 2. 目标与非目标

### 目标
1. 新增纯 Go、**零 CGO** 公共包 `internal/netproxy`，统一为桌面端更新器与 CLI 自更新提供「显式配置 > 环境变量 > 操作系统系统代理」的代理自动解析能力。
2. 完整支持 Windows（注册表）与 macOS（`scutil --proxy`）系统代理读取，包括 HTTP / HTTPS / SOCKS5 协议与系统绕过列表。
3. **严格内网安全绕过**：始终强制绕过 `localhost` / `127.0.0.1` / `::1` 并尊重 `NO_PROXY`、Windows `ProxyOverride`（含 `<local>`）与 macOS `ExceptionsList`，确保访问局域网或私有自托管 Askify 服务端时绝不被误代理。
4. 为 CLI `askify update` 提供可选 `--proxy <url>` 显式覆盖开关，并在出错日志与 `--check --json` 诊断信息中**严格脱敏代理 URL 中的用户名/密码**。

### 非目标
- 不在 Phase 1 实现复杂 PAC（`.pac` JavaScript）脚本引擎（检测到仅配置 PAC 时记录提示并安全回退直连或环境变量，避免引入 JS 运行时依赖）。
- 不强行接管与本机回环网关（`127.0.0.1`）的通信。

---

## 3. 技术方案设计

### 3.1 代理解析优先级（`internal/netproxy`）

对每个目标请求 `req *http.Request`，按以下顺序决定代理：

1. **强制回环直连**：目标主机为 `localhost`、`127.0.0.1`、`::1` 或 loopback IP 时，直接返回 `nil`（不走任何代理）。
2. **显式指定代理**：若调用方传入显式代理 URL（如 CLI `--proxy` 或未来 `config.json` 配置项），且目标不命中 `NO_PROXY`，则使用该代理。
3. **标准环境变量代理**：调用 `http.ProxyFromEnvironment(req)`；只要环境变量中配置了任意有效代理（`HTTPS_PROXY` / `HTTP_PROXY` / `ALL_PROXY`，大小写兼容），以环境变量为准（完全兼容现有终端与容器习惯）。
4. **操作系统系统代理兜底**（仅当未设置环境变量代理时触发）：
   - **Windows（`proxy_windows.go`，零 CGO，复用 `golang.org/x/sys/windows/registry`）**：
     - 读取 `HKCU\Software\Microsoft\Windows\CurrentVersion\Internet Settings`：
       - `ProxyEnable`（DWORD == 1 时生效）
       - `ProxyServer`（支持单一 `host:port` 如 `127.0.0.1:7897` 默认补 `http://`，以及分协议 `http=127.0.0.1:7897;https=127.0.0.1:7897;socks=127.0.0.1:7898`）
       - `ProxyOverride`（分号分隔绕过列表：支持 `<local>` 无点号短主机名、通配符 `*.example.local` / `10.0.*`、CIDR 与精确主机）
   - **macOS（`proxy_darwin.go`，零 CGO）**：
     - 通过带短超时（如 1s）与短 TTL 缓存（如 15s）的 `scutil --proxy` 解析：
       - `HTTPSEnable` / `HTTPSProxy` / `HTTPSPort`
       - `HTTPEnable` / `HTTPProxy` / `HTTPPort`
       - `SOCKSEnable` / `SOCKSProxy` / `SOCKSPort`（构造 `socks5://host:port`；Go `http.Transport` 原生支持 SOCKS5）
       - `ExceptionsList`（支持 `*.local`、`169.254/16`、CIDR、域名后缀与精确主机）
   - **Linux（`proxy_linux.go`）**：
     - 默认依赖标准环境变量；可选评估在存在 `gsettings` 且桌面会话开启 `org.gnome.system.proxy mode == 'manual'` 时做只读兜底（无桌面或命令不存在时零开销静默跳过）。

### 3.2 接入范围

1. **桌面端更新器（`internal/desktop/updater.go`）**：
   - 检查 GitHub Releases（`checkGitHubUpdate`）与下载更新包（`downloadAndApplyUpdate`）统一使用 `netproxy.NewHTTPClient(timeout)`；
   - 若请求服务端 `/api/desktop/release`，同样受益于绕过规则（局域网/内网域名直连，公网托管服务端按需走代理）。
2. **CLI 自更新（`cmd/askify/update.go`）**：
   - 默认 `httpClient` 切换为 `netproxy.NewHTTPClient(60 * time.Second)`；
   - 新增 `--proxy <url>` 参数显式覆写代理；
   - 在 `--check --json` 或错误提示中输出脱敏后的代理来源提示（如 `direct` / `env` / `system` / `flag`，严禁暴露代理凭据）。
3. **可选后续扩展（Phase 2）**：
   - 在 `core.Config` / 桌面端设置页提供可选「更新代理模式（自动跟随系统 / 直连 / 自定义代理地址）」，方便复杂企业网络用户手动覆写。

### 3.3 安全与健壮性要求

- **凭据脱敏**：任何日志、错误包装或 JSON 诊断字段中出现代理 URL 时，统一剥离 `userinfo`（禁止泄露代理账号密码）。
- **协议校验**：仅接受 `http`、`https`、`socks5`、`socks5h` 代理协议，忽略损坏或畸形的注册表/系统配置条目，绝不 panic。
- **性能与缓存**：系统代理查询带轻量内存缓存（如 10–15 秒 TTL），避免单次更新下载或重试频繁拉起子进程或反复读注册表，同时确保用户切换系统代理开关后数秒内即生效。
- **跨平台零 CGO 构建**：保持 `CGO_ENABLED=0`（`make build`、`make desktop-check` 与 GitHub Actions 全 6 平台交叉编译无额外系统依赖）。

---

## 4. 验收标准与测试计划

1. **纯单元测试（全平台可跑）**：
   - Windows `ProxyServer`（单值与分协议）及 `ProxyOverride`（`<local>`、通配符、CIDR、精确匹配）解析测试；
   - macOS `scutil --proxy` 标准输出（HTTP/HTTPS/SOCKS5 开启/关闭、`ExceptionsList`、IPv6）解析测试；
   - 优先级测试：`--proxy` > 环境变量 > 系统代理；回环地址 `127.0.0.1` / `localhost` / `::1` 永远直连；
   - 代理凭据脱敏测试（`http://user:secret@127.0.0.1:7890` 脱敏输出）。
2. **集成回归**：
   - `cmd/askify`：`askify update` 通过本地 `httptest` HTTP 代理转发下载 `SHA256SUMS.txt` 与压缩包并完成替换；
   - `internal/desktop`：GitHub 更新检查与下载通过注入代理 Transport 正常工作；
   - 全量 `go test -race ./...`、`golangci-lint` 与 `make desktop-check` 均通过。
3. **真机手工验证（落地后）**：
   - Windows 开启系统代理（关闭 TUN、不设终端环境变量），验证 Askify Desktop 检查/下载 GitHub 更新及 PowerShell `askify update --check` 均正常走代理；
   - macOS 开启系统代理（关闭 TUN），验证 Askify.app 检查更新正常走代理，且连接局域网自托管 Askify 服务端不受影响。
