# taskflow

一个使用 **Go 纯标准库**实现的任务管理 REST API 服务。零第三方依赖，离线可编译、可运行、可测试。

## 特性

- **项目 + 任务两级模型**：任务必须挂在项目下，删除含任务的项目会被拒绝（引用完整性保护）
- **任务状态机**：`todo → in_progress / blocked / done / archived`，非法流转返回 409
- **优先级与标签**：low / medium / high / urgent 四级优先级，标签自动去重、小写归一化
- **丰富的过滤查询**：按项目、状态、优先级、负责人、标签、关键词、是否逾期过滤
- **统计接口**：按状态/优先级聚合、逾期数、完成率
- **Bearer Token 鉴权**：常量时间比较防时序攻击，支持过期时间与作用域
- **滑动窗口限流**：按客户端 IP 限流，支持 X-Forwarded-For
- **JSON 文件持久化**：原子写（临时文件 + rename），后台定时刷盘，脏标记避免无谓 IO
- **完整中间件链**：请求 ID、结构化日志、panic 恢复、鉴权、限流、超时
- **优雅关停**：捕获 SIGINT/SIGTERM，等待在途请求，最终刷盘

## 目录结构

```
taskflow/
├── cmd/taskflow/main.go          # 程序入口：配置加载、信号处理、优雅关停
└── internal/
    ├── config/                   # 环境变量配置加载与校验
    ├── logger/                   # 分级结构化日志（标准库实现）
    ├── model/                    # 领域模型：Task、Project、过滤器、错误
    ├── store/                    # 存储层：接口 + 内存实现 + JSON 持久化
    ├── auth/                     # Bearer Token 鉴权器
    ├── service/                  # 业务逻辑：状态机、引用检查、ID 生成
    ├── validator/                # 请求载荷校验与 DTO 转换
    ├── middleware/               # HTTP 中间件：日志/恢复/鉴权/限流/超时
    └── httpapi/                  # 路由、处理器、响应编码、服务器组装
```

## 快速开始

```bash
# 构建
go build ./...

# 运行（默认监听 :8080，数据写入 taskflow-data.json）
go run ./cmd/taskflow

# 运行测试（含竞态检测）
go test -race ./...
```

## 配置

全部通过环境变量配置，均有默认值，开箱即用：

| 环境变量 | 默认值 | 说明 |
|---|---|---|
| `TASKFLOW_ADDR` | `:8080` | 监听地址 |
| `TASKFLOW_DATA_FILE` | `taskflow-data.json` | 持久化文件路径，显式设为空则纯内存模式 |
| `TASKFLOW_AUTH_TOKEN` | 空（禁用鉴权） | Bearer Token，设置后启用鉴权 |
| `TASKFLOW_LOG_LEVEL` | `info` | debug / info / warn / error |
| `TASKFLOW_RATE_LIMIT` | `120` | 每客户端每窗口最大请求数，0 禁用 |
| `TASKFLOW_RATE_WINDOW` | `1m` | 限流滑动窗口时长 |
| `TASKFLOW_REQUEST_TIMEOUT` | `15s` | 单请求超时 |
| `TASKFLOW_SHUTDOWN_TIMEOUT` | `10s` | 优雅关停超时 |
| `TASKFLOW_SAVE_INTERVAL` | `30s` | 后台刷盘间隔 |
| `TASKFLOW_MAX_BODY_BYTES` | `1048576` | 请求体大小上限 |

## API 参考

所有接口均为 JSON。鉴权开启时须携带 `Authorization: Bearer <token>`。

### 健康检查

```
GET /healthz
```

### 项目

| 方法 | 路径 | 说明 |
|---|---|---|
| POST | `/api/v1/projects` | 创建项目 |
| GET | `/api/v1/projects` | 列表，支持 `q`、`owner_id`、`archived` 过滤 |
| GET | `/api/v1/projects/{id}` | 获取单个 |
| PUT | `/api/v1/projects/{id}` | 部分更新 |
| DELETE | `/api/v1/projects/{id}` | 删除（含任务时返回 409） |

### 任务

| 方法 | 路径 | 说明 |
|---|---|---|
| POST | `/api/v1/tasks` | 创建任务 |
| GET | `/api/v1/tasks` | 列表，支持 `project_id`、`status`、`priority`、`assignee_id`、`tag`、`q`、`overdue` 过滤 |
| GET | `/api/v1/tasks/stats` | 聚合统计 |
| GET | `/api/v1/tasks/{id}` | 获取单个 |
| PUT | `/api/v1/tasks/{id}` | 部分更新 |
| DELETE | `/api/v1/tasks/{id}` | 删除 |
| POST | `/api/v1/tasks/{id}/transition` | 状态流转 |

### 示例

```bash
# 创建项目
curl -X POST localhost:8080/api/v1/projects \
  -d '{"name":"网站重构","description":"Q3 改版"}'

# 创建任务
curl -X POST localhost:8080/api/v1/tasks \
  -d '{"project_id":"<项目ID>","title":"设计首页","priority":"high","tags":["前端","设计"]}'

# 状态流转
curl -X POST localhost:8080/api/v1/tasks/<任务ID>/transition \
  -d '{"status":"in_progress"}'

# 过滤查询
curl 'localhost:8080/api/v1/tasks?status=todo&priority=high&overdue=true'

# 统计
curl localhost:8080/api/v1/tasks/stats
```

### 状态机

```
todo ──→ in_progress ──→ done ──→ archived
 │  ╲        │  ╲          │         │
 │   ╲       │   ╲         │(重开)   │(恢复)
 ↓    ╲      ↓    ╲        ↓         ↓
blocked ←───┘     todo ←───┘        todo
```

合法流转：

- `todo` → `in_progress` / `blocked` / `done` / `archived`
- `in_progress` → `blocked` / `done` / `todo` / `archived`
- `blocked` → `in_progress` / `todo` / `archived`
- `done` → `archived` / `in_progress`（重开）
- `archived` → `todo`（恢复）

### 错误响应格式

```json
{
  "error": "validation failed",
  "details": [
    {"field": "title", "message": "is required"}
  ]
}
```

状态码约定：400 参数错误 / 401 未认证 / 404 不存在 / 405 方法不允许 / 409 状态冲突 / 429 限流 / 500 内部错误 / 503 超时。

## 开发

```bash
make build    # 编译
make test     # 运行测试（含竞态检测）
make vet      # 静态分析
make fmt      # 格式化
make run      # 本地运行
make clean    # 清理构建产物与数据文件
```
