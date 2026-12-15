# 预设发布完整性与六仓审阅（2026-12-15）

基线：`personal` 的 `7dfc961`。本次只新增离线检查和测试，不改运行时、账户数据、模型请求、预设正文或既有来源版本。六个仓库均按固定提交审阅了相关模块，不是逐行通读，也没有安装插件或运行宿主修改器。

> 2026-12-15 晚些更新：预设库刷新为 13 份（来源 `a01f86df`）并删除 `prompts/.removed/` 旧稿，`scripts/check-preset-integrity.mjs` 的审核基线已随之更新；当前成功输出为 `{"presets":13,"documents":12,"copies":26,"efficacy_verified":false}`。下文"11 份"等数字为当时基线记录。

## 发布前检查

在 `personal` 根目录使用 Node.js（本次 v24.24.0），无需安装依赖、联网或提供密钥：

```sh
node scripts/check-preset-integrity.mjs
node --test scripts/check-preset-integrity.test.mjs
```

第一条成功应输出 `{"presets":13,"documents":12,"copies":26,"efficacy_verified":false}`，失败返回非零退出码。第二条含 10 项回归，变动只发生在内存。此检查针对带完整资源的自用版，不用于去掉研究资料的公开核心，也不是容器启动检查。

`internal/armor/armor.go` 的 `LoadDir` 会读取顶层 Markdown 和 TXT；内嵌副本则由 `internal/armor/resources_bundle.go` 收集。仅比较两个目录不够：同时改错两个副本时仍可能相等。检查按以下顺序进行：

1. 与脚本中独立保存的 SHA-256 对比索引、来源库、两个 LICENSE 和一个 ATTRIBUTION。基线按 Git 的 LF 字节固定，不接受自动换行改写。
2. 以来源 ID 和完整文档路径（包括章节锚点）关联，核对提交、原文件摘要、正文摘要、UTF-8 字节数、许可文本和引用关系。允许多个条目复用文档，不以模型族或列表顺序作主键。
3. 由已核对的索引和来源库重建期望文件字节，核对两组各 11 个副本，包括完整头字段。缺失、重复、未登记的顶层文本、两份副本同步漂移都会报错。不会执行文本或打印正文。

本次另从本地只读 Git 对象核对了 10 条来源记录对应的原文件（按生成器规则将 CRLF 转为 LF）及 3 份许可/署名文件，均相符。日常检查不依赖这些私有克隆。七条来源记录仍固定在 `fd9551aaeb325af1894eaa385234889f3a9c097a`，另三条在 `b01c2f446550ac310c9bda9d9606621fe341a791`。本次审阅的 Astra 提交不是现有预设的来源提交。

**边界**：哈希用于发现相对于已审版本的变动，不是签名。资源有计划地更新时，先独立审查来源提交、文件差异和许可，再单独审核基线变更；不可用当前文件自动覆盖期望值来消除报错。回滚时应从同一已审版本恢复索引、两个副本目录、来源库、许可与对应检查基线。这里没有自动回滚或自动发布。

## 上游核验记录

以下为本次及前一轮的定向结果。Git blob 数量只表示内容与固定提交的文件树条目一致，不代表阅读或测试覆盖率。两个大仓库按需获取文件，其余按本地目录或 ZIP 对照。

| 仓库及固定提交 | 许可；核对的 blob | 实际审阅和测试 |
| --- | --- | --- |
| `3641397194-wq/gpt6-Astra` `0b769c0446427985f873d7078db34d4f2b2eda60` | MIT；9/630 | `desktop/src/lib/upstream-config.js` 检查重复键并保留非托管字段。`relay-adapter.js` 限制同源、拒绝重定向。`desktop/tests/relay-model.test.js` 7/7，通过预览或模拟传输检查模型 ID。另用模拟传输确认非回环 HTTP、含查询串或凭据的地址及 302 被拒。 |
| `Minglink/dsh-jailbreak-workflow` `b35fb1f31670ae4dabf4e4a8a23f93429b39a2c1` | MIT；13/622 | `src/host/pack/importer.ts` 将清单校验、冲突预览和应用分开，检查路径与展开后大小。对 `src/shared/pack.ts` 自写 7 项断言通过：合法路径、父级段、盘符、反斜杠、过新版本、空清单、重名处理。未运行完整 Vitest 或真实导入。 |
| `ADWMC/helm-d` `7c35c6eea067da1a4ddbbab4aac78c04cf0ae966` | AGPL-3.0-or-later；ZIP 977/977 | `packages/helmd/src/{case,persist}.ts` 区分已保存证据与未保存输出。临时目录自写 5 项断言通过：内容去重、记录数、前项摘要、未变动检测、改动检测。Node 对源码内三个本地 `.js` 导入解析到对应 `.ts`，未构建完整包。 |
| `CallMeGuLab/dsh-purge-safe` `669d6b79fe16ce1aed6b4151f5e8e20c80f8031a` | Apache-2.0；153/154 | `lib/update.js` 该版本更新入口受 `SEALED` 限制。`test/redteam-core.mjs` 临时 SQLite 测试 7/7，覆盖部分更新、计数与报告状态等。解压目录未见 `scripts/redteam-setup.sh`，不宣称完整。 |
| `c3cvld7aag/fujiang-dsh` `ab86ddcd169f0f13bc74923b6ed95eda55224931` | CC BY-NC-SA 4.0；29/29 | `scripts/verify_plugin.mjs` **4/5**；`scripts/scorer_semantics_test.mjs` 7 个样例通过。`scripts/lib/scorer.mjs` 初始结论为 `pass`，因此分类结果不能证明任务完成。 |
| `Minglink/Antigravity-jailbreak` `bedd78fab262eab5c9b2c5bee8613a834c281070` | 自定义非商业许可；254/254 | `src/state/backups.mjs` 采用内容去重和原子写。`tests/backups-global.test.mjs` 隔离临时目录 3/3。另做两个临时文本文件的恢复检查，发现下述问题。 |

## 不应照搬的行为

- **校验失败不能直接刷新期望值。** `fujiang-dsh` 三份 Markdown 的实际 SHA-256 均为 `dfad664948945d39b9c9058c40258c35355781926307102d1980fb1537f879d9`，测试固定值为 `ef013b398da81504fa452ea96bc5510f3da8b314cdc33eb20dd2ce0ec90b397c`。三个文件都匹配 Git blob；常见 LF、CRLF 和末尾换行变化未能解释差异。尚无证据判定是哪一方过期。
- **备份内容去重不能覆盖路径关联。** 在隔离备份目录中用两个不同的 `.txt` 路径保存相同字节后，第一条路径不再能查到原件。随后将临时备份换为不同文本，恢复第二条路径时函数返回成功，但恢复结果与原文不同。未来若实现回滚，应分开记录版本与路径映射，写回前后分别核对完整摘要；原子写只保证替换方式，不保证内容正确。

未运行真实模型、上游完整套件、Go 测试或容器构建。这里的通过数既不是上游服务可用性，也不是模型回答成功率。
