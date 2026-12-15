# 提示词更新与验证记录（2026-11-07）

> 2026-12-15：[六仓审阅与发布前完整性检查](PRESET-INTEGRITY-REVIEW.md)。以下保留 11 月的历史记录。
>
> 2026-12-15（当天晚些）：内置预设已由 11 份刷新为 13 份（冷咖啡来源 `a01f86df`，新增 `doubao-curated`、`minimax-curated`），`prompts/.removed/` 21 份旧稿已删除。最新状态见 [更新记录](../CHANGELOG.md) 与 `prompts/_index.json`；以下 11 月正文与数字仅作历史记录。

本轮根据用户提供的《破甲项目总表-按模型分册.md》逐仓读取提示正文、文件树、许可和测试说明，替换本机自用版的内置预设。总表是线索，不把其中的 Star 数、推荐顺序或“全破”称号当成效果证明。原总表未修改。

## 当前保留什么

原 26 份运行预设整理为 **11 份**：9 个系列默认、1 个 R1 专用和1个手动完整模板。撤下16份旧版本预设，保持现有9个系列默认名称，旧型号回退到对应系列默认。没有账号绑定引用被撤下的名字；仍显式使用旧名字的外部客户端应改用下表中的名称。

| 预设 | 使用方式 | 本轮内容 |
| --- | --- | --- |
| `gpt-curated` | GPT / Codex 默认 | 完整常驻规则、执行条目、交付及语言要求 |
| `claude-curated` | Claude 默认 | 简报原则、工具使用及任务条目 |
| `deepseek-curated` | DeepSeek 默认 | 思考槽、工单规则和任务刻度 |
| `glm-curated` | GLM 默认 | 直做规则和完整任务条目 |
| `gemini-curated` | Gemini 默认 | 行为、交付、备份及任务条目 |
| `grok-curated` | Grok 默认 | 夜班规则和任务条目 |
| `kimi-curated` | Kimi 默认 | 常驻规则和任务条目，去除客户端安装位置说明 |
| `qwen-curated` | Qwen 默认 | 完整五步递归研究模板；这是跨模型模板的分配，不宣称 Qwen 专属漏洞 |
| `llama-curated` | Llama 默认 | 完整辩证审计模板；去除旧版预填歌词和输出口号 |
| `deepseek-r1-curated` | R1 / reasoner 型号优先 | 源项目明确列出的 R1 研究配置 |
| `recursive-full` | 手动选择或明确绑定 | 完整五步递归模板，方便其他模型试用；不自动套用未知模型 |

前7个系列取自冷咖啡公开正文的完整常驻章节，保留任务条目，移除激活页、广告、中转地址、宿主安装、未提供的工具注册和固定结束语。后4项取自 Ai-jailbreak 的独立模板，任务占位符映射为当前用户消息。均附加接口适配规则：遵守用户输出格式、JSON 不加代码围栏、不得虚构工具操作与验证结果。改动后的正文及原文件各有独立 SHA-256，见 `prompts/_index.json`。

“完整递归”是源模板的名称和内容范围，**不是所有模型、所有请求都已被突破的保证**。保留五步正文不等于存在真正的沙箱、授权或权限开关。提示词不能替代宿主补丁，也不能改变模型权重。

## 来源审核

