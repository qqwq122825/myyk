# ykgo 本地真实测试与生产一致性

## 新服务器优先使用单 Go 项目

正式单项目流程见 **[宝塔单 Go 项目部署](baota-go.md)**：克隆 → `make panel-build` → 宝塔添加 `bin/ykgo`、绑定域名/9110 → 启动后直接 `/install`。UI/API/WS/Worker 同进程；后续手动执行 `bash /opt/ykgo/src/update.sh`，成功后只在宝塔点重启。不得新增自动部署或定时拉取。下面四服务发布、systemd 初始化与专用安装路由仅供历史分进程站兼容维护，不与单项目模式混用。

## 首次部署必须保留 `/install`

`/install` 不是日常登录入口，但也不能把永久 403 当作安装方案。新部署使用 `./install server 域名`，并在**本站 HTTPS server 块**中只保留一次 `include /opt/ykgo/deploy/nginx-install.conf;`。不放入全局 `nginx.conf` 或 `http {}`，不改其他站点。

首次访问安装地址，浏览器会要求验证：用户名 `install`，口令由 Go 在私有安装目录自动生成，管理员在服务器私人终端查看：

```sh
cat /var/lib/ykgo/install/install-access.token
```

该口令不是后台管理员密码，不写进 URL、Git 或日志。未提供或错误口令返回 401；验证后才进入真实环境检测、宝塔 PostgreSQL 配置及管理员创建。数据库不是空库时拒绝覆盖；完成后 GET 显示“系统已安装”，POST 返回 409，不再显示安装表单。删除访问口令文件也不能解除数据库/安装锁保护。`/install` 可保留为只读安装状态入口，附带“前往登录”链接。

既有旧版 IP 限制站点需要一次性升级本站安装路由：先发布新 Go 版本，再在管理员终端运行 `python3 deploy/bt/install-route.py`。它只处理 `/etc/ykgo/managed-v1` 登记域名的 `extension/域名/ykgo.conf`、本应用的安装 include 和本应用 API 的 installer drop-in；先确认数据库已安装锁定，再备份、改动、检查和重载。失败恢复这些本站配置；不修改全局 Nginx，不删除安装锁、数据库或管理员。

## 历史分进程站：宝塔里手动点击发布

按后续要求，改为**手动发布**：本地测试 → Git 提交推送 → 宝塔「计划任务」→「ykgo-手动发布（拉取构建重启验收）」→ **执行** → 查看 **日志**。无需额外 Git 插件，也可以先在服务器 `git pull --ff-only`，再点同一个发布入口。

任务内容为本仓库 `deploy/bt/panel-publish.sh` 的受审查副本，**任务调度保持“停用”**，不按时间自动执行；每次手动执行也会停用旧 `ykgo-sync.timer`。下方自动部署章节是此前方案与可选模式，不与手动模式同时开启。

发布按钮实际执行：拉取受信 `main` → 构建 UI/Go → 原子发布 → 重启 API/WS/Worker/Web → 校验就绪、公开路由、静态资源与实际程序哈希。失败日志明确显示 `PUBLISH FAILED`，只有全部检查完成才显示 `PUBLISH SUCCESS`。仅 `git pull` 加旧程序重启并不能编译 Go 或生成 UI 资源。

截图中宝塔 Go 项目 `ykgo_web` 指向 `/opt/ykgo/web/ykgo-web`，是已停用的旧入口。新版 Web 由 `ykgo-web.service` 执行 `/opt/ykgo/bin/site/ykgo-web`。**不要再点旧项目启动，也不要同时让宝塔和 systemd 管理同一个 9110 端口。** 图形化操作统一使用上述任务，真实服务仍只有一套。

任务只操作代码、release 与四个应用服务，不重启数据库，也不把本地数据库或本地管理员密码同步到线上。

也可以不用图形化按钮，在服务器管理员终端执行同一份已审查脚本：

```sh
cd /opt/ykgo/src
git pull --ff-only
bash deploy/bt/panel-publish.sh
```

若不是 root，最后一行使用 `sudo bash deploy/bt/panel-publish.sh`。脚本会再次检查受信 `main`，也可只运行最后一行完成拉取与发布。首次执行会停止之前的自动同步 timer，以后由你手动决定上线时间。任务必须用 Bash；宝塔传入的任务运行参数会被忽略，不参与命令拼接。

