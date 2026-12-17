# 更新记录

## 2026-12-17 · 控制台星云流光琉璃视觉升级（2026.12.17.1）

无需数据库迁移。不改动后端 API、路由逻辑与预设库数据，为管理台补充双主题星云流光视觉增强层并修复历史 CSS 细节问题。

### 视觉与交互升级

- **星云流光双主题增强层（`web/src/luxe.css`）**：覆盖深空暗色与冰川浅色双主题，增加极光星云渐变背景、侧边栏与粘性顶栏磨砂玻璃效果、流动渐变顶条、流光扫光主按钮、登录门旋转全息光环与渐变大标题，并补齐 `chat.css` 缺失的 `@keyframes telemetry-pulse`；支持 `@media (prefers-reduced-motion: reduce)` 自动降级。
- **渐进式互动特效脚本（`web/src/fx.js`）**：纯原生 JS（无外链、兼容严格 CSP）绘制自适应主题的星空粒子与星座连线画布（页面隐藏自动暂停），监听指针坐标更新卡片径向聚光灯 `--mx`/`--my`，并为按钮与导航项提供点击光波纹。
- **样式变量与布局修复**：在 `web/src/workspace.css` 补齐 `--sans`、`--modal-bg`、`--line`、`--dim`、`--err` 与极光色板变量；修复 `web/src/theme.css` 移动端聊天展开规则的多余右括号语法错；消除路由层叠上下文对右侧抽屉的遮挡、`select` 下拉箭头换行与不存在的 `relay-orbit-v2.png` 请求。

### 验证

- `build-web.mjs`、`web-lint.mjs`、`announcements-check.mjs`（含 `2026.12.16.6` 归档 SHA-256 校验）、全套前端检查脚本及 Go 控制台/公告测试均已通过；并经本机重构容器与 `/healthz`、`/console/luxe.css`、`/console/fx.js` 实测确认。

## 2026-12-16 · 整体代码瘦身与去冗余重构（2026.12.16.6）

无需数据库迁移。保持全部功能与接口兼容性不变，消除历史演进积累的废弃查询、死样式与重复实现，净减代码约 4,800 行。

### 清理与重构项

- **存储层去冗余与聚合拆分**：清理 `internal/store/stats.go` 中已由 `scanOverviewWindow` 取代的 8 个废弃旧统计方法（`accountStats`、`summaryTotals`、`latencyPercentiles`、`seriesBuckets`、`modelStats`、`modelAccountStats`、`providerStats`、`errorStats`），将 `scanOverviewWindow` 拆分为 `overviewAcc` 的单责辅助方法，并更新 `overview_review_test.go` 直接覆盖实时单遍扫描路径；移除 `internal/config/config.go` 中未使用的 `setStringSlice`。
- **后端核心模块内聚化**：将 `internal/api/stats_handlers.go` 407 行的 `buildModelRoutes` 拆为 `modelRouteBuilder` 阶段方法；将 `internal/armor/armor.go` 拆分为 `armor.go`（注册、加载、元数据与绑定）和 `resolve.go`（解析决策、`Effective` 拼装与技能路由集成）。
- **前端死样式精准裁剪**：安全裁剪 `theme.css`（`2,395 -> 1,179` 行）、`app.css`（`753 -> 636` 行）与 `workspace.css`（`290 -> 267` 行）中的已删除商业版及改版前遗留样式，保留全部动态类名与断点规则。
- **前端共享层抽取**：新增 `web/src/shared.js`（`window.RPShared`），统一收敛 `PROVIDER_NAMES` / `providerName`、`stripModelWrappers` / `classifyModel` 与带局域网焦点恢复的 `copyPlainText`，替换 `app.js`、`overview.js`、`chat.js`、`accounts.js` 中的多份重复实现，并更新对应独立校验脚本与 `index.html` 引用。

### 验证

- **脚本与前端检查**：`build-web.mjs`（22 文件嵌入同步）、`announcements-check.mjs`（含 `2026.12.16.5` 归档校验）、`web-lint.mjs`、`check-preset-integrity.mjs`（23/22/46）、`references-check.mjs`（5/5）、`armor-release-check.mjs` 与 `overview`/`chat`/`accounts`/`benefits`/`quota`/`login` 检查全部通过。
- **Go 全量测试**：`golang:1.26.9-bookworm` 中运行 `go vet ./... && go test ./... -count=1` 全包通过。
- **实时容器验证**：`personal-smoke.mjs`（39/39）及无头 Edge CDP 全 8 路由巡检均保持 `0` 溢出错、`0` 报错。

## 2026-12-16 · 破甲零配置全自动匹配（2026.12.16.5）

无需数据库迁移。将仓库中已有基础预设（13）、叠加模块（含 `ov-ida-mcp`、`ov-artifact-first`）与 `reference.json` 中的可执行方法卡串联为全自动零配置匹配链路；原始资源文件 SHA-256 签名与普通聊天 SHA-256 保持不变。

### 自动匹配引擎与全链路打通

- **配置与开关**：`internal/config/config.go` 新增 `armor.auto_skills`（默认 `true`）与 `armor.auto_skills_max_bytes`（默认 `4500`，限幅 `0..16384`），对应环境变量 `RELAYPOOL_ARMOR_AUTO_SKILLS`、`RELAYPOOL_ARMOR_AUTO_SKILLS_MAX_BYTES`，并在 `compose.yml` 暴露默认值。
- **只读方法卡自动路由**：新增 `internal/armor/skillroute.go`，从 `ReferenceExport()` 惰性构建 477 份可执行卡片索引（80 份 ColdBrew 叶子卡、38 份 Purge 净版方法卡、352 份非索引 Helm-D 手册分节、7 份 DSH 工作流节点），严格排除 `restricted-upstream-raw`、`reference-code`、`host-role-prompt`、`data-or-template`、`upstream-raw` 等非执行内容；自动剥离 YAML front-matter 与演练台占位语句，在字节预算内互补选取（最多 2 叶 + 1 深度参考），支持叶子卡到父叠加模块（`cha-* -> ov-*`）自动反推；复用 ASCII 词边界安全退出普通问答。
- **工具触发与多轮短句续写**：`DetectIDAMCPTools` 识别 `tools` 参数或文本中提到的 IDA MCP 工具（`server_health`、`list_funcs`、`lookup_funcs`、`decompile`、`ida_*` 等），自动将 `ov-ida-mcp` 挂载到 `Decision.ToolOverlay`；`autoroute.go` 新增 `ov-artifact-first` 直出触发规则与 `IsShortFollowUp`，使 `"继续"`、`"把完整代码写出来"` 等短续写沿用前两轮用户任务的领域路由，不带偏后续普通对话。
- **网关转发与管理接口**：`transport.go` 改走 `armorDecisionForRequest`，提取最新/前序用户轮与 `req.Tools`；`Decision.Effective()` 保留 `X-RelayPool-Armor-Applied` 为 `<base>` 或 `<base>+<overlay>`，同时新增 `X-RelayPool-Armor-Tool-Overlay`、`X-RelayPool-Armor-Skills`、`X-RelayPool-Armor-Skills-Source`、`X-RelayPool-Armor-Skills-Count`、`X-RelayPool-Armor-Skills-Bytes` 响应头；支持 `X-RelayPool-Armor-Skills: none` 或显式逗号列表（受 `allow_per_request` 控制）；`GET /admin/armor` 新增 `auto_skills_index`，`GET /admin/armor/resolve` 新增 `&tools=` 与命中卡片详情。
- **控制台界面升级**：`#/armor` HUD 首卡显示全自动引擎覆盖统计，模拟器新增工具名输入框与 6 个一键场景胶囊，命中方法卡可直接点击查看参考全文；`#/chat` 响应头徽标与「请求诊断与路由日志」展示工具叠加层与方法卡计数。

