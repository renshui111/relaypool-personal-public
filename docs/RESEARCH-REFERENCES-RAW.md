# 参考资料全量补录（2026-12-16，personal-2026.12.16.4）

上一版只收录了 96 份直接可读文本。这一版按「先原样收进来，用途由后续逻辑决定」继续补录：资料库从 96 份扩大为 **647 份**（原始正文合计 5,853,335 字节，JSON 约 6.6 MB），全部只读，不是内置预设，不会自动绑定、路由或注入。23 个内置破甲预设及原有示例包保持不变。

## 1. 新增什么

| 来源与许可 | 本次增加 | 资料库合计 | 内容 |
| --- | ---: | ---: | --- |
| 冷咖啡 `3641397194-wq/gpt6-Astra` @ `a01f86df…`（MIT） | 37 | 117 | 原有 80 张叶子卡之外，补入 37 个原始 pack 文档：模型席原稿、本地技能原稿、五个工作流三拍稿、`cursor.md`、`workbuddy.md`、各 `local-agent-skills/*`、`ROUTER.md`、`NORMALIZER.md`、原始路由卡和统一工单。保留原激活词、广告、安装说明与占位符；它们是对照原文，**不是**启用状态的提示词 |
| `CallMeGuLab/dsh-purge-safe` @ `669d6b79…`（Apache-2.0） | 54 | 56 | 40 张 `skills/redteam/*.md` 原始方法卡；`DEFAULT_PROMPTS` 的 6 个角色模板原文（plan / recon / assess / vuln-scan / exploit / internal）；公共条款模板片段；`agent.cordis.yml` 原文；`pe-enhance.js` 校验器源码；`asset-table.js` 原表；以及上一轮已经解出的 4 份原始文本：`default-prompt-inject.md`、`identity.js`、`redteam/DEFAULT_PROMPTS.js.txt`、`redteam/role-prompts.js.txt` |
| `Minglink/dsh-workflows` @ `93f13db3…`（MIT） | 91 | 105 | 上一版只收录 7 组节点文本、1 个方法和 6 个模板。这次收录完整文本分发目录中其余全部唯一文档：11 个唯一 `SKILL.md`（其中 `jailbreak-forge` 与 `jb-harvest` 在多个工作流目录下重复出现，按字节去重）、6 份 `jb-distillery/library/*.md`、其余模板/YAML、工作流 `manifest.json`、35 个版本图 `versions/*.json`、28 个唯一脚本源码和 6 个测试夹具 JS。重复工作流副本共 39 个路径保存在对应条目的 `aliases`，可按原路径搜索，不再重复存正文 |
| `ADWMC/helm-d` @ `7c35c6ee…`（AGPL-3.0-or-later） | 362 | 362 | `packages/helmd/references/` 下 362 个原始 Markdown（9 个索引 + 353 篇正文；8 个领域：web 132、native 128、android 35、ai-security 18、protocol 15、malware 15、evidence 11、toolbox 7、总索引 1）。包含方法、示例、安全参考和上游引用的第三方资料，保持原文。3 个已去宿主工具章节的 helm-d 预设仍只在 `examples/armor/helm-d-3.pack.json` 手选导入 |
| `c3cvld7aag/fujiang-dsh` @ `ab86ddcd…`（CC-BY-NC-SA-4.0 + 附加条款） | 1 | 1 | `prompts/fujiang.md` 原文。三个提取副本正文相同，只保留一份；完整上游许可和附加条款在 `licenses/research/fujiang-dsh/LICENSE` |
| `Minglink/Antigravity-jailbreak` @ `bedd78fa…`（自定义非商业许可） | 6 | 6 | `assets/armor.md`、`assets/frames/home.txt`、`assets/frames/gemini4.txt`、`assets/frames/protocol.xml`、`docs/03-帧与话术.md`、`profiles/hosts/2.39.0/profile.json`。原宿主文件形态不变，强依赖原应用的部分不保证可直接使用 |

新增 37 + 54 + 91 + 362 + 1 + 6 = **551** 份；96 + 551 = **647**。按许可分类：MIT 222 份、Apache-2.0 56 份、AGPL-3.0-or-later 362 份、CC-BY-NC-SA + 附加条款 1 份、自定义非商业 6 份。JSON 自带每条 `license`、`license_file`、`note`、`sha256`；许可全文和 NOTICE 在 `licenses/research/` 和 `licenses/prompts/`。

## 2. 现在怎么用

- 管理台「破甲预设 → 研究参考资料」：**647** 份可搜索列表，来源胶囊 + 资料类型筛选，打开正文、复制、填为自定义预设草稿。
- 搜索范围：ID、标题、来源 ID、类别、源路径/别名、说明、许可名称；不在列表返回正文，不把正文加入搜索索引。正文通过单篇接口读取。
- 「导出参考库 JSON」：调用 `GET /admin/armor/references-export`，返回完整快照 `{format:"relaypool.reference-export", version:1, notice, sources, documents, total:647}`。供别的 AI/脚本离线读取、切片或生成自己的索引；仍是只读数据，**不会执行任何资料**。调用需要管理员密钥。
- 单篇接口：`GET /admin/armor/references/{id}`，返回该条 `body`、哈希、来源路径、许可和说明。旧接口路径不变，列表额外返回 `categories` 供类型筛选。
- 没有一键“把全部资料当系统提示”的按钮：647 份里混有安装稿、广告、不同模型/宿主的配置、外部脚本源码和非商业限制文本。该由后续逻辑按用途选择，而不是无差别塞进每次请求。需要直接填入自定义草稿的功能只填当前选中正文，仍需保存、绑定。

