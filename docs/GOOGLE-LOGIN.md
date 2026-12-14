# 浏览器登录与 Google 授权

在账号池点击「接入账号」，再点平台即可启动。快捷入口按平台默认地区、自动名称和全局网络设置运行。需要单独指定地区、模型或代理时先打开「高级设置」。授权页面由浏览器打开，网关固定代理仅影响网关侧请求和支持该功能的内置浏览器。取消未完成的新增授权会清理临时账号，重新授权成功前保留旧凭证。

| 渠道 | 仍需本人完成的操作 |
| --- | --- |
| WorkBuddy、Qoder、果办 | 在官网确认登录，返回账号池等待自动保存 |
| Codex | 在官方页面确认设备码 |
| Trae 国内、Trae 国际、OpenRouter、Claude | 本机尝试自动接收回调。浏览器未返回时可按页面提示回填本次授权结果 |
| 码道 | 官方门户使用 127.0.0.1 的 12800 端口。根据页面提示回填完整回调，有些账号需要分两步 |
| Grok | 需要获准使用的 xAI OAuth 客户端。网关可预设 `RELAYPOOL_GROK_OAUTH_CLIENT_ID` 和可选的 `RELAYPOOL_GROK_OAUTH_CLIENT_SECRET`，也支持 API Key |
| Muse App、Muse Code | 在网关主机登录或按提示确认设备码。参见 [Muse 配置](MUSE.md)。从外部桥接切换为内置登录前会提示确认 |
| Gemini、Antigravity | 按下文在 Google 页面确认登录。上游服务可能限制第三方客户端和特定账号 |

## Google 默认方式

使用 Compose 构建的 `google-login` 镜像包含固定摘要的 [Google Cloud CLI](https://docs.cloud.google.com/sdk/gcloud/reference/auth/application-default/login)。直接执行 docker build 时应指定 `--target google-login`。不需要 CLI 时可设置 `RELAYPOOL_BUILD_TARGET=minimal`。本地运行网关时，可将 `RELAYPOOL_GCLOUD` 指向可执行程序的绝对路径。

1. 选择 Gemini 或 Antigravity。无需事先提供客户端 ID、密钥、项目或模型。核对 Google 页面上的应用和权限。此方式请求 openid、邮箱和 cloud-platform 范围，可能涉及该账号有权使用的其他云资源。只在信任网关且接受所列范围时继续。
2. 将 Google 页面显示的一次性授权码粘贴到本次授权面板，点击保存。不要提交密码、短信验证码或已有凭证文件。授权码和回调地址请勿分享。
3. 网关通过 loadCodeAssist 查询 Google 分配的项目。若没有分配，请先在官方客户端完成首次开通，或在高级设置中指定有权使用的项目。网关不会自动创建项目、接受新条款或启用付费服务。
4. 授权后，Gemini 从 retrieveUserQuota 的模型分组读取型号、剩余百分比和重置时间，Antigravity 查询 fetchAvailableModels。上游没返回目录时，可以在详情里补充型号。项目、模型、额度和实际推理权限是独立的，请按需在详情中测活。测活可能消耗额度。

每个 CLI 会话使用独立的临时目录和空配置，最多同时 3 个，10 分钟过期。结束后清理临时目录，仅在账号凭证中加密保存续期所需信息。不会扫描主机现有登录。CLI 方式使用 HTTP(S) 代理，其他代理可使用自有 OAuth 客户端。Google 已撤销的授权需要重新登录。

## 自有客户端自动回调

在网关配置 `RELAYPOOL_GOOGLE_OAUTH_CLIENT_ID` 和对应的 `RELAYPOOL_GOOGLE_OAUTH_CLIENT_SECRET`（如需）。按平台覆盖时，将变量中的 GOOGLE 改为 GEMINI 或 ANTIGRAVITY。优先级为单次高级设置、平台设置、通用设置、CLI。不同来源的 ID 和密钥不混用。密钥请勿加入版本控制。

自有客户端需允许本机回调 `http://127.0.0.1:<浏览器访问端口>/auth/callback`。默认端口 8787。本机浏览器可以直接接收回调，保留手动回填。远程访问时浏览器的回环地址可能不指向网关。

## 参考与验证

项目识别参考 [Sub2API Gemini](https://github.com/Wei-Shaw/sub2api/blob/b0d97176144fddc6e860a011bb43e10397650165/backend/internal/service/gemini_oauth_service.go#L919-L1019)、[Sub2API Antigravity](https://github.com/Wei-Shaw/sub2api/blob/b0d97176144fddc6e860a011bb43e10397650165/backend/internal/service/antigravity_oauth_service.go#L338) 和 [CLIProxyAPI](https://github.com/router-for-me/CLIProxyAPI/blob/4481f79016da72643d06e06989b570cef92de95e/sdk/auth/antigravity.go)。另见 [Gemini CLI 的授权条件](https://geminicli.com/docs/get-started/authentication/)和[额度响应结构](https://github.com/google-gemini/gemini-cli/blob/1ae374fd57f77d95d0860c506b7e0c235cc0e085/packages/core/src/code_assist/types.ts)。

使用测试镜像运行 `./scripts/test-google-login.ps1 -Image relaypool:google-oauth-check -Console -PublicLogin`。脚本使用独立临时容器和随机端口。Console 使用本机 Edge 验证快捷按钮、账号详情与错误恢复。PublicLogin 会申请临时登录会话并取消。测试不会完成真实账号授权。令牌交换、项目、额度、重新授权和续期由 Go 测试模拟上游。
