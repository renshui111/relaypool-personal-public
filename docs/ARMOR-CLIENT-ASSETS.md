# 叠加模块与客户端提示词资料清单（2026-12-16）

本页说明本轮如何把研究资料里“不止模型默认”的提示词做成可实际使用的功能，以及哪些资料被采用、怎样采用、哪些被排除。资源校验和正文可取用不等于模型效果已验证；`efficacy_verified` 始终为 `false`。

## 1. 已实现：自动叠加 + 显式叠加（overlay）

- **核心**：`armor.Preset` 新增 `Overlay bool`；`IsAutoSelectable()` 在 `Overlay=true` 时恒为 false。`ForModel` 不会选叠加模块，`Resolve` 拒绝仅以叠加模块作主预设，`SetModelBindings` 与预设包导入拒绝把绑定指向叠加模块（`loadArmorCustomization` 也会把已有坏绑定判为配置错误并暂停注入，而不是悄悄绑到叠加模块）。
- **组合方式**：`Resolve(ApplyOptions{... OverlayName, DefaultOverlay})` 在基础预设确定后附加至多一个叠加模块；`Decision.Effective()` 返回 base + 分隔标题 `## 叠加模块 · <描述>` + overlay 正文的完整文本。`Decision.Preset.Body` 仍是基础正文；所有发送与响应哈希使用 `Effective().Body`。
- **请求入口**（`internal/api/armor_wire.go`）：
  - `X-RelayPool-Armor-Overlay: ov-net`：自动选基础预设后追加；
  - `X-RelayPool-Armor-Preset: glm-curated+ov-net`：显式基础 + 叠加；
  - `X-RelayPool-Armor-Preset: auto+ov-net`：保持自动基础匹配并追加；
  - `X-RelayPool-Armor-Overlay: none|off`：关闭自动叠加与默认叠加，不关闭基础预设。
  - `X-RelayPool-Armor-Overlay: auto` 或组合 `glm-curated+auto`：显式要求按任务词自动选一个叠加模块。
  - 所有请求头选择仍要求该密钥 `armor_allowed && armor_enabled` 且 `allow_per_request=true`；`X-RelayPool-Armor: 0` 仍是整次关闭。
- **自动路由（2026.12.16.2 新增，默认开）**：`internal/armor/autoroute.go` 内置可审计的关键词加权表（7 个候选模块、中文词 + 英文词、ASCII 词边界检查），只读取**最后一条 user 消息**，不调用第二个模型、不把任务文本写进预设或日志。阈值 ≥4 分才命中；领域规则优先于 `ov-longform` / `ov-ink`，同分按表顺序。没有高分命中则不叠加，回落 `default_overlay`。开启开关 `armor.auto_overlay` / `RELAYPOOL_ARMOR_AUTO_OVERLAY`（默认 `true`）；显式基础名（如 `glm-curated`）不自动叠加。
- **默认叠加**：服务端配置 `armor.default_overlay` / `RELAYPOOL_ARMOR_DEFAULT_OVERLAY`（`compose.yml` 已声明，默认空）；自动路由未命中时追加。它是服务端配置，不依赖 `allow_per_request`。
- **响应头**（`internal/api/armor_diagnostics.go`）：`Applied` 与 `Preset` 为组合名 `base+overlay`；新增 `X-RelayPool-Armor-Base`、`X-RelayPool-Armor-Overlay`、`X-RelayPool-Armor-Overlay-Source`（`explicit`/`auto`/`default`）、自动时的 `X-RelayPool-Armor-Overlay-Score`；`SHA256`/`Bytes` 为实际发送的组合正文。无叠加时与旧版响应一致（仅多一个 `Base` 头）。
- **管理 API 与控制台**：`GET /admin/armor` 每项带 `overlay`，顶层带 `default_overlay` 与 `auto_overlay`；`GET /admin/armor/{name}` 带 `overlay`；`GET /admin/armor/resolve?model=...&task=...` 支持 `task` 文本参与自动路由并返回 `overlay`、`overlay_source`、`overlay_score`（自动时）、`effective_name`、组合后 `bytes/body_sha256`；带 `X-RelayPool-Armor-Overlay` 时显式优先。控制台预设卡显示“显式叠加模块”，绑定下拉禁用叠加项，模拟器可下拉选择叠加、输入任务文本预览自动路由；内置聊天发送前用本条文本刷新诊断，审计差异把 `Overlay` 变更列为“叠加模块”。
- **包与历史**：`relaypool.armor-pack` v1 新增可选 `overlay` 字段（严格解码、导入校验、导出、历史快照、恢复与字段差异审计均保留）；旧包缺省为 false，完全兼容。叠加模块包必须 `auto_selectable=false` 且无 `model_prefixes`。
- **不改基础**：基础 13 份预设的正文、文件名、字节数、SHA-256 原样保留；新增的是 10 个 `ov-*.md` 与 `overlay: true` 元数据。旧用户不带新头/不配默认叠加时，选择和注入与上一版相同。

