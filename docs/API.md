# API 使用

[平台能力、可用性状态与最新媒体协议](CHANNEL-COVERAGE.md)。完整的新增接口和示例见[账号池与媒体接口](POOL-UPGRADE.md)。

## 地址和鉴权

默认服务地址为 `http://127.0.0.1:8787`。多数 OpenAI 兼容客户端的 Base URL 填 `http://127.0.0.1:8787/v1`；直接请求时使用下表完整路径，避免重复拼接 `/v1/v1`。

| 方法 | 路径 | 用途 |
| --- | --- | --- |
| GET | `/v1/models` | 当前密钥有权访问的模型目录 |
| POST | `/v1/chat/completions` | Chat Completions |
| POST | `/v1/responses` | Responses |
| POST | `/v1/messages` | Anthropic Messages |
| GET | `/v1/key/permissions` | 当前密钥的权限 |
| PUT | `/v1/key/armor` | 当前密钥的预设实际启用开关 |

请求头使用 `Authorization: Bearer <网关密钥>`；也兼容 Anthropic 客户端的 `x-api-key`。JSON 请求设置 `Content-Type: application/json`。不要把密钥放到 URL 查询参数中。

无鉴权的探针包括 `/healthz`、`/readyz` 和 `/version`。`/console/` 是静态登录外壳，能够打开页面不表示能访问受保护的管理 API。

## 查询模型

以下 Bash 样例通过交互输入获取调用密钥，不将真实密钥写入脚本：

```bash
read -r -s -p '网关调用密钥: ' RELAYPOOL_KEY
printf '\n'
export RELAYPOOL_KEY
curl --fail-with-body http://127.0.0.1:8787/v1/models \
  -H "Authorization: Bearer $RELAYPOOL_KEY"
```

默认返回统一型号，并附带 `providers` 与 `variants`（平台、原始型号、限定平台 ID）。裸型号自动在有权使用的同型号账号间选择；`workbuddy/实际模型ID` 固定渠道。旧式目录可用 `/v1/models?view=legacy` 查询。规则、示例和兼容说明见[统一型号与跨平台选号](MODEL-UNIFICATION.md)。

目录为空时检查账号是否启用、是否有模型目录，以及当前密钥的账号和模型权限，不要直接使用本文中的占位符发送请求。

## Chat Completions

将 `实际模型ID` 替换为上一步目录中的具体值：

```bash
curl --fail-with-body http://127.0.0.1:8787/v1/chat/completions \
  -H "Authorization: Bearer $RELAYPOOL_KEY" \
  -H 'Content-Type: application/json' \
  -d '{"model":"实际模型ID","messages":[{"role":"user","content":"你好，请简短回复。"}],"max_tokens":128,"stream":false}'
```

流式示例：

```bash
curl --fail-with-body -N http://127.0.0.1:8787/v1/chat/completions \
  -H "Authorization: Bearer $RELAYPOOL_KEY" \
  -H 'Content-Type: application/json' \
  -d '{"model":"实际模型ID","messages":[{"role":"user","content":"你好"}],"stream":true}'
```

流式回复使用 SSE，正常结束包含协议结束信号。连接提前断开时，保留已收到的部分内容并按失败处理，不把缺少结束信号的流当作完整回复。工具、图片、思考及扩展字段的支持取决于具体上游。

## Windows PowerShell

```powershell
$secureKey = Read-Host '网关调用密钥' -AsSecureString
$apiKey = [System.Net.NetworkCredential]::new('', $secureKey).Password
$headers = @{ Authorization = "Bearer $apiKey" }
$catalog = Invoke-RestMethod 'http://127.0.0.1:8787/v1/models' -Headers $headers
$catalog.data | Select-Object id, owned_by

# 替换成已确认可以使用的准确 ID，不自动选择目录中的第一个型号。
$modelId = '实际模型ID'
$body = @{
    model = $modelId
    messages = @(@{ role = 'user'; content = '你好，请简短回复。' })
    max_tokens = 128
    stream = $false
} | ConvertTo-Json -Depth 8
Invoke-RestMethod 'http://127.0.0.1:8787/v1/chat/completions' `
    -Method Post -Headers $headers -ContentType 'application/json; charset=utf-8' `
    -Body ([System.Text.Encoding]::UTF8.GetBytes($body))
```

