# 账号池、接入和媒体接口升级

后续版本已扩展额度、媒体和授权入口。当前数据见[最新渠道核验](CHANNEL-COVERAGE.md)。

2026-12-13 · personal · 对照 [Sub2API 源码快照](https://github.com/Wei-Shaw/sub2api/tree/b0d97176144fddc6e860a011bb43e10397650165) 和[原始差距清单](SUB2API-REVIEW.md)。本次保留个人版的 SQLite、账号权限、现有路由和两种内置 Muse 登录。厂商条目和站点详见[渠道清单](PROVIDERS.md)。

## 怎么用

1. 从账号池进入账号详情，先看凭证、目录和用量。目录失败仍能使用本地型号。目录和额度查询不会自动发送生成请求。
2. 选择具体型号，分别验证文本、流式、工具调用、Responses 兼容。专项测试只接受一个账号，不执行工具，不替代普通会话健康检查。测试会实际调用上游，可能收费。
3. 设置页可选「质量加权」，也可保留原调度策略。输入型号做只读诊断，查看停用、未就绪、型号缺失、冷却、预留、并发已满、候选或备用。只返回该密钥有权访问的范围。
4. 额度停调阈值默认 0，表示关闭。填 90 表示已用达到 90% 时预留余量。需有可信的总量、用量和未来重置时间。窗口到期后恢复候选资格，仍受其他冷却、手动停用和并发限制。不会自动发付费请求复测。
5. 在支持的账号详情中选择图片或视频。指定支持媒体的模型，编辑和续写需提供可由上游读取的素材。后台图片要及时取回，生成失败前先确认是否已扣费。

### 验证和调度接口

管理接口需要管理密钥。下述路径以服务根地址为基准，模型使用 `渠道/实际型号`。账号详情里的验证也可使用该账号的裸型号。

| 请求 | 用途 |
| --- | --- |
| `POST /admin/accounts/test` | 例如 `{"ids":["账号ID"],"model":"实际型号","capability":"tools"}`。支持 chat、stream、tools、responses，返回 SSE。工具验证要求返回一次指定函数调用且参数精确匹配。Responses 检查输入转换和文本输出，有些渠道会转换为 Chat |
| `GET /admin/accounts/{id}/inspect/verification` | 最近 50 条历史中，按当前凭证、最近 7 天、型号和能力提取最新非跳过结果。只有生成成功的图片或已拿到成品的视频才会记录媒体能力 |
| `GET /admin/accounts/{id}/inspect/catalog` | 获取上游目录。传 `local=1` 只读本地 |
| `GET /admin/accounts/{id}/inspect/quota` | `amounts` 为查询结果，`limits` 为上游响应头，网关用量独立显示。余额或重置时间缺失时保留未知 |
| `PUT /admin/pool/routing` | 例如 `{"strategy":"adaptive","threshold":90}`。省略 threshold 保留设置，GET 读取当前值 |
| `GET /admin/pool/diagnose?model=codex/实际型号` | 返回各账号原因、有效权重及可用的恢复时间。诊断不会消耗轮询位置，也不预测会话固定后的下一次选择 |

同优先级内综合账号权重、在途请求、近期错误率和响应耗时。流式观察首字节，非流式观察完整响应。质量样本满 3 个后参与加权，30 分钟无更新后失效。额度窗口和样本保存在内存，重启后由用量刷新及新请求重建。策略、阈值、验证历史与视频任务映射保存在本地数据库。迁移 019 和 020 由服务启动时应用，正式升级前应备份数据目录。

## 接入与核验范围

账号池保留 54 个渠道，47 个支持密钥类接入，13 个有浏览器授权入口，18 个有主动用量查询适配。几类入口有重叠。平台提供能力、账号获权和本次调用成功需分别判断。

| 渠道 | 接入与测试覆盖 | 实际边界 |
| --- | --- | --- |
| Claude | 订阅五小时、七天、Sonnet、Opus 窗口。新增 Bedrock Bearer 与 IAM SigV4 | 型号专属窗口只停对应系列。云账号需手填模型，地区与 IAM 权限由 AWS 确认 |
| OpenAI / Codex | Codex 可见目录过滤、积分、主次窗口和图片工具 SSE。OpenAI 图片编辑、语音、嵌入 | Codex 图片指定支持该工具的主模型，API Key 与订阅分开 |
| Gemini | Vertex 服务账号本地签名、固定 Google 令牌地址与区域推理地址 | 需要服务账号、项目、区域、可用型号。未实现显式缓存管理 |
| Antigravity | 保留授权网关。新增自有 Google OAuth 客户端、项目目录、按型号剩余比例与重置 | 直连属于实验功能。Google 授权成功仍需相应项目与模型权限 |
| Grok | xAI 密钥或自有客户端授权，测试 PKCE、账单结构、语音、搜索、图片与视频路由 | OAuth 按 Responses 接入，账单取决于上游开放情况。仅明确授予 grok-cli:access 的自有凭证可指定官方 CLI 地址。未加入实时语音 WebSocket 和自定义音色管理 |
| Kimi、GLM、MiniMax | 沿用各自套餐查询，已确认占比和重置的窗口可参与预留 | Coding 套餐与 API 余额分开，按对应官方站点配置 |
| DeepSeek | 保留余额分项、响应头和独立型号验证 | 金额余额不会推算为百分比窗口 |
| OpenCode Go / Zen | 按型号分协议，覆盖 Go 的 MiniMax 及 Zen 的 Qwen 与例外型号 | Go 套餐窗口可参与停调，型号别名以平台为准 |
| TypeSafe / Jev | 原有结构化消息入口与新增原生 systemone 请求、答案校验 | 单次评估，不支持多轮工具对话 |
| Command Code | GPT 同时测试 Chat 与 Responses 两条上游路径 | Claude 沿用 Messages |
| Cline | 保留积分、ClinePass 周期与响应头 | 尚未按钱包单独停调，避免把部分额度当成全账号额度 |
| Ollama Cloud | API Key 推理，显式提供本人 usage_cookie 后可尝试读取官网用量页 | 只向固定官网地址发送该会话，不跟随重定向。页面变化、登录过期可能导致未知 |
| 火山方舟 | Seedream 图片，Seedance 提交、查询和取消。模拟上游失败时只提交一次 | 任务是否仍可取消由上游决定 |
| Muse Code / App | 保留内置授权与原桥接。测试官方 CLI 下载、独立浏览器会话和本地模拟媒体响应 | 未使用真实 Muse 账号或验证付费生成质量 |

### 云凭证导入

账号池 → 手动导入 → 所选平台 → 完整 JSON。只使用本人或组织授权的凭证。密钥和网页会话仅在本机填写，勿放入日志或提交到 Git。

- Claude 下使用 [Bedrock Messages](https://docs.aws.amazon.com/bedrock/latest/userguide/inference-messages-api.html)。示例 `{"mode":"bedrock","location":"us-east-1","api_key":"本人密钥","models":["实际型号"]}`。IAM 模式将 api_key 替换为 aws_access_key_id 和 aws_secret_access_key，临时凭证另填 aws_session_token。禁止覆盖地址。
- Gemini 下导入 Google 服务账号 JSON，保留 type、project_id、client_email、private_key，增加 location 和 models。仅接受 PKCS8 RSA 私钥，忽略自定义令牌地址。
- Grok、Antigravity 的浏览器入口需填本人获准的 OAuth 客户端 ID，按注册要求提供密钥。回调为本机服务的 `/auth/callback`。Antigravity 另需项目 ID。未内置第三方应用密钥。

## 多媒体与扩展接口

均需调用密钥，受账号和模型白名单约束。付费提交不自动换号重试。普通媒体 JSON 示例为 `{"model":"doubao/实际型号","prompt":"雨后的小路"}`。

| 接口 | 用法 |
| --- | --- |
| `POST /v1/images/generations`、`POST /v1/images/edits` | 支持编辑的渠道有 OpenAI、Codex、Grok、通用兼容服务。OpenAI 和 Codex 使用 `images:[{"image_url":"https://…"}]`。Grok 使用 `image:{"url":"https://…","type":"image_url"}`。OpenAI 支持 multipart 上传图片并转为数据 URL |
| `POST /v1/images/generations/async`、`POST /v1/images/edits/async` | 返回本地任务 id。GET 或 DELETE `/v1/images/tasks/{id}` 取回或删除。仅原调用密钥可访问。删除会停止本地等待，无法保证撤销上游消费 |
| `POST /v1/images/batches` | `{"requests":[{"model":"openai/实际型号","prompt":"风景"}]}`。每批 1 至 4 项，返回 ids。全局最多保留 8 项，每项超时 5 分钟，完成后保留 10 分钟。任务只保存在进程内，重启清空 |
| `POST /v1/videos`、`POST /v1/videos/generations` | 生成后凭返回的本地 id 查询 `GET /v1/videos/{id}`。关联原密钥、账号、凭证版本和型号，映射有效期 24 小时 |
| `POST /v1/videos/edits`、`POST /v1/videos/extensions` | Grok 或实现同协议的兼容服务，提供 prompt 和 `video:{"url":"https://…"}` |
| `POST /api/v3/contents/generations/tasks` | 方舟支持 prompt 或原生 content 数组。GET 或 DELETE 同路径加 `/{id}` 查询或取消，使用网关返回的 id。禁用 callback_url |
| `POST /v1/tts`、`POST /v1/stt` | xAI 语音合成返回音频，转录使用 multipart 的 file。OpenAI 兼容路径为 `/v1/audio/speech` 与 `/v1/audio/transcriptions`。建议指定渠道和实际型号 |
| `POST /v1/web_search`、`POST /v1/x_search` | Grok 的 model 和 query 转为带相应搜索工具的 Responses 请求，返回上游 JSON |
| `POST /v1/embeddings` | model 和 input 经选定渠道提交，须具备兼容的嵌入接口。已逐一模拟 OpenAI、通用兼容、硅基流动、OpenRouter、Ollama 本地及云端、GLM、百炼、方舟、Mistral |
| `POST /v1/systemone` | TypeSafe 的 model、state、questions，返回 model、answers 和 usage |

### 验证结果

[逐渠道测试表](POOL-TESTS.csv)列出每个渠道的凭证、目录与额度状态、模拟调用和实号验证范围。2026-12-13 全量运行通过 690 项 Go 顶层测试，包含两项可选 Muse 测试。静态检查、模块校验、前端构建、控制台 105 项检查、SDK 回归及 Git 空白检查通过。

- 全量运行本项目 Go 测试，覆盖 54 个渠道的 69 个凭证与地区预览组合。新增测试位于 [调度](../internal/pool/adaptive_test.go)、[管理和媒体接口](../internal/api/addon_test.go)、[云服务与订阅](../internal/provider/native/extension_test.go)、[OAuth 与额度](../internal/provider/compatible/extension_test.go)。
- [SDK 回归](../scripts/provider-sdk-smoke.mjs)通过本地模拟上游覆盖 53 个渠道，分别测试目录、普通和流式聊天、Responses、Messages、限额以及 106 次账号验证。WorkBuddy 使用项目内专用测试，未计入这 53 个渠道。
- [控制台回归](../scripts/personal-smoke.mjs)在隔离数据目录和独立浏览器中运行。没有使用用户现有密钥或真实登录态。除 Muse 官方安装包下载外，以上结果不能证明厂商实号授权、计费、实时额度或生成质量。
