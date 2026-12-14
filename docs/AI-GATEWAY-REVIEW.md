# ai-gateway 全项目对照与 RelayPool 改动

对照日期为 2026-12-15。审阅基线为 [Wyl-cmd/ai-gateway 的 4d0a867](https://github.com/Wyl-cmd/ai-gateway/tree/4d0a8679463a0d7a81aba1a040084a488948abb0/)，覆盖服务入口、路由、上游适配、管理界面、存储、测试、打包和设计文档。参考项目采用 [AGPL-3.0](https://github.com/Wyl-cmd/ai-gateway/blob/4d0a8679463a0d7a81aba1a040084a488948abb0/LICENSE)。本轮在 RelayPool 现有 Go 和 Web 架构中独立实现，未引入对方源码、预设或运行时依赖。对照基于源码阅读，测试对象是 RelayPool。

## 已经落地

| 参考模块 | 值得采用的做法 | RelayPool 的实现 |
| --- | --- | --- |
| [手动目标](https://github.com/Wyl-cmd/ai-gateway/blob/4d0a8679463a0d7a81aba1a040084a488948abb0/src/gateway/mode/manual.py)和[模式路由](https://github.com/Wyl-cmd/ai-gateway/blob/4d0a8679463a0d7a81aba1a040084a488948abb0/src/gateway/mode/router.py) | 让调用者决定一次请求失败后还能尝试多少次 | 聊天新增按会话保存的“失败时不换号”。接口支持单次请求降低尝试上限。沿用原有账号、渠道和型号授权范围。 |
| [账号池](https://github.com/Wyl-cmd/ai-gateway/blob/4d0a8679463a0d7a81aba1a040084a488948abb0/src/gateway/routing/pool.py) | 让选号结果可以解释 | 在原有选号循环中统计匹配、冷却、并发占满、优先级、地域和到期策略筛选后的数量。仅统计符合权限等基本条件的账号。定向命中直接记录策略，不扫描全池。 |
| [请求追踪](https://github.com/Wyl-cmd/ai-gateway/blob/4d0a8679463a0d7a81aba1a040084a488948abb0/src/gateway/observability/trace.py)和[界面状态](https://github.com/Wyl-cmd/ai-gateway/blob/4d0a8679463a0d7a81aba1a040084a488948abb0/src/gateway/gui/state.py) | 用户能看见实际路由及变化 | 修复请求原名被覆盖的问题。日志区分原始请求、网关目标和上游报告，展示是否跨渠道以及前序尝试耗时。型号规范化后仍有差异时提示核实，版本别名也可能造成差异。 |
| [入口](https://github.com/Wyl-cmd/ai-gateway/blob/4d0a8679463a0d7a81aba1a040084a488948abb0/src/gateway/app.py)和[Anthropic 转换](https://github.com/Wyl-cmd/ai-gateway/blob/4d0a8679463a0d7a81aba1a040084a488948abb0/src/gateway/ingress_anthropic.py) | 对齐各协议的工具语义 | 保留显式关闭并行的指令，处理扁平与嵌套函数定义，修复 WorkBuddy 指定工具及强制调用的映射。测试覆盖兼容接口、Claude、Codex Responses 和 WorkBuddy 的请求构造。 |
| [上游聚合](https://github.com/Wyl-cmd/ai-gateway/blob/4d0a8679463a0d7a81aba1a040084a488948abb0/src/gateway/providers/aggregator.py)和[流式说明](https://github.com/Wyl-cmd/ai-gateway/blob/4d0a8679463a0d7a81aba1a040084a488948abb0/README.md) | 把传输状态与输出结果分开 | 对成功聊天按结束原因及输出结构标记正文、工具、截断、过滤等状态。不按字数、关键词评判内容，不改写回复，不因此换号重试，维持实时流式返回。 |
| [用量统计](https://github.com/Wyl-cmd/ai-gateway/blob/4d0a8679463a0d7a81aba1a040084a488948abb0/src/gateway/observability/tokens.py)和[数据访问](https://github.com/Wyl-cmd/ai-gateway/blob/4d0a8679463a0d7a81aba1a040084a488948abb0/src/gateway/storage/repo.py) | 解释多次尝试带来的开销 | 保留已经收到的用量和积分，包括写回客户端失败的情况。单列前序耗时，未报告的费用保持未知，避免把最后一次用量当作全程账单。 |
| [包验证器](https://github.com/Wyl-cmd/ai-gateway/blob/4d0a8679463a0d7a81aba1a040084a488948abb0/packaging/verify_package.py)和[命令行](https://github.com/Wyl-cmd/ai-gateway/blob/4d0a8679463a0d7a81aba1a040084a488948abb0/src/gateway/cli.py) | 由打包后的程序检查实际资源 | 新增 `-check`。Docker 在构建期以运行用户执行自检，另用断网只读容器验证运行期配置。 |
| [模拟上游](https://github.com/Wyl-cmd/ai-gateway/blob/4d0a8679463a0d7a81aba1a040084a488948abb0/src/gateway/demo.py)和[测试目录](https://github.com/Wyl-cmd/ai-gateway/tree/4d0a8679463a0d7a81aba1a040084a488948abb0/tests) | 不依赖真实付费账号复现错误 | 用合成账号、模拟上游、独立浏览器容器和旧库样本验证跨渠道、无候选、回复分类、工具协议、升级及界面。 |

## 沿用现有实现的部分

- [上游适配器](https://github.com/Wyl-cmd/ai-gateway/tree/4d0a8679463a0d7a81aba1a040084a488948abb0/src/gateway/providers)覆盖 OpenAI、Anthropic、Gemini、DeepSeek 等路径。RelayPool 已有兼容接口、原生适配器和账号授权体系，保留 Chat Completions、Messages、Responses 三个入口。并行工具设置只转换到已支持的目标，未假定每个渠道都能执行。
- [路由池](https://github.com/Wyl-cmd/ai-gateway/blob/4d0a8679463a0d7a81aba1a040084a488948abb0/src/gateway/routing/pool.py)将选号、占用与失败处理分开。现有轮询、加权、优先填充、自适应、会话绑定和额度组冷却继续生效。单个账号失效不能证明整个渠道不可用。
- [配置](https://github.com/Wyl-cmd/ai-gateway/blob/4d0a8679463a0d7a81aba1a040084a488948abb0/src/gateway/config.py)、[运行时装配](https://github.com/Wyl-cmd/ai-gateway/blob/4d0a8679463a0d7a81aba1a040084a488948abb0/src/gateway/runtime.py)和[设置编辑器](https://github.com/Wyl-cmd/ai-gateway/blob/4d0a8679463a0d7a81aba1a040084a488948abb0/src/gateway/gui/config_editor.py)将配置与运行状态分离。继续使用现有 JSON、环境变量、持久设置和账号加密存储，避免新增另一套密钥文件。
- [桌面窗口](https://github.com/Wyl-cmd/ai-gateway/blob/4d0a8679463a0d7a81aba1a040084a488948abb0/src/gateway/gui/main_window.py)适合本机常驻。当前 Web 控制台同时服务 Windows 和无桌面的 Docker，直接在聊天和日志页面展示相应信息。未新增 Qt、托盘进程或桌面安装包。
- [上游项目根目录](https://github.com/Wyl-cmd/ai-gateway/tree/4d0a8679463a0d7a81aba1a040084a488948abb0/)中的设计稿、第三方许可清单和构建脚本用于核对实现边界。方案文档里的设想没有当作已验证功能。未改变本项目现有提示词、预设和授权流程。

## 尚未启用的策略

| 候选项 | 启用前需要解决的问题 |
| --- | --- |
| 整个渠道自动熔断 | 先区分账号授权失败、同一网络出口故障和多个独立账号共同出现的服务故障。需要隔离地区并验证半开恢复，避免误停健康账号。 |
| 自动改用不同型号 | 型号价格、工具、上下文及数据流向可能改变。当前保留[同型号选号](MODEL-UNIFICATION.md)，不会因本次升级自动扩大范围。 |
| 跨渠道费用窗口和预算拦截 | 需要可核对的价格版本、用量单位、重试计费和缺失数据处理。现有积分、Token 与订阅额度不直接相加。 |
| 独立路由预演 | 预演不得占用并发名额、改变轮询位置或写入会话绑定。本轮先记录实际决策，避免预演结果和真实选号不一致。 |

## 如何验证

1. 在[聊天](USAGE.md)勾选“失败时不换号”。查看已结束请求的尝试链路。取消勾选后恢复服务器策略。
2. 打开请求日志并筛选“达到输出上限”，或使用管理员权限访问 `GET /admin/requests?reply_state=truncated`。查看候选数量、换号和目标型号。没有候选时也可能产生选号记录。历史数据缺少诊断字段时不回填猜测值。
3. 用 `relaypool -check` 检查当前环境，也可传 `-config` 指定配置文件。成功返回 JSON，失败以非零状态退出。不启动监听、不打开账号数据库、不调用上游。磁盘预设计数可以为零，自检不证明账号已授权。
4. 部署前按[维护说明](OPERATIONS.md)备份数据库和配套加密密钥。首次正常启动自动执行迁移 `023_request_diagnostics.sql`，仅给请求日志新增两列。自检不会执行迁移。

具体字段见 [API 文档](API.md)。本地协议和浏览器测试验证网关行为，不能替代每个厂商的真实登录和付费推理测试。
