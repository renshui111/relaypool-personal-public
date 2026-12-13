# Sub2API 与 RelayPool 个人版功能对照

2026-12-13 · 对照 [Wei-Shaw/sub2api 主分支快照](https://github.com/Wei-Shaw/sub2api/tree/b0d97176144fddc6e860a011bb43e10397650165) 与本地 personal 工作区。上游 [VERSION](https://github.com/Wei-Shaw/sub2api/blob/b0d97176144fddc6e860a011bb43e10397650165/backend/cmd/server/VERSION) 为 0.2.29，主分支提交与 [v0.2.29 发布标签](https://github.com/Wei-Shaw/sub2api/releases/tag/v0.2.29) 不同。本文链接固定在主分支快照。

**先把账号能用什么、还能用多少、什么时候恢复说清楚。** 个人版已覆盖上游登记的 14 个平台的至少一种入口。差距集中在同一平台的不同授权方式、不同型号所用协议，以及额度和调度的联动。最值得先投入的是 Codex 目录、账号能力测试、额度窗口和异常恢复。若优先做视频，可单独推进 Seedance。

[全部路由索引](SUB2API-ROUTES.csv) 可按模块、注册函数、HTTP 方法或路径筛选，每行链接到对应源码。正文按实际用途合并重复接口。

下表记录改动前的对照结果。最新实现和剩余缺口见[账号池升级记录](POOL-UPGRADE.md)。

## 1. 核验范围

| 范围 | 结论 |
| --- | --- |
| 文件清点 | 快照共 4,992 个普通文件。后端 3,857，前端 989，部署 33，文档 19，规格 24，资源 39，GitHub 配置 12，技能 4，工具 1，仓库根文件 14 |
| 与上次核对的 v0.2.29 比较 | 对比平台清单、后端路由目录中 9 个非测试文件、前端路由表、Command Code 和 OpenCode 协议文件，13 个文件的 SHA-256 均相同。两处协议差异属于个人版与上游之间的差异，未发现上游在这批文件中新加平台 |
| [网关与后台](https://github.com/Wei-Shaw/sub2api/blob/b0d97176144fddc6e860a011bb43e10397650165/backend/internal/server/router.go) | 静态提取 744 条后端注册记录。安装模式和正常模式都注册了 `GET /setup/status`，按方法和路径去重后为 743 组。包括别名、可选功能、安装、支付和管理接口，不能当作 743 个独立功能 |
| [前端](https://github.com/Wei-Shaw/sub2api/blob/b0d97176144fddc6e860a011bb43e10397650165/frontend/src/router/index.ts) | 66 条顶层路由声明，含重定向及兜底页面。检查了用户端、管理员端、账号表单、监控和设置等模块 |
| 测试与数据 | 1,974 个 Go 测试文件、396 个前端 spec/test 文件、306 个 SQL 迁移文件。均为文件计数，未运行上游测试或发起真实平台调用 |
| 方法 | 扫描全仓文件目录、路由、模块和测试分布，重点查阅处理函数、服务、账号类型、配置、页面和文档。未逐行审计每份实现。源码存在只代表实现或入口存在，真实权限、地区、客户端版本及生成质量仍需实测 |
| 本地基线 | [已接渠道](PROVIDERS.md)、[接口路由](../internal/api/server.go)、[统一型号](MODEL-UNIFICATION.md)、[调度](../internal/pool/pool.go)、[账号验证](../internal/api/verification.go)、[媒体](MUSE.md)。个人版保持本机、单用户、SQLite，服务端功能单列 |

## 2. 平台逐项对照

[平台清单](https://github.com/Wei-Shaw/sub2api/blob/b0d97176144fddc6e860a011bb43e10397650165/backend/internal/domain/platforms.go) 与 [账号类型](https://github.com/Wei-Shaw/sub2api/blob/b0d97176144fddc6e860a011bb43e10397650165/backend/internal/domain/constants.go) 是两套维度。上游单列的 14 个平台之外还有 Bedrock、Vertex AI 和特定端点能力。下表的“已有”表示存在接入路径，不承诺本人账号已通过验证。

| 上游平台 | 个人版现状 | 值得补的能力与证据 |
| --- | --- | --- |
| Anthropic | Claude API 和浏览器授权、续期，解析部分响应头 | [套餐窗口](https://github.com/Wei-Shaw/sub2api/blob/b0d97176144fddc6e860a011bb43e10397650165/backend/internal/service/account_usage_service.go) 细分 5 小时、7 天和部分型号，补主动刷新与重置时间。[Bedrock](https://github.com/Wei-Shaw/sub2api/blob/b0d97176144fddc6e860a011bb43e10397650165/backend/internal/service/bedrock_signer.go) 作为另一种授权来源 |
| OpenAI | 官方密钥、Codex 浏览器授权，订阅型号当前需填写 | [Codex 动态目录](https://github.com/Wei-Shaw/sub2api/blob/b0d97176144fddc6e860a011bb43e10397650165/backend/internal/service/openai_codex_models_service.go)、[可选目录来源](https://github.com/Wei-Shaw/sub2api/blob/b0d97176144fddc6e860a011bb43e10397650165/backend/internal/service/openai_codex_models_pinned.go)、[套餐窗口](https://github.com/Wei-Shaw/sub2api/blob/b0d97176144fddc6e860a011bb43e10397650165/backend/internal/service/openai_quota_service.go)、[订阅图片](https://github.com/Wei-Shaw/sub2api/blob/b0d97176144fddc6e860a011bb43e10397650165/backend/internal/service/codex_image_generation_bridge.go)。有效授权、读到目录、可生成分开记录 |
| Gemini | 官方 API 和 Code Assist，支持部分图片生成 | [Vertex 服务账号](https://github.com/Wei-Shaw/sub2api/blob/b0d97176144fddc6e860a011bb43e10397650165/backend/internal/service/vertex_service_account.go)、[显式缓存](https://github.com/Wei-Shaw/sub2api/blob/b0d97176144fddc6e860a011bb43e10397650165/backend/internal/service/gemini_cached_content.go) 和 [Pro、Flash、共享窗口](https://github.com/Wei-Shaw/sub2api/blob/b0d97176144fddc6e860a011bb43e10397650165/backend/internal/service/account_usage_service.go#L1103)。后者使用网关统计和配额策略，无法当作厂商实时余额 |
| Antigravity | 需外部已授权网关，手填模型 | [授权流程](https://github.com/Wei-Shaw/sub2api/blob/b0d97176144fddc6e860a011bb43e10397650165/backend/internal/service/antigravity_oauth_service.go)、[额度](https://github.com/Wei-Shaw/sub2api/blob/b0d97176144fddc6e860a011bb43e10397650165/backend/internal/service/antigravity_quota_fetcher.go)、[作用范围](https://github.com/Wei-Shaw/sub2api/blob/b0d97176144fddc6e860a011bb43e10397650165/backend/internal/service/antigravity_quota_scope.go)。直连前需确认有权使用的客户端及授权范围 |
| Grok | xAI API Key，图片、视频生成 | [授权](https://github.com/Wei-Shaw/sub2api/blob/b0d97176144fddc6e860a011bb43e10397650165/backend/internal/service/grok_oauth_service.go)、[账单与媒体资格](https://github.com/Wei-Shaw/sub2api/blob/b0d97176144fddc6e860a011bb43e10397650165/backend/internal/service/grok_quota_service.go)、[目录差异](https://github.com/Wei-Shaw/sub2api/blob/b0d97176144fddc6e860a011bb43e10397650165/backend/internal/service/grok_model_diagnostics.go)、[语音](https://github.com/Wei-Shaw/sub2api/blob/b0d97176144fddc6e860a011bb43e10397650165/backend/internal/handler/grok_audio.go)。读取账单和消耗调用额度的探测必须分开 |
| Kimi | 已有官方与 Coding 入口、窗口查询 | 增加[按窗口提前停调](https://github.com/Wei-Shaw/sub2api/blob/b0d97176144fddc6e860a011bb43e10397650165/backend/internal/service/account_scheduling_threshold_eval.go)，区分编码套餐与按量账户 |
| 智谱 GLM | 国内外 Coding 地址与套餐额度 | 借鉴[套餐解析](https://github.com/Wei-Shaw/sub2api/blob/b0d97176144fddc6e860a011bb43e10397650165/backend/internal/service/cn_provider_quota_service.go)，让多种时间窗口分别影响选号，缺值保留未知 |
| DeepSeek | 已有余额、赠送与充值拆分 | 对照[国产厂商测试](https://github.com/Wei-Shaw/sub2api/blob/b0d97176144fddc6e860a011bb43e10397650165/backend/internal/service/account_test_service_cn_adaptive.go)补协议和权限诊断，余额与限流分开显示 |
| MiniMax | 已有 API 及套餐窗口 | [多协议适配测试](https://github.com/Wei-Shaw/sub2api/blob/b0d97176144fddc6e860a011bb43e10397650165/backend/internal/service/account_test_service_cn_adaptive.go)，按站点与账号独立记录可用协议 |
| OpenCode | Zen 和 Go 已分开，按模型分流，支持 Go 用量 | [规则差异](https://github.com/Wei-Shaw/sub2api/blob/b0d97176144fddc6e860a011bb43e10397650165/backend/internal/service/opencode_go.go#L122)见下一节。[用量刷新](https://github.com/Wei-Shaw/sub2api/blob/b0d97176144fddc6e860a011bb43e10397650165/backend/internal/service/opencode_go_usage.go)可由实际请求触发，避免闲置时反复拉取 |
| TypeSafe / Jev | 已通过统一消息入口接入结构化评估 | [原生 systemone 入口](https://github.com/Wei-Shaw/sub2api/blob/b0d97176144fddc6e860a011bb43e10397650165/backend/internal/server/routes/gateway.go)可供已有客户端使用。继续保持单次评估语义 |
| Command Code | 积分、限额、Claude Messages、其他模型默认 Chat | [上游规则](https://github.com/Wei-Shaw/sub2api/blob/b0d97176144fddc6e860a011bb43e10397650165/backend/internal/service/command_code.go)为 GPT 同时声明 Responses 和 Chat，优先核验 |
| Cline | 已有积分和 ClinePass 窗口 | [按账户内钱包区分限流](https://github.com/Wei-Shaw/sub2api/blob/b0d97176144fddc6e860a011bb43e10397650165/backend/internal/service/cline.go)，减少一类额度耗尽导致其他可用模型也停用的情况 |
| Ollama Cloud | 已有云端 API Key 和目录，本地 Ollama 另列 | [网页用量窗口](https://github.com/Wei-Shaw/sub2api/blob/b0d97176144fddc6e860a011bb43e10397650165/backend/internal/service/ollama_cloud_usage.go)另需本人授权的网页会话。可借鉴延迟刷新、限频和身份变更校验，不假设 API Key 能读取网页余额 |

### 从平台名称看不出来的差异

- **Muse** 在该快照的 [OpenCode 规则](https://github.com/Wei-Shaw/sub2api/blob/b0d97176144fddc6e860a011bb43e10397650165/backend/internal/service/opencode_go.go#L122)里按 `muse-spark-*` 转到 Responses。未发现独立 Muse Code 或 Muse App 账号类型。我们已经有[两套内置登录](MUSE.md)，后续优先验证真实账号、持久化及用量准确度。
- **云服务** 上游把 AWS Bedrock 放在 Anthropic 账号下，把 Google 服务账号用在 Vertex AI。实现需覆盖区域、模型映射、临时凭据更新和流式错误归类，不能只加地址框。
- **视频** [火山方舟 Seedance](https://github.com/Wei-Shaw/sub2api/blob/b0d97176144fddc6e860a011bb43e10397650165/docs/seedance-api.md) 是按账号启用的原生任务接口。个人版有豆包文本渠道，当前[媒体能力表](../internal/provider/media.go)没有豆包视频。可复用现有任务归属校验，增加结构化输入、创建、查询与删除，把任务可见范围限定在原密钥和账号。
- **账号分身** 上游有[共享母账号凭据](https://github.com/Wei-Shaw/sub2api/blob/b0d97176144fddc6e860a011bb43e10397650165/backend/internal/service/credential_shadow.go)的逻辑。个人版更适合把一个账号的不同额度窗口分别展示，避免重复计算可用额度。

## 3. 两个应先复测的协议差异

本地依据为 [protocolFor](../internal/provider/compatible/protocols.go) 与 [目录过滤](../internal/provider/compatible/catalog.go)。分流表也影响目录展示，协议选错时可能表现为“目录缺模型”。两边实现不同尚不能认定哪一边失效。

| 场景 | 差异 | 如何确认 |
| --- | --- | --- |
| Command Code 的 GPT 模型 | 本地默认 Chat。上游对 Chat 和 Responses 同协议直通，其他入口首选 Responses | 对同一型号分别测两种协议的普通、流式、工具调用，区分无权限、端点不存在和参数不兼容。工具只校验参数，不执行 |
| OpenCode Go 的 MiniMax、Zen 的 Qwen | 本地 Go 对 MiniMax 只特判 `minimax-m3`，上游匹配整个系列。Zen 本地枚举部分 Qwen，上游按系列处理并为 `qwen3.8-max` 保留例外 | 对照厂商当前目录列出的端点，为新增型号、例外型号和带前缀型号建立回放样例。对比目录、实际转发、失败冷却是否使用同一原生名称 |

实际探测要有明确触发动作与预算。超时或已产生输出后不要自动重复提交。401、403、429 和临时网络故障不能当作协议不支持。

## 4. 账号池、调用与管理台

| 模块 | 已有基础 | 建议借鉴 |
| --- | --- | --- |
| [接入、批量操作与同步](https://github.com/Wei-Shaw/sub2api/blob/b0d97176144fddc6e860a011bb43e10397650165/backend/internal/server/routes/admin.go#L363) | 接入预览、单号导入、批量启停、解除冷却、删除、查额度 | 一次预览多条记录，按平台、站点及可靠的账号标识提示冲突。分行显示新增、更新、跳过、无效。支持批量刷新、更新型号、失败项重试。复制设置默认排除密钥 |
| [目录同步与模型广场](https://github.com/Wei-Shaw/sub2api/blob/b0d97176144fddc6e860a011bb43e10397650165/backend/internal/handler/model_plaza_handler.go) | 多渠道同名归并、目录、已验证型号、密钥白名单 | 对照上游新增和下架型号，展示原名、公开名、协议、上下文、工具、媒体、来源与核验时间。未确认下架时保留手填别名 |
| [连接与能力测试](https://github.com/Wei-Shaw/sub2api/blob/b0d97176144fddc6e860a011bb43e10397650165/backend/internal/service/openai_apikey_responses_probe.go) | 单型号普通或流式验证、定时任务、历史 | 将身份、目录、纯文本、流式、Responses、工具结构、图片输入、图片生成和视频分开。普通文本成功不能自动证明工具可用。结果按账号、凭证版本、模型、协议存储，过期回到待验证 |
| [计划与恢复](https://github.com/Wei-Shaw/sub2api/blob/b0d97176144fddc6e860a011bb43e10397650165/backend/internal/service/scheduled_test_service.go) | 每个账号一个具体模型计划，禁用媒体目标 | 多模型分时，避免同时触发。区分授权失效、临时限流、上游不可用、参数错误。冷却后只对受影响范围复查，保留管理员手停状态 |
| [用量与停调](https://github.com/Wei-Shaw/sub2api/blob/b0d97176144fddc6e860a011bb43e10397650165/backend/internal/service/account_scheduling_threshold_eval.go) | [响应头窗口](../internal/provider/limits.go)、部分渠道主动查询、共享组冷却、临期优先 | 按账号或平台设置预留比例，展示触发窗口和预计恢复时间。过期快照、重置时间未知、本地估算均不永久停号。重置权益单独展示，任何消耗需明确授权 |
| [模型与钱包隔离](https://github.com/Wei-Shaw/sub2api/blob/b0d97176144fddc6e860a011bb43e10397650165/backend/internal/service/model_rate_limit.go) | 模型级、账号级、共享组熔断 | 按真实上游模型和钱包识别范围。别名不能绕过同一模型冷却，图片额度不足时文本仍可选。上游 [0.2.29](https://github.com/Wei-Shaw/sub2api/releases/tag/v0.2.29) 专门修正了映射后冷却的问题 |
| [组合路由](https://github.com/Wei-Shaw/sub2api/blob/b0d97176144fddc6e860a011bb43e10397650165/docs/COMPOSITE_GROUPS.md) | 裸型号跨平台选号，固定渠道、地区和权限过滤 | 加可配置的公开别名及有序候选池。保存前预览实际协议、原生型号、可能命中的账号。不同模型间切换须显式配置，不能默默降级 |
| [路由诊断](https://github.com/Wei-Shaw/sub2api/blob/b0d97176144fddc6e860a011bb43e10397650165/backend/internal/service/model_availability_diagnosis_cache.go) | 账号状态与请求尝试日志 | 增加只读“为什么没号可用”。按筛选阶段显示无权、模型不匹配、冷却、并发已满、凭证失效等计数。限制在调用者可见范围，不发送推理请求 |
| [质量调度](https://github.com/Wei-Shaw/sub2api/blob/b0d97176144fddc6e860a011bb43e10397650165/backend/internal/service/openai_account_scheduler.go#L2959) | 轮询、加权轮询、优先填满、会话绑定和熔断 | 参考 OpenAI 调度器，结合近期失败率、首个有效输出等待时间、负载与排队。样本不足时回到现有策略，先记录模拟排名，确认改善后再改变选号 |
| [代理管理](https://github.com/Wei-Shaw/sub2api/blob/b0d97176144fddc6e860a011bb43e10397650165/backend/internal/service/proxy_fallback.go) | 公共上游代理配置 | 以账号为单位检查连接、延迟、有效期和故障归属。仅使用明确配置的备用出口。避免代理出错后将所有账号误报为失效 |
| [凭证生命周期](https://github.com/Wei-Shaw/sub2api/blob/b0d97176144fddc6e860a011bb43e10397650165/backend/internal/service/token_refresh_service.go) | 部分平台授权、加密保存、底层续期和重新授权 | 续期失败退避、同账号并发合并、旧凭证结果不能覆盖新授权。按账号列出可续期、需重新登录、凭证失效三类 |
| [密钥与分组](https://github.com/Wei-Shaw/sub2api/blob/b0d97176144fddc6e860a011bb43e10397650165/backend/internal/server/routes/custom_admin_keys.go) | 本机管理与调用权限、账号和模型白名单 | 细分只读诊断、账号维护、调用权限，增加轮换与到期。操作记录保存对象及结果，不保存明文令牌 |

## 5. 推理协议、图片、视频、音频

统一核对入口为 [上游 gateway.go](https://github.com/Wei-Shaw/sub2api/blob/b0d97176144fddc6e860a011bb43e10397650165/backend/internal/server/routes/gateway.go) 与 [个人版 server.go](../internal/api/server.go)。区分外部客户端可以直接调用的路径和网关内部已有的上游适配器。

| 功能 | 个人版对照与取舍 |
| --- | --- |
| Chat、Messages、Responses、流式转换 | 三个主入口已具备。上游另有 [Responses 到 Chat 回退](https://github.com/Wei-Shaw/sub2api/blob/b0d97176144fddc6e860a011bb43e10397650165/backend/internal/service/openai_gateway_responses_chat_fallback.go)、[Messages 到 Chat 回退](https://github.com/Wei-Shaw/sub2api/blob/b0d97176144fddc6e860a011bb43e10397650165/backend/internal/service/openai_gateway_messages_chat_fallback.go)、原生协议优先和上下文压缩探测。优先处理已明确不支持的端点，不能在已输出、已扣费或工具状态不明时重发 |
| 长会话与实时连接 | [Responses WebSocket](https://github.com/Wei-Shaw/sub2api/blob/b0d97176144fddc6e860a011bb43e10397650165/backend/internal/service/openai_ws_forwarder_v2.go)、[跨协议历史](https://github.com/Wei-Shaw/sub2api/blob/b0d97176144fddc6e860a011bb43e10397650165/backend/internal/service/openai_ws_http_bridge_history.go)、[实时通话](https://github.com/Wei-Shaw/sub2api/blob/b0d97176144fddc6e860a011bb43e10397650165/backend/internal/handler/openai_live.go)。适合有明确客户端需求后做，先解决断线、上下文隔离和取消 |
| 模型、计数及向量 | 上游有单型号查询、`/v1/messages/count_tokens`、`/v1/embeddings`、使用量入口及无前缀别名。个人版先加向量与计数，标明估算或厂商返回。向量模型独立展示，避免进入聊天调度 |
| Gemini 原生客户端 | 上游提供 `/v1beta/models/*` 与 `cachedContents` 的创建、查询、更新、删除。个人版能向 Gemini 发请求，尚无相同的对外路由。缓存资源需绑定创建账号、密钥和有效期 |
| 图片生成与编辑 | 本地有同步生成。[上游图片接口](https://github.com/Wei-Shaw/sub2api/blob/b0d97176144fddc6e860a011bb43e10397650165/backend/internal/handler/openai_images.go)提供编辑入口，[Codex 图片说明](https://github.com/Wei-Shaw/sub2api/blob/b0d97176144fddc6e860a011bb43e10397650165/docs/OPENAI_IMAGES_CODEX.md)讨论长请求与错误状态。优先加编辑、参考图及单独的图片权限检测 |
| [异步图片](https://github.com/Wei-Shaw/sub2api/blob/b0d97176144fddc6e860a011bb43e10397650165/docs/ASYNC_IMAGE_TASKS.md) | 上游默认关闭，依赖 Redis 和对象存储。个人版可用 SQLite 保存状态、私有文件目录保存结果。大图不塞进数据库或长时间留在内存 |
| [批量图片](https://github.com/Wei-Shaw/sub2api/blob/b0d97176144fddc6e860a011bb43e10397650165/docs/BATCH_IMAGE_MVP.md) | 上游有 Gemini API、Vertex 批处理、逐项状态、取消、下载、清理。文档明确有一条 Gemini 验证因预付款不足未完成。先做好单任务再加批量与费用预估 |
| [视频](https://github.com/Wei-Shaw/sub2api/blob/b0d97176144fddc6e860a011bb43e10397650165/backend/internal/service/grok_media.go) | 本地已有生成、状态及部分渠道下载。上游 Grok 还有编辑、续写，Ark 有独立任务协议。先补 Seedance，再做下载、过期和失败恢复的统一界面 |
| 语音与搜索 | 上游 Grok 提供 TTS、STT、自定义语音、实时音频、网页与 X 搜索。还有 [OpenAI 搜索](https://github.com/Wei-Shaw/sub2api/blob/b0d97176144fddc6e860a011bb43e10397650165/backend/internal/service/openai_alpha_search.go)和 [搜索转接](https://github.com/Wei-Shaw/sub2api/blob/b0d97176144fddc6e860a011bb43e10397650165/backend/internal/service/gateway_websearch_emulation.go)。先对有权限的账号验证，搜索请求需明确数据会发往何处 |
| 请求与流式稳定性 | 借鉴[请求字段冲突检查](https://github.com/Wei-Shaw/sub2api/blob/b0d97176144fddc6e860a011bb43e10397650165/backend/internal/server/middleware/request_field_conflict.go)、[请求体内存限制](https://github.com/Wei-Shaw/sub2api/blob/b0d97176144fddc6e860a011bb43e10397650165/backend/internal/server/middleware/request_body_memory.go)、[结构化余额错误识别](https://github.com/Wei-Shaw/sub2api/blob/b0d97176144fddc6e860a011bb43e10397650165/backend/internal/service/openai_images_balance.go)与[批量 JSON 编辑](https://github.com/Wei-Shaw/sub2api/blob/b0d97176144fddc6e860a011bb43e10397650165/docs/moego-json-batching.md)。先用回放与性能测试证明收益 |

## 6. 运维、安全、用户与工程配套

| 范围 | 上游实现 | 对个人版的判断 |
| --- | --- | --- |
| [渠道监控](https://github.com/Wei-Shaw/sub2api/blob/b0d97176144fddc6e860a011bb43e10397650165/backend/internal/service/channel_monitor_v2.go) | V1 主动检测、请求模板和历史，V2 从现有请求聚合成功率、首个输出、缓存与错误分布 | 本地已有总览、首字等待、P95、缓存和请求尝试。优先补按渠道、账号、型号对比，区分主动测试和真实请求，低样本显示数量 |
| [运维中心](https://github.com/Wei-Shaw/sub2api/blob/b0d97176144fddc6e860a011bb43e10397650165/backend/internal/server/routes/admin.go#L194) | 并发、账号可用率、实时流量、QPS、延迟直方图、入口拒绝、请求与上游错误、系统日志、告警规则、静默、邮件和定期报告 | 本机先做状态变化、失败原因排行、额度临界及凭证到期提醒。告警合并去重，不默认外发 |
| [诊断和错误映射](https://github.com/Wei-Shaw/sub2api/blob/b0d97176144fddc6e860a011bb43e10397650165/backend/internal/service/channel_monitor_v2_error_taxonomy.go) | 入口错误、权限、模型、额度、容量和上游故障归类，另有可配置错误透传规则 | 本地已有失败分类与冷却。可将请求尝试串成时间线，说明首次失败和最终结果。对客户端只返回脱敏后的原因 |
| [操作审计](https://github.com/Wei-Shaw/sub2api/blob/b0d97176144fddc6e860a011bb43e10397650165/backend/internal/server/middleware/audit_log.go)、[输入检查](https://github.com/Wei-Shaw/sub2api/blob/b0d97176144fddc6e860a011bb43e10397650165/backend/internal/securityaudit/prompt_guard.go) | 管理操作记录、风险控制、提示输入审核、事件清理、合规确认 | 优先记录账号修改、重新授权、批量操作和密钥变更。默认不保存问题原文、附件、密码、令牌，外部审核需显式开启 |
| [身份与访问](https://github.com/Wei-Shaw/sub2api/blob/b0d97176144fddc6e860a011bb43e10397650165/backend/internal/server/routes/auth.go) | 注册、验证邮件、密码找回、第三方登录、身份绑定、二次验证、通行密钥、管理操作二次确认 | 多用户登录留给服务版。个人版可复用敏感操作确认、权限分层和本地访问限制 |
| [用户中心](https://github.com/Wei-Shaw/sub2api/blob/b0d97176144fddc6e860a011bb43e10397650165/backend/internal/server/routes/user.go) | 个人资料、密钥、分组、用量、订阅、兑换、公告、渠道状态及通知 | 保留个人版已有工作台、福利、公告、本机聊天和任务功能。整合可用渠道、密钥权限及用量视图 |
| [管理员与商业功能](https://github.com/Wei-Shaw/sub2api/blob/b0d97176144fddc6e860a011bb43e10397650165/backend/internal/server/routes/payment.go) | 用户属性、分组、套餐、余额、平台配额、用户 RPM、费率与利润、订单、退款、优惠码、推荐返利、支付回调。支付实现含支付宝、微信、Stripe、Airwallex、易支付 | 个人版已主动移除多用户收费功能。仅建议引入可选成本估算，分开显示平台返回费用与本机估值 |
| [备份与恢复](https://github.com/Wei-Shaw/sub2api/blob/b0d97176144fddc6e860a011bb43e10397650165/backend/internal/service/backup_service.go) | 定时备份、归档保留、S3、下载、恢复、独立媒体存储，另有 [datamanagementd](https://github.com/Wei-Shaw/sub2api/blob/b0d97176144fddc6e860a011bb43e10397650165/deploy/DATAMANAGEMENTD_CN.md) | 个人版先做 SQLite 一致性备份、恢复预检、版本与校验信息。单独说明加密密钥和浏览器资料的恢复边界，不能把浏览器登录承诺为跨机可迁移 |
| [管理 MCP](https://github.com/Wei-Shaw/sub2api/blob/b0d97176144fddc6e860a011bb43e10397650165/docs/mcp.md) | Streamable HTTP、OAuth 授权、范围和撤销、个人及管理工具、调用审计 | 对个人版价值高。先提供只读的账号状态、可用模型、额度、失败原因和统计。工具结果不包含上游凭证。写操作另行授权 |
| [插件](https://github.com/Wei-Shaw/sub2api/blob/b0d97176144fddc6e860a011bb43e10397650165/docs/PLUGIN_DEVELOPMENT.md) | 独立进程、gRPC、静态 UI、插件会话及启停，文档以特定传输能力作示例 | 当前更适合继续使用 Go 内置适配器。文档不代表已有通用渠道插件市场。TLS 配置、平台特定客户端行为也无需作为个人版通用能力移植 |
| [配置与维护](https://github.com/Wei-Shaw/sub2api/blob/b0d97176144fddc6e860a011bb43e10397650165/backend/internal/server/routes/admin.go#L679) | 版本检查、更新、回滚、重启、限流冷却、流超时、邮件模板、配置测试与数据清理 | 优先做版本诊断、配置校验和可回退的数据库升级。先备份再升级，不默认远程下载安装 |
| [部署和基础设施](https://github.com/Wei-Shaw/sub2api/blob/b0d97176144fddc6e860a011bb43e10397650165/README_CN.md) | 简易与完整模式、安装向导、源码、Linux 服务、Docker Compose、Apple container、Caddy、Nginx 注意事项、PostgreSQL 与 Redis | 保持本机单程序。借鉴部署前检查、健康与就绪区分、存储限额及反向代理超时说明。遇到需要桌面授权的适配器单独提示 |
| [前端与文档](https://github.com/Wei-Shaw/sub2api/blob/b0d97176144fddc6e860a011bb43e10397650165/frontend/src/router/index.ts) | 公共主页、模型广场、法律与自定义页面、用户视图、后台、支付、渠道状态、设置、错误页。另有中英日 README、规格、截图和资源 | 优先借鉴模型能力筛选、账号批量预览、错误解释和可用渠道状态。保留个人版现有前端技术栈 |
| [测试与发布](https://github.com/Wei-Shaw/sub2api/blob/b0d97176144fddc6e860a011bb43e10397650165/.github/workflows/backend-ci.yml) | 后端 CI、依赖安全扫描、发布流程、GoReleaser、Ent 模式与迁移、前端测试、贡献协议、管理技能及依赖例外检查工具 | 借鉴跨版本迁移测试、接口契约回放、权限回归、发布校验。本文只按功能研究。上游为 [LGPL-3.0](https://github.com/Wei-Shaw/sub2api/blob/b0d97176144fddc6e860a011bb43e10397650165/LICENSE)，个人版自有代码为 MIT，移植源码前要单独处理许可与分发义务 |

## 7. 建议开发顺序和验收

| 顺序 | 交付物 | 验收条件 |
| --- | --- | --- |
| 1 | 账号能力表与协议测试 | 将“仅目录可见、已验证、无权限、暂时限流、待确认”分开。普通、流式、工具分别判定。正文第 3 节的协议差异覆盖成功、失败、超时和未判定 |
| 2 | Codex 目录、额度窗口及来源标注 | 可获取时自动发现，失败保留手填。主动查询、响应头、本地统计三种来源可区分。换凭证后旧结果不生效。打开列表不会触发计费推理 |
| 3 | 额度预留、恢复与路由解释 | 某一窗口到达阈值时只停相应范围。支持模拟时间测试，重置后自动复查。相同的型号别名共享正确冷却；不影响无关账号或手工停用状态 |
| 4 | 账号接入与异常处理 | 多账号导入先预览、逐项报告、可单独重试。展示一条失败请求每轮选号原因、可恢复时间和建议。诊断不得泄露其它密钥可见的账号 |
| 5 | Seedance、图片编辑与异步任务 | 同一任务重复查询不生成新任务。跨密钥访问被拒绝，重启后可恢复已保存的上游任务映射，失效状态明确。真实生成单独征得付费授权 |
| 6 | 更多授权来源及管理工具 | 分开评估 Antigravity、Grok、Bedrock、Vertex 的合法授权条件，逐渠道验证。只读 MCP 与本地备份可以独立上线 |

### 测试分层

1. **本地契约** 使用无私人信息的固定样例、受控模拟上游和隔离数据库，覆盖正确解析、空数据、权限不足、限流、超时、取消和重试。
2. **本人授权后的只读核验** 检查登录恢复、目录、套餐和限额，记录平台、地区、账号类型、型号与时间。未返回字段保留未知。
3. **实际生成** 分别记录文本、工具、图片与视频的真实成功结果及成本。模型目录可见、协议模拟通过、真实账号验证通过三种结果必须分列。

本次产物是功能调研与源码索引，没有引入上游运行依赖或修改网关行为。