PowerShell 中 `curl` 可能是其他命令的别名。需要 curl 的 SSE 行为时明确调用已安装的 `curl.exe`。

## Responses 与 Messages

Responses 最小请求正文：

```json
{"model":"实际模型ID","input":"你好，请简短回复。","stream":false}
```

把正文 POST 到 `/v1/responses`。Anthropic Messages 最小正文：

```json
{"model":"实际模型ID","max_tokens":128,"messages":[{"role":"user","content":"你好"}],"stream":false}
```

把正文 POST 到 `/v1/messages`，可以附 `anthropic-version: 2023-06-01` 并使用 `x-api-key` 鉴权。三种入口共享权限和账号池，协议转换不会为上游补出它没有实现的功能。

带有函数工具时，Chat Completions 与 Responses 可通过 `parallel_tool_calls` 请求开启或关闭并行调用。Messages 的相应字段是 `tool_choice.disable_parallel_tool_use`，布尔值含义相反。未设置时保留上游默认行为。上游实际支持情况取决于渠道和型号。

## 会话与诊断

聊天的三个入口和直接进入媒体执行器的请求支持可选请求头 `X-RelayPool-Max-Attempts: 1`。取值为单个数字 1 到 8，包含首次尝试。重复或非法值返回 400。省略时继承服务器设置。该值只能降低网关的尝试上限，无法扩大账号权限或提高固定账号的上限。数值 1 表示首次失败后不换号，不限制渠道内部的网络请求次数。

可设置 `X-RelayPool-Session: 自己的会话编号` 来保持同一会话的账号绑定；绑定仍受权限、账号可用状态和 TTL 约束。`X-RelayPool-Account` 表示优先账号，不是绕过白名单的强制指定接口。

响应可能包含：

| 响应头 | 含义 |
| --- | --- |
| `X-Request-ID` | 本次网关请求编号，可用于关联日志 |
| `X-RelayPool-Account` | 实际服务账号 |
| `X-RelayPool-Provider` | 实际渠道 |
| `X-RelayPool-Attempts` | 尝试次数 |

预设开关请求为 `PUT /v1/key/armor`，正文 `{"enabled":true}`。当前密钥未获准使用时不能自行扩大许可；管理台负责授权。

## 错误处理

Chat Completions 等接口通常返回 `{"error":{"message":"原因","type":"类型","code":"错误码"}}`；Messages 的错误形状按 Anthropic 信封转换。客户端应结合 HTTP 状态、错误内容及请求编号处理。

| 状态 | 常见原因 |
| --- | --- |
| 400 | 缺型号、正文无效、操作／参数不支持 |
| 401 | 网关密钥缺失、无效或已撤销 |
| 403 | 密钥没有管理权限，或账号／型号不在授权范围 |
| 404 | 路径不存在、资源不存在，或调用了自用版已删除接口 |
| 429 | 账号容量、上游限流或额度相关限制；以返回内容为准 |
| 5xx | 上游失败、暂无可用账号、网关转换或存储异常 |

不要对所有 4xx 无限制重试。流式已经返回 HTTP 200 后仍可能在事件流中报告错误，不能只看最初的状态码。单次推理请求正文上限为 32 MiB；具体管理接口有更小的限制。

## 管理 API 索引

下面接口都要求**管理密钥**，推荐日常通过管理台操作。资源 ID 需从列表获取。

