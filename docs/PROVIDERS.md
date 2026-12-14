# 账号池渠道核验表

[逐渠道十项核验与实测](CHANNEL-COVERAGE.md) · [下载 CSV](CHANNEL-COVERAGE.csv)

2026-12-13 核验。个人版共 54 个渠道，包含国内和国际渠道、两个本地服务以及一个自定义入口。47 个渠道支持 API 密钥类凭证，14 个支持浏览器授权，其中 Claude、Gemini、Grok、Antigravity、OpenRouter、Muse Code 和 Muse App 同时支持两种方式。

## 添加账号

1. 在对应平台开通推理服务，确认组织、业务空间、地区和套餐。使用下面的厂商链接找到对应工作台。API 账号从密钥管理页新建最小权限的推理密钥，订阅账号优先使用本人浏览器授权。
2. 在账号池选择“API 密钥直连”或“高级建号 / 导入 JSON”。输入基础地址和密钥，或选择本人导出的 JSON 文件。先核对地址和凭证来源，避免把密钥发往错误的网关。地区预设变更会清空密钥。
3. “检查凭证格式”仅在本机网关解析。“检查并读取目录”会携带密钥访问表单所示地址。可以点选上游目录中的聊天型号，或手填控制台允许调用的完整 ID。手填多个时用逗号分开。
4. 创建账号后在详情页查询额度和目录。需要确认推理权限时，固定账号和型号做短消息测试，该操作可能扣费。目录公开、账户有余额、型号有调用权限是三项独立结果。

表中 **公开** 后的数字是无密钥请求返回并经过本项目解析、去重与过滤的候选型号数。**401 / 403** 为本次无密钥目录请求的 HTTP 状态，只能确认访问受限。**手填** 表示本项目要求明确填写实际型号，未验证该上游是否另有目录服务。**本地目录** 需要部署者启动自己的服务。**订阅目录** 使用既有适配器，由账号授权和上游版本决定。没有用真实账号登录、推理、查询余额或领取奖励。

## 已有渠道与新增站点

