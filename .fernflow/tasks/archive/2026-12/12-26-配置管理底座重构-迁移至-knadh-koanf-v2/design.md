# Technical Design: 配置管理底座重构：迁移至 knadh/koanf/v2

## Approach and Constraints

1. **逐层独立 `koanf.Koanf` 实例，避免全局状态**：
   - 每次 `LoadLayeredConfig` / `LoadConfig` 均新建局部变量实例，绝不使用包级全局 `*koanf.Koanf`。
   - 按顺序构建：`base`（`DefaultConfig()` via `structs.Provider`）→ `globalLayer`（JSON）→ `projectLayer`（JSON）→ `envLayer`（基于映射表从注入的 `getenv` 读取并产出 `confmap`）→ 可选 `overrideLayer`（CLI / 桌面端显式 flag）。
   - 每一层在 `Merge` 前检查该层自身的 `Exists("server")`、`Exists("token")`、`Exists("profile")` / `Exists("active_profile")`（并判断非空），直接生成 `configLayerFlags`，无缝保留 `applyResolvedProfile` 的防跨实例凭据串用逻辑，彻底删掉手写 `map[string]json.RawMessage` 探测代码。

2. **Struct Tag 与解码器接线**：
   - 现有 `Config` 及嵌套子结构体全部已标 `json:"..."`（含 Go 1.24+ 的 `omitzero` / `omitempty`），`koanf.UnmarshalWithConf` 可直接指定 `Tag: "json"`（配合自定义 `mapstructure.DecoderConfig`），避免在几十个字段上重复维护两套几乎相同的 `json` + `koanf` tag。
   - 针对特殊类型准备精简 `DecodeHook`：自定义字符串枚举类型、逗号分隔切片（`ASKIFY_DINGTALK_ADMIN_UNIONS`）、`ASKIFY_WORKSPACES` 的 `name=/path` 解析、以及环境变量层的布尔/整型解析（仅作用于 env 映射阶段，避免污染 JSON 文件层弱类型行为）。

3. **环境变量声明式映射表（单一真源）**：
   - 用一张集中维护的 `envBindings` 描述表统一声明 `ASKIFY_*` 环境变量 → `koanf` 点分路径（例如 `DATABASE_URL -> database.url`、`S3_ENDPOINT -> storage.s3.endpoint`、`ADMIN_USERNAME -> auth.bootstrap_admin_username`）以及值解析器（string / bool / int / csv / workspaceSpecs / browserOpenPolicy）。
   - 既完整兼容现有扁平 `ASKIFY_*` 命名（如 `compose.example.yml` 与 Docker 部署脚本），又彻底消除分散在 `config.go`、`auth_config.go`、`db_config.go` 的手写 `apply*EnvOverrides`。

4. **CLI 与桌面端加载入口收敛**：
   - 在 `cmd/askify` 提供统一的 `loadCLIConfig(configFlag string)` 辅助函数替代 7 处重复的 `resolveConfigPath` + `FindProjectConfigPath` + `LoadLayeredConfig`。
   - `desktop/main.go` 改为将 `--mode` / `--server` / `--token` 通过 `desktop.RuntimeOptions` 显式覆盖，移除 `os.Setenv` 副作用。

## Key Decisions

1. **为什么先替换跑测试看差异，再定严格解码边界，而不是一步照搬绿地 `service-config.md` 全套规范？**
   - `askify` 已发布至 `v0.7.x`，存在大量存量用户 `config.json`（含 `token`、S3 密钥与桌面端自动写回字段）与扁平 `ASKIFY_*` Docker 部署配置。
   - 若直接照搬绿地规范（改 TOML、禁止配置文件存 secret、强制 `PREFIX_SECTION__KEY`）会造成大面积破坏性变更；先以 `koanf/v2` 平滑替换合并与加载底座、观察测试暴露出的实际行为差异，再决定哪些严格校验或行为变更值得采纳，风险最小且收益立竿见影。

2. **为什么直接复用 `Tag: "json"` 而不是为所有结构体新增 `koanf` tag？**
   - `Config` 及其子结构体需要通过 `encoding/json` 序列化给 `SaveConfig` 与部分 API 视图；单套 `json` tag 即可同时服务 `SaveConfig` 与 `koanf.UnmarshalWithConf`，消除双 tag 同步漂移风险。
   - 风险与核查点：需在实施时用单测验证 `mapstructure/v2` 对 `json:",omitzero"` 标签的解析兼容性（确认 `omitzero` 不会被误当成字段名）；若 `mapstructure/v2` 对 `omitzero` 有异常，则在对应字段补充 `koanf` tag 或改用 `TagName` 处理。

3. **冗余配置清理的兼容风险控制**
   - `ASKIFY_S3_PATH_STYLE` vs `ASKIFY_S3_FORCE_PATH_STYLE`、`ASKIFY_BROWSER_OPEN` vs `ASKIFY_OPEN_BROWSER` 等冗余项清理前先在全仓（含 `docs/`、`README*`、`skills/`、`compose.example.yml`、测试）检索引用，确保文档、示例与代码完全一致；对于已在外部发版文档中长期公开的变量名，实施时确认是否直接删除还是仅保留规范名并更新文档。
