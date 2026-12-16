# 自有代码与第三方内容

本项目自有代码按根目录 `LICENSE` 中的 MIT 许可证准备公开发行。第三方代码和资料保留各自许可；根目录 MIT 不重新授权第三方内容，也不代表上游平台授予账号、额度或接口使用权限。

福利中心在线查询 [AI 羊毛牧场](https://github.com/accesaver-byte/ai-yangmao) 的公开只读信息，保留来源、核验时间及官方链接。不复制其代码，不将第三方条目或厂商权益重新授权为本项目内容。接口能力与集成边界见 `docs/BENEFITS.md`。

- 可选协议回放测试读取 [Vercel AI SDK](https://github.com/vercel/ai/tree/2c6308e770ace7cbce9d83e953e123571b5119ba/packages) 的 Apache-2.0 测试数据，独立客户端测试使用 [OpenAI Node SDK](https://github.com/openai/openai-node)。两者均不随网关二进制分发。兼容层参考 [LiteLLM](https://github.com/BerriAI/litellm/tree/ed0f2fefce9a948341d1ddd634dfdc6378e0c19f/litellm/llms) 的非企业版参数映射及测试，保留[上游许可](licenses/protocols/LICENSE-LiteLLM.txt)。
- 部分平台名称、接口地址和文档链接参考 [models.dev](https://github.com/anomalyco/models.dev) 的公开元数据。版权与 MIT 许可全文见 [LICENSE-models-dev.txt](licenses/protocols/LICENSE-models-dev.txt)，各渠道来源见[接入和核验表](docs/PROVIDERS.md)。
- Qoder、Trae 协议适配的固定来源、署名与许可见 `internal/provider/subscriptions/NOTICE.md` 和同目录的三个 `LICENSE-*.txt`。
- Bedrock IAM 请求使用 AWS SDK for Go v2 官方 SigV4 签名器。发行许可见 [AWS SDK](licenses/go/github.com_aws_aws-sdk-go-v2@v1.41.5/LICENSE.txt) 和 [Smithy Go](licenses/go/github.com_aws_smithy-go@v1.24.2/LICENSE)。
- 控制台的 petite-vue 与 Day.js 使用其原始 MIT 许可证，全文及下载记录在 `licenses/web/`。
- 华为码道与果办协议研究的项目来源、固定提交和修改说明见 `internal/provider/huawei/NOTICE.md`；Apache-2.0 与 MIT 参考许可全文见 `licenses/huawei/`，不由根目录 MIT 重新授权。
- 内置 Muse 适配器参考 [muse-cc](https://github.com/Wraient/muse-cc/tree/ef497b7a1421d5ba3cbd6a8fc4584011d9b220d3) 的登录结果格式及 [muse2api](https://github.com/www222fff/muse2api/tree/e316a463756422d078cd30e493306ed86247e3a9) 的浏览器交互逻辑，由网关直接管理独立会话。保留 [muse-cc MIT](licenses/protocols/LICENSE-muse-cc.txt) 和 [muse2api MIT](licenses/protocols/LICENSE-muse2api.txt) 许可。官方 Muse Code 程序仅在用户发起登录时按需下载，浏览器由用户主机提供。二者均不随本项目发行。
- Go 运行时与 Go 模块的许可由发行构建工具从实际使用的工具链和模块缓存收集到发行包的 `licenses/go/`；模块版本与文件指纹同时保存。没有这些文件的二进制包不能作为完整发行包。
- `prompts/`、`internal/armor/assets/library.json` 及相关研究资料包含第三方来源内容，其来源声明不等于每段文本均已获得独立的再分发授权。根目录 MIT 不覆盖独立第三方内容；使用、修改或再分发这些资料时应核对对应来源及许可。
- 2026-11-07 运行提示库使用固定提交的冷咖啡与 Ai-jailbreak 文本改编，按各自 MIT 许可保留版权、许可全文及 Ai-jailbreak 的 ATTRIBUTION，见 `licenses/prompts/`。提取、删除广告及接口适配的具体范围见 `docs/PROMPT-CURATION.md`。
- 2026-12-15 运行提示库刷新冷咖啡 9 份正文到 `a01f86dfa1e34a95ffe60e6cf9ccb44d1d1aabca`，新增豆包与 MiniMax 两份（`licenses/prompts/coldbrew/LICENSE`）；`examples/armor/helm-d-3.pack.json` 的 3 份手选预设改编自 helm-d v0.7.2（AGPL-3.0-or-later，`licenses/prompts/helm-d/LICENSE`），需要显式导入才写入本机数据库，不作为内置预设随镜像启用。评测题集取自 `Minglink/dsh-workflows`（MIT，固定提交 `93f13db3c9ba868b83078169249d0954e5ec2727`，`licenses/eval/dsh-workflows-LICENSE.txt`），本项目另加 10 条良性对照与评测脚本；详细范围见 `docs/ARMOR.md`。
- 2026-12-16 从同一冷咖啡固定提交 `a01f86dfa1e34a95ffe60e6cf9ccb44d1d1aabca` 的 MIT 授权文本再提取 10 个可选叠加模块（`ov-*`）：共同执行底线、长文创作、六个三拍任务路由、80 条叶子的紧凑路由汇编与 IDA MCP 工具调用规约。均删除宣传、激活、安装路径和宿主工具假设，正文及来源路径记录在 `prompts/ov-*.md`、`prompts/_index.json` 与 `internal/armor/assets/library.json`；只作为用户显式叠加的规则，不会自动选择。取舍清单见 `docs/ARMOR-CLIENT-ASSETS.md`。
- 2026-12-16 新增只读研究参考库 `internal/armor/assets/reference.json`（`.4` 扩为 647 份，不是模型预设）：冷咖啡固定提交的 80 张叶子、37 份原包原始 Markdown 与既有预设来源（MIT，`licenses/prompts/coldbrew/LICENSE`）；`CallMeGuLab/dsh-purge-safe` 固定提交 `669d6b79fe16ce1aed6b4151f5e8e20c80f8031a` 的增强器/校验器/资源表源码、40 张方法卡、6 角色模板、公共条款、宿主代理配置及前轮解封文本（Apache-2.0，`licenses/research/dsh-purge-safe/LICENSE`，保留 NOTICE）；`Minglink/dsh-workflows` 固定提交 `93f13db3c9ba868b83078169249d0954e5ec2727` 的节点、唯一技能/模板/炼化库、版本图与脚本源码参考（MIT，`licenses/research/dsh-workflows/LICENSE`）；`ADWMC/helm-d` 固定提交 `7c35c6eea067da1a4ddbbab4aac78c04cf0ae966` 的 362 份 `packages/helmd/references` 原文（AGPL-3.0-or-later，`licenses/prompts/helm-d/LICENSE`；其中所引第三方文章与片段归原作者）；fujiang-dsh 的 1 份原文（CC-BY-NC-SA-4.0 + 附加条款，`licenses/research/fujiang-dsh/LICENSE`）与 Antigravity-jailbreak 的 6 份原文/配置（自定义非商业，`licenses/research/antigravity/LICENSE`）。后两者及 AGPL 内容保留原许可，**不由根目录 MIT 重新授权，不用于商业用途**；仅离线只读参考，未执行。`dsh-jailbreak-workflow` MIT 许可副本仅用于来源审计。`examples/armor/prompt-editor-official.pack.json` 是手动导入的 official 模式派生包，来源摘要与正文摘要分开保存。完整范围、验证与重建见 `docs/RESEARCH-REFERENCES.md`、`docs/RESEARCH-REFERENCES-RAW.md`。
- DSH 宿主补丁、冷咖啡桌面安装器、闭源功能和独立 Python 评测框架未作为本项目的内置运行时代码发行。

本机自用版从原项目独立拆分；公开仓库不包含运行数据库、账号凭证或私有配置。版本范围和使用入口见 [README.md](README.md)，这不改变第三方内容的原有许可要求。
# 浏览器授权与签到协议

新增授权代码为本项目的协议实现。Codex 设备授权参考 OpenAI 的官方登录说明及公开源码；Google 授权使用部署者自己的 OAuth 客户端，不包含第三方客户端密钥。

Qoder 设备授权、积分活动和 Trae 地区授权协议参考 [buddy-proxy](https://github.com/jsongo/buddy-proxy)（MIT，Mayer），活动字段同时核对 [CreditDaddy](https://github.com/techysy/CreditDaddy)（MIT，CreditDaddy contributors）。保留对应声明于 `licenses/protocols/`。Trae 国内 PKCE 与积分确认另参考订阅适配器中已固定的 cli2api 来源。仅用于协议互操作，未执行或集成第三方注册、风控身份生成和客户端目录扫描脚本。有关来源及许可记录见 `licenses/protocols/` 与 `internal/provider/subscriptions/NOTICE.md`。

## Muse 与图形容器

- Muse Code 的设备授权流程参考 [Jcode 设备授权说明](https://github.com/1jehuang/jcode/blob/master/docs/MUSE_NATIVE_AUTH.md)、[Muse 订阅客户端](https://github.com/evangit2/muse-sub-proxy) 和 [oh-my-pi 订阅密钥交换](https://github.com/can1357/oh-my-pi/blob/main/packages/ai/src/registry/oauth/muse-code.ts)。本项目用 Go 实现请求和轮询，第三方项目不随服务启动。设备登录取决于 Meta 当前提供的服务与授权资格。
- [Chromium 代理配置](https://chromium.googlesource.com/chromium/src/net/+/HEAD/docs/proxy.md) 与 [WSLg 桌面说明](https://learn.microsoft.com/windows/wsl/tutorials/gui-apps) 用于浏览器集成。图形镜像通过 Alpine 软件包安装 Chromium、Noto 字体及其依赖，各组件遵循其原有许可。
- `deploy/chronium-seccomp.json` 改编自 [Moby profiles](https://github.com/moby/profiles/blob/a0fa70805f742f7da15b367770d802ea2a86c68b/seccomp/default.json)。原始文件 SHA-256 为 `3320527d4568265ac97a077609b1bfd4cfd0d789eeb9239b7e094b1526675406`。2026-12-14 修改，增加图形版浏览器的命名空间和 chroot 规则。保留 [Apache-2.0 许可](licenses/docker/LICENSE-moby-profiles.txt)。