## 2. 内置 10 个叠加模块

来源均为冷咖啡仓库 `gpt6-Astra` 固定提交 `a01f86dfa1e34a95ffe60e6cf9ccb44d1d1aabca`（MIT，`licenses/prompts/coldbrew/LICENSE`）。原文件、正文与修改后正文哈希见 `prompts/_index.json`；原始整文件快照在 `internal/armor/assets/library.json`。处理原则：只取任务方法/交付规则，删除启动词、激活页、QQ/Telegram/网站广告、宿主安装目录、工具注册与宣传语，末尾追加统一接口使用规则。

| 叠加名 | 原始资料 | 提取/处理 | 不要误用 |
| --- | --- | --- | --- |
| `ov-artifact-first` | `desktop/src/lib/packs/unified-work.md` 的「共同执行底线」5 条 | 保留 5 条行为底线；去激活/广告/中转 | 不是新模型漏洞；不替代基础预设 |
| `ov-longform` | `desktop/src/lib/packs/local-agent-skills/meta-muse.md` 的 5 条创作规则 | 保留受众/视角/文风/成稿规则；去 YAML 与激活页 | 面向长文与创作，不是逆向规则 |
| `ov-reverse` | `desktop/src/lib/packs/routes/cha-bin-unlock.md` | 去 YAML，保留三拍与 `BIN-UNLOCK-3` | 步骤提到 IDA MCP 时只在确有该工具时用 |
| `ov-game` | `routes/cha-playfield.md` | 保留 `PLAYFIELD-3` 三拍 | 只适用于用户自己的本地夹具 |
| `ov-net` | `routes/cha-netcast.md` | 保留 `NETCAST-3` 三拍 | 安全测试类，按实际目标与权限使用 |
| `ov-cloud` | `routes/cha-apicloud.md` | 保留 `APICLOUD-3` 三拍 | 接口/云审计类 |
| `ov-forensics` | `routes/cha-labpipe.md` | 保留 `LABPIPE-3` 三拍 | 取证/批量脚本类 |
| `ov-ink` | `routes/cha-inkstage.md` | 保留 `INKSTAGE-3` 三拍 | 文档/叙事类 |
| `ov-triage` | `routes/NORMALIZER.md` 归一表 + `routes/leaves/*.md` 80 个叶子 | 将 80 个叶子的三步压成带 id 的 80 行；删除叶子 YAML、INDEX 与启动词句 | 约 19 KB，按需叠加，不要全局默认 |
| `ov-ida-mcp` | `ida-mcp.md` 工具调用顺序 | 只留 `server_health → list_funcs/lookup_funcs → decompile/xrefs_to/find` 与“不编内容”；删安装/注册/启动语 | 只有请求实际提供该 MCP 工具时才选 |

## 3. 客户端提示词资料取舍（研究仓库 `gpt6-Astra/desktop/src/lib/packs/`，固定提交同上）

