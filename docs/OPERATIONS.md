# 备份、恢复、升级和排错

各渠道的续期材料、检查时机和重新授权条件见[令牌续期说明](TOKEN-RENEWAL.md)。

## 码道显示临时凭证过期

临时访问凭证和长期登录授权的有效期不同。旧版本每天固定时段保活，后台拉取目录可能恰好使用已到期的临时凭证。自 2026.12.13 起，启用保活的服务每 5 分钟检查启用的码道账号，在临近到期的 10 分钟内按需刷新。拉取目录时也会先检查续期条件。关机或休眠期间后台任务无法运行。

查看账号详情里的到期时间，手动刷新一次型号目录即可触发检查，无需用付费聊天测试。浏览器登录的刷新授权被撤销、缺少原登录绑定材料，或者只导入临时 AK/SK 时，需重新授权或更新凭证。仅在网络不可达时应先恢复连接。果办的积分临时凭证与模型应用密钥各自独立。

## 数据在哪里

| 位置 | 内容 |
| --- | --- |
| Docker 卷 `relaypool-personal-data` | SQLite 数据库、独立凭证加密密钥和服务持久设置 |
| 卷内 `relaypool.db` | 上游账号、加密凭证、网关密钥、预设定制和请求日志 |
| 卷内 `credential.key` | 默认独立加密密钥，必须与数据库配套保存 |
| 浏览器本地存储 | 聊天会话、草稿、部分界面偏好 |
| 浏览器会话存储 | 当前管理密钥 |

自定义加密密钥来自环境变量时，应另行安全保存对应环境配置。数据卷备份不会自动包含容器环境变量、宿主机 `.env`、自定义配置文件或浏览器聊天历史。

## 一致性备份

备份时停止服务再复制整个 `/data`，避免只复制一个正在写入的数据库文件而漏掉 WAL。以下命令会短暂中断服务，使用前确认没有正在生成的回复。

Windows PowerShell，在项目根目录执行：

```powershell
$backupRoot = Join-Path (Get-Location) ('backups/' + (Get-Date -Format 'yyyyMMdd-HHmmss'))
New-Item -ItemType Directory -Path $backupRoot -Force | Out-Null
docker compose stop relaypool
if ($LASTEXITCODE -ne 0) { throw '服务停止失败，未开始复制备份' }
try {
    docker cp relaypool:/data $backupRoot
    if ($LASTEXITCODE -ne 0) { throw '备份复制失败，请检查输出' }
} finally {
    docker compose start relaypool
}
```

Linux Bash，在项目根目录执行：

```bash
backup_root="$PWD/backups/$(date +%Y%m%d-%H%M%S)"
mkdir -p "$backup_root"
docker compose stop relaypool || exit 1
trap 'docker compose start relaypool' EXIT
if ! docker cp relaypool:/data "$backup_root/"; then
  exit 1
fi
docker compose start relaypool
trap - EXIT
```

成功后确认备份目录下 `data/relaypool.db` 和 `data/credential.key` 均存在；若使用环境加密密钥，则核对它的独立备份。不要把备份上传到公开仓库。仓库已忽略 `backups/`、`private/`、数据库和密钥文件。

## 恢复到新的数据卷

保留原卷，先把备份恢复到一个新命名卷。以下示例把日期路径换成自己的备份位置；运行前确认不存在同名临时容器和恢复卷。

```console
docker volume create relaypool-personal-restore
docker create --name relaypool-restore-copy -v relaypool-personal-restore:/data alpine:3.22
docker cp ./backups/你的备份日期/data/. relaypool-restore-copy:/data
docker rm relaypool-restore-copy
docker run --rm -v relaypool-personal-restore:/data alpine:3.22 chown -R 10001:10001 /data
```

准备 `private/compose.restore.yml`，内容为：

```yaml
volumes:
  personal-data:
    name: relaypool-personal-restore
```

停止当前服务并应用恢复卷：

```console
docker compose stop relaypool
docker compose -f compose.yml -f private/compose.restore.yml up -d --no-build
docker compose -f compose.yml -f private/compose.restore.yml ps
docker exec relaypool /app/relaypool -show-api-key
```

