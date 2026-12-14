# 部署文档入口

新安装请阅读 [Docker 部署](docs/DEPLOYMENT.md)。

备份恢复、升级回滚、完整版迁移及故障排查请阅读[维护说明](docs/OPERATIONS.md)。

本分支的变更和实际验证范围记录在[更新记录](CHANGELOG.md)。公开仓库不包含维护者的本机账号、私有数据或备份；首次安装从空账号池开始。

## Windows 上的 Muse 图形版

在有 WSLg 的 Windows 桌面会话使用 `docker compose -f compose.yml -f compose.wslg.yml up -d --build --wait`。图形版使用现有数据卷和端口，增加浏览器运行环境、只读 Wayland 套接字和 Chromium 所需的系统调用规则。启用前请阅读 [图形版权限与回退](docs/MUSE.md)。默认轻量镜像没有可交互的登录桌面。无显示服务时可使用 Muse Code 设备授权或已授权的外部桥接。
