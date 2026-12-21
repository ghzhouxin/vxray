# VXRay Server

Go 后端服务与嵌入式 Web UI 单二进制入口。

## 技术栈

- Go 1.27
- Gin Web Framework
- GORM (SQLite)
- Xray-core（内置测速引擎 + gRPC HandlerService 热切换）

## 目录结构

```
server/
├── cmd/                # main、CLI 子命令、go:embed Web UI
├── internal/
│   ├── api/            # HTTP / SSE 路由与处理
│   ├── config/         # 系统元信息、用户设置与默认 Xray 配置
│   ├── constants/      # 公共常量
│   ├── database/       # SQLite 初始化与 VACUUM
│   ├── model/          # GORM 数据模型
│   ├── repository/     # 数据访问层
│   └── service/        # 核心业务（Xray/TUN、测速、订阅、日志）
└── pkg/                # 无状态基础库（clash/geo/process/proxy/response/speedtest/subscription/types/utils/xray）
```

## 构建与测试

```bash
# 先构建前端（输出到 server/cmd/webdist）
cd ../web && npm run build

# 构建单二进制并运行测试
cd ../server
go test -race ./...
go build -o vxray ./cmd
```

完整配置与接口文档见 [docs/README.md](../docs/README.md) 与 [docs/API.md](../docs/API.md)。