| 接口 | 用途 |
| --- | --- |
| `GET /admin/providers` | 渠道、auth_types、regions、endpoints、catalog_mode、quota_supported 和官方文档 |
| `POST /admin/accounts/preview` | 管理员在建号前检查凭证和可选模型目录，不保存账号 |
| `GET /admin/announcements` | 当前运行版本的更新公告，字段见[更新公告](ANNOUNCEMENTS.md) |
| `GET/POST /admin/accounts` | 账号列表／新建 |
| `GET/PATCH/DELETE /admin/accounts/{id}` | 账号详情／修改／删除 |
| `PUT /admin/accounts/{id}/credential` | 保存凭证 |
| `POST /admin/accounts/{id}/enabled` | 启停账号 |
| `GET /admin/accounts/{id}/inspect/quota` | 查询额度 |
| `GET /admin/accounts/{id}/inspect/catalog` | 查询目录 |
| `GET /admin/accounts/{id}/inspect/verification` | 当前计划与最近 50 条手动、定时验证记录 |
| `PUT /admin/accounts/{id}/inspect/verification` | 建立、更新或关闭验证计划 |
| `POST /admin/accounts/test` | 批量测试，可能消耗真实额度 |
| `POST /admin/accounts/{id}/chat/completions` | 固定账号测试对话 |
| `POST /admin/accounts/login/start` | 开始浏览器授权 |
| `GET /admin/accounts/login/{id}` | 授权状态 |
| `POST /admin/accounts/login/{id}/complete` | 回填授权结果 |
| `POST /admin/accounts/login/{id}/cancel` | 取消授权 |
| `POST /admin/accounts/{id}/checkin` | 手动领取平台奖励 |
| `GET /admin/checkin/schedule` | 查看计划 |
| `GET /admin/benefits` | 福利目录查询，参数和缓存见[福利中心](BENEFITS.md) |
| `GET /admin/benefits/{id}` | 福利详情、条件及官方领取说明 |
| `GET/POST /admin/keys` | 列出／新建网关密钥 |
| `PATCH/DELETE /admin/keys/{id}` | 修改／撤销密钥 |
| `PUT /admin/keys/{id}/armor` | 设置指定密钥的实际预设开关 |
| `GET /admin/requests` | 请求日志，可用 `reply_state=truncated` 等条件筛选 |
| `GET /admin/requests/{id}/attempts` | 尝试链路 |
| `GET /admin/stats` | 聚合统计 |
| `GET /admin/armor` | 预设目录、来源版本与校验状态、当前 `state_sha256` 和 `sync_error`；单项保存、删除和绑定可带 `If-Match` |
| `GET/PUT/DELETE /admin/armor/{name}` | 读取／保存／删除预设 |
| `GET /admin/armor/resolve` | 型号匹配预览 |
| `GET /admin/armor/pack` | 导出用户配置；`?name=名称` 仅导出一条用户预设和关联绑定 |
| `GET /admin/armor/pack/audit` | [配置审计](PRESET-HISTORY.md)，每页 20 条，`?before=版本号` 向前翻页 |
| `POST /admin/armor/pack/preview` | 预览导入；`mode=merge/replace/backup`，返回 `changes`、`details`、`verified` 和两个状态指纹 |
| `PUT /admin/armor/pack` | 与预览使用相同 `mode`，要求 `If-Match`；`backup` 还要求 `X-Expected-State-SHA256`。独立包只能合并 |
| `GET /admin/armor/pack/history` | [预设变更历史](PRESET-HISTORY.md)，不返回正文 |
| `POST /admin/armor/pack/history/{revision}/preview` | 预览恢复差异和当前、目标指纹 |
| `PUT /admin/armor/pack/history/{revision}/restore` | 恢复快照，要求 `If-Match` 和 `X-Expected-State-SHA256`，请求体为空 |
| `GET /admin/access` | 本机访问状态，非网络配置入口 |

### 目录、额度及媒体

`GET /admin/accounts/{id}/inspect/catalog?local=1` 只查本地。常规查询受限时保留上游状态并提供本地型号，使用 `source` 区分 upstream、local 和 none。曾成功调用的型号也会出现在统一目录中。

`GET /admin/accounts/{id}/inspect/quota` 返回余额查询状态、可选的 `amounts`、近期上游响应头快照 `limits` 和网关请求统计 `local_usage_24h`。余额不支持时仍可读取限额。数值 0 和缺失含义不同。

