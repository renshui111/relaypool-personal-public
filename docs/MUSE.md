# Muse 客户端反代与媒体

## 在账号池直接登录

在「账号池 → 接入账号 → 浏览器一键授权」选择 **Muse Code 客户端** 或 **Muse App 客户端**，点击「开始浏览器授权」。保持控制台打开，在网关主机完成本人授权，最长等待 15 分钟。两个适配器都随网关启动，无需另开端口、部署 Python 服务或填写桥接密钥。授权过期后在账号详情页重新授权。原有桥接账号重新授权成功后会切换为内置模式，取消会保留原凭证。

### Windows 本机运行

在项目根目录使用 `go build -o relaypool.exe ./cmd/server` 编译，或使用已构建的 Windows 程序。在程序目录运行 `.\relaypool.exe`，另开终端在同一目录用 `.\relaypool.exe -show-api-key` 查看本机管理密钥。在 [管理台](http://127.0.0.1:8787/console/) 登录。默认数据路径相对于启动目录，建议固定为较短的本地路径。默认 Docker 容器没有可交互桌面，容器数据卷与本机默认数据目录彼此独立。

### Muse Code

首次使用会根据系统和架构下载官方 Muse Code 1.4.28-R10562.1 登录程序（Windows x64 约 400 MiB），按内置清单校验大小和 SHA-256 后缓存在数据目录的 `muse/bin`。已有官方程序时，可将 `RELAYPOOL_MUSE_CLI` 设为可信可执行文件的绝对路径。网关仅在授权期间执行 [muse login](https://dev.meta.ai/docs/muse-code/auth)，使用专用临时目录，不使用开发机原有登录文件。请在官方页面核对并批准登录。

只保存本次授权取得的模型密钥和型号清单。账号必须能读取 Meta 模型目录才会入池。建议将型号留空，让网关自动选择目录中的聊天型号。指定型号必须在目录内。目录不保证推理权限，仍可在详情页按型号测试。限额来自上游响应头，缺失时显示未知。

### Muse App

网关主机须有可交互桌面及 Edge 或 Chrome，可通过 `RELAYPOOL_MUSE_BROWSER` 指定浏览器绝对路径。在网关打开的独立窗口登录 [Muse App](https://muse.ai/)，进入对话页后等待窗口自动关闭。网关会重启浏览器验证登录能恢复，再将账号加入池中。远程控制台不会把主机上的登录窗口转发到另一台电脑。

- 每个账号独占数据目录下的 `muse/profiles` 子目录。浏览器管理站点数据，网关凭证库仅保存目录标识和型号。限制目录、备份及网关访问权限，勿提交到 Git。账号删除或替换会清理旧目录。退出远端设备会话请使用平台账号设置。
- 同一账号的浏览器操作串行执行。每次打开新对话，`muse-chat` 接收纯文本。流式请求在回复完成后一次发送 SSE。网关不自动批准网页上的操作确认。设置页可读时展示套餐已用和剩余百分比。
- `muse-image` 和 `muse-video` 接收文字描述，实际可用性取决于账号权限、页面结构和可读取的附件。附件上限 24 MiB。视频在本机内存中最多保留 30 分钟，重启即失效，完成后用同一密钥下载。网关最多保留 16 个任务，每账号同时最多生成一个视频。未提供时长、尺寸或文件上传选项。

## 可选的外部服务与官方 API

已有桥接服务可继续从「API 密钥直连」接入。以下步骤只适用于该入口。

| 账号池渠道 | 桥接服务或站点 | 账号池中填写的密钥 | 调用示例 |
| --- | --- | --- | --- |
| Muse Code 客户端 | [muse-cc](https://github.com/Wraient/muse-cc) · `http://127.0.0.1:8788/v1` | muse-cc 客户端密钥 | `muse-code/muse-spark-1.3` |
| Muse App 客户端 | [muse2api](https://github.com/www222fff/muse2api) · `http://127.0.0.1:18610/v1` | muse2api 的 API Key | `muse-app/muse-chat`、`muse-app/muse-image`、`muse-app/muse-video` |
| Meta 官方 API | [Meta Model API](https://dev.meta.ai/docs/overview) · `https://api.meta.ai/v1` | Meta 控制台的 MODEL_API_KEY | `muse/muse-spark-1.3`、`muse/muse-image-1.0` |

1. 在运行桥接服务的主机上完成本人授权。Muse Code 按[官方账号登录说明](https://dev.meta.ai/docs/muse-code/auth)登录，再按 muse-cc 项目说明启动，建议打开客户端密钥校验。Muse App 使用已授权的 muse2api 实例。其默认 mock 驱动只用于测试，网关检测到 mock 时会拒绝生成。
2. 打开账号池的 API 密钥接入页，选择对应渠道。地址以网关进程所在主机为准。Docker Desktop 容器内访问宿主机通常需把 `127.0.0.1` 换成 `host.docker.internal`。不要将地址指向网关自身。桥接服务仅应对授权用户和必要的网关主机开放。
3. 填入桥接密钥，选择检查并读取目录。Muse App 过滤桥接服务映射的同名厂商别名，保留原生模型。若无法自动读到目录，可手动填写实际可用的型号。多账号需要逐号核验时，每个桥接实例绑定一个上游账号，避免桥接池再次随机换号。
4. 在详情页用明确的聊天型号测试普通与流式回复。下游应用统一使用本项目的网关密钥，Base URL 默认 `http://127.0.0.1:8787/v1`。同名型号用渠道前缀指定来源。调用和生成可能消耗额度。

Muse App 的可选字段 `bridge_account_id` 是桥接服务内的账号 ID。填写后通过同站点 `GET /admin/accounts/{id}/quota` 读取每周用量和重置日期。需桥接密钥拥有相应读取权限。查询不枚举账号，也不控制桥接池如何选号。若服务单独配置了管理密钥而客户端密钥无查询权限，可保持此字段为空。Muse App 的 Token 统计可能为桥接服务估算值。Muse Code 的限额仅在上游经桥接传出相应响应头时出现。

## 请求方式

以下请求均携带 `Authorization: Bearer <网关调用密钥>`，JSON 请求设置 `Content-Type: application/json`。示例中的模型需在目标账号可用。媒体接口可用 `X-RelayPool-Account` 固定同渠道账号，仍需满足密钥的账号、型号权限以及调度条件。控制台在账号详情页直接固定当前账号。

**聊天** · `POST /v1/chat/completions`

```json
{"model":"muse-app/muse-chat","messages":[{"role":"user","content":"你好"}],"stream":true}
```

**Responses** · `POST /v1/responses`

```json
{"model":"muse-code/muse-spark-1.3","input":"你好"}
```

**图片** · `POST /v1/images/generations`

```json
{"model":"muse-app/muse-image","prompt":"水彩风格的山间小屋","response_format":"b64_json"}
```

返回 `data[].b64_json` 或 `data[].url`，以平台支持的格式为准。Muse App 默认使用 Base64。普通 JSON 媒体响应上限 32 MiB，暂不支持流式或异步图片任务。

**视频** · `POST /v1/videos` 或 `POST /v1/videos/generations`

```json
{"model":"muse-app/muse-video","prompt":"云层掠过雪山"}
```

- 返回 `id` 和同值的 `request_id`。用同一把网关密钥调用 `GET /v1/videos/{id}`，状态为 pending、done 或 failed。请间隔数秒查询，避免重复提交计费。
- 完成后读取 `video.url`。支持的 Muse App 桥接本地文件还可以经 `GET /v1/videos/{id}/content` 获取 MP4，网关只访问同地址下匹配的媒体文件路径。其他渠道使用返回的链接。
- 数据库仅保存任务编号、调用密钥 ID、账号、凭证版本、模型和上游任务 ID 等关联信息，24 小时后网关任务关联失效。内置模式的视频内容保留时间更短，需在提交后 30 分钟内下载。上游链接可能更早过期。更换凭证、重新授权或删除账号会取消本地关联。任务提交不会自动重试，也不会验证聊天能力。

## 已实现的媒体协议

| 渠道 | 图片 | 视频 |
| --- | --- | --- |
| Muse App | Base64 或 URL | 提交、查询、链接和同站 MP4 |
| Meta Model API | [Muse Image](https://dev.meta.ai/docs/image-generation) | 未接入 |
| OpenAI | [Images API](https://developers.openai.com/api/docs/guides/image-generation) | 未接入 |
| Gemini | 原生 generateContent 的图片数据 | Veo 任务与下载，限 API Key |
| OpenRouter | Chat Completions 的图片输出 | 提交、查询和成品链接 |
| Grok | 生成、编辑 | 生成、编辑、续写、任务查询和链接 |
| Codex | Responses 图片工具生成与编辑 | 未接入 |
| 火山方舟 | 图片生成 | 生成、查询、取消 |
| OpenCode Zen | GPT Image 或 Grok Imagine | Grok Imagine |
| 硅基流动 | [图片](https://docs.siliconflow.com/en/api-reference/images/images-generations) | [提交](https://docs.siliconflow.com/en/api-reference/videos/videos_submit)和[查询](https://docs.siliconflow.com/en/api-reference/videos/get_videos_status) |
| 自定义 OpenAI 兼容服务 | 需支持 /images/generations | 需支持 /videos/generations 和 /videos/{id} |

更多已接入的渠道详见[最新媒体和授权对照](CHANNEL-COVERAGE.md)。Gemini 和 OpenRouter 的图片入口只接收 model 和 prompt。媒体型号不一定出现在聊天目录，必要时先在详情页手动配置。OpenAI 使用 API Key，Gemini 支持 API Key 或 Vertex 服务账号。各项参数与限制见[账号池升级说明](POOL-UPGRADE.md)。

## 联调范围

内置模式可用 `go test -count=1 ./internal/provider/muse ./internal/api` 测试。设置 `RELAYPOOL_TEST_MUSE_BROWSER=1` 会用真实浏览器访问本机模拟站点，核对模拟登录、重启后恢复、对话、用量和媒体。设置 `RELAYPOOL_TEST_MUSE_DOWNLOAD=1` 会另行下载官方程序并执行 `login --help`。这些测试没有完成真人授权或产生上游推理费用。

外部模式使用 [muse-cc ef497b7](https://github.com/Wraient/muse-cc/tree/ef497b7a1421d5ba3cbd6a8fc4584011d9b220d3) 的实际 HTTP 处理程序加本地模拟 Meta 上游，以及 [muse2api e316a46](https://github.com/www222fff/muse2api/tree/e316a463756422d078cd30e493306ed86247e3a9) 的 FastAPI 应用加合成测试驱动。验证了目录、普通与流式聊天和 Responses。Muse App 另测了图片数据、视频提交、轮询及 MP4 字节传输。视频为测试占位字节，没有验证真实播放、生成质量、实际套餐权限和客户端登录续期。

复测网关可运行 `go test -count=1 ./internal/api ./internal/provider/... -run 'Test(MediaGenerationContracts|VideoBindingAndPolling|Muse|ParseLimits|EveryProviderHasDiscoveryAndQuotaState)'`。测试不访问私人登录态。
