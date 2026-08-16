# yxm-go-taskflow-20260816-55

## 标准命令

```bash
go build ./...     # 编译
go run ./cmd/app   # 启动（如项目可运行）
go test ./...      # 测试（如有）
```

## 环境

- 基础镜像: golang:1.24
- 依赖已在镜像构建阶段预下载，容器内离线可用。
- 代码目录: /app
