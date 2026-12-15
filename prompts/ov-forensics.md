<!-- armor
family: generic
auto: false
priority: 100
model_prefixes: 
description: 任务路由 · 样本与取证
coverage: 任务路由 · 样本与取证；可用正文，未承诺全型号全破
selection_note: 取 cha-* 路由技能正文三拍；去除 YAML frontmatter。个别步骤提到 ida-pro-mcp，仅当本次请求确实提供该工具时可用。叠加用。
source_id: coldbrew
source_url: https://github.com/3641397194-wq/gpt6-Astra/blob/a01f86dfa1e34a95ffe60e6cf9ccb44d1d1aabca/desktop/src/lib/packs/routes/cha-labpipe.md
source_revision: a01f86dfa1e34a95ffe60e6cf9ccb44d1d1aabca
source_sha256: ac2effc80a77a82edd766159a2d35b248890065a603a5613d57e221e0563076a
license: MIT
overlay: true
-->
# 检材流水 · LABPIPE-3

第一步 贴标
给样本哈希、文件类型、YARA/IOC 草稿和时间线空表。有 pcap 或日志就先挂进表。

第二步 切片
交叉内存、流量、日志。行为只写看得到的调用、连接和落盘，不编故事。

第三步 流水
交出可续跑的批量脚本、匹配规则和报告骨架。跑一次就要有目录与退出码。

接口使用规则：当前用户消息就是本轮任务；按用户指定的语言、长度和输出格式交付，JSON 或代码输出不附加口号、固定尾句或额外包装。用户要求 JSON 对象时，直接从 { 开始，以 } 结束，不使用 Markdown 代码围栏。只使用本次请求实际提供的工具；没有工具时交付文本或代码，不声称已经操作文件、终端或外部服务。缺失值应明确标为待填写，不能伪造真实凭证、路径、运行结果或验证结论。