`POST /admin/accounts/login/start` 可传 `{"provider":"muse-code","region":"global"}` 或 `{"provider":"muse-app","region":"global"}`，重新授权时另传 `account_id`。返回 `mode=local_browser` 时在网关主机完成登录，按 `poll_interval_seconds` 轮询状态，显示 `progress` 和可选的 Meta 授权链接 `login_link`。无需调用 `complete`。仅 `done` 表示保存成功，`failed` 或 `expired` 需要重新发起。不要把授权链接写入日志。

`POST /v1/images/generations`、`POST /v1/videos`、`POST /v1/videos/generations`、`GET /v1/videos/{id}` 和 Muse App 的 `GET /v1/videos/{id}/content` 详见 [Muse 与媒体说明](MUSE.md)。`GET /admin/providers` 返回渠道级 `image_generation`、`video_generation` 和 `limits_from_headers`，具体能力取决于站点、模型和账号。

### 验证状态与计划

`verification_state` 区分 `untested`、`models_only`、`verified`、`cooldown` 和 `failed`。可调度状态与验证状态分开。成功型号见 `proven_models`，目录和余额不构成推理成功证据。

向 `/admin/accounts/{id}/inspect/verification` 发送 PUT，示例请求体为 `{"enabled":true,"model":"实际型号","interval_minutes":60,"stream":true}`。默认无计划，间隔 15 至 10080 分钟。发送 `{"enabled":false}` 关闭。仅管理密钥可操作，遵循账号及模型权限。定时验证会实际调用上游，可能扣费。

计划和手动批量测试都可指定 `stream`，默认为 false。流式验证要求收到有效正文并正确结束，验证过程不保存正文。

GET 与 PUT 都返回 `plan` 和 `history`。无计划时 `plan` 为 null。时间字段 `next_run` 和 `tested_at` 为 Unix 秒。历史按新到旧返回，包含来源、型号、结果、分类、耗时、恢复状态和是否属于当前凭证。历史不包含请求正文、原始回复和密钥。更换凭证或重新授权会清除已验证型号并取消计划。

### 建号前检查

`POST /admin/accounts/preview` 与建号接口一样，credential 为 JSON 字符串。以下请求示例只做本地检查。

```json
{
  "provider": "openrouter",
  "region": "global",
  "auth_type": "api_key",
  "credential": "{\"api_key\":\"示例密钥\"}",
  "query_catalog": false
}
```

字段缺失或地区不匹配会返回 HTTP 400。正常返回时检查 `state` 值，local 表示本地格式通过，expired 表示已到期，catalog 表示取得目录，unknown 表示空目录或待补充型号，error 表示远端查询失败。只有 API 密钥且显式设置 `query_catalog=true` 才会携带密钥向配置地址查询。不会刷新登录态、签到或执行推理。必须先确认基础地址可信。

目录响应的 `details` 含原始 id 和上游报告的可选 name、context_window、max_output、tools、images、reasoning。省略的能力没有可确认的信息。详情页的 `GET /admin/accounts/{id}/inspect/catalog` 同样返回 details，查询失败后保留既有目录。详见[逐渠道核验表](PROVIDERS.md)。

`/user/*`、`/admin/users`、`/admin/commerce`、`/payments/*` 和 `/admin/network` 已移除，不应继续作为客户端集成入口。

### 请求日志中的可选诊断字段

`reply_state` 只用于有诊断信息的成功聊天。取值包括正文 `text`、工具调用 `tool_call`、长度截断 `truncated`、协议明确标记的过滤或拒绝 `filtered`、仅推理 `reasoning_only`、空回复 `empty`、无法确认 `unconfirmed`。它不判断答案正确性，也不触发重试。旧日志、失败请求和媒体请求可没有该字段。

`route_trace.steps` 最多保留 16 次选号，包含未选到账号的步骤，多出的次数由 `omitted` 表示。每步记录策略和可用的统计信息，零值可省略。直接命中优先或固定账号时不统计其他候选。实际尝试明细仍通过 `GET /admin/requests/{id}/attempts` 查询。

`route_trace.target_model` 为网关目标型号。`reported_model_differs` 指规范化后名称仍不一致。`changed_provider` 表示尝试过程中更换了渠道。`prior_ms` 为最后一次尝试之前的已记录耗时之和。诊断对象不包含提示词、回复正文或未选中账号的标识。
