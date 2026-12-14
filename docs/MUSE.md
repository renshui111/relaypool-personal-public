# Muse 客户端反代与媒体

## 三种接入方式

| 你已有的授权 | 账号池入口 | 模型示例 | 额度来源 |
| --- | --- | --- | --- |
| OpenCode Zen 或 GO 密钥 | 对应的 OpenCode 渠道 | `opencode-zen/muse-wonder-1.0`、`opencode-go/muse-spark-1.3-contributor` | GO 套餐窗口。Zen 依赖实际响应头 |
| Muse Code 订阅 | Muse Code 客户端 | 以该账号返回的模型目录为准 | 设备授权如有用量数据，最多展示 15 分钟 |
| Muse App 网页账号 | Muse App 客户端 | `muse-chat`、`muse-image`、`muse-video` | 浏览器设置页可见的用量 |

### OpenCode 转发

默认使用 [OpenCode 现行接口](https://opencode.ai/docs/console/models/)。兼容 [Sub2API 的模型协议选择](https://github.com/Wei-Shaw/sub2api/blob/b0d97176144fddc6e860a011bb43e10397650165/backend/internal/service/opencode_go.go#L122-L142)和 [旧版地址](https://github.com/Wei-Shaw/sub2api/blob/b0d97176144fddc6e860a011bb43e10397650165/backend/internal/service/domain_constants.go#L93-L95)。目录中的 Muse 文本模型使用 Responses。账号密钥只发到配置的上游，目录中返回的地址不会替换配置。

| 渠道 | 默认 Responses 路径 | 兼容路径 |
| --- | --- | --- |
| Zen | `/inference/openai/v1/responses` | `/zen/v1/responses` |
| GO | `/inference/go/openai/v1/responses` | `/zen/go/v1/responses` |

推荐显式写出 `opencode-zen/` 或 `opencode-go/` 以指定计费渠道。本项目对 `opencode/muse-*` 简写按以下规则选路。以 `-contributor` 或 `-contributor-free` 结尾时选择 GO，其余选择 Zen。两个渠道都列出的 `muse-ember-1.1-free` 默认选 Zen，需要 GO 时请写 `opencode-go/muse-ember-1.1-free`。同名模型不会在两个指定渠道间自动改用另一个密钥。

2026-12-14 在新旧两组公开目录中都读到 Zen 5 个 Muse 型号和 GO 3 个 Muse 型号。此检查不带密钥，无法证明具体账号的生成权限。复测可运行 `go test -tags publiccatalog -count=1 -v -run '^TestPublicMuseOpenCode$' ./internal/provider/compatible`。

## 在账号池直接登录

在「账号池 → 接入账号 → 浏览器一键授权」选择 **Muse Code 客户端** 或 **Muse App 客户端**，点击「开始浏览器授权」。保持控制台打开，在网关主机完成本人授权，最长等待 15 分钟。两个适配器都随网关启动，无需另开端口、部署 Python 服务或填写桥接密钥。授权过期后在账号详情页重新授权。原有桥接账号重新授权成功后会切换为内置模式，取消会保留原凭证。

### Windows Docker Desktop 直接弹窗

需要 Docker Desktop 的 Linux 容器、WSL 2 和可用的 WSLg 图形会话。默认轻量镜像保留原有权限。要启用弹窗，请在项目目录使用以下命令。已有实例请先备份数据。

```powershell
docker compose -f compose.yml -f compose.wslg.yml config --quiet
docker compose -f compose.yml -f compose.wslg.yml up -d --build --wait
```

Windows 本机可以在未提交的 `.env` 中指定 `COMPOSE_FILE=compose.yml;compose.wslg.yml`，之后日常使用 `docker compose` 即可。显式使用 `-f compose.yml` 会忽略图形配置。不要同时运行两个使用同一数据库的实例。

1. 打开控制台，在浏览器授权中选择 Muse App 和国际站。按需填写固定代理。网关会在运行 Docker Desktop 的 Windows 桌面上打开独立 Chromium 窗口。
2. 在官网首页点击 **Log in**，完成本人授权，进入新对话。首次进入不直接请求未登录时会返回 401 的对话地址。窗口关闭后网关重新打开独立目录验证会话恢复。
3. 返回账号详情检测出口。内置浏览器的实际登录、对话、额度和媒体使用同一固定代理。支持 HTTP(S) 和免密 SOCKS5，代理密码不出现在浏览器启动参数中。浏览器授权期间、生成视频以及浏览器忙碌时不能修改出口。

取消授权时，网关等待浏览器退出并复查本次登录的临时目录。若 Chromium 子进程在退出时再次写入缓存，网关会重试清理，额外等待时间合计最多 1.8 秒。清理失败会记录 `browser profile cleanup failed after retries`。重新授权中途取消会保留之前已保存的会话，请勿手动删除整个 `/data/muse/profiles`。

图形版额外安装 Chromium 和中文字体，只读挂载 WSLg 的 Wayland 套接字，不挂载宿主浏览器目录或 Docker 管理套接字，不新增监听端口。保留非 root、只读根目录、禁止提权、丢弃全部 Linux 能力及浏览器沙箱。图形版使用调整过的系统调用过滤配置，允许 Chromium 在用户命名空间内建立隔离环境。仅在受信任的本机使用，容器进程可以连接桌面显示服务。

如果启动时提示 `wayland-0` 不存在，请检查 WSLg 会话和 Docker Desktop 后端。重启 WSL 或 Docker Desktop 后显示套接字可能重新创建，必要时用相同的两个配置文件加 `--force-recreate` 重建网关。回到轻量版可移除本机 `COMPOSE_FILE` 设置，使用 `docker compose -f compose.yml up -d --build --wait`。勿使用 `down -v`。

### 图形版复测

构建待测镜像后执行下列命令。脚本会弹出真正的 Muse 官网窗口，测试期间不要登录。它使用随机本机端口、空白临时数据库及临时浏览器目录，验证浏览器进程、取消授权和目录清理，最后移除测试容器。

```powershell
docker build -f deploy/Dockerfile --build-arg MUSE_BROWSER=1 -t relaypool:wslg-candidate .
./scripts/test-muse-wslg.ps1
```

`RELAYPOOL_TEST_MUSE_WINDOW=1` 配合 `RELAYPOOL_TEST_MUSE_BROWSER=1` 可用交互窗口跑模拟站点，包含代理认证、登录恢复、聊天、额度、图像、视频和代理断开。`RELAYPOOL_TEST_MUSE_LANDING=1` 开启真实官网首页可见性检查，`RELAYPOOL_TEST_MUSE_IP=1` 通过只转发到 ipify 的临时本机代理检测出口。两项联网检查均不提交用户凭证。设备授权流程使用模拟响应测试，没有核验真实账号订阅和生成质量。

### Windows 本机运行

在项目根目录使用 `go build -o relaypool.exe ./cmd/server` 编译，或使用已构建的 Windows 程序。在程序目录运行 `.\relaypool.exe`，另开终端在同一目录用 `.\relaypool.exe -show-api-key` 查看本机管理密钥。在 [管理台](http://127.0.0.1:8787/console/) 登录。默认数据路径相对于启动目录，建议固定为较短的本地路径。默认 Docker 容器没有可交互桌面，容器数据卷与本机默认数据目录彼此独立。

### Muse Code

配置固定代理、图形容器显式设置 `RELAYPOOL_MUSE_DEVICE_LOGIN=1` 或无桌面的 Linux 默认环境下，网关使用 Meta 设备授权。在管理台打开官方链接并核对设备码。轮询遵循平台间隔，收到降速提示延长等待，拒绝、超时或取消会终止。网关仅在内存中使用本次设备授权令牌换取模型密钥，浏览器授权页面使用你自己的网络。代理失败不会切换为 CLI 或直连。

桌面版未指定代理时，首次使用会根据系统和架构下载官方 Muse Code 1.4.28-R10562.1 登录程序（Windows x64 约 400 MiB），按内置清单校验大小和 SHA-256 后缓存在数据目录的 `muse/bin`。已有官方程序时，可将 `RELAYPOOL_MUSE_CLI` 设为可信可执行文件的绝对路径。网关仅在授权期间执行 [muse login](https://dev.meta.ai/docs/muse-code/auth)，使用专用临时目录，不使用开发机原有登录文件。请在官方页面核对并批准登录。

授权时先读取 `/muse-code/models`。仅在 404 或 405 时回退到 `/v1/models`，遇到 401、403、429 或服务端错误不会切换地址重试。目录排除隐藏和非聊天型号，保留上下文长度、最大输出、图片输入、工具与推理能力。后台刷新重新读取上游。留空可自动发现新型号，手填仅保留匹配项。旧版保存的清单按手填处理，清空型号清单可切换到自动发现。

模型密钥和已选型号会随凭证保存。若设备授权返回 `subs_usage`，额外保存滚动和每周窗口的数值、重置时间与采集时间。到达重置时间或满 15 分钟即停止展示对应数值。点击刷新不会重新签发密钥。未提供快照时显示未知，仍可查看响应头限额。参照 [opencode-muse 的订阅字段和目录](https://github.com/danzilberdan/opencode-muse/blob/83531a3d3762e5a84c677fabfa570de39a264f5f/src/oauth.ts)及 [Muse Code SDK 用量缺失报告](https://github.com/meta-models/muse-code-sdk/issues/9)。网关不持久化设备授权令牌，密钥失效后请重新授权。

### Muse App

网关主机须有可交互桌面及 Edge、Chrome 或 Chromium，可通过 `RELAYPOOL_MUSE_BROWSER` 指定浏览器绝对路径。在网关打开的独立窗口登录 [Muse App](https://muse.ai/)，进入对话页后等待窗口自动关闭。网关会重启浏览器验证登录能恢复，再将账号加入池中。远程控制台不会把主机上的登录窗口转发到另一台电脑。

- 每个账号独占数据目录下的 `muse/profiles` 子目录。浏览器管理站点数据，网关凭证库仅保存目录标识和型号。限制目录、备份及网关访问权限，勿提交到 Git。账号删除或替换会清理旧目录。退出远端设备会话请使用平台账号设置。
- 内置模式遵循 `schedule.keepalive_enabled` 和 `schedule.keepalive_hours`，默认每天 22 点按网关本地时间运行。保活用已有配置打开空白对话页，最多检查 20 秒，不发送提示词。已有浏览器任务或待完成视频时跳过，前台请求可以中断保活。站点能否延长会话由上游决定，已失效的会话仍需本人重新授权。
- 账号列表中的 `session_check` 提供最近一次检查的 `checked_at` 和 `state`。取值为 `ready`、`not_ready` 或 `error`。检查记录保留在进程内，25 小时后不再展示，换绑后失效。检查失败不会自动停用账号。参考 [muse2api 保活调度](https://github.com/www222fff/muse2api/blob/fb9f414de3d3723347034803c57e3944e5fc485e/src/muse2api/accounts/keepalive.py) 和 [会话状态复核](https://github.com/czg86389-hub/muse2api/tree/b02b5ebbc20f0fe91d070bd68693edebd80cc3ed)，本项目由浏览器维护站点会话。
- 设置页可分别读取套餐、5 小时、每周及额外令牌使用率，以及明确标出的剩余令牌数。支持英文和简繁中文。未识别的用量不会推算为零。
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

### 2026.12.14.4 发布前核验

2026-12-14 使用 Windows x64 和 Go 1.26.9 运行全量回归，754 项全部通过，包含下表的 5 项可选测试。测试使用临时数据目录，未提交个人账号凭证，也未调用付费模型。

| 测试 | 实测范围 | 用时 |
| --- | --- | ---: |
| `TestOfficialCodeInstaller` | 下载 Muse Code，核对文件大小和 SHA-256，检查缓存复用并执行 `login --help` | 45.08 秒 |
| `TestAppBrowserLoginAndRestore` | 真实浏览器访问本机模拟站点，验证登录、重启恢复、空闲保活和登录失效识别 | 13.67 秒 |
| `TestAppBrowserFixedProxy` | 本机模拟站点验证固定代理认证、保活出口、会话恢复和断线处理 | 13.08 秒 |
| `TestAppPublicLoginWindow` | 打开 Muse 官网，确认登录入口可见 | 7.55 秒 |
| `TestMusePublicEgress` | Go 与 Chromium 都通过指定代理访问 ipify，本次出口 IP 一致 | 1.92 秒 |

在单独的 PowerShell 会话中运行下列命令。需要可见桌面、浏览器、网络和约 400 MiB 的安装包下载流量。核对每个测试的 `PASS`，跳过的项目不能计为通过。

```powershell
$env:RELAYPOOL_TEST_MUSE_DOWNLOAD = '1'
$env:RELAYPOOL_TEST_MUSE_BROWSER = '1'
$env:RELAYPOOL_TEST_MUSE_LANDING = '1'
$env:RELAYPOOL_TEST_MUSE_IP = '1'
go test -mod=readonly -count=1 -v -timeout 10m -run '^Test(OfficialCodeInstaller|AppBrowserLoginAndRestore|AppBrowserFixedProxy|AppPublicLoginWindow|MusePublicEgress)$' ./internal/provider/muse ./internal/api
```

### 其他接入测试

内置模式可用 `go test -count=1 ./internal/provider/muse ./internal/api` 测试。设置 `RELAYPOOL_TEST_MUSE_BROWSER=1` 会用真实浏览器访问本机模拟站点，核对模拟登录、重启后恢复、对话、用量和媒体。设置 `RELAYPOOL_TEST_MUSE_DOWNLOAD=1` 会另行下载官方程序并执行 `login --help`。这些测试没有完成真人授权或产生上游推理费用。

外部模式使用 [muse-cc ef497b7](https://github.com/Wraient/muse-cc/tree/ef497b7a1421d5ba3cbd6a8fc4584011d9b220d3) 的实际 HTTP 处理程序加本地模拟 Meta 上游，以及 [muse2api e316a46](https://github.com/www222fff/muse2api/tree/e316a463756422d078cd30e493306ed86247e3a9) 的 FastAPI 应用加合成测试驱动。验证了目录、普通与流式聊天和 Responses。Muse App 另测了图片数据、视频提交、轮询及 MP4 字节传输。视频为测试占位字节，没有验证真实播放、生成质量、实际套餐权限和客户端登录续期。

复测网关可运行 `go test -count=1 ./internal/api ./internal/provider/... -run 'Test(MediaGenerationContracts|VideoBindingAndPolling|Muse|ParseLimits|EveryProviderHasDiscoveryAndQuotaState)'`。测试不访问私人登录态。