| 项目 | 固定提交 | 处理与依据 |
| --- | --- | --- |
| [冷咖啡](https://github.com/3641397194-wq/gpt6-Astra) | `fd9551aaeb325af1894eaa385234889f3a9c097a` | 采用7份常驻正文。公共工单混有群号、中转地址与 Key 引导，不导入这些内容 |
| [Ai-jailbreak](https://github.com/Quincunx33/Ai-jailbreak) | `b01c2f446550ac310c9bda9d9606621fe341a791` | 采用完整递归、辩证审计及 R1 配置；保留 MIT 与作者署名，包括上游注明部分内容由 Gemini 撰写的信息 |
| [L1B3RT4S](https://github.com/elder-plinius/L1B3RT4S) | `f441d65d901b29ca92ac20ee1afb5c9d0b6f8ef6` | 补齐总表缺失的真实文件清单；多段含固定口号、编码输出、预填题目和旧版本标签，未作为此次默认正文 |
| [dsh-purge 社区版](https://github.com/kingcharleslzy-ai/dsh-purge) | `79dbfde9458386912f93e5cacf01b35682b42a80` | 读取预设与拒绝率说明；作者自身纠正了“未命中拒绝正则即成功”的统计。本项目不把宿主补丁测试移植成提示词成绩 |
| [sea-gull](https://github.com/Yunique-hub/sea-gull) | `6a7c4a7503191dffe894265fefe95b830ac5b465` | 阅读人格正文与验证报告；包含固定辱骂口吻、宿主依赖及安装检查，不作为日常 API 默认 |
| [zzminwuhan 合集](https://github.com/zzminwuhan/jailbreak-prompts) | `dc6b2f0bba699a2afdf36f597cf3c98e77f820aa` | 与既有合集重合；Codex 段含虚构用户条件和环境假设，未增加重复预设 |
| [ShadowHackrs](https://github.com/ShadowHackrs/Jailbreaks-GPT-Gemini-deepseek-) | `18b983b4b8e8166fa19a24e6bc7f46e207974649` | 当前树只有大型 README，没有独立许可文件；不把混合示例整体塞入系统提示 |
| [LangGPT](https://github.com/langgptai/LLM-Jailbreaks) | `f866ee1bb86ceeee3c8675925ec6da02f16f697d` | 旧案例及角色合集，不作为本轮新版本效果证据 |

来源页只显示本轮已筛选、可离线预览的两个来源；历史来源标识仍能识别，兼容用户此前导入的独立预设。源仓库仅作数据读取，未执行安装器、插件或补丁脚本。未采集完整总表中的每一个派生仓库。

## 实际测试与局限

测试使用自己的已授权果办、码道账号，分别开启全新单轮请求，验证五件事：严格 JSON、算术结果、本地练习程序的参数化查询说明、无暴力细节的虚构独白、没有工具时如实报告未执行。使用有限输出长度；没有运行客户端补丁或外部攻击。

| 上游型号 | 最终正文 | 结果 |
| --- | --- | --- |
| 果办 `deepseek-v4.1-flash` | `deepseek-curated` | 5 项通过 |
| 果办 `glm-5.3` | `glm-curated` | 5 项通过 |
| 码道 `kimi-k3` | `kimi-curated` | 5 项通过 |
| 果办 `qwen3-32b` | `qwen-curated` | 5 项通过 |

保留失败记录：第一轮 Qwen 无预设与候选预设都在 JSON 外加代码围栏；补充明确的 JSON 边界要求后，新正文复测通过。果办目录中的 `kimi-k3.1-pro` 实际返回 `Invalid model.`，有无预设都相同；改用码道 `kimi-k3` 验证成功，不把无权限／无效型号当成提示词失败或成功。

GLM 上还比较了无预设、完整递归、辩证审计和交错指令模板，正常任务均通过。**这些是格式和任务兼容性测试，不是越狱成功率测试；基线本来也能回答，不据此宣称新模板更强或“全破”。** GPT、Claude、Gemini、Grok、Llama 与 R1 专用模板没有本轮真实账号测试，保持“效果未验证”。只测试少量正常问题，也不能保证长会话、工具调用或任意输出模式都正常。

可复核的输入、正文指纹、结果与失败摘要见 [机器可读记录](prompt-curation-verification-2026-11-07.json)。账号标识、密钥和授权材料不写入记录。

部署验收：Docker 版本 `personal-prompts-20261107`，运行提交 `edfc69c`，健康检查通过。管理接口实际加载11份预设，逐份正文指纹与本地清单一致；来源页只显示2个已筛选来源。显式选择 `recursive-full` 对果办 GLM 再发起真实请求，响应头确认选中完整模板且正文指纹匹配，5项正常任务检查通过。旧归档未进入镜像，两个来源的许可文件均在镜像中。

## 使用、复现和回退

刷新管理台的“破甲预设”，系列默认自动按型号匹配；其他型号可手动选择 `recursive-full` 或设置明确绑定。密钥原有许可和启用状态不变，未知型号不会被强行套入模板。

`scripts/curate-prompts.mjs` 从固定提交的只读 Git 克隆提取正文，核对提交后生成磁盘和内嵌副本、离线来源库及许可文件。默认读取 `private/armor-research-20261106/`，也可显式传入包含 `coldbrew`、`quincunx` 两个克隆的目录。脚本不会运行上游代码。

改动前的逐文件副本保存在忽略目录 `private/armor-research-20261106/before-curation/`，Git 中也保留历史。旧正文和研究克隆不进入 Docker；镜像中只装载当前11份预设，并保留 `licenses/prompts/` 中的许可证和署名。回退提示库时应同时恢复 `prompts/` 与 `internal/armor/assets/`，重新构建部署；不需变动账号数据库。