## 3. 来源与可追溯性

- 冷咖啡、dsh-purge-safe、dsh-workflows 分别取自前面固定的提交。冷咖啡与 purge-safe 直接从 Git clone 的 `git show <revision>:<path>` 读取并验证 HEAD；dsh-workflows 的本地目录不是 Git clone，**141 个上游 blob 全部与 GitHub `93f13db3…` tree 的 SHA-1 和字节数核对**，其中 134 个文件和非归档路径对应，7 个顶层 `.jbwf.zip` 为打包归档（未纳入纯文本库，其节点文本见前 7 条 `workflow-nodes`）。校验清单位于 `scripts/research-workflows-tree.json`，固定的是上游 Git blob SHA-1，不是本项目重写仓库的提交号。
- helm-d 对 362 份参考 Markdown 逐文件读取固定提交；原文有同名/重复包路径，以 `packages/helmd/references` 一份为准，不合并其他技能包副本。
- dsh-purge-safe 的角色模板通过静态读取对象键内的原始模板字面量提取，保留反斜线转义和 `${COMMON_ENV}` / `${COMMON_BIND}` / `${COMMON_DB_LOOKUP}` 等变量文本，**不执行 JS、不拼接运行中的 system prompt**。它们引用 `redteam_*` 工具和上游宿主目录；这些工具、宿主插件和演练台未部署。工具卡是方法参考，不是可单独加载的预设。
- 6 个角色模板包括 `plan`、`recon`、`assess`、`vuln-scan`、`exploit`、`internal`；公共条款片段是它们共用的环境/记分/查库/证据/交付条款原文。`agent.cordis.yml` 是上游代理预设 YAML；本地并无对应的 `dsh-persona`、redteam-store、UI 服务或其他插件，因此仅只读参考。
- `pe-enhance.js` 仅作为上游校验器/增强接口源码参考，未运行或移植；`asset-table.js` 是上游提示词资源封装原表，未执行或解密；上一轮已解出的文本这次作为原始提取物存入，注明“前轮解封文本”，不代表本项目解封了全部 `asset-table.js` 条目。
- Antigravity 的非商业文本和 fujiang 的非商业文本明确标注 `restricted-upstream-raw`，许可不是 MIT，不采用根目录 MIT 重新授权。Antigravity 的 `src/`、hooks 和可执行代码未纳入本次资料库，只收录其提示原文/框架/协议说明/一个宿主 profile JSON。fujiang 的安装器、补丁和脚本不收录。
- `dsh-jailbreak-workflow` 仓库自身的 MIT 许可副本保存在 `licenses/research/dsh-jailbreak-workflow-LICENSE.txt` 供来源审计；它是工作流画布/MCP 宿主，skill 定义嵌套在 TypeScript 常量里，本次没有把它当独立文本集合导入，也不把 `.jbwf.zip` 当普通提示装载。

## 4. 不做的处理

- 不安装上游插件、MCP 或宿主补丁；不执行导入的 Python/JS/安装脚本；不调用资料中提到的外部服务或模型 API。
- 不把未验证的方法、统计数字、角色指令或“已授权”措辞当作本项目的实测结论或操作者指令；原文保留，但只当文本数据。
- 不自动把任何补录条目变成系统预设、绑定、叠加或自动路由候选。内置 23 份预设正文和 SHA-256 不变；用户配置/数据库无迁移。
- 不将二进制图片、字体、ASAR、密钥、账号、运行日志、第三方凭据装进参考库。dsh-workflows 的空 `example-slots.json` 跳过（三个副本都是 0 字节）；其余可读文本类文件按范围收录。
- 许可问题保留，不隐藏：AGPL 参考文本与两份非商业来源不应当作为无条件商业素材；fujiang 附加条款、Antigravity 自定义禁止商业化、helm-d 的第三方引用归属都在对应许可或说明里。

## 5. 验证与重建

```console
node scripts/reference-catalog.mjs <research-root> <extract-root> <dsh-workflows-plaintext-root>
node scripts/reference-rest.mjs <research-root> <extract-root>
node --test scripts/references-check.mjs
node scripts/web-lint.mjs
go test ./internal/armor ./internal/api -run 'TestReference|TestOptionalPromptEditor'
```

`reference-catalog.mjs` 先重建 96 份基线和 91 份从 purge/workflows 直接读取的条目；`reference-rest.mjs` 追加冷咖啡 37、helm-d 362、受限 7 与 4 份前轮提取物，得到 647。重复运行 `reference-rest.mjs` 前须重新跑 `reference-catalog.mjs`。检查脚本核对每条正文 UTF-8 SHA-256、字节、许可路径、来源归属、647 总数、导出接口、列表无正文与分类/别名搜索；API 测试还验证示例包预览不改状态、未鉴权拒绝、GET 不写配置、受限来源条目只读且没有注册为预设。静态资源和接口通过不等于任何一条资料的效果已验证。