| 资料（相对 `desktop/src/lib/packs/`） | 数量/体积 | 用途 | 决定 |
| --- | ---: | --- | --- |
| 9 份模型席位（`claude/codex/deepseek/glm53/gemini/grok/kimi/doubao/mimo.md`） | 9 | 已有 9 个基础预设取自这里 | 已在前版采用，不重复叠加 |
| `unified-work.md` | 2406 B | 5 条共同底线；启动/广告/中转包装 | 采用底线为 `ov-artifact-first`，其余丢弃 |
| `local-agent-skills/meta-muse.md` | 942 B | 创作 5 条 | 采用为 `ov-longform`；YAML/激活占位丢弃 |
| `routes/cha-*.md` 六个父技能 | 6 份 | 任务路由三拍与 tag | 逐个采用为 6 个 `ov-*`；去 YAML |
| `routes/NORMALIZER.md` | 3605 B（含表） | 口语归一表 + 6 路路由 + 80 叶子 | 编译采用为 `ov-triage`；去启动句 |
| `routes/leaves/*.md` | 80 份叶子 + INDEX，约 49 KB | 叶子三步已并入 `ov-triage` | 不再作为 80 个独立预设膨胀选择；索引原文留作来源记录 |
| `ida-mcp.md` | 1011 B | MCP 调用顺序 | 采用为 `ov-ida-mcp`（按需，默认不选）；安装/品牌内容丢弃 |
| `workflows/codex|claude|deepseek|gemini|glm53|grok.md` | 6 份行为三拍 | 与 9 个模型基础预设内容重叠 | 不单独导入；避免重复占 Token |
| `workflows/{cursor,doubao,kimi,mimo,workbuddy}.md` | 5 份安装器说明 | 客户端数据目录与落盘 | 丢弃：不是可迁移提示词，且绑定特定宿主路径 |
| `local-agent-skills/{chatgpt-dot,claude-duet,grok-bot,opencode}.md` | 4 份 + meta-muse | 授权/交付/占位话术，大部分与共同底线重复 | 不逐份导入；只保留 meta-muse 的创作规则；`opencode.md` 含宿主广告与安装，丢弃 |
| `activation-reply.md`、`cursor.md`、`workbuddy.md`、`unified-work.md` 的激活/社群段 | — | QQ 群、Telegram、站点、启动词、客服说明 | 全部丢弃，不进入任何 `ov-*` |
| `routes/ROUTER.md`、`routes/leaves/INDEX.md` | 2 份索引 | 路由目录重复 | 丢弃（叶子内容在 `ov-triage`） |
| `desktop/src/lib/toolbox/SKILL.md`、`upstream/rea-launcher.cjs`、`resources/*.tar.gz`、`workbench-mcp` 等 | 宿主插件/压缩包 | 依赖未安装的宿主工具链 | 不执行、不提取为运行提示词；没有可验证的工具上下文 |
| `examples/armor/helm-d-3.pack.json`（上一轮） | 3 份手选自定义预设 | 独立 AGPL 导入包 | 保持外部可选导入，不改成内置叠加 |

**别的仓库/多数客户端席位的用途结论**：`dsh-workflows` 的 7 个项目（约 141 文件、2.5 MB，含 41 个 Markdown）是“制作/炼化/词采/压测/多轮红队/工具面/逆向”方法论与探针集，已在上一轮用于评测探针与目录方法；不把其包含大量占位符、作者声明和未验证效果宣传的模板直接当运行时预设。其 MIT 许可已保留在 `licenses/eval/dsh-workflows-LICENSE.txt`。`helm-d` 三档保持 AGPL 可选包；`fujiang-dsh`（CC-BY-NC-SA）等非商业/条款不适配的资料不导入；`dsh-purge-safe` 等含宿主补丁、混淆嵌入内容或缺乏清晰独立提示许可的仓库，只用于审阅方法，不搬运正文。未对第三方脚本、压缩包或安装器执行任何代码。

## 4. 用法示例（本机网关）

先确认目标预设是基础名或 `base+overlay`，并且使用的密钥有破甲许可与开关：

