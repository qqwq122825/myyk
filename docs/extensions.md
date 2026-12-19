# 模块扩展与故障语义

## 任务

模块在 Init 保存 Deps.Tasks。配置 PG 时同名模块的 API、Worker 指向同一队列；未配置时只有进程私有内存，不能跨进程。执行 bin/api migrate 后才有共享表。每个模块是一个队列；同队列的消费者必须能处理相同载荷。显式在模块的 Workers() 中注册 task.Consumer，不启动通用的任意命令执行器。

```go
// q 为本模块的 Deps.Tasks，handle 为 task.Handler。
worker := task.Consumer{Queue: q, ID: "archive", AttemptTimeout: 30*time.Second, Handle: handle}
err := q.Enqueue(ctx, "2026-01", []byte("2026-01"), 3)
```

任务键在模块内唯一；相同载荷重投不重置状态，不同载荷报 ErrConflict。PG 索引按 scope 和时间分离待运行与租约回收；每次竞争用短事务 SKIP LOCKED，处理期间不持锁。pending → running → done；失败或超时按 50 ms 起步退避、最多 3.2 s；达到上限进 failed。Retry 只为 failed 追加一次机会。Cancel 阻止后续完成；长任务每 250 ms 检查一次，处理器仍需响应 ctx。崩溃后下一次轮询回收过期租约（超时加一秒），每次至多 64 条，未耗尽次数才重新入队。代次和尝试号阻止旧消费者覆盖新状态。

这是**至少一次**：外部副作用和确认之间崩溃仍可重放。使用同一个业务幂等键，数据库写入按唯一键去重；不能宣称 exactly-once。Get/Stats 查询。Forget 只清理成功记录，删除后该键可再次投递；内存版历史含载荷最多 4096 条、64 MiB，单任务 ≤1 MiB。不要长期在内存后端积累历史。周期调度仍走原有有界池，每个常驻消费者占用一个并发槽。

指标：yk_queue_wait_seconds 是原进程池等待；yk_tasks_pending、yk_tasks_failed、yk_tasks_oldest_seconds、yk_task_wait_seconds 对应模块队列。前三个是消费者轮询时刷新的快照，同一 PG 队列不能把不同实例快照相加。

## 对象及归档

- object.Store 提供本地 os.Root、PG 共享表和 S3/MinIO 三种后端。未选 S3 且未配置 PG 时 Deps.Objects 为 nil；本地用 object.Local(root)，一个目录只交由一个进程管理。与原 console 私有文件隔离。键是逻辑名，不直接用作路径；调用方按模块划分前缀。Put 不覆盖不同内容，Delete 幂等，Grant 返回限时进程内读取能力而非公开 URL，Sweep 需明确前缀、时间和批量上限。Register 后 yk_object_write_failures_total 记录写失败，yk_object_bytes 在调用 Usage 时刷新。不在每次写入时扫描存储。共享表为小块归档而非 S3 替代品，单对象 ≤8 MiB。
- lifecycle.Plan 实现 module.Worker。模块自行选择按 UTC 时间戳分区的父表、KeepMonths（含当前月）和归档存储；首次用 Ensure 创建当月，之后每小时预建下月。只管理本计划登记过的分区，不收编既有业务表。脱离父表和记录 detached 在一个短事务中完成；再锁住子表并按 JSONL 导出，块目标 1 MiB，超限行报错。归档对象按内容摘要命名，逐块读回比对，清单保留顺序；Aggregate 回调、保存清单和删子表同事务。失败时保留 detached 原表，可重跑；已脱离数据不再参与父表查询。
- 为共享归档留出额外 PG 连接；避免在相同前缀并行执行清理。清单引用的对象须独立保护，禁止 Sweep 归档保留期内的对象。中断可能留下孤立块，清理前核对清单。没有默认注册任何对真实业务表的清理计划。

## 路由

