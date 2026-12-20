# ykgo · Go 后端

针对原 FastAPI 实际提供的 HTTP 接口与安全 MDM v1 契约。运行时不依赖 Python。不导入旧配置、账号、会话、数据库或私有文件。默认只是本机开发服务，**启动不会把旧 UI 的流量切过来**。

## 新服务器推荐：宝塔一个 Go 项目

克隆后执行 **`make panel-build`**，在宝塔 Go 项目选择 **`bin/ykgo`**，端口 **9110**，执行命令加 **`-origin https://你的域名`**，绑定域名/HTTPS后启动，直接访问 **`/install`**。UI、API、WS、Worker 同一个真实进程，前端嵌入二进制；不需要 `./install server`、四个 systemd 服务或专用安装路由。后续服务器只执行 **`bash /opt/ykgo/src/update.sh`**（自动拉取 main 并编译 UI/Go），成功后到宝塔点重启；不自动重启或重置数据。

数据库/Redis仍需就绪；安装口令可通过宝塔文件管理查看，后台账号由你在安装页创建，没有默认密码。详见 **[宝塔单 Go 项目部署](docs/baota-go.md)**。以下分进程部署是现有服务器兼容方案，不与新模式同时运行。

## 唯一正式本地验收入口：5174

```sh
make ui-local
```

从本仓库真实编译 Go API/WS/Worker，使用私有 `.local/pg` PostgreSQL、`.local/cache.sock` Redis 和真实安装账号。首次通过终端标准输入设置密码，之后保留数据库；不是 mock、自动登录或返回假数据的预览。入口固定为 **http://127.0.0.1:5174/**。前端的轻量预览进程只做生产路由/CSP和同源 API 转发，登录、会话与数据写入由 Go 执行。Ctrl+C 停止本次服务，数据库不会删除。

`make ui-check` 检查构建与路由契约；`make ui-smoke` 检查运行中的完整本地入口。`5173` 若来自相邻的原工程，不是 ykgo 验收环境；Vite `5175` 仅用于热更新，不能替代完整验收。详见 [本地与生产一致性](docs/local-production.md)。

## 演示站（独立于常规 Go 模式）