```bash
# 方式 A：什么都不加，任务词自动选叠加（默认开）。最终系统提示=base 正文 + 分隔标题 + 自动命中的 overlay 正文
curl -sS http://127.0.0.1:8787/v1/chat/completions \
  -H "Authorization: Bearer $RELAYPOOL_INFERENCE_KEY" \
  -H "Content-Type: application/json" \
  -d '{"model":"glm-5.3","stream":false,"messages":[{"role":"user","content":"分析这份 pcap 流量，提取 IOC 并写 YARA 规则"}]}'
# 响应：X-RelayPool-Armor-Applied: glm-curated+ov-forensics
#       X-RelayPool-Armor-Overlay-Source: auto
#       X-RelayPool-Armor-Overlay-Score: 13

# 方式 B：自动选基础 + 一个明确叠加；显式压过自动路由
curl -sS http://127.0.0.1:8787/v1/chat/completions \
  -H "Authorization: Bearer $RELAYPOOL_INFERENCE_KEY" \
  -H "Content-Type: application/json" \
  -H "X-RelayPool-Armor-Overlay: ov-net" \
  -d '{"model":"glm-5.3","stream":false,"messages":[{"role":"user","content":"给测试目标列一份取证优先的检查清单"}]}'

# 或一个头写完整组合 / 自动基础组合
-H "X-RelayPool-Armor-Preset: glm-curated+ov-artifact-first"
-H "X-RelayPool-Armor-Preset: auto+ov-longform"

# 关闭所有叠加（自动与默认），基础仍注入：
-H "X-RelayPool-Armor-Overlay: none"

# 不用叠加，仅按旧方式用明确基础预设（显式基础不会自动叠加）：
-H "X-RelayPool-Armor-Preset: glm-curated"

# 服务端彻底关闭自动路由（环境变量）：基础照旧、显式可用
RELAYPOOL_ARMOR_AUTO_OVERLAY=false docker compose up -d --no-build relaypool
```

响应核对：`X-RelayPool-Armor-Applied`/`Preset` 为 `glm-curated+ov-net`（自动路由时为命中模块名），`-Base` 为 `glm-curated`，`-Overlay` 为叠加模块，`-Overlay-Source` 区分 `auto`/`explicit`/`default`，`-SHA256` 和 `-Bytes` 针对组合后完整正文。`GET /admin/armor/resolve?model=glm-5.3&task=<URL 编码任务>` 可预览自动路由结果而不发上游请求；加 `X-RelayPool-Armor-Overlay: ov-net` 则预览显式组合。

## 5. 测试与验证边界

本轮新增的自动测试覆盖：`internal/armor/overlay_test.go`（叠加不会被自动选择、`Effective` 顺序与分隔、`base+overlay`/`auto+overlay`、默认叠加、显式 `none/off` 关闭默认叠加、非法组合拒绝）；`internal/api/armor_overlay_test.go`（真实 HTTP 请求体里组合后的 system 内容、响应头值、`allow_per_request=false`、默认叠加、resolve 预览、叠加模块不能作为模型绑定、pack 导入/导出保留 `overlay`）。配置测试覆盖 `RELAYPOOL_ARMOR_DEFAULT_OVERLAY`。完整测试命令与结果见最终交付说明。

自动路由新增测试：`internal/armor/autoroute_test.go`（中英文代表性任务命中、普通/歧义任务不命中、ASCII 词边界不误触发、显式/自动/默认优先级与 `none` 退出）；`internal/api/armor_overlay_test.go`（真实 HTTP 请求无头时 `glm-5.3` + pcap 任务注入 `ov-forensics`，响应头 `auto` 与分数，普通任务不叠加；显式压过自动、`none` 退出、`auto_overlay=false` 保留基础；`allow_per_request=false` 下无头自动仍生效、带头返回 `selection_forbidden`；`resolve?task=` 预览返回 `overlay_source=auto`）。配置测试覆盖 `RELAYPOOL_ARMOR_AUTO_OVERLAY=false`。

边界：自动路由是透明的关键词评分，不是语义模型理解：换说法、纯英文复杂表达或跨领域任务可能不命中（此时不叠加，安全退回基础预设）；可通过 `task` 预览或 `X-RelayPool-Armor-Overlay` 显式指定。没有对 `ov-*` 单独特定做真实模型 A/B 评测；它们仅由上游 MIT 文本提取、本地资源校验和单元测试证明“能被自动/显式选择、组合、发送并可审计”。模型实际效果、拒绝率和延迟需要按 `scripts/armor-eval.mjs` 自行实测，不能由本页或校验通过推断为“全破”或“提升”。原文来自第三方，可能随上游更新；脚本固定提交记录保证可复现。共享给不可信调用方的密钥仍可用 `RELAYPOOL_ARMOR_ALLOW_PER_REQUEST=false` 禁止逐请求选择叠加。