Deps.Routing 默认只做本地直投。跨进程边界是 Directory（Claim、Renew、Lookup、Release）与 Forwarder；相同 Sender.Send 对调用方隐藏归属。实例和绑定代次必须匹配，未绑定或旧绑定返回 ErrOffline。可显式选择 Redis Pub/Sub，业务模块无需改接口。

### 可选传输与配置

默认配置保持本地直投；配置 PG 时继续用 PG 共享对象表。下列选项互相独立。
环境变量优先于同名小写 JSON 字段（去掉 YK_ 前缀）。凭据不写入 JSON、源码或命令行。

| 开关 | 依赖 | 行为 |
|---|---|---|
| YK_ROUTING=local（默认） | 无 | 进程内绑定和投递 |
| YK_ROUTING=redis | YK_REDIS | 共享归属与实例收件箱，启动时等订阅确认，不可用时不静默降级 |
| YK_OBJECT_BACKEND=pg | YK_POSTGRES | 显式选用 PG |
| YK_OBJECT_BACKEND=s3 | YK_S3_BUCKET、YK_S3_REGION、YK_S3_ACCESS_KEY、YK_S3_SECRET_KEY；可选 YK_S3_SESSION_TOKEN | 使用预先创建的专用桶。默认区域端点；MinIO 用 YK_S3_ENDPOINT 指定 HTTPS 源地址（无路径、用户信息、查询串）。仅数字回环允许 HTTP |

**Redis。** 同一部署使用相同的 Redis DB、YK_SCHEMA 和模块名。每个进程的每个模块有独立的随机实例 ID 与订阅。Bind 使用 SET NX + TTL，TTL 至少 1 秒，正常建议 30 秒。每 100 ms 检查到期计划，约每 TTL/3 批量续期。续期和释放用 Lua 同时校验实例与代次；过期不自动夺回，需重新绑定。停止时先排空，后释放。Redis 不可用时由租约到期收尾。Redis 仅供同一信任域的应用使用，命名空间不是鉴权边界。

Send 先查归属。跨实例路径最大 1 MiB，接收进程再次验证归属后调用 Receive。回执只代表回调已接受，不代表下游处理完毕。ErrBound 表示重复占用，ErrOffline 表示无归属、无订阅或代次失效，ErrRejected 表示接收失败或队列繁忙。发送后收不到回执（最长 2 秒）返回 ErrUnconfirmed；结果不确定时避免盲目重试。Pub/Sub 不持久化，不保证跨故障重放。模块回调需响应取消并快速返回；不要在 WS 读循环内同步等待网络或用同一个回调递归阻塞投递。断开时用独立超时上下文 Unbind。

**S3。** 使用 AWS SDK for Go v2，显式端点采用 path-style，按 schema 与逻辑键分别编码。Put 使用 If-None-Match 防止覆盖；同内容重试成功，不同内容返回 ErrExists。Sweep 分页列出指定前缀，按时间过滤并带 ETag 条件删除，不回退到无条件覆盖或清理。单对象不超过 8 MiB。Grant 与其他后端一样是进程内限时读取能力；不创建公开 URL。Usage 只统计本命名空间的当前对象，不统计历史版本。应用需具备该范围的列举、读、写、删除权限。切换配置不搬迁历史对象；需先迁移并校验归档，再统一切换读写端。原 console 私有目录未变。

### 联测

执行 `python3 scripts/verify-transports.py`，需本机 PATH 中有 Go、redis-server、minio。测试创建临时 Unix socket、回环 MinIO 与随机凭据，结束后停止并删除临时数据。没有启动已部署的服务，也不使用现有桶。双 WS 测试由两个独立 OS 子进程运行真实 Hub 与仅供测试的合成模块，B 向 A 转发 65,536 字节并对照内容，断开后返回离线。另测续期、过期接管、旧代次隔离、取消后回执清理、双客户端对象契约及 8 MiB 边界。MinIO 联测版本为 Go 模块 github.com/minio/minio@v0.0.0-20260212201848-7aac2a2c5b7c；未访问 AWS 生产桶。此测试不是分机性能复验。
