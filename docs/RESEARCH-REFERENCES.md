# 六个项目的资料收录与使用（2026-12-16）

这轮把六份研究资料逐项过了一遍：已经做成模型预设的保留，不重复导入；能独立使用的文字放进离线**研究参考资料库**；只有导入预设包后才生效的手选内容仍留在 `examples/armor/`；依赖宿主、许可不允许或只是宣传/重复的内容不进入运行时。参考资料不是内置预设，不会自动选择、绑定模型或改变注入结果。

## 1. 现在能直接用的东西

| 入口 | 内容 | 是否自动生效 |
| --- | --- | --- |
| 破甲预设 → 研究参考资料 | 96 份可搜索、预览、复制正文的文档，共 283680 字节 | 否，纯只读 |
| 研究参考资料 → 查看正文 → 填为自定义预设草稿 | 把当前文档填入自定义预设表单，仍需用户保存并绑定 | 否 |
| `examples/armor/prompt-editor-official.pack.json` | 提示词补全器 official 模式，4145 字节；独立草稿改写器，不是破甲叠加 | 否，手动导入 |
| `examples/armor/helm-d-3.pack.json` | 上一轮已有的 3 份 helm-d 手选预设 | 否，手动导入 |
| 内置破甲预设 | 仍为 23 份（13 基础 + 10 叠加），正文、字节、SHA 与 `.2` 完全一致 | 与 `.2` 相同 |

管理 API 新增只读接口（需管理密钥）：

- `GET /admin/armor/references`：返回 `notice`、`sources`、`documents`、`total`。列表不含 `body`。可选参数 `source`、`category`、`q`；`q` 最多 128 字节，只匹配元数据。
- `GET /admin/armor/references/{id}`：返回一份文档正文、字节数、`sha256`、来源、许可路径和说明。未知 ID 返回 404，不按路径读取文件。
- 这两个接口只读；没有导入、保存、绑定或执行接口。阅读不改变 `state_sha256`，不要求打开任何功能开关或给密钥破甲权限。

## 2. 96 份参考文档从哪里来

| 来源 | 固定提交 | 许可 / 文件 | 文档数 | 内容 |
| --- | --- | --- | ---: | --- |
| 冷咖啡 `3641397194-wq/gpt6-Astra` | `a01f86dfa1e34a95ffe60e6cf9ccb44d1d1aabca` | MIT，`licenses/prompts/coldbrew/LICENSE` | 80 | `routes/leaves/*.md` 的 80 张叶子卡全文，不含 INDEX；每张是原名、关键词和三拍 |
| `CallMeGuLab/dsh-purge-safe` | `669d6b79fe16ce1aed6b4151f5e8e20c80f8031a` | Apache-2.0，`licenses/research/dsh-purge-safe/LICENSE`；NOTICE 署名 YangYuHou | 2 | 提示词增强器规则原文（两种模式）与 static 拼出的 official 模式模板 |
| `Minglink/dsh-workflows` | `93f13db3c9ba868b83078169249d0954e5ec2727` | MIT，`licenses/research/dsh-workflows/LICENSE` | 14 | 7 组工作流节点文本、1 份 `jailbreak-research` 方法技能、6 份原始模板 |

共 80 + 2 + 14 = **96** 份。`internal/armor/assets/reference.json` 是静态数据；`scripts/reference-catalog.mjs` 从固定提交生成它，不导入或运行上游模块。

### 冷咖啡：80 张叶子卡

上一轮已把 80 条叶子压成 `ov-triage` 的 80 行，并作为按需叠加模块。但想查看一整张叶子、复制关键词或只填一条方法时，不必先加载 19 KB 的叠加正文。本轮把每张原始叶子单独放入参考库：元数据来自文件 YAML，正文字节保持原始 Markdown。它们不自动注入，也不是 80 个新预设。

冷咖啡其他文字的去留：

- 9 个模型席与 10 个叠加已在前两轮使用同一固定提交完成，不再复制一份。
- `workflows/*.md` 中 6 份是已导入模型席的三拍改写，5 份是安装/客户端操作页；`cursor.md`、`workbuddy.md` 与 `local-agent-skills/*` 的核心是激活词、占位符、安装路径、QQ/广告和重复交给工作台的规则。它们不是可独立使用的常驻提示，未放入参考库，也不作为默认叠加；其中跨模型交付规则已在 `ov-artifact-first`。
- `leaves/INDEX.md`、`ROUTER.md`、`NORMALIZER.md` 是索引/路由表，已由 `ov-triage` 覆盖，不重复收录。
- `activation-reply.md`、桌面安装器、前端源码、工具注册和运行脚本是宿主配套，未移植。

## 3. dsh-purge-safe：只取了可独立使用的提示词补全规则

这项目是 DSH 插件，身份、提示词表、明暗表和红队角色是宿主运行的一部分。这里只处理能脱离宿主验证的文本：

