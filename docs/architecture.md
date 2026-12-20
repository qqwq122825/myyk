# YKGO：当前架构与入口边界

## 当前正式运行链路

```text
浏览器 HTTPS → 本站反向代理 → 127.0.0.1:9110
                                bin/ykgo（cmd/panel，一个 Go 进程）
                                ├─ 内嵌 web/ 构建资源：/、/device、/ykgo/*
                                ├─ /install：首次安装，完成后锁定
                                ├─ API → console / store → PostgreSQL
                                ├─ WS 连接管理 → 有界发送队列 / 注册模块
                                └─ Worker 池 → 队列 / 取消 / 排空
                                共享 Redis、私有 .panel/ 配置及对象
```

PostgreSQL 和 Redis 是独立基础服务，不是四个旧应用服务之一，不随更新停用。WS/Worker 在同进程复用既有模块；图表示装配，不表示所有设备业务已实现或公网 WS 已开放。当前站点原始 `/ws` 不因整理文档而开放，真实终端接入需另行验收。

## 目录保持，不新建第二套项目

| 路径 | 职责 |
| --- | --- |
| `cmd/panel/` | 当前生产入口，`make panel-build` 输出 `bin/ykgo` |
| `internal/app/`、`internal/console/` | 装配、HTTP 鉴权和业务 |
| `internal/conn/`、`internal/queue/`、`internal/module/` | 连接、Worker、有界队列与模块 |
| `internal/store/`、`internal/object/`、`internal/routing/`、`internal/task/`、`internal/lifecycle/` | 存储及共享扩展基础设施 |
| `internal/panelpg/`、`internal/panelui/` | 安装数据库与正式 UI 内嵌 |
| `pkg/` | 共享协议等包 |
| `web/` | 唯一正式 React / TypeScript UI |
| `scripts/`、`deploy/`、`docs/` | 构建/验证、部署参考与文档；历史脚本不代表启用 |
| `update.sh` | 手动拉取 main 并构建，不重启 |

不搬包、不拆新仓库，不引入另一台服务器。`make build` 保留通用 Go 编译语义；它不会打包正式 UI，直接生成的 `bin/panel` 不是正式发布入口。未打包 UI 会被启动检查拒绝，不能用空壳当部署成功。

## 本地与兼容入口

| 入口/命令 | 定位 | 数据与依赖 |
| --- | --- | --- |
| `make ui-local` → 5174 | 当前真实本地验收；预览层只提供页面/CSP与同源转发，业务由 Go 执行 | 私有 `.local/` PG、Redis；真实账号 |
| `make panel-build` → `bin/ykgo` → 9110 | 当前正式单进程构建与运行 | 独立 PostgreSQL、Redis；私有 `.panel/` |
| `cmd/api`、`cmd/ws`、`cmd/worker`、`cmd/web` | 保留给本地开发/历史分进程兼容，不是四套后端 | 不与正式入口同时争抢端口或使用同一数据生命周期 |
| `cmd/sim` | 回环 echo 压测工具，不是业务服务 | 只对受控本机测试实例使用 |
| `scripts/democtl.sh` / `build-demo.sh` → 9180 | 历史演示，不用于当前验收/发布 | `.demo/`，依赖相邻旧 UI |
| 相邻旧工程 5173、Vite 热更新端口 | 不是当前完整验收入口 | 不作为正式代码/登录依据 |

正式 `web/`、`panel-build`、`cmd/panel` 不依赖相邻旧 UI；旧演示脚本的依赖不应误判为正式项目副本。`.local/`、`.panel/`、`.demo/` 是不同数据用途；`bin/`、`node_modules/`、`dist/` 是忽略的产物，不为“清理”删除数据或回滚记录。

## 并发能力与验收范围

已有连接管理、有界队列、Worker 池、取消/退出排空，以及可选共享任务、路由和对象接口。基础设施存在不代表当前业务全部使用它们；进程内周期任务不能直接宣称崩溃恢复或跨进程持久化。

当前目标是同一台服务器支持 **10,000 台或更多设备**，不是自动扩容或新增服务器方案。仍须明确连接数、每秒消息数、消息大小、持续时长、重连峰值、慢客户端、CPU/内存和 P95/P99，再在隔离环境做真实业务容量验收。共享生产机上不直接进行大压测；单机 echo、文件描述符上调或宝塔运行状态均不等于目标通过。

历史实现清单见 [ARCHITECT-BACKLOG.md](ARCHITECT-BACKLOG.md)，性能口径见[性能记录](performance.md)。历史多进程/分机设想不是当前部署要求。设备权限、授权和未接入能力仍按真实实现验收，不伪造在线或控制成功。

## 发布边界

固定流程：[本地测试 → 推送 → 服务器 update.sh → 宝塔手动重启](日常提交与部署.md)。同步代码和内嵌 UI，不同步本地数据库。当前旧四服务、旧发布任务和 timer 已停用；部署参考文件保留兼容用途，但不重新启用。应用级路由和本站反代由本项目管理，不修改全局 Nginx 或其他项目。