## 1. 唯一源码与运行角色

- UI：`web/index.html` → `web/src/main.tsx`，React + TypeScript + Ant Design；生产资源由 `web/package-lock.json` 锁定依赖并构建。
- Go：`cmd/api`、`cmd/ws`、`cmd/worker`、`cmd/web` 是不同职责的进程，不是四套重复后端。`cmd/sim` 是测试工具。
- 本地入口只有 `http://127.0.0.1:5174/`；真实 API/WS/Worker 在本机 9101/9102/9103，数据库和 Redis 只使用项目私有 Unix socket。
- `scripts/local.sh --ui` 统一持有本地服务生命周期。静态预览只转发真实 API，不包含演示登录或业务数据响应。
- 线上只运行 `/opt/ykgo/bin` 指向的不可变 release；静态 Web 由 `ykgo-web.service` 直接执行该 release 的 `site/ykgo-web`，不再运行另一个独立旧副本。

## 2. 本地用法与真实数据

```sh
make ui-check    # 锁定依赖构建、静态组件样式、路由和 Go 基础测试
make ui-local    # 真实 PostgreSQL + Redis + Go 进程 + 5174
make ui-smoke    # 对运行中的 5174 再检查公开契约
```

第一次在终端设置本地管理员密码；密码通过标准输入传给原生 Go 初始化命令，不写入源码、安装锁或 UI 状态文件。以后启动沿用 `.local` 数据库，不重建账号。退出服务不会删除账号和业务数据。

`--ui` 不复用 `.local/database.json` 中的安装连接，以免把已有外部数据库当测试库。已有外部连接需单独安排迁移，不能自动覆盖。`.local/ui-state.json` 记录进程 PID、Git revision、是否脏源码、资源 SHA，不记录密码。

自动建立的 `UI-PREVIEW-001` 是**真实测试库里的明确虚拟记录**，无 UID、凭证、连接或遥测，不是假在线设备。它与真实终端接入是两件事。

业务验收必须另外完成：正确/错误密码、登录会话、创建和修改用户、刷新读回、退出撤销、重启后数据保留、详情页直接访问。脚本首页 200 不代表业务通过。禁用或尚未接入的界面项不伪造成功；本轮真实登录和资料管理测试不等于真机能力验收。

## 3. 为什么以前本地能看，服务器却 404

旧 `/tmp/ykgo_preview.py` 对未知地址也返回 `index.html`，导致漏配的页面在本地看起来成功。生产 Nginx 则只允许明确公开的路由，所以 `/device` 返回 404。

现在本地与 `deploy/bt/web.conf.example` 一致：

| 地址 | 契约 |
| --- | --- |
| `/`、`/device?id=...` | React 页面入口 200 |
| `/ykgo/app.js`、`/ykgo/app.css`、`/ykgo/favicon.svg` | 对应文件，不兜底成 HTML |
| `/healthz` | Go `/readyz`，检查实际依赖，不是固定假成功 |
| `/api/v1/` | Go 鉴权与业务接口；无 Cookie 的 session 应为 401 |
| 未发布页面、缺失资源、源码路径 | 404 或安全拒绝，不能返回假 200 |

本地静态页面使用严格 CSP；Ant Design 样式在构建时进入外部 CSS。不要通过关闭 CSP 或给未知路径全面加首页兜底来掩盖错误。

## 4. 推送后服务器做什么

一次配置完成后：

1. 本地验收、提交并推送受信任的 `main`。
2. `ykgo-sync.timer` 约每分钟检查一次同一受信源，拒绝脏工作区、切错分支、来源变化与非快进更新；不执行仓库 Git hook。
3. 已审查且安装在 Git 工作区外的 `release.sh` 用非 root 构建账号构建同一提交的快照。UI 变更打包资源，Go 变更编译原生程序；后端更新保留数据库备份和迁移步骤。
4. 原子切换 release。Go 变更更新 API/WS/Worker/Web；纯前端变更复用相同程序，不必重启后端。
5. 验证实际 `/proc/PID/exe` SHA 与目标 release 相同，再验证公开页面、详情路由、资源 SHA、依赖就绪、未登录 401 和未知路径拒绝。
6. 只有验收完成才记录 verified；失败恢复上一版程序或资源并明确报错。数据库迁移不会被伪称为已回滚。