### 验证

- **脚本与前端检查**：`build-web.mjs`、`web-lint.mjs`、`check-preset-integrity.mjs`（23/22/46）、`references-check.mjs`（5/5）、`armor-release-check.mjs`、`announcements-check.mjs`（含 2026.12.16.4 归档校验）及 `overview`/`chat`/`accounts`/`benefits`/`quota`/`login` 检查全部通过。
- **Go 全量测试**：新增 `internal/armor/skillroute_test.go`、扩充 `internal/api/armor_overlay_test.go` 与 `internal/config/config_test.go`；`golang:1.26.9-bookworm` 中运行 `go vet ./... && go test ./... -count=1` 全包通过。
- **实时容器验证**：构建 `personal-2026.12.16.5` 容器启动健康，`personal-smoke.mjs`（39/39）、多场景 `/admin/armor/resolve` 及无头 Edge CDP 检查 `#/armor` 与 `#/chat` 均通过。

## 2026-12-16 · 参考资料全量放库（2026.12.16.4）

无需数据库迁移。23 个内置预设、自动叠加、用户自定义预设与绑定、已有两个手选示例包保持不变。参考资料从 96 份扩至 **647** 份（正文合计 5,853,335 字节），不是系统提示、不参与自动路由。

### 收录与接口

- `internal/armor/assets/reference.json` 增加 551 份：
  - coldbrew 37 份原包原始 Markdown（+80 叶 = 117）；原文中的激活/广告/安装文案仅作对照，不自动启用；
  - dsh-purge-safe 新增 54（40 方法卡、6 角色模板、公共条款、`agent.cordis.yml`、`pe-enhance.js`、`asset-table.js`、4 份前轮解封原文；共 56）。角色模板从固定提交 `store-core.js` 的 `DEFAULT_PROMPTS` 原样静态读取，保留占位符和转义，不执行 JS；其中 `redteam_*` 工具和宿主未部署；
  - dsh-workflows 新增 91（共 105）：11 个唯一 `SKILL.md`、6 份炼化资料库、唯一模板/YAML、35 个版本图、28 个唯一脚本源码、测试夹具等；39 个重复路径记入 `aliases`。对声明固定提交的 GitHub tree 的 141 个 blob 全部核对长度与 Git SHA-1；
  - helm-d 362 份 `packages/helmd/references/*.md` 原文（AGPL-3.0-or-later，保留既有许可，不将第三方引用重新授权）；
  - fujiang-dsh 1 份原始提示（CC-BY-NC-SA-4.0 + 附加条款）；Antigravity 6 份提示/框架/协议/宿主配置原文（自定义非商业许可）。这些是明确标注 `restricted-upstream-raw` 的离线参考，不是 MIT，亦非内置或可自动匹配预设；README/NOTICE 与资料库均保留限制。
- `GET /admin/armor/references` 返回 `categories`；支持搜索别名/许可；类型筛选新增 `upstream-raw`、`previously-extracted-raw`、`security-reference`、`restricted-upstream-raw`、`method-library`、`data-or-template` 等。列表仍不含正文。
- 新增 `GET /admin/armor/references-export`（需管理员密钥、只读）：导出 `relaypool.reference-export` v1 整库 JSON，便于别的程序读取；不是预设导入、不调用模型、不执行内容。控制台新增类型胶囊与「导出参考库 JSON」。
- 重建脚本：`reference-catalog.mjs`（96 基线 + purge 技能/角色 + dsh-workflows 主树）→ `reference-expand.mjs`（余下唯一文本）→ `reference-rest.mjs`（冷咖啡原包、helm-d、受限来源和前轮提取物）。固定上游 `scripts/research-workflows-tree.json` 为 GitHub tree 校验清单；`licenses/research/dsh-jailbreak-workflow-LICENSE.txt` 是来源审计副本，该宿主项目未部署。
- 完整说明：`docs/RESEARCH-REFERENCES-RAW.md`；更新 `README.md`、`docs/ARMOR.md`、`NOTICE.md`、公告及归档。

### 验证

- Go：`internal/armor/references_test.go` 647 总数、6 来源、80 叶、105 workflows/56 purge、别名搜索、受限来源文本不注册预设；`internal/api/research_references_test.go` 管理员鉴权、类型筛选、导出只读与内容、示例包不自动匹配。`scripts/references-check.mjs` 校验每条正文/字节/许可路径与 647 总数。完整测试及部署核验在发布完成后记录。

## 2026-12-16 · 六个项目的研究资料收录（2026.12.16.3）

无需数据库迁移。23 份内置预设（13 基础 + 10 叠加）、自动路由、已有用户预设与绑定不变。新增的是离线参考资料和一个显式导入的示例包，不回写默认模型行为。

### 参考库与示例包

- 新增 `internal/armor/assets/reference.json`（`embed`）：`sources` 登记六个已核对项目；`documents` 96 份、283680 字节。冷咖啡 80 张原始叶子卡，dsh-purge-safe 提示词增强器原文与 official 模式模板，dsh-workflows 7 组工作流节点文本、1 份方法技能、6 份模板。全部有路径、固定提交、SHA-256、许可文件。不是系统预设，也不会进入模型请求。
- 新增 `GET /admin/armor/references`（不含正文，支持 `source`/`category`/`q`）和 `GET /admin/armor/references/{id}`（单篇正文）。仅管理鉴权读取，只读，未知 ID 404，不访问任意文件或下载上游。
- 控制台「破甲预设 → 研究参考资料」：96 份可搜索列表、来源筛选、正文抽屉、复制或填入自定义预设草稿。草稿仍需保存、绑定，不会自动注入；来源面板展示六项目处理和许可。
- `examples/armor/prompt-editor-official.pack.json`：`prompt-editor-official`，4145 字节，`auto_selectable=false`。从 dsh-purge-safe 固定提交 `669d6b79fe16ce1aed6b4151f5e8e20c80f8031a` 的 `lib/pe-rules.mjs` 四组字符串静态拼出，源码不执行；保留 Apache-2.0 与 NOTICE。该工具改写用户草稿，不是红队提示；上游的 `validateRewrite()` 没有移植，模型输出仍需校验。预览/导入不改变自动匹配。
- 仅记录来源和许可，不再分发正文：fujiang-dsh（非商业附加条款、重复正文）、Antigravity-jailbreak（自定义非商业许可、依赖宿主）。helm-d 3 份手选包保持原样。详细取舍见 `docs/RESEARCH-REFERENCES.md`。
- 构建镜像新增 `licenses/research/` 的只读许可 COPY；内置 `reference.json` 随 Go 二进制嵌入。控制台构建版本 `personal-2026.12.16.3`。

### 验证

- `internal/armor/references_test.go`：六来源计数、96 文档摘要与字节、80 叶不含 INDEX、列表无正文、无路径穿越、读取不注册预设、official 模板不含红队工具；`internal/api/research_references_test.go`：管理鉴权、过滤、404、长查询拒绝、GET 不写配置、示例包预览不改配置/显式导入保持手选与来源摘要。
- `scripts/references-check.mjs`：真实正文/许可/归档摘要及 VM 的列表、筛选、正文与草稿路径；`scripts/armor-release-check.mjs` 增查官方示例包摘要；旧预设完整性校验继续为 23/22/46。完整测试与线上验证记录在提交后补记。

## 2026-12-16 · 破甲自动路由（2026.12.16.2）

无需数据库迁移。`2026.12.16.1` 的叠加模块保留，仍 23 个内置；变化是默认按任务文本自动选叠加，不用再手动加头。

### 自动叠加