| 平台与渠道 ID | 获取及接入 | 目录与数据 |
| --- | --- | --- |
| [WorkBuddy](https://www.codebuddy.cn/) `workbuddy` | 国内或国际浏览器授权，导入需 access_token、uid 和对应域名 | 订阅目录、额度、每日签到 |
| [Qoder](https://docs.qoder.com/cli/quickstart) `qoder` | 国内或国际浏览器授权，亦可用工作台个人令牌 personal_token 和 region 或完整账号导出 | 换取登录态后查询订阅目录，活动领取 |
| [Trae 国内](https://www.trae.cn/) `trae` | 浏览器授权，完整导入保留 uid、令牌和原设备字段 | 订阅目录、每日积分 |
| [Trae 国际](https://www.trae.ai/) `trae-intl` | 国际站浏览器授权，需本人有效远程会话权限 | 订阅目录，仅文本回复 |
| [华为码道](https://codearts.huaweicloud.com/) `codearts` | 浏览器授权，或[导入本人 AK/SK](HUAWEI.md) | 订阅目录，完整授权支持积分、签到 |
| [华为果办](https://www.huaweicloud.com/product/officeace.html) `officeace` | 浏览器授权，或应用 Key、Secret 和平台下发的模型地址 | 订阅目录，积分和签到须另有完整临时凭证 |
| [OpenAI](https://platform.openai.com/api-keys) `openai` | 项目 API Key，原生 Responses 协议 | 401 |
| [Codex](https://developers.openai.com/codex/auth/) `codex` | 浏览器授权或本人 auth.json，需账号 ID | 查询 Codex 可见目录、套餐百分比、重置时间和可选积分。失败保留手填型号 |
| [Anthropic](https://console.anthropic.com/settings/keys) `claude` | API 密钥、浏览器授权、Claude Code 导出、Bedrock API Key 或 IAM | API 401，分页目录，按返回展示上下文和输出限制 |
| [Google AI Studio](https://aistudio.google.com/apikey) `gemini` | API 密钥、Code Assist 或 Vertex 服务账号 | API 403，分页筛选 generateContent，Code Assist 按上游分型号额度发现模型，可手填 |
| [DeepSeek](https://api-docs.deepseek.com/api/get-user-balance) `deepseek` | 开放平台密钥，默认地址 https://api.deepseek.com | 401，账户余额 |
| [xAI](https://docs.x.ai/developers/rest-api-reference/inference/models) `grok` | 控制台 API Key 或自有客户端 OAuth（实验） | 两站 401 |
| [百炼](https://help.aliyun.com/zh/model-studio/compatibility-of-openai-with-dashscope) `qwen` | 北京、新加坡、东京或美国业务空间密钥，选择专属域名时填实际空间 ID | 同站点分页查询，北京和美国公共域名 401 |
| [GLM](https://docs.bigmodel.cn/cn/api/introduction) `glm` | 国内智谱或海外 Z.AI，普通 API 与 Coding 套餐分别选址 | 手填 |
| [Kimi](https://platform.kimi.com/docs/api/balance) `kimi` | 国内 moonshot.cn 或[国际 moonshot.ai](https://platform.kimi.ai/docs/api/balance) 开放平台密钥 | 两站 401，账户余额 |
| [豆包](https://www.volcengine.com/docs/82379/1298454) `doubao` | 火山方舟 API Key | 手填实际型号或推理接入点 ep-ID，支持 Seedream 图片和 Seedance 任务 |
| [混元](https://cloud.tencent.com/document/product/1823/130078) `hunyuan` | 腾讯 TokenHub API Key，广州或新加坡 | 两站 401 |
| [MiMo](https://mimo.mi.com/docs/en-US/quick-start/summary/first-api-call) `mimo` | 按量或 Token Plan 国内、新加坡、阿姆斯特丹，使用 api-key 请求头 | 手填 |
| [兼容服务](https://github.com/openai/openai-python) `openai-compatible` | 用户自管 Chat Completions 基础地址和 Key | 尝试同地址 /models，失败可手填 |

## 新增的 26 个渠道

均采用 Chat Completions 和 Bearer 凭证，基础地址保留接口前缀。两行地址依次为国内和国际。表中“公开”及状态码仅指目录接口，模型能力须以上游实际响应为准。

| 平台与渠道 ID | 基础地址 | 获取及接入 | 目录与数据 |
| --- | --- | --- | --- |
| [硅基流动 SiliconFlow](https://docs.siliconflow.com/cn/api-reference/userinfo/get-user-info) `siliconflow` | `https://api.siliconflow.cn/v1`<br>`https://api.siliconflow.com/v1` | 国内与国际密钥分开，查询文本聊天模型和账户总余额。 | 401，账户余额 |
| [MiniMax 海螺开放平台](https://platform.minimax.cn/docs/api-reference/text-openai-api) `minimax` | `https://api.minimax.cn/v1`<br>`https://api.minimax.io/v1` | 使用开放平台 API Key 和文本模型 ID，选择与密钥一致的站点。 | 手填 |
| [阶跃星辰 StepFun](https://platform.stepfun.com/docs/zh/overview/concept) `stepfun` | `https://api.stepfun.com/v1`<br>`https://api.stepfun.ai/v1` | 使用开放平台 API Key。Step Plan 套餐另有专用地址。 | 401 |
| [魔搭 ModelScope](https://modelscope.cn/docs/model-service/API-Inference/intro) `modelscope` | `https://api-inference.modelscope.cn/v1` | 使用有推理权限的访问令牌，模型 ID 保留组织名前缀。 | 公开 42 |
| [美团 LongCat](https://longcat.chat/platform/docs/) `longcat` | `https://api.longcat.chat/openai` | 使用 LongCat 开放平台密钥，保留 /openai 地址前缀。 | 手填 |
| [蚂蚁百灵 Ling](https://developer.ant-ling.com/zh-CN/docs) `bailing` | `https://api.ant-ling.com/v1` | 控制台 API Key | 手填 |
| [OpenRouter](https://openrouter.ai/docs/api/api-reference/api-keys/get-current-api-key) `openrouter` | `https://openrouter.ai/api/v1` | 保留组织名/模型名。可查询当前密钥的限额和用量，无需管理密钥。 | 公开 466，Key 限额和可取得的账户余额 |
| [GroqCloud](https://console.groq.com/docs/openai) `groq` | `https://api.groq.com/openai/v1` | 控制台 API Key | 401 |
| [Mistral AI](https://docs.mistral.ai/getting-started/models/) `mistral` | `https://api.mistral.ai/v1` | 控制台 API Key | 401 |
| [Cerebras Inference](https://inference-docs.cerebras.ai/resources/openai) `cerebras` | `https://api.cerebras.ai/v1` | 控制台 API Key | 403 |
| [Together AI](https://docs.together.ai/docs/inference/openai-compatibility) `together` | `https://api.together.ai/v1` | 控制台 API Key | 401，数组格式 |
| [Fireworks AI](https://docs.fireworks.ai/tools-sdks/openai-compatibility) `fireworks` | `https://api.fireworks.ai/inference/v1` | 填写完整部署或模型路径，保留 accounts/.../models/... 前缀。 | 手填 |
| [DeepInfra](https://deepinfra.com/docs/openai) `deepinfra` | `https://api.deepinfra.com/v1/openai` | 控制台 API Key | 公开 90 |
| [NVIDIA NIM](https://docs.api.nvidia.com/nim/) `nvidia` | `https://integrate.api.nvidia.com/v1` | 控制台 API Key | 公开 25 |
| [Hugging Face Inference Providers](https://huggingface.co/docs/inference-providers) `huggingface` | `https://router.huggingface.co/v1` | 使用有 Inference Providers 调用权限的访问令牌，保留组织名和可选路由后缀。 | 公开 104 |
| [Perplexity Sonar](https://docs.perplexity.ai/) `perplexity` | `https://api.perplexity.ai` | 填写 Sonar 聊天型号，仅使用 Chat Completions。 | 手填 |
| [SambaNova Cloud](https://docs.sambanova.ai/cloud/docs/get-started/supported-models) `sambanova` | `https://api.sambanova.ai/v1` | 控制台 API Key | 公开 4 |
| [Nebius Token Factory](https://docs.tokenfactory.nebius.com/) `nebius` | `https://api.tokenfactory.nebius.com/v1` | 控制台 API Key | 401 |
| [Novita AI](https://novita.ai/docs/guides/introduction) `novita` | `https://api.novita.ai/openai` | 控制台 API Key | 公开 45 |
| [Scaleway](https://www.scaleway.com/en/docs/generative-apis/) `scaleway` | `https://api.scaleway.ai/v1` | 控制台 API Key | 手填 |
| [FriendliAI Serverless](https://friendli.ai/docs/guides/serverless_endpoints/introduction) `friendli` | `https://api.friendli.ai/serverless/v1` | 控制台 API Key | 公开 5 |
| [Upstage Solar](https://developers.upstage.ai/docs/apis/chat) `upstage` | `https://api.upstage.ai/v1/solar` | 控制台 API Key | 手填 |
| [Chutes](https://chutes.ai/) `chutes` | `https://llm.chutes.ai/v1` | 控制台 API Key | 公开 23 |
| [Ollama Cloud](https://docs.ollama.com/cloud) `ollama-cloud` | `https://ollama.com/v1` | 使用 Ollama 云端密钥和已开放的云端模型名。 | 公开 27 |
| [Ollama 本地](https://docs.ollama.com/api/openai-compatibility) `ollama` | `http://127.0.0.1:11434/v1` | 本机免鉴权实例的密钥栏可填 ollama。Docker Desktop 内请改用 http://host.docker.internal:11434/v1，请勿填写其他平台密钥。 | 本地目录 |
| [LM Studio 本地](https://lmstudio.ai/docs/developer/openai-compat) `lmstudio` | `http://127.0.0.1:1234/v1` | 先开启本地服务器。未启用认证时密钥栏可填 lm-studio。Docker Desktop 内请改用 http://host.docker.internal:1234/v1。 | 本地目录 |

## 对照 Sub2API 补充的接入方式

对照 [Sub2API v0.2.29 的平台清单](https://github.com/Wei-Shaw/sub2api/blob/v0.2.29/backend/internal/domain/platforms.go) 和[测试服务](https://github.com/Wei-Shaw/sub2api/blob/v0.2.29/backend/internal/service/account_test_service.go)核对 14 个平台。已有 Anthropic、OpenAI、Gemini、Grok、Kimi、智谱、DeepSeek、MiniMax 和 Ollama Cloud。以下 5 个平台增加 6 个入口。平台有对应入口只说明具备下表列出的接入方式。Grok 可以在网关预设自有 xAI 客户端。Gemini 与 Antigravity 支持[Google 授权和项目发现](GOOGLE-LOGIN.md)。

| 平台与渠道 ID | 基础地址及密钥 | 模型与测试范围 |
| --- | --- | --- |
| [OpenCode Zen](https://opencode.ai/docs/zen/) `opencode-zen` | `https://opencode.ai/inference/v1`，Zen 密钥 | 公开 84。校验 Chat、Responses、Messages 和 Gemini 的分流与流式响应 |
| [OpenCode Go](https://opencode.ai/docs/go/) `opencode-go` | `https://opencode.ai/inference/go/v1`，Go 套餐密钥 | 公开 31。四种分流及滚动、每周、每月额度 |
| [Command Code](https://commandcode.ai/docs/provider) `command-code` | `https://api.commandcode.ai/provider/v1`，Provider API Key | 公开 116。Claude 走 Messages，GPT 按入口选择 Chat 或 Responses。按个人或组织读取积分和限额 |
| [Cline](https://docs.cline.bot/api/overview) `cline` | `https://api.cline.bot/api/v1`，Cline API Key | 公开 357。保留厂商前缀。分别读取积分和 ClinePass 周期用量 |
| [TypeSafe / Jev](https://api.typesafe.ai/openapi.json) `typesafe` | `https://api.typesafe.ai/v1`，TypeSafe API Key | 无密钥查询目录返回 403。单条用户消息包含结构化评估参数，响应为答案 JSON。流式一次性返回结果 |
| [Antigravity 网关](https://github.com/Wei-Shaw/sub2api/tree/v0.2.29#antigravity-support) `antigravity` | 自有 Sub2API 服务地址加 `/antigravity`，使用该服务的网关密钥 | 手填 `claude-*` 或 `gemini-*` 具体型号。分别测试 `/v1/messages` 和 `/v1beta/models`。另可通过 Google 登录尝试直连、项目发现和型号额度查询 |

OpenCode 只展示公开目录中与本地分流规则匹配的文本模型。以账户填写的地址为准，目录中的第三方地址不会接收密钥。型号或协议变更后可能需要更新分流规则。

TypeSafe 接收的用户消息文本示例为 `{"state":"OK","questions":{"check":{"type":"noul","instructions":"Is the text OK?"}}}`。由网关补入所选模型后请求 `/v1/systemone`。只支持结构化评估，不接受多轮对话、工具和输出长度参数。

## Muse 客户端及官方接口

| 渠道 | 地址 | 接入和返回 |
| --- | --- | --- |
| [Muse Code](https://github.com/Wraient/muse-cc) `muse-code` | 内置官方登录 | 直接登录，兼容已有 muse-cc 客户端密钥。订阅目录、聊天、Responses、响应头限额及可选的设备授权用量快照 |
| [Muse App](https://github.com/www222fff/muse2api) `muse-app` | 内置浏览器 | 直接登录，提供聊天、图片、视频、空闲会话保活及页面可见用量。兼容已有 muse2api 密钥，外部模式查询额度另需桥接账号 ID 与查询权限 |
| [Meta Model API](https://dev.meta.ai/docs/overview) `muse` | `https://api.meta.ai/v1` | 官方 MODEL_API_KEY。无密钥目录返回 401，支持聊天、图片和响应头限额 |

详见 [Muse 接入、测试和限制](MUSE.md)。图片输入能力与生成能力分别判断。媒体生成只在明确请求后执行。

## 验证与历史

账号详情页可以手动测试单个型号，也可以勾选“流式验证”检查流是否能正常结束。批量测试每个账号只选一个型号，成功只证明该型号有过成功回复。空文本、仅结束标记、内容拦截、流内报错和提前断流都不会增加验证记录中的成功数。正常对话的有效工具调用也可以证明对应型号曾经成功返回，短消息测试要求有效文本或结构化答案。

每个账号可以开启一个定时计划，默认关闭。指定具体型号和 15 至 10080 分钟间隔。每分钟检查到期计划，停用、认证异常、冷却或额度过期时跳过，不补发积压次数。手动测试可检查停用账号，不改变手动启停。验证可能消耗上游额度，建议先单号测试。只保留最近 50 条手动、定时和媒体结果，普通对话仍在请求日志查看。更换密钥或重新授权会取消计划并标记旧记录，自动续期不会取消计划。

## 额度与模型数据

[本次改动与分项核验](POOL-UPGRADE.md)说明了云服务导入、额度预留和媒体任务的边界。详见[逐渠道测试表](POOL-TESTS.csv)。

54 个渠道统一返回本地已知模型、查询状态及最近的上游限额信息。可查询余额、积分、套餐窗口或授权时用量快照的 22 个渠道为 Gemini Code Assist、Muse Code、 Novita、已显式配置的兼容网关、 Codex、Claude、Antigravity、Grok、Ollama Cloud、 WorkBuddy、CodeArts、OfficeAce、DeepSeek、Kimi、硅基流动、OpenRouter、智谱、MiniMax、OpenCode Go、Cline、Command Code 和 Muse App，需满足对应凭证及站点条件。其他渠道目前只解析上游实际提供的限额响应头，并展示网关本地用量。限额缺失时保留未知，模型目录缺失时保留已知型号。

[Meta](https://dev.meta.ai/docs/pricing-rate-limits)、[Groq](https://console.groq.com/docs/rate-limits) 和 [Anthropic](https://platform.claude.com/docs/en/api/rate-limits) 等接口会按请求和套餐返回不同窗口。本项目按账号及型号保留最近 8 组响应头快照，不持久化。未给出重置时间的窗口在 5 分钟后失效，重启和更换凭证都会清除。

- 套餐接口按[各平台用量定义](https://github.com/Wei-Shaw/sub2api/blob/v0.2.29/backend/internal/service/cn_provider_quota_service.go)、[Cline](https://github.com/Wei-Shaw/sub2api/blob/v0.2.29/backend/internal/service/cline_usage.go) 和 [Command Code](https://github.com/Wei-Shaw/sub2api/blob/v0.2.29/backend/internal/service/command_code_usage.go) 编写同源请求和解析测试。Kimi Coding 使用 `https://api.kimi.com/coding/v1`，智谱使用国内或海外 Coding 地址，MiniMax 套餐使用 `https://api.minimaxi.com/v1` 或 `https://api.minimax.io/v1`。可用窗口取决于套餐和响应字段，未查询真实余额。

- [DeepSeek](https://api-docs.deepseek.com/api/get-user-balance/) 查询 `/user/balance`，分币种读取总余额、赠送和充值。Kimi 查询 `/users/me/balance`，读取可用、现金和代金券余额。仅按官方站点判断单位。
- [硅基流动](https://docs.siliconflow.com/cn/api-reference/userinfo/get-user-info) 查询 `/user/info` 的 totalBalance，忽略个人资料。[OpenRouter](https://openrouter.ai/docs/api/api-reference/api-keys/get-current-api-key) 查询 `/key` 的限额、剩余、用量和日月统计，未设限额时仅显示已用金额。无需管理密钥。
- 成功额度缓存 60 秒，失败缓存 15 秒。查询不到余额时保留未知，平台没有支持的额度接口时只统计网关本地请求。币种和积分分别显示。
- [OpenRouter](https://openrouter.ai/api/v1/models?output_modalities=text)、[Hugging Face](https://router.huggingface.co/v1/models)、[Chutes](https://llm.chutes.ai/v1/models)、[DeepInfra](https://api.deepinfra.com/v1/openai/models)、[Novita](https://api.novita.ai/openai/models)、[NVIDIA](https://integrate.api.nvidia.com/v1/models)、[Ollama Cloud](https://ollama.com/v1/models)、[SambaNova](https://api.sambanova.ai/v1/models) 的公开目录共解析到 784 条候选记录，跨平台可重复。Hugging Face 同一模型有多个在线后端时取共同能力和较低上限。缺失字段留空。只提供 ID 的目录可能仍包含非聊天任务，建议手选。
- 模型 ID 含厂商名时保留前缀，例如聚合渠道原始 ID 为 `openai/example`，客户端可使用 `openrouter/openai/example`。账号池将完整的 `openai/example` 发给上游。

## 开源实现交叉验证

在隔离数据库中验证了 54 个渠道的普通回复和流式回复。所有推理请求使用合成凭证和本地模拟上游。以下各层有重叠，不能相加为更多渠道。

| 验证层 | 实测范围 | 仍需真实账号确认 |
| --- | --- | --- |
| [OpenAI Node SDK](https://github.com/openai/openai-node) 7.74.0 | 47 个 API 渠道及 Codex、码道、果办、Qoder、Trae 国内与国际共 53 个渠道。逐个验证预检、创建、列出模型、指定渠道的普通及流式 Chat、Responses、Messages 和账号池普通、流式验证共 106 次。Messages 和账号测试使用 HTTP 请求 | 厂商实际接受的型号、鉴权和套餐权限 |
| WorkBuddy | 国内、海外均单独替换测试进程内的 HTTP 传输层。校验站点选择、请求头、普通与流式内容、用量和结束标记 | 浏览器实际登录和续期 |
| [Vercel AI SDK 固定版本](https://github.com/vercel/ai/tree/2c6308e770ace7cbce9d83e953e123571b5119ba/packages) | 11 个渠道，43 项上游响应样本回放。覆盖 OpenAI、Claude、Gemini、DeepSeek、百炼、Kimi、Groq、Cerebras、Mistral、Grok 和通用兼容入口 | 上游当前版本、账号实际权限和调用费用 |
| 公开目录 | 12 个目录通过无密钥 GET 联网读取，共 1372 条候选记录，跨平台可重复 | 指定账号推理是否可用 |

首轮回放有 5 项字段校验失败。依据 [Mistral 的块处理](https://github.com/vercel/ai/blob/2c6308e770ace7cbce9d83e953e123571b5119ba/packages/mistral/src/mistral-chat-language-model.ts) 和 [LiteLLM 的 Groq 转换](https://github.com/BerriAI/litellm/blob/ed0f2fefce9a948341d1ddd634dfdc6378e0c19f/litellm/llms/groq/chat/transformation.py)，补充正文和推理解析。修复后 43 项均通过。另按 [LiteLLM 的渠道配置](https://github.com/BerriAI/litellm/blob/ed0f2fefce9a948341d1ddd634dfdc6378e0c19f/litellm/llms/openai_like/providers.json) 为 MiMo 和 Chutes 转换输出上限参数，参考[流式用量测试](https://github.com/BerriAI/litellm/blob/ed0f2fefce9a948341d1ddd634dfdc6378e0c19f/tests/integration/streaming/test_openai_like_stream_usage_wire.py) 检查在结束原因之后单独发送的用量帧。

### 复测

以下第一条命令从 GitHub 固定提交读取公开 JSON 和流式样本，不执行下载的代码。独立客户端测试需要 Node.js 和可用的 `openai@7.74.0`，也可在脚本末尾追加该包的 `index.mjs` 文件路径。临时服务只监听本机回环地址，使用一次性数据库和测试密钥。

```sh
go test -mod=readonly -tags sdkfixtures -count=1 -parallel=5 ./internal/api -run '^TestSDKFixtures$'
go build -mod=readonly -o relaypool-sdk-test.exe ./cmd/server
node scripts/provider-sdk-smoke.mjs ./relaypool-sdk-test.exe
go test -mod=readonly -count=1 ./internal/provider/workbuddy -run TestWorkBuddyChatRoundTripByRegion
```

## 测试和来源

- 本地 54 个渠道按 67 组地区与凭证类型执行预检、拒绝空凭证和建号测试。41 个兼容渠道使用模拟上游验证请求鉴权、流式与非流式聊天、工具及用量。订阅协议测试依赖本地测试数据，线上兼容性待本人账号确认。
- 默认测试 `go test -count=1 ./...`。单独运行 `go test -tags publiccatalog -count=1 -v ./internal/provider/compatible -run TestPublicCatalogs` 可重新读取上述 12 份公开目录。该测试只发无密钥的目录请求。上游可能变更内容或收紧访问权限。
- 地址和平台元数据参考 [models.dev](https://github.com/anomalyco/models.dev) 的[公开清单](https://models.dev/api.json)，保留 [MIT 许可](../licenses/protocols/LICENSE-models-dev.txt)。对照 [Vercel AI SDK](https://github.com/vercel/ai/tree/main/packages)、[Together Python SDK](https://github.com/togethercomputer/together-python/blob/main/src/together/resources/models.py)、[OpenAI Python SDK](https://github.com/openai/openai-python/blob/main/src/openai/resources/models.py)、[Anthropic Python SDK](https://github.com/anthropics/anthropic-sdk-python/blob/main/src/anthropic/resources/models.py) 及 [Google Gen AI](https://github.com/googleapis/go-genai) 的协议约定。配置随项目发行，启动时不从第三方下载代码或加载远端配置。
- 订阅实现的来源与边界见[Qoder 和 Trae 说明](../internal/provider/subscriptions/NOTICE.md)及[华为适配说明](../internal/provider/huawei/NOTICE.md)。