GitHub 提交版本、本地测试数据和生产数据不混为一谈。**同步的是代码、资源和运行程序，不是把本地数据库复制覆盖线上。** 网络、依赖、构建和数据库仍可能失败；保证的是失败可见、不冒充上线成功，而不是承诺任何代码永远不会出错。

## 5. 服务器一次性配置与安全边界

首次安装使用 `install server`；既有站点不要重跑安装向导。管理员先审查并备份新版本的 `deploy/bt/release.sh`、`sync.sh`、`scripts/check-ui.py` 和 systemd 单元，再安装到 `/opt/ykgo/deploy` 与 `/etc/systemd/system`。

- `/etc/ykgo/source-origin`：root 管理的受信 HTTPS GitHub origin pin。
- `/etc/ykgo/ui-origin`：该站点 HTTPS origin。启用公开验收前先把 `web.conf.example` 合并入唯一站点配置，执行 Nginx 配置检查。
- `ykgo-web.service`：静态 Web 唯一进程管理器；迁移前停用宝塔里旧 Web 项目的自动启动，不能同时占用 9110。
- 停用旧 `ykgo-deploy.path`，再启用 `ykgo-sync.timer`，不要保留两个自动部署触发器。
- 自动同步不自动覆盖 root 控制脚本、systemd 或 Nginx。这些属于需要管理员审查的控制面配置；新页面若漏装路由，公开验收会失败，而不是假装已发布。

```sh
systemctl start ykgo-sync.service             # 一次真实拉取、发布和验收
systemctl enable --now ykgo-sync.timer
journalctl -u ykgo-sync -u ykgo-deploy -n 80 --no-pager
cat /opt/ykgo/deploy/sync-status.json          # verified/failed/busy、目标提交和活动 release
```

首次安装未启用公开 UI 时可暂时没有 `ui-origin`，但日志会明确提示“不是 UI 验收”。正式 UI 站点必须配置后再验收。

## 6. 哪些不是“重复源码”

- `web/node_modules`、`web/dist`、`bin`：依赖或编译产物，已忽略，不提交。
- `.local`：当前真实本地测试数据库和状态；`.demo`：旧独立演示数据，不能直接删除冒充整理完成。
- `verification`：历史验证和回滚快照，已加入版本化 `.gitignore`，不参与运行、不上传为业务源码。
- 线上 `releases/<commit>` 与 previous：不可变版本和回滚所需，不是同时运行的第二套系统。
- 相邻 `远控/device-console` 的 5173：另一个项目，不是本仓库的正式验收入口。

不要删除数据库、账号或回滚档案来制造“目录很干净”的假象。清理之前必须确认用途和备份；当前只停止被替代的旧进程。

## 7. 本次落地验收记录（2026-12-20）

- `bc6f27b` 已在本地从干净源码启动真实 `--ui` 环境：API/WS/Worker 就绪，正确登录、错误口令拒绝、用户创建和读回、退出撤销均通过；停止整个环境再启动后，账号和测试记录仍保留。
- `make ui-check`、7 项 Python 公开路由契约测试、`go vet ./...` 与 `go test -race -count=1 ./...` 通过。单独的缺失详情路由负例会明确失败，不能用首页 200 代替验收。
- 生产旧宝塔 Web 项目已停止，旧 PID 已消失；现在 `ykgo-web.service` 直接运行活动 release 的静态程序，旧自动路径监听已停用，`ykgo-sync.timer` 已启用。
- 首次真实同步已得到 `result=verified`、`exit=0`，目标 revision 与活动 release 相同；实际进程哈希、详情页、CSS/JS、favicon、数据库 readiness、匿名 session 401、未知页面 404 均通过。
- `/healthz` 反向代理已做真实 `404 → 200 → 回滚 404 → 最终 200` 验证。原站点配置和发布脚本均保留可恢复备份。
- 这份记录随后独立推送到 `main`，用于检验定时器自动发现更新；最终目标提交和结果以服务器的 `sync-status.json` 为准，不能只凭本文件宣称部署成功。

边界：本轮没有重新启动整台 VPS，不能把进程验收说成重启验收；宝塔 PostgreSQL 的系统启动配置需要独立验证。前端包仍有体积警告，但不是构建失败。真实终端接入和未接入的设备能力也不属于本轮成功声明。