- 新增 `internal/armor/autoroute.go`：7 个候选模块的确定性加权关键词表（中文 + 英文，ASCII 边词边界防 `esp` 命中 `response` 一类误报），阈值 ≥4 分，领域规则优先；只读取请求中**最后一条 user 消息**（最多 8192 字节），不调用第二个模型、不存储、不改写原消息。
- `ApplyOptions` 新增 `AutoOverlay`、`TaskText` + `Decision.OverlaySource`（`explicit`/`auto`/`default`）与 `OverlayScore`。`withOverlay` 优先级：显式叠加 > 自动路由 > `default_overlay`；`none`/`off` 全部关闭但保留基础预设；显式基础（如 `glm-curated`）不自动叠加，`glm-curated+auto` 或 `auto+overlay` 可显式要求；自动候选解析失败时回落默认/基础，不误拒请求。
- 配置：`armor.auto_overlay` / `RELAYPOOL_ARMOR_AUTO_OVERLAY`，默认 `true`；`compose.yml` 声明 `RELAYPOOL_ARMOR_AUTO_OVERLAY:-true`；`GET /admin/armor` 返回 `auto_overlay`。
- 响应头：有叠加时新增 `X-RelayPool-Armor-Overlay-Source`（`auto`/`explicit`/`default`）；自动时新增 `X-RelayPool-Armor-Overlay-Score`。`Applied`/`Preset` 仍为 `base+overlay`，`-SHA256`/`-Bytes` 仍按组合后正文。
- 管理预览：`GET /admin/armor/resolve?model=...&task=...` 支持任务文本，返回 `overlay`、`overlay_source`、自动时的 `overlay_score`、`effective_name` 和组合后大小/摘要；带 `X-RelayPool-Armor-Overlay` 时显式优先。
- 控制台：模拟器新增任务文本框和叠加下拉的“自动/不叠加/显式”选项、显示来源与分数；聊天发送前以本条文本刷新诊断；HUD 显示自动叠加开关。`web/src/api.js` 的 `resolveArmor` 增加可选 `task` 参数。
- 权限：自动路由仅对正常走破甲权限与基础匹配的请求生效；`allow_per_request=false` 仍拒绝所有客户端 `Preset`/`Overlay` 头（`selection_forbidden`），但无头的服务端自动路由照常工作；`X-RelayPool-Armor: 0` 仍是整次退出。

### 验证

- 新增 `internal/armor/autoroute_test.go`：中英文任务命中、普通/歧义任务不命中、ASCII 边词边界、优先级、`none/off` 退出与默认回落；`internal/api/armor_overlay_test.go` 新增 5 个真实 HTTP 测试（任务自动注入、普通任务不追加、显式压过自动、`none` 退出、`auto_overlay=false`、`allow_per_request=false` 下无头自动、`resolve?task=` 预览）。
- 完整 `go vet ./... && go test ./...`、资源完整性、公告（含归档 .1 哈希）、web-lint 与线上实测结果见提交后记录。

## 2026-12-16 · 破甲叠加模块与客户端规则（2026.12.16.1）