核对账号、凭证、管理台和模型目录，再验证真实调用。使用覆盖文件恢复后，后续维护也要持续带上同一组 `-f` 参数；直接运行原始 Compose 会切回原卷。不要在验证前删除原数据卷。

## 升级

### 2026.12.15.1 从 2026.12.14.4 升级

先确认备份包含数据库、配套加密密钥和单独保存的本机配置。正常启动会自动执行以下三项迁移，无需手工执行 SQL。

| 迁移 | 变化 | 验收 |
| --- | --- | --- |
| 023 | 请求日志新增 `reply_state` 和 `route_trace` | 旧记录仍可查看，新增字段默认为空 |
| 024 | 新增 `setting_history` | 每个配置键保留最近 10 份变更前快照 |
| 025 | 新增 `setting_audit` | 审计随变更提交，独立保存，当前不会自动清理 |

升级后检查 `/healthz` 和 `/readyz`，对照备份核实账号数。首次打开[配置历史和审计](PRESET-HISTORY.md)时可以为空。只读核验可在数据库的一致性副本上运行以下查询，预期最后三个迁移编号依次为 025、024、023。

```sql
SELECT filename FROM schema_migrations ORDER BY filename DESC LIMIT 3;
SELECT COUNT(*) FROM accounts;
PRAGMA quick_check;
```

Windows Docker Desktop 已启用 Muse 弹窗登录时，构建和更新都要加载原覆盖文件。保留数据卷、Wayland 挂载及原有环境配置。以下命令适用于已完成备份、已更新源码的工作区。

```powershell
$env:RELAYPOOL_COMMIT = git rev-parse --short HEAD
docker compose -f compose.yml -f compose.wslg.yml build relaypool
if ($LASTEXITCODE -ne 0) { throw '构建失败' }
docker run --rm --network none --read-only relaypool:personal -check
if ($LASTEXITCODE -ne 0) { throw '镜像自检失败' }
docker compose -f compose.yml -f compose.wslg.yml up -d --no-deps --no-build --wait relaypool
```

回退到 2026.12.14.4 时，先保存升级后的数据，再按上文用升级前备份恢复到新卷，配套使用旧镜像。启用 WSLg 时将 `-f compose.wslg.yml` 放在主文件与恢复覆盖文件之间。旧版不会写入配置审计，避免新旧实例共用同一数据库。恢复备份后，备份时间之后的变更只在升级后的卷里保留。

### 通用更新步骤

可先用 `docker run --rm --read-only --network none relaypool:personal -check` 检查新构建镜像的内嵌页面和默认配置。该命令不挂载生产卷，不检查 Compose 覆盖值或上游授权。本机程序可执行 `relaypool -check -config config.json` 检查指定配置。自检不启动服务，也不触发数据库迁移。

先备份数据和本地配置，并记录当前 Git 提交与镜像。可以给旧镜像保留一个本地标签：

```console
git rev-parse HEAD
docker tag relaypool:personal relaypool:personal-before-update
git pull --ff-only
docker compose build
docker compose up -d --no-build
docker compose ps
```

有自己的源码改动时，先提交或保留改动，再合并更新，不要直接覆盖。仓库提交了嵌入页面，普通源码更新不要求运行 Node.js；自己修改 `web/src/` 后应先执行 `node scripts/build-web.mjs`。

更新后核对 `/version`、`/readyz`、账号列表、密钥权限及一次短消息。浏览器仍显示旧页面时重新加载；只刷新浏览器不能替换旧镜像里的页面。

如果 `.env` 仍填写旧的 `RELAYPOOL_VERSION`，它会覆盖 Compose 的新默认值，导致新版代码显示旧版本名。升级时删除不再需要的版本覆盖，或同步改成目标版本。需要记录源码提交时，在构建前设置（构建有未提交修改时，此提交号不能完整描述镜像内容）：

```powershell
$env:RELAYPOOL_COMMIT = git rev-parse --short HEAD
docker compose build
docker compose up -d --no-build
```

Linux Bash 使用 `RELAYPOOL_COMMIT="$(git rev-parse --short HEAD)" docker compose build`，然后重新创建容器。已运行镜像的实际标识可用 `docker exec relaypool /app/relaypool -version` 查看。

