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

- object.Store 有本地私有 os.Root 和 PG 共享表两种后端。PG 配置下通过 Deps.Objects 提供，未配置时为 nil；本地用 object.Local(root)，一个目录只交由一个进程管理。与原 console 私有文件隔离。键是逻辑名，不直接用作路径；调用方按模块划分前缀。Put 不覆盖不同内容，Delete 幂等，Grant 返回限时进程内读取能力而非公开 URL，Sweep 需明确前缀、时间和批量上限。Register 后 yk_object_write_failures_total 记录写失败，yk_object_bytes 在调用 Usage 时刷新。不在每次写入时扫描存储。共享表为小块归档而非 S3 替代品，单对象 ≤8 MiB。S3/MinIO 适配未实现。
- lifecycle.Plan 实现 module.Worker。模块自行选择按 UTC 时间戳分区的父表、KeepMonths（含当前月）和归档存储；首次用 Ensure 创建当月，之后每小时预建下月。只管理本计划登记过的分区，不收编既有业务表。脱离父表和记录 detached 在一个短事务中完成；再锁住子表并按 JSONL 导出，块目标 1 MiB，超限行报错。归档对象按内容摘要命名，逐块读回比对，清单保留顺序；Aggregate 回调、保存清单和删子表同事务。失败时保留 detached 原表，可重跑；已脱离数据不再参与父表查询。
- 为共享归档留出额外 PG 连接；避免在相同前缀并行执行清理。清单引用的对象须独立保护，禁止 Sweep 归档保留期内的对象。中断可能留下孤立块，清理前核对清单。没有默认注册任何对真实业务表的清理计划。

## 路由

Deps.Routing 默认只做本地直投。跨进程边界是 Directory（Claim、Renew、Lookup、Release）与 Forwarder；相同 Sender.Send 对调用方隐藏归属。实例和绑定代次必须匹配，未绑定或旧绑定返回 ErrOffline。测试使用两个路由器和进程内传输替身，不是两个生产 WS 进程。共享注册表、租约自动续期与真实 Pub/Sub 未接入；不能据此宣称高可用。
