# 54 个渠道逐项核验

2026-12-15 · 2026.12.15.1 · 14 个浏览器渠道均已在独立容器验证启动和取消。其余记录沿用 12 月 13 至 14 日的结果 · [下载逐渠道结果](CHANNEL-COVERAGE.csv) · [渠道和官方入口](PROVIDERS.md) · [续期材料](TOKEN-RENEWAL.md)

表中“模拟通过”表示网关与本地上游按对应协议交换了有效测试数据。“未接入”表示本版本没有确认可用的实现。无密钥目录实测单列；本次没有用用户的真实凭证批量登录、生成媒体、发起签到或扣费。不同型号和套餐可能具有不同权限。

| 项目 | 覆盖 | 限制 |
| --- | --- | --- |
| 余额、额度或积分 | 22 | 含 Gemini Code Assist 分型号额度、Muse Code 授权时可选快照、可查询套餐窗口、部分网关接口和实验性查询。其余 32 个渠道可显示网关统计和厂商实际提供的响应头，不能据此推算余额 |
| 模型目录 | 41 个常规目录、3 个依授权类型、10 个创建时仍需配置型号 | 后一组中 9 个可先尝试读取目录再选型号。Perplexity 默认地址无密钥请求返回 404，保留手填 |
| 文字 | 53 | 另一个 TypeSafe / Jev 返回结构化评估，不能当作通用聊天 |
| 图片输出 | 19 | 指生成结果，图片输入不计入。StepFun、Nebius 仅测试兼容协议，需核实具体型号和站点 |
| 视频输出 | 11 | 单次提交、后续查询。大多数返回上游 URL，Muse App 和 Gemini 支持对应的本地下载路径 |
| 自动续期、自动保活 | 11、12 | 新增 Muse App 空闲浏览器会话保活，无法保证延长授权。果办只续期积分会话，普通 Key 无法自动换发 |
| 浏览器授权 | 14 | 包含自备客户端授权和桌面登录。默认 Docker 不包含可交互的 Muse App 登录桌面 |
| 自动签到、领取 | 5 个原有渠道，另支持配置了 New API 的兼容网关 | WorkBuddy、码道、果办、国内 Trae 和 Qoder。Qoder 是活动领取。New API 需单独授权、站点允许且用户开启 |
| 账号可用性 | 54 | 只读状态和主动测试分开。定时和手动测试可能消耗额度 |

## 实际目录检查

使用 [公开目录测试](../internal/provider/compatible/public_catalog_test.go)对 38 个已配置默认 HTTPS 地址的兼容适配器发起只读请求，移除鉴权和 Cookie。14 个返回了非空可解析目录，21 个返回 401，2 个返回 403，1 个返回 404。响应代码只描述这次无密钥请求。没有探测本地端口、自定义网关或登录态。目录数量是适配器过滤后的结果，随时间变化。

魔搭和 FriendliAI 可直接获取公开目录。智谱、豆包、MiMo、MiniMax、LongCat、百灵、Fireworks、Scaleway、Upstage 创建前可点击“尝试读取目录”，会将密钥发给表单中的地址。保存时仍要求至少一个具体型号。目录权限与推理权限分别确认。

## 账号池操作