## 回滚

代码和镜像回滚不一定能回滚数据库。先读更新记录；若数据库结构不兼容，使用升级前的完整备份恢复到新卷，再配套使用旧镜像。

确认数据库兼容时，可使用此前保留的镜像标签：

```console
docker compose stop relaypool
docker tag relaypool:personal-before-update relaypool:personal
docker compose up -d --no-build --force-recreate
```

数据库需要恢复时，把上面的最后一步换成恢复章节的 Compose 覆盖文件命令。该流程仅适用于你已保留的自用版旧镜像；不要把完整版直接连接到自用版迁移后的数据库。

## 从完整版迁移

自用版沿用历史迁移 001–012 的校验和，并增加迁移 013。数据库第一次由自用版打开时，会删除用户表、商业和支付表、用户专属 API 密钥及隧道／商业相关设置和秘密。

迁移保留上游账号、加密凭证、独立管理／调用密钥和请求日志。用户专属密钥不会变成独立调用密钥。仅在**完整备份的副本**上迁移，不让两个运行实例共用同一个数据库卷。

建议步骤：停止完整版 → 保存旧容器配置及整个数据目录 → 复制到新卷并修正 UID/GID → 停用原入口 → 启动自用版 → 验证账号与权限。旧版数据库、加密材料及原镜像保留到验收完成；回退完整版使用原始备份。

## 常见问题

| 现象 | 排查 |
| --- | --- |
| 8787 或容器名占用 | `docker ps -a`，检查原实例；改宿主机端口或按迁移流程替换 |
| 网页能打开，后台 401 | 使用网关管理密钥；确认没有粘贴上游 API Key、旧撤销密钥或错误后端的密钥 |
| 403 | 调用密钥不能访问管理接口；检查账号／型号白名单，空白名单表示禁止 |
| 模型目录为空 | 确认账号启用、有完整凭证及目录；手填实际型号；检查当前密钥授权 |
| `healthy` 但无法聊天 | 健康检查不验证上游；看账号详情、真实测试及请求日志 |
| 限流、冷却、无可用账号 | 查看上游错误、单号并发和每次尝试；不要靠重复点击测试消耗更多额度 |
| `attempt to write a readonly database` | 恢复卷是否可写，`/data` 是否属于 UID/GID `10001:10001`，不能把数据目录只读挂载 |
| 凭证／秘密解密失败 | 数据库必须配套原 `credential.key` 或原环境密钥；重新生成密钥无法解密旧数据 |
| 浏览器授权不回调 | 使用本机地址，检查端口；按页面回填完整地址或授权码，保留状态字段 |
| 重新登录后担心旧续期覆盖 | 新版后台续期核对调用前快照；账号已换凭证或凭证已删除时丢弃旧结果，见[续期保护](CREDENTIAL-REFRESH.md) |
| 提示凭证渠道／地区不一致或账号渠道／地区已变化 | 核对账号地区与导入凭证所属平台，修正后重新请求；不要把国际区凭证用于国内账号，见[回读校验](CREDENTIAL-REFRESH.md#请求触发续期与回读) |
| 容器无法访问电脑上的代理 | 容器的 localhost 指向自己；检查 `host.docker.internal`、监听地址和防火墙 |
| Token 或剩余额度未知 | 上游未提供完整数据；不是自动计为零，也不是本地计费失败 |
| 某个账号目录一直旧、续期没有变化 | 看后台任务日志；目录单号 30 秒、续期单号 60 秒后取消并继续后续账号，失败保留旧数据，见[后台任务说明](BACKGROUND-JOBS.md) |
| 清理后聊天历史不见 | 历史在浏览器，不在 Docker 卷；检查浏览器、地址和本地存储是否变化 |
| 删除用户／支付／网络路径返回 404 | 自用版的预期行为，使用新的文档与客户端入口 |

诊断时先运行 `docker compose ps`、`docker compose logs --tail 100 relaypool` 并保留请求编号。提交公开问题前删除日志中的个人身份和私密信息，不附完整数据库、凭证或密钥。