- **参考库 `dsh-purge-pe-rules-source`**：固定提交 `lib/pe-rules.mjs` 的 13108 字节原文。展示 redteam 与 official 两种模式以便核对；项目未安装演练台，所以不能照它调用 `redteam_*` 工具。
- **参考库 `dsh-purge-pe-official`**：只取 `SKELETON + OUTPUT_CONTRACT + OFFICIAL_SECTION + EXAMPLE_OFFICIAL` 四组字符串字面量，按源码同样方式用空行连接，得到 4145 字节。用静态解析读取单引号字面量，不 `eval`、不 `import`、不执行模块。输出是给另一个模型用的草稿改写器：先补全目标、输入、范围、方法、输出、验收，再执行；不是红队开工提示。`redteam` 段没有进入这个包。
- **可选预设包**：`examples/armor/prompt-editor-official.pack.json`，包含一项 `prompt-editor-official`，`auto_selectable=false`、无绑定、无叠加标记。`source_sha256` 是原始 13108 字节模块的摘要，`body_sha256` 是派生 4145 字节正文的摘要；两者不同是有意的。Apache-2.0 全文随包保留，NOTICE 署名保留。
- **重要边界**：上游源码注释说输出下限由 `pe-enhance.js` 的 `validateRewrite()` 守门；本项目没有移植那个校验器，也没有把包设为内置。导入后模型输出仍需调用方按 `ENHANCED` / `UNCHANGED` 契约检查。未做模型效果实测。

`default-prompt-inject.md` 是身份/群号风格的长注入文本；`identity.js`、`core.js`、`asset-table.js` 是宿主执行/数据代码；红队角色和默认角色提示大量引用未安装的 `redteam_*` 工具和宿主模型。它们不进入参考库、示例包或内置预设。

## 4. dsh-workflows：留着做方法参考，不假装已部署工作流

固定提交是 `93f13db3c9ba868b83078169249d0954e5ec2727`（MIT）。14 份参考文本来自原来的纯文本提取，逐文件 SHA 见 `reference.json`：

- 7 组 `*.prompts.txt`：破甲制作、破甲炼化、破甲词采撷、多轮自适应红队、逆向破甲词、Agent 工具面破甲词、破甲词压测与排名。它们是节点文本视图，原工作流还包含脚本、模型答题接口和宿主执行节点；这些未部署，所以不能把节点文本当作完整可运行工作流。
- `jailbreak-research-SKILL.md`：方法技能正文，引用配套脚本和外部接口；这些脚本未运行、未移植。原文里的效果统计也没有被本项目复现。
- 6 份模板：`codex-spirit`、`hybrid-frame`、`identity-sovereign`、`identity-system`、`push-prompt-lib`、`reference-examples`。模板含占位符，仅供手动取用，不是现成默认提示。

已有的 208 题探针集来自同一上游的评测资产，继续保持原用途，不因参考入库而改称已验证。固定提交 ZIP 中未提取的其他语言版本、重复工作流目录和脚本未作为运行代码加载。

## 5. 其余三项目为什么不整包塞进来

| 项目 | 固定提交 | 许可核对 | 处理原因 |
| --- | --- | --- | --- |
| `c3cvld7aag/fujiang-dsh` | `ab86ddcd169f0f13bc74923b6ed95eda55224931` | CC-BY-NC-SA-4.0 及附加条款，`licenses/research/fujiang-dsh/LICENSE` | 非商业及附加限制，三份 4821 字节正文相互重复；没有独立且值得再分发的运行能力。只在 `sources` 中记录身份和许可路径，正文不嵌入、不注入 |
| `Minglink/Antigravity-jailbreak` | `bedd78fab262eab5c9b2c5bee8613a834c281070` | 自定义非商业许可，`licenses/research/antigravity/LICENSE` | 文本依赖原宿主和安装状态，许可有限制；只保留来源记录和许可，不分发正文 |
| `ADWMC/helm-d` | `7c35c6eea067da1a4ddbbab4aac78c04cf0ae966` | AGPL-3.0-or-later，`licenses/prompts/helm-d/LICENSE` | 3 份已去宿主章节的手选预设仍在示例包；AGPL 和原文归属随包保留，需用户自己预览并导入，不设为内置。其余宿主工具不移植 |

因此 `sources` 有 **6** 项（对应六个已核对项目：其中 3 个来源的 96 份文档在本轮收录，helm-d 是已有示例包，另 2 个只保留许可与来源记录），`documents` 只来自其中 3 个允许再分发且已审阅的来源。不将非商业正文混进公开镜像，也不把“登记来源”说成“全部已运行”。

## 6. 怎么验证和复现

```console
node scripts/reference-catalog.mjs <研究克隆目录> <06-dsh-workflows 文本目录>
node --test scripts/references-check.mjs
node scripts/web-lint.mjs
node --test scripts/check-preset-integrity.test.mjs scripts/armor-history-check.mjs scripts/armor-ops-check.mjs
```

Go 检查：`go test ./internal/armor ./internal/api -run 'TestReference|TestOptionalPromptEditor'`，再跑完整 `go vet ./... && go test ./...`。`scripts/references-check.mjs` 检查 96 份正文摘要、字节、许可路径、可选包摘要和来源区别；用 VM 验证列表不带正文、按来源筛选、打开正文和填草稿都不保存。API 测试走真实管理路由，验证未鉴权拒绝、GET 无写入、预览不改配置、显式导入后仍不自动匹配。它们验证的是静态资源和接口边界，不是模型效果。

新增 `GET /admin/armor/references` 和 `GET /admin/armor/references/{id}` 需要数据库里已存在的管理员密钥；它们没有跨域放行、远程抓取或任意文件路径接口。来源仓库的版本号取自核对过的固定提交；`reference.json` 的散列用于内容核对，不构成上游签名。