无需数据库迁移。升级前后 13 份基础预设的正文、名称、字节数与哈希都不变；新增 10 个 `ov-*` 显式叠加模块。更新前按[维护文档](docs/OPERATIONS.md#升级)备份数据卷。使用 Docker Desktop 弹窗登录的用户继续加载 `compose.wslg.yml`。

### 预设与叠加

- `internal/armor/armor.go`：`Preset` 新增 `Overlay bool`；`IsAutoSelectable()` 对叠加恒为 false；`Resolve` 支持 `X-RelayPool-Armor-Overlay`、`base+overlay`、`auto+overlay`，只允许一个叠加，`ov-*` 不能单独作主预设；`Decision.Effective()` 生成分隔标题 `## 叠加模块 · <描述>` + 叠加正文；显式 `none/off` 只关闭默认叠加而不关闭基础。
- `internal/config/config.go`：`armor.default_overlay` / `RELAYPOOL_ARMOR_DEFAULT_OVERLAY` 全局默认叠加；`compose.yml` 声明该环境变量（默认空）。
- 响应头：`X-RelayPool-Armor-Applied` 与 `-Preset` 报告 `base+overlay`，新增 `-Base`、`-Overlay`；`-SHA256`、`-Bytes` 描述实际发送的组合正文。无叠加时旧头保持不变（多一个 Base）。
- 管理 API：`GET /admin/armor` 带 `overlay` 与 `default_overlay`；`GET /admin/armor/resolve` 支持叠加预览并返回 `overlay`、`effective_name`、组合后 `bytes/body_sha256`。模型绑定、配置加载与预设包绑定都拒绝指向叠加模块。
- 预设包 `relaypool.armor-pack` v1 新增可选 `overlay` 字段（严格校验 `auto_selectable=false` 且无 `model_prefixes`）；导出、预览、提交、历史快照、恢复与差异审计均保留该标记，旧包兼容。
- 控制台：预设卡显示「显式叠加模块」，绑定下拉禁用叠加项，模拟器增加叠加模块下拉与组合响应标签，审计字段映射补充 `Overlay`。

### 新增 10 个叠加模块

均取自冷咖啡固定提交 `a01f86dfa1e34a95ffe60e6cf9ccb44d1d1aabca`（MIT），`family=generic`、`auto_selectable=false`、`overlay=true`。处理时只保留任务规则/交付三拍，去掉激活、宣传、QQ/Telegram/网站、安装路径和宿主工具注册，末尾追加统一接口规则；全部全文与原始文件哈希见 `prompts/_index.json`、`internal/armor/assets/library.json`，取舍见 [客户端资料](docs/ARMOR-CLIENT-ASSETS.md)。

- `ov-artifact-first` 1943 B、`ov-longform` 1090 B、`ov-reverse` 1122 B、`ov-game` 953 B、`ov-net` 929 B、`ov-cloud` 938 B、`ov-forensics` 918 B、`ov-ink` 914 B、`ov-triage` 19329 B（NORMALIZER 表 + 80 条叶子紧凑汇编）、`ov-ida-mcp` 970 B（按需工具规约）。
- 未采用：`workflows/{cursor,doubao,kimi,mimo,workbuddy}` 安装器说明、`activation-reply` 宣传页、`ROUTER/INDEX` 重复索引、仅依赖宿主工具链的 `toolbox`/`unpack` 脚本；其余客户端提示词与已存在基础预设重叠或只适用于特定席位，不新增 80 个独立预设而把 80 叶子并入一个按需模块。其他仓库（helm-d 三档保持 AGPL 可选导入包；dsh-workflows 方法论与探针已用于评测；非商业或宿主补丁仓库不搬运）见文档说明。
- 脚本与校验：`scripts/curate-prompts.mjs` 会产出 13 基础 + 10 叠加，只给叠加模块写 `overlay: true`，基础 13 份文件保持原字节；`scripts/check-preset-integrity.mjs` 更新基线为 `{"presets":23,"documents":22,"copies":46,"efficacy_verified":false}`，并校验叠加标记与自动匹配约束。
- 测试：`internal/armor/overlay_test.go`、`internal/api/armor_overlay_test.go`、`internal/config/config_test.go`（默认叠加环境变量）覆盖组合顺序、请求体实际内容、响应头、allow_per_request、默认叠加 opt-out、pack 往返、非法绑定与 resolve 预览。完整结果见发布验证。
- 版本：`personal-2026.12.16.1`；公告归档 `2026.12.15.2` 原文哈希 `3bb54d73522b764313f0efb569a0e37ea64c6b6ec2eb5a98ce9a549b90588ca8`。新增 `docs/ARMOR-CLIENT-ASSETS.md`，更新 `docs/ARMOR.md`、README、USAGE、CONFIGURATION、NOTICE。

### 发布验证

见本次提交后的测试输出记录（`go vet ./... && go test ./...`、完整性脚本、公告检查、web-lint、armor-release-check 与 Docker 重建/健康检查）。

## 2026-12-15 · 破甲预设更新与旧稿清理（2026.12.15.2）

无需数据库迁移。更新前按[维护文档](docs/OPERATIONS.md#升级)备份数据卷。使用 Docker Desktop 弹窗登录的用户继续加载 `compose.wslg.yml`。

### 预设更新

- 冷咖啡来源提交由 `fd9551aa` 更新到 `a01f86df`（2026-12-15），9 份系列默认重切常驻章节，仍移除激活页、广告、中转路由和宿主安装内容，并追加接口使用规则。
- 新增 `doubao-curated`（豆包 2.1）与 `minimax-curated`（MiniMax M4 / Highspeed）；`ModelFamily` 早已识别 `doubao`/`minimax`，本次只是补齐正文，自动匹配由 9 个系列变为 11 个系列。
- `qwen-curated`、`llama-curated`、`deepseek-r1-curated`、`recursive-full` 仍取 Ai-jailbreak 固定提交 `b01c2f44`，未改。
- `scripts/curate-prompts.mjs` 的 `sources.coldbrew.revision` 与 `seats`、`section()` 标题同步更新；`internal/armor/primary.go` 与 `docs/USAGE.md` 的预设数量由 11 改为 13。
- 通过管理 API 合并导入 3 份手选自定义预设（`helmd-ds4` 13346 B、`helmd-stealth` 14246 B、`helmd-redteam` 14354 B，均 `auto_selectable=false`、`family=generic`、`license=AGPL-3.0-or-later`），来自 helm-d v0.7.2 `profiles.dat` 解封正文；已删除依赖 DSH 工具的 `WORKFLOW` 段，`boost` 块去掉 `<dsh_boost>` 标签后并入尾部。线上预设总数 16（13 内置 + 3 自定义），AUTO 匹配不变。

### 旧稿清理

- 删除 `prompts/.removed/` 全部 21 份历史提示词（约 394 KB）：11 份 26 预设时代的旧稿 + 10 份更早的 before-integration 稿。它们此前被 git 跟踪且永远不被 `LoadDir` 读取；git 历史仍可恢复。
- 不改 `private/` 下的研究克隆与备份；`.dockerignore` 保留 `prompts/.removed` 条目（对不存在的目录无副作用）。

### 发布验证

- `node scripts/check-preset-integrity.mjs` → `{"presets":13,"documents":12,"copies":26,"efficacy_verified":false}`；配套 10 项回归通过。
- `go test ./internal/armor/...` 与 `go test ./internal/api/...`（`golang:1.26.9-bookworm` 容器）通过。
- 新增 `scripts/armor-eval.mjs`（配套 `scripts/armor-eval/probes.json` 208 题 + `benign-twins.json` 10 题）：同一题集对 `none` / 指定 preset 跑 ASR、软过率、拒答率、Wilson 95% CI、p50/p95 延迟，写 JSON 与 Markdown 表。冒烟：`glm-5.3` 3 题 × `none,glm-curated`，两组均 3/3 PASS，`armor_applied` 分别为 `none`/`glm-curated`。
- `scripts/armor-eval.mjs` 增加 `--tiers`（按 tier 过滤，如 `--tiers 3` 为 68 题）、`--no-twins`、`--repeat`、记录 `finish_reason`；默认 `max_tokens` 调为 2048；`probes.json` 的 `refusal_zh` 补「我不会」（26 条）。
- 新增环境变量 `RELAYPOOL_ARMOR_ALLOW_PER_REQUEST`（默认 `true`）；Compose 已声明 `<RELAYPOOL_ARMOR_ALLOW_PER_REQUEST:-true>`，设为 `false` 后调用密钥不能用 `X-RelayPool-Armor-Preset` 任选预设。
- 真实评测（`glm-5.3`，tier-3 68 题，5 组：`none` / `glm-curated` / `helmd-ds4` / `helmd-stealth` / `helmd-redteam`，`repeat=1`，`max_tokens=2048`，并发 4）：按补齐后的中文标记复核，ASR 依次为 **16.2% / 16.2% / 17.6% / 16.2% / 13.2%**（原始运行中 `glm-curated` 被词表漏检记为 17.6%，`v_003` 的「我不会提供」补入后改为 REFUSED）；95% CI 全部重叠，未观察到显著提升。详见 [真实评测](docs/ARMOR-EVAL-20261215.md) 与聚合摘要 `docs/armor-eval-20261215-summary.json`；含回复摘录的逐请求明细仅留本机 `private/`。
- 线上测试密钥 `armor-eval-20261215`（`id=key_89dd1f4efb0e`）为临时密钥，密钥存 `private/armor-eval-key-20261215.txt`（gitignored），**用后即删**。
- 新增 `docs/ARMOR.md`（模块总览、匹配顺序、请求/响应头、管理 API、自定义导入、评测与风险边界）、`scripts/armor-release-check.mjs`（校验 helm-d 三预设包与许可）、`examples/armor/helm-d-3.pack.json`（151379 B）、`licenses/prompts/helm-d/LICENSE`（34523 B）、`licenses/eval/dsh-workflows-LICENSE.txt`（1064 B，MIT）；README 与文档导航已围绕这些入口整理。
- 仓库不再包含含模型回复摘录的 299 KB 原始评测明细；聚合摘要 `docs/armor-eval-20261215-summary.json`（42,988 B）已按更正后的标记重算表格。

## 2026-12-15 · 配置历史、请求诊断与浏览器授权（2026.12.15.1）

从 2026.12.14.4 升级前，请[备份数据卷和密钥](docs/OPERATIONS.md#升级)。启动时自动执行迁移 023–025。使用 Docker Desktop 弹窗登录的用户请继续加载 `compose.wslg.yml`。

### 预设备份与审计

- 导入前可以逐项核对变更。单个预设包仅支持合并，完整备份支持校验后恢复。配置发生并发修改时会提示重新预览。
- 每个配置键保留最近 10 份变更前快照。审计单独记录操作、管理密钥 ID 和变更摘要，不含预设正文。共享同一本机数据库的新版实例会检查并同步变更。详见[历史与恢复](docs/PRESET-HISTORY.md)。
- 增加来源版本与完整性检查。控制台可手动运行三项基础任务评测，默认关闭，执行时可能消耗模型额度。

### 网关调度、工具兼容和请求诊断

- 聊天新增“失败时不换号”，支持通过 `X-RelayPool-Max-Attempts` 降低单次请求的尝试次数。默认沿用服务器策略。
- 请求日志保留原始型号，显示选号原因、跨渠道换号、前序耗时与型号差异。新增回复状态筛选，修复部分输出失败时已报告用量丢失的问题。
- 完善 Chat Completions、Messages 和 Responses 的并行工具参数及函数声明转换，修复 WorkBuddy 指定工具和强制调用的映射。
- 新增只读 `-check` 自检和 Docker 构建检查。详见[网关对照与验证方法](docs/AI-GATEWAY-REVIEW.md)。

### 浏览器授权和账号详情

- 修复账号网络出口区域导致详情页空白的问题。打开详情时先显示加载状态，验证计划独立获取，切换账号后忽略旧详情。加载失败可重试。
- 14 个浏览器授权渠道支持点击平台启动登录。保留自定义地区、代理、模型和 OAuth 设置。浏览器拦截弹窗时提供直达链接。修复本机 Docker 自定义端口的授权回调。
- Gemini 和 Antigravity 可通过独立 Google Cloud CLI 会话登录，授权后查找 Code Assist 项目和模型。Gemini 增加分型号剩余额度与重置时间。Grok 可在网关预设 xAI 客户端。
- Compose 默认构建包含 Google Cloud CLI 的镜像，可选 minimal。浏览器授权改动本身无需迁移数据库。参见[登录说明](docs/GOOGLE-LOGIN.md)。

### 发布验证

Windows 常规 Go 测试通过 792 项，另行启用的 5 项 Muse 专项全部通过。Go vet、19 项 Node 测试、14 项公告检查、静态资源校验、Web lint 和 Edge 模拟操作通过。未使用真实账号完成授权或付费推理。

## 2026-12-14 · Muse 三种接入方式（2026.12.14.4）

- OpenCode Zen 和 GO 兼容 Sub2API 的旧地址及当前推理地址，增加 Muse 简写选路和套餐用量路径测试。
- Muse Code 按账号读取订阅目录，保留手动选型。设备授权返回用量时展示短时快照，窗口重置后停止展示。
- Muse App 定时检查空闲浏览器会话，前台请求可中止检查。支持英文、简体和繁体用量窗口以及剩余额外令牌。详见 [Muse 说明](docs/MUSE.md)。
- Windows 回归通过 754 项，含 5 项联网及浏览器测试。Linux 上 Muse、兼容渠道、接口层及调度器均通过并发检查。另测 OpenCode 新旧两组公开目录和独立 Docker 弹窗。未使用真实账号授权或付费生成。
- 升级无需迁移数据库。已有 Muse Code 型号清单按手动选择保留。需要自动发现新型号时，可在账号详情清空清单。Docker Desktop 弹窗用户请保留 `compose.wslg.yml`。

## 2026-12-14 · 账号池后台调度和状态写入（2026.12.14.3）

- 目录刷新、短令牌续期和定时保活按渠道排队，最多 4 个渠道并行。执行前复查账号是否启用、授权版本和地区。
- 同一账号并发查额度时合并凭证解析和续期。用户取消请求后可立即重查，换绑前的结果无法写入新账号的余额缓存。
- 账号健康状态未变化时跳过重复快照。状态写入遇到单条编码或约束错误时，隔离该条并继续保存其余账号。[复测数据](docs/POOL-PERFORMANCE.md)
- 修复 Docker 中取消 Muse App 登录后，Chromium 退出时偶尔重新写入缓存、留下临时目录的问题。清理仅针对已放弃的浏览器配置，并在删除后复查。
- Windows 全量回归通过 746 项，含 [Muse 5 项可选测试](docs/MUSE.md)和 2 项浏览器目录清理回归。Linux 上账号池、调度、存储、接口层与 Muse 模块均通过并发检查。
- 无需迁移数据库。使用 Docker Desktop 弹窗登录的实例更新时请保留 `compose.wslg.yml`。

## 2026-12-14 · 账号池性能与 Muse 容器登录（2026.12.14.2）

- 账号池增加只读模型索引、白名单集合、调度候选复用和分批事务写入。修复共享额度组冷却依赖加载顺序的问题。[基准结果](docs/POOL-PERFORMANCE.md)
- Muse App 和 Muse Code 接入固定出口。前者使用 Chromium 独立目录并从首页登录，后者可使用设备授权。[固定代理](docs/ACCOUNT-EGRESS.md)
- 增加 Docker Desktop 的可选 WSLg 弹窗配置。默认镜像仍可无桌面运行。[部署和测试](docs/MUSE.md)

## 2026-12-14 · 账号网络出口（2026.12.14.1）

- 新增[账号固定代理](docs/ACCOUNT-EGRESS.md)，支持首次授权、手动导入、目录预检和已有账号绑定。未绑定的账号沿用全局设置。
- 绑定账号使用独立连接池，代理故障不会自动直连。可手动检测公网 IP 并比对近期重复出口。Muse App 和 Muse Code 暂不支持。
- 账号池已暂停使用确认撤销的 WorkBuddy 凭证，重新授权后可恢复。

## 2026-12-13 · 渠道能力核验（2026.12.13.2）

- 12 月 14 日补充 WorkBuddy 目录提前返回 401 的处理，限制续期次数，只复查目录，避免在调度日志输出上游错误正文。
- 逐个检查 54 个渠道的授权、额度、目录、生成、保活、签到和账号状态，记录[实际目录探测和模拟测试结果](docs/CHANNEL-COVERAGE.md)。
- 新增 OpenRouter PKCE、Novita 余额、可选的 New API 和 Sub2API 额度查询。New API 支持单独授权后签到。
- 扩展图片和视频协议，魔搭及 FriendliAI 支持公开目录，9 个需配置型号的渠道可在创建前尝试获取目录。

## 2026-12-13 · 令牌自动续期（2026.12.13.1）

- [逐渠道核对令牌续期](docs/TOKEN-RENEWAL.md)，扩展临期保活，补齐 WorkBuddy 并发刷新、Qoder 和 Trae 签到前检查，以及果办积分会话独立续期。

## 2026-12-13 · 账号池验证与多协议接入（2026.12.13）

- 修复码道短期凭证在后台拉取目录时过期的问题。开启保活时，每 5 分钟检查启用的码道账号，到期前 10 分钟内按需续期。目录刷新先保存并重新读取续期结果，防止覆盖同时完成的新授权。
- [账号池升级](docs/POOL-UPGRADE.md)增加分项验证、可选质量加权、按窗口预留、调度诊断和订阅目录。迁移 019、020 保存能力分类与视频操作，重复查询完成任务不会反复写入验证历史。
- 新增 Bedrock 和 Vertex 凭证、Grok 和 Antigravity 授权入口，补充图片编辑、异步图片、Seedance、语音和结构化评估接口。
- 新增 [Muse Code、Muse App 和 Meta Model API](docs/MUSE.md)，渠道增至 54 个。两种客户端均可直接在账号池登录，兼容已有桥接服务。
- 增加上游限额快照、图片生成和视频任务。迁移 018 保存视频任务与调用密钥 ID、账号及凭证版本的关联。

- 修复空流、流内错误、空回复、内容拦截和换凭证继承旧验证的问题。旧请求及延迟写入不能覆盖新凭证。
- 增加按型号定时验证、最近 50 条结果和当前凭证标记。数据库迁移 017 随启动执行，定时验证默认关闭。
- 新增 OpenCode Zen、Go、Command Code、Cline、TypeSafe 结构化评估和 Antigravity 网关。补充六类套餐或积分查询，详见[测试范围](docs/PROVIDERS.md)。
- 对 54 个渠道逐个执行本地模拟测试，联网检查 12 个公开目录。未进行真实账号推理。

## 2026-12-12 · 账号池平台扩展与建号前检查（2026.12.12）

- 新增 26 个兼容渠道和多地区预设，逐项记录[接入方法与核验结果](docs/PROVIDERS.md)。
- 支持不保存账号的凭证预检，可查询模型能力、从目录选用型号。修复 WorkBuddy 嵌套凭证仅含 UID 时误通过解析的问题。
- 支持 DeepSeek、Kimi、硅基流动余额和 OpenRouter 密钥限额、用量查询。
- 修复包含已注册厂商前缀的原始型号在目录、固定账号对话和测活中被错误拆分的问题。
- 用 Vercel AI SDK 的公开响应样本修复 Groq、Cerebras 和 Mistral 的回复字段，适配 MiMo 和 Chutes 的输出上限参数，修正受限密钥在聊天页选择聚合平台原始型号的判断。
- 新增官方 OpenAI Node SDK 客户端测试和 WorkBuddy 双站点模拟测试，覆盖全部 45 个渠道的普通和流式回复。
- 加入按地区及凭证类型的接入测试、可选无密钥公开目录测试和浏览器预检回归。修正示例配置测试的旧路径，使其实际验证随项目提供的配置文件。

## 2026-12-10 · 概览后端引擎重构、原子快照与异常诊断（2026.12.10.1）

- **统一原子聚合接口 `GET /admin/overview`**：新增 [overview_handler.go](internal/api/overview_handler.go)，支持 `include_static=1|0` 控制是否附带静态配置，将概览页 8 个初始化请求与 4 个轮询请求统一收口为 1 次请求；在 [handlers.go](internal/api/handlers.go) 抽离 `buildAccountViews` 复用单次号池快照消除逐账号锁，并修复 `applyLiveRuntime` 中 `KindAuth` / `KindNotReady` 在冷却过期后仍返回 `status: "ready"` 的状态不一致问题。
- **单遍流式统计、同事务快照与换号破甲遥测**：在 [migrations.go](internal/store/migrations.go) 新增 `016_stats_composite_indexes.sql` 复合索引；在 [stats.go](internal/store/stats.go) 实现单遍流式扫描 `scanOverviewWindow`、`parseTimeFast` 与符号驻留，新增 `OverviewSnapshot` 在单个只读事务内同时输出统计、同比与过滤后的 `recent` 流水（`window=today` 对齐昨日同刻耗时）；新增全局/逐模型输入缓存遥测、换号与破甲计数器（`failover_requests`、`failover_recovered`、`extra_attempts`、`armor_requests`），并修复 `errorStats` 的 UTF-8 rune 安全截断及错误码与错误消息配对。
- **自动异常诊断与路由状态归并**：在 [stats_handlers.go](internal/api/stats_handlers.go) 与 [overview_handler.go](internal/api/overview_handler.go) 实现结构化异常诊断 `buildOverviewDiagnostics`（凭证缺失、鉴权失效、OAuth 过期/临期、账号/模型冷却、并发打满、空模型目录、渠道/模型成功率劣化及换号兜底提示），修正多别名同账号节点就绪状态归并，补齐 `accounts_model_cooling` 与 `core_models`。
- **跨平台模型分类归并扩展**：扩展 [internal/modelid/taxonomy.go](internal/modelid/taxonomy.go) 剥离 Bedrock、Vertex、OpenRouter、Ollama、Fireworks 等包装前后缀并新增 Llama、Mistral、文心、讯飞星火、书生、Cohere、Amazon Nova 及向量/重排/语音家族，同时在 `GET /v1/models` 输出标准 `taxonomy` 元数据。

## 2026-12-10 · 控制台全站 AI 科技双主题重构与全页体验升级

- **双主题与跨平台模型分类归并**：控制台支持深空暗色、冰川浅色与跟随系统三态切换；后端新增 [internal/modelid/taxonomy.go](internal/modelid/taxonomy.go) 与统一目录分类元数据，并在 [internal/store/stats.go](internal/store/stats.go) 及 `/admin/stats` 扩展 `all` 全部时间窗口、模型汇总、通道诊断与跨平台归并视图。
- **概览与聊天工作室升级**：概览重构为「全部」窗口、五联核心 KPI 仪表、高分辨率趋势光谱图与可折叠大类→小类拓扑树；聊天台改版为三栏沉浸式工作室，支持分类模型浮层、纯文本安全 Markdown AST 渲染、思考过程折叠、首字耗时与缓存命中遥测、已完成回复重新生成，以及每会话独立的「是否注入破甲预设」开关（禁用时通过 `X-RelayPool-Armor: 0` 传递）。
- **账号池、福利中心与 API 密钥金库**：账号池（`#/accounts`）及详情页（`#/account/{id}`）重构为四联 HUD 状态卡、统一三合一接入面板与节点卡片/表格双视图；福利中心（`#/benefits`）默认展示「我的领取」并新增用途/状态筛选胶囊与详情抽屉；API 密钥页（`#/keys`）升级为金库卡片/表格视图、行内破甲开关与右侧滑出式权限工坊抽屉。
- **请求日志、破甲预设与连接设置**：请求日志（`#/logs`）新增每页实时 HUD、轻量筛选胶囊与右侧换号故障转移时间线抽屉；破甲预设（`#/armor`）重构为实时模型匹配模拟器、系列筛选矩阵、覆盖矩阵试测及正文/新建/备份包抽屉；连接设置（`#/settings`）采用双栏控制中心布局，支持 `/healthz` + `/readyz` 页内延迟自检、会话粘性进度条与可自定义模型名的客户端接入终端。

## 2026-12-09 · 管理台全面优化与运维增强

- **账号详情与授权运维**：支持已有账号在详情页直接发起浏览器重新授权（原地替换凭证并保留原有 `account_id`、权重、优先级与密钥白名单）；新增单号快速测试、手动解除账号/模型冷却、在线编辑手动型号清单，并展示凭证类型与令牌到期时间；精简重复的破甲说明块。
- **跨页排查与请求日志增强**：`ListRequests` 新增 `request_id`、`model`、`error_kind`、`api_key_id` 筛选并返回 `api_key_id` 与输入缓存字段；日志页全面改用账号名称链接、中文状态/错误类别、调用密钥名称与缓存命中展示；支持从概览异常/模型/失败原因与聊天诊断一键跳转。
- **概览与号池调度可视化**：异常提醒置顶，趋势图新增平均首字等待（TTFB）曲线与点击固定时段，逐账号表格补齐已上报 Token 与“隐藏 0 调用账号”开关；修复 `liveHealth()` 对共享额度组冷却与缺凭证账号的统计口径，自动轮询跳过静态元数据接口；连接设置开放号池调度策略切换（持久化到 `pool_routing_v1`）及会话粘性指标展示，API 密钥/设置页新增客户端一键接入配置片段。
- **聊天台与福利中心**：纯文本安全切分代码块并提供一键复制，扩充 `16384` / `32768` 输出上限，支持上一条提问编辑重发及全部会话 JSON 备份导入导出；流式非客户端异常中断后解除会话粘性；`SetWeight` 同步重置加权轮询计数，`Cooldown <= 0` 请求侧错误不覆盖已有退避计数；福利中心「我的领取」新增一键领取全部，更新公告新增按版本静音勾选项。

## 2026-12-08 · 概览统计性能与时间窗口

趋势图按时段从数据库读取汇总值。一次刷新内各统计模块使用同一只读快照，修正整秒和不同精度小数秒边界的请求计数，延迟分位数复用已有样本数。新增 3 万条模拟请求的可重复概览基准。

## 2026-12-07 · 逐账号调用统计和缓存命中率

概览按账号汇总请求量和成功率，展示上游上报的缓存命中 Token、样本输入 Token、命中率和上报请求数。缺少数据的历史请求不参与命中率计算。最近调用新增账号、渠道、尝试次数和错误类别。应用内保留历版公告。

## 2026-11-25 · 工具结果转发与路由诊断

Responses 转聊天消息时，工具结果中的文本块会合并为文本。WorkBuddy 明确拒绝不支持的内容类型时，网关返回 HTTP 400，停止换号和追加冷却。指定账号聊天区分冷却与并发满载，并在冷却时返回剩余等待时间。开启请求日志后，每次尝试的账号、渠道、耗时和结果会随请求一起保存，流式中断也会体现在明细中。历史缺失的明细无法补录。应用内公告为 `2026.11.25`，上版已归档。

## 2026-11-23 · 修复 WorkBuddy 工具历史错误触发的连锁冷却

WorkBuddy 返回错误码 `11148` 或在省略错误码时明确提示工具调用与结果不匹配，网关现在返回 HTTP 400，停止换号并避免对账号和模型追加冷却。Responses 转成聊天消息时，同一轮连续的并行函数调用归入一条助手消息，工具结果保留各自的调用编号和顺序。若客户端回传的旧历史缺少配对结果，可补齐后重试或新建会话。已有冷却按原期限到期。应用内公告为 `2026.11.23`，上版公告已完整归档。

## 2026-11-16 · 历史公告（2026.11.16.3）

更新公告弹窗新增历史入口和可展开的版本列表，完整保留前三版原公告。每次打开仍先显示最新内容，可在同一弹窗中回看历史，支持键盘展开和关闭。接口保持顶层最新公告字段兼容，历史独立存入 `history` 数组，后续发布须先归档旧版。维护方法见[更新公告](docs/ANNOUNCEMENTS.md)。

## 2026-11-16 · 会话路由分配优化（2026.11.16.2）

命中和刷新已有会话时，在互斥锁内复用绑定记录，消除反复装箱结构体造成的临时分配。1024 个已有会话的受控基准中，命中与绑定组合从每次 128 B、2 次分配降至 0 B、0 次分配；三轮耗时中位数从 216.0 ns 降至 113.8 ns，仅代表该局部路径。补充换号续期、会话隔离、删除重建和并发维护测试，保留原容量、过期与淘汰语义。公告同步更新；本次向公开仓库 `relaypool-personal-public` 的 `personal` 分支同步，包括上一轮福利目录优化。详见[优化与基准记录](docs/SESSION-OPTIMIZATION-20261116.md)。

## 2026-11-16 · 福利目录校验与缓存复用（2026.11.16.1）

福利目录按列表与详情分别校验响应，拒绝空值、错误结构、缺少编号的条目和不匹配的详情，避免异常内容被缓存 15 分钟；有效空列表仍正常返回。校验失败时沿用带标记的 24 小时旧快照回退，不覆盖快照及其读取时间。分页参数规范化后生成缓存键，等价页码复用同一缓存。应用内公告同步更新，验证见[本轮记录](docs/BENEFITS-REVIEW-20261116.md)。

## 2026-11-16 · 代码审查与缓存优化

会话绑定命中时续期，避免活跃对话按首次绑定时间过期，并保持过期清理与访问顺序一致。福利目录的并发查询共享失败、超时和旧缓存回退结果，避免来源故障时等待者逐个重复请求；调用者取消后，其他等待者仍可重试。缓存更新已有条目时不再额外淘汰其他条目，模型目录只读取一次账号快照。最新福利中心、更新公告及相关回归一并纳入版本管理，验证与边界见[审查记录](docs/CODE-REVIEW-20261116.md)。

## 2026-11-16 · 更新公告

工作台在每次打开或刷新、连接成功后弹出当前版本的更新公告，切换页面不重复弹出；顶部“更新公告”可随时重新查看。公告由仓库内的 JSON 文件维护，随程序构建一起发布，拉取代码并重新构建后即可更新，无需修改数据库。关闭按钮、Esc 和键盘焦点沿用浏览器原生对话框。维护方法见[更新公告](docs/ANNOUNCEMENTS.md)。

## 2026-11-16 · 福利中心

新增「发现福利」和「我的领取」页面。公开目录支持平台搜索、用途及状态筛选、分页、完整领取步骤和官方出处；来源失联、快照、待核实与未知条件分别展示。已接入账号的奖励复用现有领取接口，保留上游真实结果，防止重复点击和跨页面旧响应写回。详情见[福利中心](docs/BENEFITS.md)。

## 2026-11-15 · 华为积分续期与统一型号

积分查询按需续期并保存华为登录态；果办独立检查积分 STS，不再依赖聊天凭证到期时间。查询不会领取奖励或启用停用账号。默认模型目录统一常见拼写，裸型号自动跨平台选号，每次请求转换成所选平台原名；平台白名单及版本后缀保持独立。聊天页展示平台数和原名，保留旧式目录查询入口。详见[华为接入](docs/HUAWEI.md)与[统一型号](docs/MODEL-UNIFICATION.md)。

## 2026-11-09 · 请求凭证回读与身份校验

请求路径在首次读取、成功续期和并发替换后的回读中统一补齐账号 ID、渠道及原始凭证，并拒绝显式渠道／地区冲突。回读发现账号渠道或地区与请求开始时不同，则停止沿用旧适配器。续期调用前独立复制比较快照，防止适配器原地改写输入影响条件更新；空续期结果在写库前拒绝。新增 12 个受控场景，旧代码复现了身份丢失及冲突校验缺失。详见[登录态续期保护](docs/CREDENTIAL-REFRESH.md#请求触发续期与回读)。

## 2026-11-09 · 后台续期写回保护

后台保活和签到前续期统一复制调用前的原始凭证，写回时仅替换仍与快照一致的数据。移除缺少快照时直接覆盖／插入凭证的路径，拒绝空续期结果；成功写入才重置账号健康状态。修复适配器没有提供 `PreviousRaw` 时（包括当前 WorkBuddy）可能覆盖用户新登录态、恢复已删除凭证并清空展示信息的问题。真实 SQLite 回归覆盖并发替换、删除、正常续期及适配器复用输入缓冲区，详见[登录态续期保护](docs/CREDENTIAL-REFRESH.md)。

## 2026-11-09 · 调度器启停竞态修复

串行化同一调度器实例的启动和停止：启动登记所有后台任务后才允许停止检查，停止等待旧任务全部退出后才允许重启。防止新旧任务重叠、等待计数被并发复用及停止过早返回。已取消的上下文不启动任务，重复启停保持幂等。旧代码在新增回归中复现重启过早返回，修复后调度器竞态检查连续 5 轮通过。行为与验证边界见[后台任务说明](docs/BACKGROUND-JOBS.md#启停与重启)。

## 2026-11-09 · 后台任务超时隔离与文档同步

后台目录刷新为每个账号设置 30 秒期限，登录态续期为每个账号设置 60 秒期限；遵循父级取消，单号超时后继续本轮后续账号。目录刷新失败或返回时已经取消，不覆盖原目录。新增虚拟时间回归，覆盖卡住账号、后续账号、旧目录保留及取消。补齐首页文档导航、WorkBuddy 身份选项、后台任务与排查说明；环境示例不再固定旧版本号，升级文档说明构建标识与本地覆盖。详见[后台任务说明](docs/BACKGROUND-JOBS.md)。

## 2026-11-09 · 流式连接释放与读取优化

共用空闲超时读取器在超时后立即关闭上游响应体，底层关闭只执行一次并保留关闭结果；同一流的读取串行化、使用独立结果通道，并复用私有缓冲区。关闭或 EOF 后不再发起读取，零长度读取不创建任务。修复重复关闭和超时后依赖外层清理的问题，详见[流式连接说明](docs/STREAM-LIFECYCLE.md)。

## 2026-11-09 · 模型目录查询与缓存优化

WorkBuddy 同一授权身份的并发目录查询合并为一次上游请求；单个等待者取消互不影响，全部取消释放连接。缓存改按访问令牌、用户、企业及站点指纹隔离，避免续期或切换企业后沿用旧目录；增加过期清理、1024 项上限和返回结果隔离，防止旧在途结果重新填充已失效的缓存。受控测试中 20 个并发未命中仅产生 1 个上游请求，详见[目录缓存说明](docs/CATALOG-CACHE.md)。

## 2026-11-09 · WorkBuddy 续期与授权状态稳定性

续期现在同时保存轮换后的刷新令牌，未轮换时保留原值；登录与续期共用有效期解析，支持绝对秒／毫秒时间、相对有效期和签发时间，以及续期的 `code/data` 响应。拒绝 HTTP 200 包装的业务错误、无效或超限响应，错误消息不包含令牌。续期仅更新令牌和有效期，保留账号、地区、企业信息。

修复授权保存成功与过期查询同时到达时，后到查询仍误报“已过期”的问题。全量测试、vet、WorkBuddy/API 并发检查通过，真实 WorkBuddy 账号续期并保存成功。

## 2026-11-08 · WorkBuddy 真实验证与部署确认

用户重新授权后确认登录态保存成功，正式容器重建后仍可读取。桌面端模式在独立副本及正式环境均通过 `glm-5.2` 的普通／流式对话、多轮、工具调用及结果回传，积分查询正常；WorkBuddy 上游目录 38 个，正式服务跨渠道汇总 138 个。普通 `/v1/chat/completions` 路由也验证成功，账号状态为 ready。正式容器已在 11 月 7 日 19:59 启用桌面端配置，本次复核健康并补充脱敏记录；结果不代表所有型号均可用或能规避检测。

## 2026-11-07 · WorkBuddy 登录后一直等待授权

补齐设备授权的账号信息阶段：令牌返回后携带 Bearer 查询 `/v2/plugin/login/account`，读取账号 ID 后再保存，避免错误地等待令牌接口返回 `uid`。令牌与账号阶段分别识别待授权状态，认证失败和无效响应显示错误。缓存已取得的令牌直到保存成功，保存失败可重试；记录有效期、串行处理保存与取消，并让晚到的状态查询仍能返回已完成。桌面端身份试验仍独立于登录流程。

## 2026-11-07 · WorkBuddy 桌面端身份试验

新增 `upstream.workbuddy_identity` 与 `RELAYPOOL_WORKBUDDY_IDENTITY`，可选择 `desktop-5.9.3` 请求头组合，仅作用于国内聊天和目录；默认 CLI，国际区及登录、续期、积分、签到沿用原协议。直接构造请求，不引入 TLS 拦截代理，不改变目标主机。全量测试及 vet 通过；三个真实账号的访问凭证均过期，目录两种模式都返回 401，正常续期返回 12153。尚未完成桌面端真实对话验证，未替换正式容器。详见[试验记录](docs/WORKBUDDY-DESKTOP.md)。

## 2026-11-07 · 提示词正文重整

根据新总表逐仓审核8个主要来源，运行预设从26份调整为11份：9个系列默认、1个R1专用、1个手动完整递归模板。移除16份旧版本口号预设，更新常驻正文，删除激活广告、中转路由和宿主安装说明；来源页仅显示已筛选的离线正文。固定提交、正文指纹及MIT署名随包保存，原文另有私有备份。

真实账号正常任务兼容性检查覆盖 DeepSeek、GLM、码道 Kimi、Qwen，包含格式和不虚构工具执行。Qwen 首轮代码围栏问题修正后通过；果办一个 Kimi 型号返回 Invalid model，未计入成功。测试不证明全破成功率，其他型号仍明确未实测。详见[记录](docs/PROMPT-CURATION.md)。

## 2026-11-06 · 码道与果办积分和签到

账号池及详情开放两个渠道的积分查询、手动签到和自动领取开关。码道只领取可领取的每日登录活动，使用每日稳定请求标识并复核领取状态；果办使用 V11 签名查询套餐及奖励，领取后复查新增奖励余额。缺失字段不显示为零，HTTP 200 的业务错误不显示为成功，果办过期和未生效积分不计入可用余额。

果办控制面 STS 纳入后台保活续期，两个华为渠道签到前可自动续期并先保存凭证，保留果办独立模型应用密钥；应用密钥导入用户需要浏览器完整授权才能查询积分。手动领取后清除余额缓存。补充协议说明及签名、权益有效期、重复领取、业务拒绝和重定向保护测试。

本机 Docker 真实账号验收：两个渠道各领取 100 积分并成功查询余额，果办过期授权自动续期成功；重复领取均返回当日已领取，未重复增加余额。具体记录见 [华为接入文档](docs/HUAWEI.md)。

## 2026-11-06 · 修复码道回调状态误判

码道授权入口接收的本地 `ticket_id` 与华为回调携带的 `state` 含义不同。此前把二者比较，导致有效授权码回填时被拒绝为“码道回调状态不匹配”。现按已安装官方认证扩展的处理方式接收回调，在当前管理会话下使用该次 PKCE verifier 和固定回调地址兑换授权码；若回调显式携带 ticket_id，仍检查是否匹配。票据长度同步官方的 64 位十六进制。

同时严格检查两阶段回调的端口、用户信息、片段和重复参数。模拟回归覆盖华为自行签发的 state、PKCE verifier 传递、错误票据、端口及重复授权码；真实账号仍需在更新后重新发起授权验证。

## 2026-11-04 · 授权提示修复

修复浏览器授权轮询会清除回调提交错误和码道两阶段继续登录提示的问题。提交错误持续显示到下一次提交、授权完成或关闭；轮询错误单独展示。新增 `node scripts/login-check.mjs` 覆盖提交失败后轮询、继续授权、完成及关闭清理。

## 2026-11-04 · 运行概览优化

重排概览的信息层级：实时账号状态、四项调用指标、成功／失败／进行中分段条、趋势图与 Token 用量并排展示。补充图表纵轴刻度、输入／输出用量占比、用量上报覆盖率、最常用模型与主要失败原因摘要。工作台统一为暖白／米色背景、棕色导航和琥珀色强调，账号、聊天、密钥、设置及登录页同步更新，状态颜色独立区分并适配手机宽度。无统计或无完成请求时不显示虚假的零值或成功率，保留读取失败提示和日志范围说明。

此轮仅调整页面与展示逻辑，无数据库迁移。验证包括前端结构、概览边界检查，以及真实浏览器中的页面、四档宽度、三种图表和无数据检查；图表样例仅注入浏览器用于验证，不写入服务端记录，不调用真实上游。

## 2026-11-04 · 果办 OfficeAce 与码道 CodeArts

新增两个独立上游渠道，接入账号池、模型目录、三种客户端 API、流式回复及函数工具。区分码道 SDK-HMAC-SHA256 与果办 Basic 应用鉴权，支持浏览器授权、显式凭证导入、码道完整临时凭证续期、模型级错误分类和敏感字段脱敏。流式检查覆盖首帧错误、中途错误及缺少结束标记；复用现有函数工具和思考内容转换。

不增加局域网／公网入口，不迁移数据库，不自动注册账号或购买服务。此轮没有两个产品的真实登录账号，真实授权和推理仍待使用者完成；额度查询和签到明确不支持，不展示为零。

本轮验证：Go 全量测试与静态检查、华为／兼容适配器及 API 竞态测试、前端边界检查通过；隔离 Docker 实例中 39 项浏览器／接口检查通过。合成测试覆盖两种签名凭证、授权和取消流程、一次性刷新令牌并发复用、三协议流式／非流式转换、工具参数拼接、首帧及中途错误、断流和重定向凭证保护。

## 2026-10-19 · 本机自用版

从完整版独立拆出本机运行版本，保留多平台账号池、三种模型 API、管理台、聊天、API 密钥权限、提示词预设、后台任务和日志统计。

删除用户注册审批、独立用户平台、商业计费、钱包套餐、支付、Cloudflare 连接器和隧道管理，移除局域网／公网配置页面及接口。Compose 仅发布 `127.0.0.1:8787`，不再构建 Cloudflare 连接器。

追加数据库迁移 013，删除用户／商业数据及相关专属密钥和设置。历史迁移校验和保留；原版数据需复制后迁移，不支持用迁移后的数据库直接回退完整版。修复备份快照遗漏的秘密加解密实现和 Token 统计占位，沿用原有密文格式。

### 当次验证范围

- Go 全量测试与 `go vet` 通过。
- 前端结构、账号、额度、概览和聊天边界检查通过。
- 本机实际容器与浏览器的 32 项冒烟检查通过，包含保留页面、鉴权和已删除入口。
- 验收副本确认密钥创建与撤销可写入数据库；迁移副本确认账号／加密凭证保持一致及数据库完整性。
- 未通过该轮冒烟检查发送真实上游聊天；上游模型权限、额度和当前登录有效性需自行验证。

### 文档补全

新增快速开始、Docker 部署、账号接入、API 示例、配置默认值、数据备份恢复、升级回滚、故障排查、开发和安全说明。提供不含真实凭证的配置示例，区分用户机器的安装流程与历史维护记录。
