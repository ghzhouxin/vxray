# VXRay

Local Xray manager with embedded web UI and CLI.

## Installation

```bash
brew tap ghzhouxin/vxray
brew install ghzhouxin/vxray/vxray
brew services start ghzhouxin/vxray/vxray
```

Access Web UI at http://127.0.0.1:11888/

## CLI

```bash
vxray status                    # 查看运行状态、当前节点与统计
vxray start | stop              # 启停 Xray 核心
vxray tun <on|off>              # 开关 TUN 模式
vxray proxy <on|off>            # 开关系统代理
vxray mode <rule|global|direct> # 切换路由模式
vxray auto                      # 自动优选节点
vxray egress                    # 探测当前节点出口 IP 与地区
```

## Development

本地调试使用独立端口与目录，不影响正式版：

- port: `10888`
- data dir: `~/.vxray-dev`

```bash
scripts/dev.sh start
scripts/dev.sh check # 检查 vxray 服务状态
scripts/dev.sh logs  # 查看 vxray 服务日志
```

See [docs/DEBUGGING.md](docs/DEBUGGING.md) for debugging details.

## Documentation

See [docs/README.md](./docs/README.md) for architecture, configuration, and API reference.