- `GET /admin/providers` 增加 text_generation、structured_evaluation、catalog_probe、renewal_mode、keepalive_supported、keepalive_enabled 和 account_probe。checkin_by_region 给出常规签到能力，newapi_checkin 单独描述有条件的网关签到。
- `GET /admin/accounts/{id}/inspect/verification` 的 availability 可为 disabled、not_ready、cooldown、catalog_auth_failed、unverified、recent_success 或 recent_failure。仅参考当前凭证近 7 天内可见的文本和流式验证，每个型号与验证方式各取最新一次。存在成功记录时仍要核对目标型号。仅查状态不会调用上游。目录鉴权失败单独显示，重新授权或目录读取成功后清除，最长保留一小时。它不自动停用账号。
- `POST /admin/accounts/test` 可主动验证所选账号和型号。图片、视频请在详情页单独生成，避免批量验证产生媒体费用。视频任务绑定原账号、原密钥和凭证版本。
- [OpenRouter PKCE](https://openrouter.ai/docs/use-cases/oauth-pkce) 在官方页面授权后换取用户可撤销的 API Key。额度查询分别显示当前 Key 用量和能够取得的[账户余额](https://openrouter.ai/docs/api/api-reference/credits/get-credits)。
- Novita 只在官方默认地址查询本人余额，按万分之一美元换算。没有金额字段时保留未知。

### 兼容网关可选配置

在“其他 OpenAI 兼容服务”中选手动完整 JSON 导入。普通网关无需配置这些字段，系统不会擅自尝试其他管理地址。

```json
{
  "base_url": "https://gateway.example/v1",
  "api_key": "本人推理密钥",
  "gateway": "newapi",
  "checkin_user_id": 123,
  "checkin_user_token": "仅签到需要的本人用户令牌"
}
```

- 仅查询 New API 额度时移除两个 checkin 字段。Sub2API 改用 `"gateway":"sub2api"`，同样移除两个字段。网关自定义计量单位按原值展示。
- 仅当站点允许自动签到时，才配置本人用户令牌并打开自动领取。该令牌和推理密钥分别使用。只向配置的 HTTPS 站点请求，不跟随跳转。先读今日状态，未签到才提交，提交后再查一次。若站点要求人工验证，到原站完成。
- 其他站点缺少可验证的个人接口时，保留未接入。企业管理接口需要独立权限，不拿推理密钥尝试管理员功能。

### 新增媒体协议

沿用 [媒体 API](POOL-UPGRADE.md) 的渠道前缀、账号权限和任务绑定。先将具有访问权限的媒体型号添加到对应账号。

| 渠道 | 调用与限制 |
| --- | --- |
| 智谱 | 通用 API 支持[图片](https://docs.z.ai/api-reference/image/generate-image)、[视频](https://docs.z.ai/api-reference/video/generate-video)和[结果查询](https://docs.z.ai/api-reference/video/get-video-status)，Coding 地址不用于媒体 |
| 百炼 | 标准 compatible-mode/v1 地址，同一站点调用[千问图片](https://help.aliyun.com/zh/model-studio/qwen-image-api)与[万相文生视频](https://help.aliyun.com/zh/model-studio/text-to-video-api-reference)，其余选项传入 parameters |
| MiniMax | [图片](https://platform.minimax.io/docs/api-reference/image-generation-t2i)与[海螺 v1 视频](https://platform.minimax.io/docs/api-reference/video-generation-t2v)，视频完成后按文件 ID 查询链接。未接 v2 特有参数 |
| Gemini | [Veo](https://ai.google.dev/gemini-api/docs/video) 限 Gemini API Key。完成后凭同一调用密钥读取 /v1/videos/{id}/content，使用固定文件路径，不透传任意下载地址 |
| OpenRouter | [提交视频任务](https://openrouter.ai/docs/api/api-reference/video-generation/create-videos)并[按 ID 轮询](https://openrouter.ai/docs/api/api-reference/video-generation/get-videos)，仅取首个可用结果 |
| 魔搭 | 后台轮询图片任务，建议选择异步图片，等待上限 4 分钟 |
| Together、DeepInfra、StepFun、Nebius | 使用兼容图片生成接口。[Together](https://docs.together.ai/docs/images-overview)、[DeepInfra](https://deepinfra.com/black-forest-labs/FLUX-1-schnell/api)提供对应说明，实际可用模型依服务而定 |
| OpenAI | [Sora 2 和 Videos API](https://developers.openai.com/api/docs/guides/video-generation)已于 2026-09-24 关闭，无可用官方视频接口时不展示该能力 |

## 参考与回归

对照 [Sub2API](SUB2API-REVIEW.md)、[New API 额度适配](https://github.com/QuantumNous/new-api/blob/eb34206a16231ab7ba2ad86c1f9390fd446b0ead/controller/channel-billing.go)、[签到接口](https://github.com/QuantumNous/new-api/blob/eb34206a16231ab7ba2ad86c1f9390fd446b0ead/controller/checkin.go)、[视频任务处理](https://github.com/QuantumNous/new-api/tree/eb34206a16231ab7ba2ad86c1f9390fd446b0ead/plugins/tasks)和 [OpenCode Usage Limits 的 Novita 解析](https://github.com/mynameistito/opencode-plugins/blob/68a30f3659258d88d807cf7eeeb408f6db07d26f/packages/opencode-usage-limits/src/providers/novita-ai.ts)。按本项目的鉴权、调度与返回格式独立实现，不依赖另外部署这些项目。

本轮 704 项 Go 顶层测试、静态检查、105 项浏览器检查、53 渠道 SDK 模拟回归通过。WorkBuddy 使用独立双地区用例。新增[渠道检查](../internal/api/channel_coverage_test.go)、[媒体协议测试](../internal/api/vendor_media_test.go)、[授权、余额及签到测试](../internal/provider/compatible/gateway_test.go)。每个平台的公开目录访问与本地模拟分开记录。