**这不是正式站预览。** 正式站与本地发布检查统一使用本仓库的 `web/`，见[构建与验收](docs/部署.md#c-日常只拉代码)。

入口 [http://127.0.0.1:9180/](http://127.0.0.1:9180/)。使用演示库内的 admin 登录。点击 **DEMO-001** 打开原版设备控制面板；点击 **用户 → 添加用户** 创建真实的本地账号。演示操作不连接任何实际终端。原前端目录、旧后端及原库不变。

```sh
./scripts/democtl.sh status
./scripts/democtl.sh start   # 未运行时启动；首次提示设置 admin 口令
./scripts/democtl.sh stop    # 另一个终端停止本演示实例
```

需要 Node、下方 Go 与数据库工具及相邻的 ../远控/device-console（含已安装的 node_modules）。启动时从原前端源码构建，不替换组件或样式，使用独立 PG、Redis 与 Cookie 名称。不要将演示口令用于正式环境。详见 [架构与边界](docs/architecture.md)。

## 首次安装与更新

首次部署保留 `/install`：新版仅在本站 HTTPS 配置中 include 应用的 `nginx-install.conf`，先用服务器生成的专用安装口令验证，再配置真实数据库和管理员；完成后该地址只显示“系统已安装”，不再提供安装表单。不要以永久 403 代替首次安装流程，不改全局 Nginx。详见一致性文档的“首次部署必须保留 /install”。

[部署说明：宝塔建库 / 网页安装 / 备份与更新](docs/部署.md)。在宝塔「数据库 → PgSQL」创建专用空库和普通账号，首次执行 `./install server 站点域名`。配置好 HTTPS 并限制安装入口仅管理员可访问。打开本站 **/install**，依次检查环境、填写并测试数据库连接、创建超级管理员。普通更新不重开安装向导。

本地网页体验：`./install web` → [打开安装向导](http://127.0.0.1:9101/install)。此模式不启动 PostgreSQL，需自备本机空库。网页模式与下方自动创建私有库的命令行模式二选一，不共用数据。只想在本机试运行且没有现成库可用 `./install`。

## React 网页和生产更新

**当前选用手动图形化发布**：提交推送后，在宝塔「计划任务」点击 `ykgo-手动发布（拉取构建重启验收）` 的「执行」，再看「日志」。任务调度保持停用，自动同步 timer 也停用，避免提交后自行上线。脚本为 `deploy/bt/panel-publish.sh`；它统一拉取、构建、重启并验收，不是只重启旧二进制。下面的自动部署为可选旧模式，详见一致性文档开头。

登录页、设备列表和用户列表只有一套源码，位于 `web/`。服务器完成一次受审查的同步脚本、systemd 和 Nginx 配置后，推送 `main` 会由 `ykgo-sync.timer` 拉取并发布；UI 重新打包，Go 变更重新编译和更新服务，最后核对真实进程的二进制与公开路由。失败保留或回滚旧程序，不覆盖线上数据库。具体准备、首次安装与回退见 [本地与生产一致性](docs/local-production.md) 和 [部署说明](docs/部署.md)。

## 本地运行

需要 Go 1.26+、make、PostgreSQL 16 工具（initdb / pg_ctl / psql）、redis-server 和 redis-cli。普通用户运行：

```sh
cd /path/to/ykgo  # 当前源码目录
./scripts/local.sh
```

首次启动可指定超级管理员用户名（默认 admin），在终端隐藏输入口令（8–128 字符，无预设口令）；不是旧系统的账号。脚本在项目私有的 .local 下启动只走 Unix socket 的独立 PG 和 Redis、执行可重入迁移并启动三个进程。Ctrl+C 排空退出，PG 和私有对象持久化，Redis 临时状态不保留。适用于短、无空格的 ASCII 项目路径。若异常断电，请确认没有此项目进程占用后再处理 .local/running 锁。不要将 .local、配置、日志或口令提交到源码库。

| 进程 | 默认回环端口 | 验证 |
| --- | --- | --- |
| API | 9101 | GET /echo?q=hello、/api/v1/... |
| WS | 9102 | /ws，兼容原二进制 echo；另有 /echo/ws 文本及二进制回显，不接入设备控制业务 |
| Worker | 9103 | 启动即运行 echo.tick，每 10 秒执行一次 |
| sim | 不监听 | bin/sim -ports 9102 -n 100 -qps 1000 -duration 10s |

每个服务提供 /healthz、/readyz、/metrics。API 无 PG、无 Redis、缺主要表时不就绪；WS/Worker 检查配置的依赖。日志为 JSON，记录 request_id，WS 关联 conn_id 的明细为 debug；不写请求体和凭证。

### 不改 UI 的切换方式

原 UI **默认模式**把 /api 和 /healthz 代理到 127.0.0.1:8000。目前该地址仍由 Python 使用。联调时先在原终端手动停 Python，确认 8000 空闲，再在这里执行 `YK_API=127.0.0.1:8000 ./scripts/local.sh`。沿用原 Vite 默认模式，不要使用另一路由到 8001 的可选 go 查询模式。独立库请使用新口令重新登录。回退时先退出 Go，再按旧工程方式启动 FastAPI；没有需要撤销的 UI 变更。没有自动复制旧数据，也没有自动切换、关闭任何旧服务。

### 手动装配

```sh
make build
# 在当前 shell 预先配置 YK_POSTGRES、YK_REDIS、YK_SCHEMA 和 YK_OBJECT_ROOT
bin/api migrate
# 仅首次新库，使用受保护的标准输入；不接受命令行口令，不覆盖既有 admin
# bin/api init-admin < 仅自己可读的单行口令文件
bin/api -config config.example.json
# 另开两个终端
bin/ws
bin/worker
```

- JSON 或 YK_CONFIG，环境变量覆盖：YK_API、YK_WS（逗号分隔多监听地址）、YK_WORKER、YK_WORKERS、YK_QUEUE、YK_MAILBOX、YK_PING_SECONDS、YK_DRAIN_SECONDS、YK_POSTGRES、YK_REDIS。只接受 IP 回环监听。另有 YK_SCHEMA（默认 ykgo）、YK_ORIGINS（默认 http://127.0.0.1:5173 和 http://localhost:5173，逗号分隔）、YK_SECURE_COOKIES=true、YK_OBJECT_ROOT（绝对路径、专用目录，权限 0700）。通过环境传密，不要把连接串写入示例或命令历史。
- PostgreSQL + pgxpool：账号、会话、批准、台账、事件与审计；按内嵌 SQL 文件及 schema_migrations 版本名执行，事务锁串行迁移。Redis：限流、90 秒在线租约，失效时不虚构在线数据。私有目录：仅在明确同意且有效的单次支持窗口内接收一张，经解码、重编码后保存。过期拒绝读取不等于物理擦除，清理和备份需独立治理。
- 需要原数据时，先在备份恢复的隔离库上配置原 schema（通常为 console_auth）、匹配的 Redis 前缀和对象目录进行验证；不要对既有库执行 init-admin。没有把旧库当测试环境。只验证了原 Argon2id 参数的互认，未验证真实生产数据迁移。

## 接口兼容范围

接口前缀 /api/v1，成功 JSON 为 ok/data，失败为 ok/error（code、message），204/304 无正文。以 tests/replay.py 为可执行示例。

- POST auth/login，GET auth/session，POST auth/logout。沿用 console_session（HttpOnly）、console_csrf、Origin 与 X-CSRF-Token；会话 12 小时，失败窗口 15 分钟、10 次。用户注册是管理员 POST users 开户，**没有匿名注册**。支持角色、所属、有效期、默认 5 名直属普通用户配额、停用、会话撤销、查询和 CSV。
- devices 列表、limit/after 游标、详情、备注、分组、归属、清理离线、导出。按当前授权范围过滤。清理离线对已登记设备看实时租约；跨归属时失效旧支持窗口。未移植可选 go-inventory 的 view=table，原 Python 默认模式不需要它。
- enrollments 批准和撤销；client/register 需一次性批准、匹配 UID 与明确同意，注册重试不返还旧令牌。client/online、state、event、config，健康字段白名单、事件幂等、ETag。设备撤销、申请/结束支持、查看者刷新/关闭、前台同意或拒绝、单张非敏感图片提交及授权读取。图片读取额外限定申请者；未做真机验证，不包含屏幕采集客户端或远程输入。未实现其他草案协议。
- 兼容性测试覆盖代表性成功与错误路径，并非每个非法输入、错误文案、时间字符串、CSV 字节或旧会话都做了逐字节比对。不应直接当作生产切换凭据。

## 扩展与验证

[模块队列、归档和路由契约](docs/extensions.md) · [本机恢复演练](docs/operations.md) · [多路径压测](docs/performance.md)

升级后先执行 `bin/api migrate`。新增框架表 yk_tasks、yk_objects、yk_partitions，不自动改动业务分区。配置 PG 后，模块可通过 Deps.Tasks 访问共享任务；原 Echo 周期任务仍为进程内调度。

### 模块接入

可选 Redis Pub/Sub 路由和 S3/MinIO 对象存储，默认不启用。见[配置及投递语义](docs/extensions.md#可选传输与配置)。联测：`python3 scripts/verify-transports.py`。

- 在目标进程中注册 Module。启动时先调用 Init(Deps)，再挂载路由或启动任务。Deps 共享 PG 与 Redis 客户端，未配置即为 nil，模块不要关闭它们。Config 只读取当前模块的字符串配置，例如 JSON 中的 `"modules":{"echo":{"label":"local"}}`。Metrics("http_requests") 在 Echo 下对应 `yk_module_echo_http_requests_total`。
- 每个模块使用独立 Router。Use 只影响此后注册的路由，Group("/v1") 继承分组创建时的中间件。支持方法与路径参数，如 `POST /items/{id}`。GET /echo?q=hello 仍返回 hello，新增 X-Echo-Module 响应头。
- WSModule 可选。WebSockets 中用 Upgrade 注册路径，Accept 在升级前读取请求并可拒绝；禁止浏览器 Origin 的规则仍然优先。/echo/ws 回显文本和二进制，单条消息含分片共 ≤64 KiB；路径上限可设 1 字节到 1 MiB。ReadTimeout 为完整应用消息的空闲超时，0 表示只检查心跳。关闭后取消连接上下文并触发 OnClose。自定义路径用 SendText / SendBinary，原 /ws 通过 WireModule 和 Send 保留。
- Workers 中 Every 为 0 的常驻任务各占一个并发槽，返回后退避重启；有周期任务时至少再留一个槽。Timeout 必须为正值，Run 必须响应取消。
- 运行 bin/api migrate 时，先运行原 SQL，再按注册顺序和模块声明顺序运行 Migrations，版本键为 模块名/版本。共享事务，失败整批回滚；已应用版本跳过。Echo 示例新增 echo/001.sql 和空表 echo_events。源码回滚不会自动删除数据库表或版本记录。仅在一次性数据库上设置 YK_TEST_POSTGRES 可启用 TestMigrationTransaction。

### 实现与测试

- HTTP 兼容层在 internal/console，由 cmd/api 装配；不把业务表名写进 platform、conn 或 store。通用扩展按 internal/module/echo 实现 Module，包初始化调用 module.Register，在目标 main 匿名导入。重复名字和指令拒绝；模块不得互相导入。
- WS：每个已升级连接一个常驻 goroutine；定时读截止点在帧解析之下处理唤醒、ping 和 pong，只有持有者写 socket。按连接的有界 channel 满时淘汰最旧帧。仅合并已缓冲的数据，不等下一条消息；固定读缓冲和消息区通过 sync.Pool 复用。原 /ws 格式为二进制 `名称 + LF + 不透明字节`，总长 ≤4096 字节，见 pkg/wire。Payload 只借用至回调结束，保留须复制；Send 拷贝后入队。回调不可阻塞。连接对象不跨用户复用。
- 周期 Worker 使用进程内有界队列，任务需响应 context 取消。超时按次、限次退避重试，停机先停止调度再排空。非跨进程持久队列，不保证崩溃恢复。
- PromQL：`rate(yk_messages_out_total[1m])`、`histogram_quantile(0.99, sum by (le) (rate(yk_dispatch_seconds_bucket[5m])))`；后者为服务器分发时间，非 RTT。另有 yk_connections、yk_queue_depth、yk_dropped_total、yk_pong_timeouts_total、yk_jobs_total。
- `make test` 运行 vet 和 race 测试；`make compare LEGACY=../远控/backend` 仅测试时依赖旧工程 .venv，用临时 PG、Redis、随机口令与两个隔离 schema 对照 HTTP 行为。详见 [基准](docs/benchmark.md) 和 [验收记录](verification/VERIFICATION.txt)。
