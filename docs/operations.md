# 运行、存储与恢复

## 从空库演练

执行 `python3 scripts/verify-stack.py`。需 Go 及本地模块缓存、Python 3、PostgreSQL 工具、Redis、curl。脚本清除继承的 YK/PG/REDIS 环境，创建临时私有目录，PG 与 Redis 只监听各自的 Unix socket。双跑迁移后写入合成任务和归档对象，不导入正式数据，不接触现有服务。成功或失败均停止脚本自己创建的进程。

1. 备份：在临时集群中执行 `pg_dump -Fc -n ykdrill -f backup.dump postgres`。
2. 恢复：`createdb drill_restore` 后执行 `pg_restore -e --single-transaction -d drill_restore backup.dump`。不覆盖源库。
3. 对照原库与恢复库的迁移数、任务状态/尝试次数/字节、对象内容。用恢复库启动三个进程并分别检查 healthz、readyz、metrics。Go 测试 TLS 代理仅开放 /echo 和 /readyz；/metrics 应为 404。随后执行隔离 schema 的队列、存储、分区集成测试。
4. 结果见下。时间包含本地建目标库，不含启动与测试，不是生产恢复时间。演练不包含 Redis 临时数据、本地目录文件、真实业务量或已有分区的跨库重绑定。PG 恢复后表 OID 会变化；启用分区任务前须由管理员核对清单、表名及挂载关系，身份不符时任务拒绝删除。禁止盲目批量替换 OID。

## 仅回环的部署样例

- 三个程序仍只监听回环。主机准备独立的 ykgo 账号、受限环境文件 /etc/ykgo/stack.env、/opt/ykgo/bin 下的二进制和 deploy/ready.sh。指定 YK_POSTGRES、YK_REDIS、YK_SCHEMA 及私有 YK_OBJECT_ROOT。API 缺少必需配置会在监听前退出；migrate 只要求 PG。首次运行迁移后再启服务，升级前备份。不能直接把现有用户库用作演练库。
- [systemd 模板](../deploy/ykgo@.service) 面向 Linux：分别为 api、ws、worker 启动实例。依赖检查由 /readyz 完成，脚本支持 IPv4 回环地址及 WS 多端口。模板使用宿主可见的数据库服务地址，PrivateTmp 不适用于共享 /tmp 下的 socket。YK_DRAIN_SECONDS 要小于停止时限。
- [Nginx 示例](../deploy/local-nginx.conf) 只演示本机 TLS 终止，将 localhost 的证书和密钥交给代理。替换证书路径、检查配置后再启用。应用端口不对外，示例不代理控制台、WS、指标。实际验证的是 Go 临时 TLS 代理；未声称在本机运行过 Nginx 或 systemd。
- 成功 HTTP 访问日志默认每 100 次取一次，YK_LOG_EVERY=1 保留全部，4xx/5xx 不采样；WS 升级拒绝计入 yk_ws_rejected_total。未新增限流或连接配额，因此不捏造限流事件。

## 本轮实测

一次性 PG + Redis，迁移连续执行两次。自定义格式备份 41,674 字节，备份 0.036 s，建目标库及恢复 0.067 s。原库和目标库都返回 `8|pending:0:616263|78797a`（版本数、任务状态/尝试数/载荷、对象字节）。恢复后三个进程九项检查都为 200；本机 TLS 代理 Echo 和就绪为 200，未开放的指标路径为 404。三个进程排空退出，退出码均为 0。该记录只适用于合成小样本。
