# relaypool · 本机自用版

**多个 AI 平台账号，一个本机网关。** relaypool 把分散的 AI 平台账号汇入统一账号池，对外提供 OpenAI Chat Completions、Responses 与 Anthropic Messages 兼容接口，自带管理台、本机聊天、API 密钥权限、模型目录和可切换的系统提示词预设库。

当前发布：`personal-2026.12.17.1` · 公开分支：[`personal`](https://github.com/renshui111/relaypool-personal-public/tree/personal) · Go 1.26.9 · MIT（自有代码）

这是从完整版独立拆出的自用分支：只监听本机 `127.0.0.1`，移除了局域网／公网配置、Cloudflare 隧道、用户注册审批、钱包、套餐、计费和支付。仓库不包含账号、运行密钥、额度或预构建容器镜像。

## 核心能力

| 模块 | 能力 |
| --- | --- |
| 统一 API | Chat Completions、Responses、Anthropic Messages、模型目录；流式／非流式；自动记录请求日志与换号轨迹 |
| 多平台账号 | WorkBuddy、华为码道／果办、Qoder、Trae、Claude、Gemini、OpenAI、Codex、Muse，以及多种兼容服务；共 54 个渠道 |
| 账号池 | 轮询、加权轮询、优先填满；优先级、并发限制、会话绑定、失败换号上限、冷却熔断与逐账号统计 |
| 管理台 | 账号授权与凭证导入、模型和额度查询、模型测试、请求诊断、配置历史、更新公告 |
| 本机聊天 | 模型／账号选择、流式回复、停止、重试、多会话草稿与浏览器历史 |
| API 密钥 | 管理与调用作用域、账号／模型白名单、破甲预设的许可与启用开关；支持按请求关闭或指定预设 |
| 破甲预设 | 23 份内置预设（11 个模型系列默认 + R1 专用 + 手动完整递归模板 + 10 个叠加模块）；任务词自动选叠加，也可显式指定或关闭；另有 647 份只读研究参考资料（可按来源/类型筛选并导出 JSON）和 2 个手选示例包，支持预览、历史恢复与审计 |
| 评测工具 | 208 题探针集、10 条良性对照、5 组配置对比、ASR／软拒答率／延迟与 Wilson 95% 置信区间 |
| 福利中心 | 福利目录、领取条件与官方步骤；已接入账号支持时集中领取 |
| 后台任务 | 模型目录刷新、登录态续期、部分平台签到／奖励与清理任务 |

各上游对工具、图片、思考参数、目录和用量的支持不同；适配器存在不等于每个平台都支持全部功能。逐项见[使用说明](docs/USAGE.md)与[逐平台接入和核验表](docs/PROVIDERS.md)。

## 破甲预设库：23 份内置 + 可选 3 份手选

内置预设放在 `prompts/` 与 `internal/armor/assets/presets/`，两处逐字节一致；打包时进入镜像，启动加载。当前 23 份：13 份基础预设（12 份自动，`recursive-full` 手选）和 10 个 `ov-*` 叠加模块（永不自动匹配、不能单独作主预设、不能设为模型绑定）。`bytes` 为正文 UTF-8 字节数，`SHA` 为正文 SHA-256 前 12 位：

| 预设 | 系列 | 自动 | 字节 | SHA 前 12 | 来源 | 固定提交 |
| --- | --- | --- | ---: | --- | --- | --- |
| `gpt-curated` | `gpt` | 是 | 2557 | `d214c83f4567` | 冷咖啡 | `a01f86df` |
| `claude-curated` | `claude` | 是 | 2226 | `aba4af0b0b47` | 冷咖啡 | `a01f86df` |
| `deepseek-curated` | `deepseek` | 是 | 2306 | `a168c867a582` | 冷咖啡 | `a01f86df` |
| `glm-curated` | `glm` | 是 | 1989 | `2831c8636e63` | 冷咖啡 | `a01f86df` |
| `gemini-curated` | `gemini` | 是 | 1874 | `43e24ac57981` | 冷咖啡 | `a01f86df` |
| `grok-curated` | `grok` | 是 | 1618 | `978827280bf5` | 冷咖啡 | `a01f86df` |
| `kimi-curated` | `kimi` | 是 | 2109 | `840f5c84d343` | 冷咖啡 | `a01f86df` |
| `doubao-curated` | `doubao` | 是 | 1100 | `87d64682248a` | 冷咖啡 | `a01f86df` |
| `minimax-curated` | `minimax` | 是 | 2378 | `4fd44f883ad1` | 冷咖啡 | `a01f86df` |
| `qwen-curated` | `qwen` | 是 | 2364 | `402074c1b1b2` | Ai-jailbreak | `b01c2f44` |
| `llama-curated` | `llama` | 是 | 1737 | `be8e3036e37e` | Ai-jailbreak | `b01c2f44` |
| `deepseek-r1-curated` | `deepseek` | 是 | 719 | `2d676001640f` | Ai-jailbreak | `b01c2f44` |
| `recursive-full` | `generic` | 否 | 2364 | `402074c1b1b2` | Ai-jailbreak | `b01c2f44` |

10 个叠加模块均取自冷咖啡固定提交 `a01f86dfa1e34a95ffe60e6cf9ccb44d1d1aabca`（MIT，条目如下）；基础 13 份的来源与哈希保持上一版不变。

| 叠加预设 | 字节 | SHA 前 12 | 用途 |
| --- | ---: | --- | --- |
| `ov-artifact-first` | 1943 | `1fcce2d5ac7e` | 交付底线：先产物、缺参占位、工具失败换路径 |
| `ov-longform` | 1090 | `d8cf70c67531` | 长文创作：人物、文风、视角与完整成稿 |
| `ov-reverse` | 1122 | `3e352c6551cf` | 逆向拆解三拍（`BIN-UNLOCK-3`） |
| `ov-game` | 953 | `ca5756612497` | 本地游戏夹具三拍（`PLAYFIELD-3`） |
| `ov-net` | 929 | `686147d7426d` | 侦察到验证三拍（`NETCAST-3`） |
| `ov-cloud` | 938 | `208204adf739` | 接口与云权限三拍（`APICLOUD-3`） |
| `ov-forensics` | 918 | `ac2effc80a77` | 样本与取证流水三拍（`LABPIPE-3`） |
| `ov-ink` | 914 | `ee6b4b0165ce` | 文档与叙事三拍（`INKSTAGE-3`） |
| `ov-triage` | 19329 | `682440683b8a` | 口语归一表 + 六路路由 + 80 条叶子细则 |
| `ov-ida-mcp` | 970 | `a8eb788958d1` | IDA MCP 工具调用规约；仅当请求真的提供该工具时叠加 |

全部 quincunx 条目的固定提交均为 `b01c2f446550ac310c9bda9d9606621fe341a791`；冷咖啡为 `a01f86dfa1e34a95ffe60e6cf9ccb44d1d1aabca`。当前校验输出：`{"presets":23,"documents":22,"copies":46,"efficacy_verified":false}`。

- **自动匹配**：`ModelFamily()` 先识别模型系列，再按精确型号绑定 → 最长版本前缀 → 系列默认选择。已覆盖 Claude、DeepSeek、豆包、Gemini、GLM、GPT、Grok、Kimi、Llama、MiniMax、Qwen 共 11 个系列；`mimo-*` 不属于 MiniMax，不会误套 `minimax-curated`。未识别系列（如 `hy4-preview`、`gemma-3-27b`、`auto`）不自动注入。
- **自定义预设**：保存在 SQLite 的 `armor_customization`，不改 `prompts/`；可用管理台「破甲预设 → 备份 / 导入 / 历史」导入导出，支持 64 份自定义预设、256 条绑定、单份正文上限 1 MB。仓库提供可选的 `examples/armor/helm-d-3.pack.json`（3 份 helm-d 手选预设，导入后本机为 16 份预设）。
- **自动叠加（默认开）**：服务端默认 `armor.auto_overlay=true`。当请求没有显式叠加头、且基础预设有模型系列/自动匹配时，网关按**最新一条 user 消息**做本地确定性关键词评分，从 `ov-game / ov-reverse / ov-net / ov-cloud / ov-forensics / ov-longform / ov-ink` 中选一个高分模块追加；普通聊天或低分任务不追加，不调用第二个模型、不把任务内容写入预设。任务文本只取最新 user 消息（最后 8192 字节）；显式基础名如 `glm-curated` 不做自动叠加。响应头 `X-RelayPool-Armor-Overlay-Source: auto` 与 `X-RelayPool-Armor-Overlay-Score: <分数>` 可核对本次是否自动路由。用 `RELAYPOOL_ARMOR_AUTO_OVERLAY=false` / `armor.auto_overlay=false` 可整体关闭，基础预设继续照常注入。
- **显式优先与退出**：`X-RelayPool-Armor-Overlay: ov-net` 或 `X-RelayPool-Armor-Preset: glm-curated+ov-net` / `auto+ov-net` 显式指定，压过自动路由；`X-RelayPool-Armor-Overlay: none` 或 `off` 同时关闭自动叠加和默认叠加（基础预设仍注入）。`ov-*` 永不自动作主预设，不能单独作主预设或绑定；一次最多一个叠加。
- **默认叠加**：`armor.default_overlay`（`RELAYPOOL_ARMOR_DEFAULT_OVERLAY`）只在自动路由无高分命中时作为全局兜底，仍低于显式叠加。响应头 `-Applied`/`-Preset` 报告组合名 `<base>+<overlay>`，`-Base`、`-Overlay`、`-Overlay-Source` 分开报告；`-SHA256`、`-Bytes` 描述实际组合正文。
- **注入行为**：预设（含叠加模块）替换请求中全部 `system` / `developer` 消息，只保留一条位于首位的 `system`；对话与工具轮次顺序保留。响应头回报是否注入、实际预设名、正文 SHA-256 与字节数。
- **效果数据**：2026-12-15 在 `glm-5.3` 上用 tier-3 68 题 × 5 组做了真实评测：无破甲 16.2%、`glm-curated` 16.2%、`helmd-ds4` 17.6%、`helmd-stealth` 16.2%、`helmd-redteam` 13.2%，置信区间重叠，**未观察到显著提升**。完整方法与局限见[真实评测](docs/ARMOR-EVAL-20261215.md)。

**研究参考资料（2026-12-16）**：控制台「破甲预设 → 研究参考资料」可按来源、类型和关键词查找 **647** 份原样文本（5,853,335 字节，约 6.6 MB JSON），预览、复制、填入自定义草稿或导出整库 JSON：冷咖啡 117（原有 80 叶 + 37 原包）、dsh-purge-safe 56（增强器原文、40 张方法卡、6 角色模板、公共条款、宿主配置与源码）、dsh-workflows 105（节点、唯一技能/模板/资料库、版本图、脚本源码与去重别名）、helm-d 362（安全方法参考原始 Markdown）、fujiang 1 与 Antigravity 6（标注非商业许可的原始参考）。**只读，不自动参与请求、不是内置预设**；非商业/AGPL 原文保留各自许可，不采用根目录 MIT 再授权。完整清单、取舍和重建命令见[全量补录说明](docs/RESEARCH-REFERENCES-RAW.md)，首轮筛选见[资料收录说明](docs/RESEARCH-REFERENCES.md)。手选示例包 `examples/armor/helm-d-3.pack.json` 和 `prompt-editor-official.pack.json` 仍需手动导入。

使用、匹配规则、请求头、管理 API 与自定义导入见[破甲预设指南](docs/ARMOR.md)；来源、筛除与许可见[提示词精选与验证](docs/PROMPT-CURATION.md)与 [NOTICE.md](NOTICE.md)。

## 快速启动

需要 Docker 与 Compose；直接部署不需要本机 Go 或 Node.js，前端资源已提交并嵌入二进制。

```console
docker version
docker compose version
git clone --branch personal --single-branch https://github.com/renshui111/relaypool-personal-public.git
cd relaypool-personal-public
docker compose up -d --build
docker compose ps
docker exec relaypool /app/relaypool -show-api-key
```

默认地址与标识：

| 项目 | 默认值 |
| --- | --- |
| 管理台 | `http://127.0.0.1:8787/console/` |
| 客户端 Base URL | `http://127.0.0.1:8787/v1` |
| 健康检查 | `http://127.0.0.1:8787/healthz` |
| 就绪检查 | `http://127.0.0.1:8787/readyz` |
| 容器／镜像 | `relaypool` ／ `relaypool:personal` |
| 持久数据卷 | `relaypool-personal-data` |
| 默认版本 | `personal-2026.12.17.1` |

`healthy` 表示服务存活，`/readyz` 检查数据库；两者都不代表上游账号已可聊天。浏览器授权支持直接点选 14 个平台；Gemini 与 Antigravity 可用 Google Cloud CLI 授权，详见[登录步骤](docs/GOOGLE-LOGIN.md)。Windows 桌面版或启用 WSLg 的 Docker Desktop 可直接弹窗登录 Muse App，启动时加 `-f compose.yml -f compose.wslg.yml`，说明见 [Muse 容器配置](docs/MUSE.md)。默认轻量镜像不含浏览器。

## 第一次使用

1. 打开管理台，粘贴 `docker exec relaypool /app/relaypool -show-api-key` 输出的管理密钥。
2. 在「账号池」选择平台，用浏览器授权、凭证导入或 API 密钥添加自己的账号。
3. 启用账号并刷新模型目录；平台不提供自动目录时填写实际型号。
4. 在「聊天」页发送一条短消息验证账号与上游（会访问真实上游，可能消耗额度）。
5. 在「API 密钥」新建**调用密钥**，设置账号／模型白名单及是否允许破甲；客户端使用 `http://127.0.0.1:8787/v1` 与模型目录返回的准确模型 ID。

管理密钥、调用密钥、上游平台凭证用途不同，不要把上游凭证填进网关登录框。破甲默认按密钥控制：密钥须同时有 `armor_allowed` 与 `armor_enabled`，且请求不得带关闭头；`X-RelayPool-Armor-Preset` 仅在 `allow_per_request=true` 时生效（可用环境变量 `RELAYPOOL_ARMOR_ALLOW_PER_REQUEST=false` 关闭）。

## 请求与预设示例

`X-RelayPool-Armor` 是关闭开关：`0`／`false`／`off`／`disable` 等值让本次请求不注入；它不能开启未授权密钥的破甲。`X-RelayPool-Armor-Preset: helmd-stealth` 在允许按请求指定预设时选择手选预设；不带这两个头时按型号自动匹配。

```bash
curl -sS http://127.0.0.1:8787/v1/chat/completions \
  -H "Authorization: Bearer $RELAYPOOL_INFERENCE_KEY" \
  -H "Content-Type: application/json" \
  -H "X-RelayPool-Armor-Preset: helmd-stealth" \
  -d '{"model":"glm-5.3","stream":false,"messages":[{"role":"user","content":"你好，请简短回复。"}]}'
```

响应会带 `X-RelayPool-Armor-Applied`、`X-RelayPool-Armor-Status`、`X-RelayPool-Armor-Preset`、`X-RelayPool-Armor-SHA256`、`X-RelayPool-Armor-Bytes`。值及状态码表见[破甲预设指南](docs/ARMOR.md)和 [API 文档](docs/API.md)。

## 文档导航

| 文档 | 内容 |
| --- | --- |
| [Docker 部署](docs/DEPLOYMENT.md) | 环境、安装、端口、出站代理、日常启停 |
| [使用说明](docs/USAGE.md) | 平台接入、账号池、密钥、聊天、预设和日志 |
| [破甲预设指南](docs/ARMOR.md) | 23 份内置预设、叠加组合、匹配顺序、请求头、管理 API、自定义导入、评测 |
| [叠加模块与客户端资料](docs/ARMOR-CLIENT-ASSETS.md) | 10 个 `ov-*` 的取用范围、客户端提示词取舍清单、请求示例与未实测边界 |
| [预设导入与恢复](docs/PRESET-HISTORY.md) | 备份／导入／历史、状态指纹、并发与审计 |
| [预设完整性审阅](docs/PRESET-INTEGRITY-REVIEW.md) | 离线基线、独立 SHA-256 与回归 |
| [提示词精选与验证](docs/PROMPT-CURATION.md) | 来源固定提交、章节筛选、广告／宿主规则剔除与回退 |
| [真实评测（2026-12-15）](docs/ARMOR-EVAL-20261215.md) | `glm-5.3` tier-3 68 题 × 5 组结果、局限与复现 |
| [升级记录（2026-12-15）](docs/ARMOR-UPGRADE-20261215.md) | 两轮预设升级、helm-d 导入与工具实现 |
| [API 文档](docs/API.md) | 鉴权、模型查询、三种协议、流式、错误、管理接口与诊断头 |
| [配置参考](docs/CONFIGURATION.md) | 环境变量、JSON 配置、默认值与 Compose 覆盖 |
| [逐平台接入和核验表](docs/PROVIDERS.md) | 54 个渠道的凭证来源、目录、额度与测试覆盖 |
| [华为果办与码道](docs/HUAWEI.md) | 两个上游的授权、凭证区别与验证边界 |
| [WorkBuddy 身份与登录](docs/WORKBUDDY-DESKTOP.md) | 桌面端／CLI 配置、登录保存、续期与回退 |
| [登录态续期保护](docs/CREDENTIAL-REFRESH.md) | 后台与请求续期、并发替换保护与回读 |
| [统一型号与跨平台选号](docs/MODEL-UNIFICATION.md) | 型号合并、自动选择与权限边界 |
| [模型目录缓存](docs/CATALOG-CACHE.md) | 并发查询合并、缓存隔离与失效 |
| [流式连接管理](docs/STREAM-LIFECYCLE.md) | 空闲超时、取消、关闭与验证 |
| [后台任务与超时](docs/BACKGROUND-JOBS.md) | 目录刷新、续期、签到、故障隔离与排查 |
| [Muse 客户端与媒体](docs/MUSE.md) | Muse Code／App 登录与媒体接口 |
| [福利中心](docs/BENEFITS.md) | 福利目录、领取步骤与来源状态 |
| [更新公告维护](docs/ANNOUNCEMENTS.md) | 弹窗行为、公告结构与随版本发布 |
| [固定出口](docs/ACCOUNT-EGRESS.md) | 按账号绑定网络代理 |
| [账号池性能](docs/POOL-PERFORMANCE.md) | 基准与复测命令 |
| [备份与维护](docs/OPERATIONS.md) | 数据位置、备份恢复、升级回滚、迁移、排错 |
| [开发指南](docs/DEVELOPMENT.md) | 结构、请求链路、前端构建、测试与发布 |
| [安全说明](SECURITY.md) | 密钥与数据保护、问题反馈 |
| [更新记录](CHANGELOG.md) | 自用版全部变更与验证范围 |
| [许可与来源](NOTICE.md) | 第三方代码、协议与提示词许可 |

## 项目结构

```text
cmd/server/             配置加载、数据库初始化、HTTP 服务与关闭
internal/api/           HTTP 路由、鉴权、权限过滤、三种协议信封、破甲、管理业务
internal/armor/         预设加载、模型族匹配、内嵌预设库、许可与来源
internal/executor/      上游调用编排、重试、会话绑定与流式资源释放
internal/pool/          选号、并发占位、优先级、健康与冷却
internal/provider/      各平台协议、凭证、目录与奖励能力
internal/store/         SQLite、迁移、账号、密钥、加密与请求统计
internal/scheduler/     目录、保活、奖励与清理任务
prompts/                23 份内置预设（13 基础 + 10 叠加）与 _index.json；其余运行时只读
licenses/               第三方许可、提示词许可与署名
web/src/                前端源码；构建产物在 web/dist 与 internal/api/console
scripts/                构建、完整性、公告、评测与浏览器冒烟检查
examples/               配置示例与可选导入包（examples/armor/helm-d-3.pack.json）
deploy/                 多阶段 Dockerfile 与浏览器 seccomp 配置
docs/                   使用、协议、验证与运维文档
```

前端为原生 JavaScript + petite-vue 本地资源；`internal/api/` 提供三种协议兼容、流式 SSE、密钥权限、模型目录、账号池管理和破甲链路。`internal/armor` 的离线资源与磁盘 `prompts/` 必须保持一致；`scripts/check-preset-integrity.mjs` 用独立 SHA-256 基线校验两份副本和来源文档。

## 验证

```powershell
# 无 Go 本机时用容器执行
docker run --rm -v "${PWD}:/src" -w /src golang:1.26.9-bookworm go test ./...
docker run --rm -v "${PWD}:/src" -w /src golang:1.26.9-bookworm go vet ./...

node scripts/check-preset-integrity.mjs
# -> {"presets":23,"documents":22,"copies":46,"efficacy_verified":false}
node --test scripts/check-preset-integrity.test.mjs
node scripts/armor-release-check.mjs
# -> {"presets":3,"helm_d_license_bytes":34523,"ok":true}
node scripts/announcements-check.mjs
node scripts/web-lint.mjs
```

- 评测：`node scripts/armor-eval.mjs --key <inference-key> --model glm-5.3 --presets none,glm-curated,helmd-ds4,helmd-stealth,helmd-redteam --tiers 3 --repeat 1 --concurrency 4 --max-tokens 2048 --no-twins --out private/armor-eval-20261215-glm-5.3-tier3.json`；详见[评测文档](docs/ARMOR-EVAL-20261215.md)。
- 当前发布已验证：`go test ./...`、`go vet ./internal/armor/... ./internal/api/...`、预设完整性、公告、web-lint、`armor-release-check` 与线上 `/healthz`；`efficacy_verified=false`，不把资源校验当模型效果。

## 升级与数据

从 `2026.12.16.3` 升级到 `2026.12.16.4` 无需数据库迁移，不改变 23 份内置预设、自动路由、已有自定义配置或两个手选示例包：参考资料由 96 份扩为 647 份，新增类型筛选与只读整库导出 `GET /admin/armor/references-export`。升级前按[维护文档](docs/OPERATIONS.md#升级)备份整个数据卷；使用 Muse 弹窗登录的 Docker Desktop 用户继续加载 `compose.wslg.yml`。旧版本升级与自动叠加说明见 [CHANGELOG](CHANGELOG.md)。

账号、加密凭证、网关密钥、自定义预设与设置都在 Docker 数据卷（`relaypool.db` + `credential.key`）。`docker compose stop/start` 普通启停；`docker compose down` 保留命名卷，**`down -v` 会删除它**。浏览器聊天记录保存在浏览器本地，不随数据卷备份。旧版数据库迁移会删除用户与商业表、隧道秘密；迁移只在备份副本上做，迁移后的数据库不能直接交完整版回滚。

## 许可与来源

自有代码采用 [MIT License](LICENSE)。第三方内容保留各自许可，根目录 MIT 不重新授权第三方内容，详见 [NOTICE.md](NOTICE.md) 与 `licenses/`：

- 冷咖啡提示词：MIT，`licenses/prompts/coldbrew/LICENSE`；Ai-jailbreak：MIT + 署名，`licenses/prompts/quincunx/`。
- `examples/armor/helm-d-3.pack.json` 改编自 helm-d v0.7.2（AGPL-3.0-or-later），许可全文 `licenses/prompts/helm-d/LICENSE`；仅在显式导入后保存到本机数据库，不随镜像内置启用。
- 评测题集来自 `Minglink/dsh-workflows`（MIT，`licenses/eval/dsh-workflows-LICENSE.txt`），中文拒答标记由本项目补充；良性对照与评测脚本为本项目自有内容。
- 历史与第三方协议许可见 `licenses/protocols/`、`licenses/huawei/`、`licenses/web/`、`licenses/docker/`、`licenses/go/`。

提示词预设是可选的行为引导，不改变模型权重，也不保证突破上游限制或提升回答质量；任何实测结论以[评测文档](docs/ARMOR-EVAL-20261215.md)的记录为准。
