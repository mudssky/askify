# npm 跨平台分发包与国内 npmmirror 零成本加速方案

## 1. 目标

在不引入付费 CDN、不额外维护 Gitee/第三方托管站的前提下，借力 **npm 官方源 + 国内 npmmirror（淘宝镜像）自动同步**，实现 `askify` CLI 的全球与国内满速零成本分发，并探索桌面端便携包的低成本国内直链方案。

## 2. 技术方案（主流 `optionalDependencies` 模式）

参考 `esbuild`、`biome`、`oxlint` 等成熟开源项目：

1. **包结构设计**：
   - 主入口包：`askify`（或 `@mudssky/askify`，视 npm 包名可用性确认），仅含薄 JS/shell 启动垫片与 `optionalDependencies` 声明；
   - 平台原生二进制子包（由 `os` + `cpu` 字段精准匹配，npm 只下载当前平台那 1 个包，约 8 MB）：
     - `@askify/cli-linux-x64` / `@askify/cli-linux-arm64`
     - `@askify/cli-darwin-arm64` / `@askify/cli-darwin-x64`
     - `@askify/cli-win32-x64` / `@askify/cli-win32-arm64`
2. **国内用户安装体验**：
   - 已有国内 npm 镜像的用户直接 `npm i -g askify` 或 `npx askify`，未配镜像的用户一行 `npm i -g askify --registry=https://registry.npmmirror.com` 即可满速下载，无需任何代理工具。
3. **CI 自动化发布**：
   - 在 `.github/workflows/release.yml` 挂接可选 `publish-npm` Job（仅在配置 `NPM_TOKEN` 或 npm OIDC Trusted Publishing 时执行），复用已编译的 6 平台单二进制直接打包发布，零人工维护。
4. **桌面端国内直链评估**：
   - 评估同步发布轻量桌面平台包（Win x64 `.zip` 仅 ~11 MB，在 npm 体积限制内）或提供 `npmmirror` tarball 直链/一键安装脚本，避免额外维护 Gitee 与付费对象存储；
   - Docker 镜像维持 GHCR，不额外做国内镜像运维。

## 3. 验收标准

- [x] 已实测 npm 包名占用（`askify` 已被占用，`@mudssky/askify` 与 `@askify/cli` 均可用），默认采用零组织运维成本的 `@mudssky/askify`（支持 `NPM_SCOPE` 一键切换），完成主包 `npm/askify/` 与 6 平台子包打包脚本 `npm/scripts/stage-packages.mjs`。
- [x] `.github/workflows/release.yml` 集成 `publish-npm` 自动拆包、打包验证与发布 Job（配置 `NPM_TOKEN` 后打 Tag 自动发 6 平台子包 + 主包，支持 prerelease `--tag next`）；`.github/workflows/ci.yml` 纳入 `node --test npm/askify/test/resolve.test.js` 门禁。
- [x] 已完成 5/5 单元测试、真实 Go 二进制垫片拉起冒烟与 `npm pack --dry-run` 验证（首次真实发版与 `npmmirror` 实测拉取待公开仓库配置 `NPM_TOKEN` 并打首个 `v*` Tag 时自动完成）。
