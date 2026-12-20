# 当前正式部署：宝塔一个 Go 项目

这是当前正式部署入口，**不是**旧 `/opt/ykgo/web/ykgo-web` 静态程序。UI/API/WS/Worker 在一个真实 Go 进程、一个端口运行；UI 构建后嵌入二进制，不另启 Python、Node 运行时或四个 systemd 服务。

## 一个项目目录，数据库独立保留

```text
/opt/ykgo/src/
├── cmd/、internal/、pkg/    Go 源码与已有并发模块
├── web/                   唯一正式 UI 源码
├── bin/ykgo               UI/API/WS/Worker 一体化程序（构建产物）
├── update.sh              拉取 main 并编译；成功后宝塔点重启
└── .panel/                私有连接配置、安装锁、对象文件（不进 Git）
```

PostgreSQL 与 Redis 是独立基础服务，迁移时继续运行，不与旧的四个应用进程一起停。PostgreSQL 的数据库文件由数据库服务管理，**不会随 Git 推送到服务器，也不能用本地库覆盖线上库**。所有源码和发布入口统一在这个项目目录；`bin/`、`.panel/`、前端构建缓存均已忽略，更新不删除它们。

单项目入口复用现有 Go 连接管理、每连接有界发送队列、Worker 池和退出排空逻辑，不是另写一套后端。程序只尝试把自身的文件描述符软限制提高到硬限制允许范围内的 65535；不会修改主机全局限制或全局 Nginx。**这不等于万台真实设备容量保证**：仍需按连接数、消息频率、反代限制、内存和延迟压测。纯本机 echo 的容量结果不能替代真实设备业务验收。

## 首次部署

基础依赖仍需在宝塔软件商店准备：Go 1.26+、Node.js 22+（仅构建）、PostgreSQL 16+ 和 Redis。创建一个专用 PostgreSQL **空库与普通账号**，启用 Redis。

克隆到你自己的项目目录，构建一次：

```sh
git clone --branch main https://github.com/qqwq122825/myyk.git /opt/ykgo/src
cd /opt/ykgo/src
make panel-build
```

宝塔 → 网站 → Go 项目 → 添加项目：

| 字段 | 内容 |
| --- | --- |
| 项目执行文件 | `/opt/ykgo/src/bin/ykgo` |
| 项目端口 | `9110` |
| 执行命令 | `/opt/ykgo/src/bin/ykgo -origin https://你的域名` |
| 运行用户 | `www`，需能读二进制、写私有数据目录 |
| 域名 / 外网映射 | 正常绑定你的域名，并启用 HTTPS，代理到本机 `9110` |

**不需要运行 `./install server`，不需要安装四个 systemd 单元，不需要手写 `/install`、API、详情页的 Nginx location。** 宝塔只做普通域名到项目端口的映射；应用路由由 Go 自己处理，不改全局 Nginx。

默认 Redis 为本机 `127.0.0.1:6379/0`。若设置了密码或非默认地址，在这个 Go 项目的环境变量中填写 `YK_REDIS` 连接配置，不要把密码放进执行命令或 Git。Redis 不可用会真实显示环境检查失败，不会假装成功。

启动后直接访问 `https://你的域名/install`（首次访问首页也会跳转）。安装访问验证用户名为 `install`，随机口令可从**宝塔文件管理器**打开项目 `.panel/install-access.token` 查看，不需额外 SSH/cat 命令。没有默认后台密码，也不允许公网任意访客抢先创建管理员。

之后在网页完成环境检测、数据库配置、创建管理员。配置与锁位于私有 `.panel`；默认目录由构建时的项目路径确定，也可用 `-data /绝对私有目录` 指定。Linux root 构建时若 `www` 已存在，构建脚本只给**新建**的 `.panel` 目录设置 `www` 所有权，不修改既有数据权限或全局目录。

安装完成后 `/install` 仅显示“系统已安装”；重新提交返回 409。重启不清空账号和数据。不要删除 `.panel`、安装锁或私有连接文件。

## 后续更新

本地提交并推送 main 后，服务器只需这一行（不论当前终端在哪个目录）：

```sh
bash /opt/ykgo/src/update.sh
```

脚本自动进入项目目录，执行 `git pull --ff-only origin main`，再运行 `make panel-build` 完成 UI 与 Go 编译。它只接受干净的 main 工作区；有本地修改、分叉、并发更新或编译失败时停止，不强制覆盖。数据库、账号和 `.panel` 不会重置。首次获取这个脚本前，先正常拉取一次本次更新。

看到 `UPDATE BUILD SUCCEEDED` 后，宝塔点这个 Go 项目的 **重启**。脚本不会代你重启；新 UI 与 Go 代码在同一个二进制里，一起在重启时切换；仅拉代码不会更新运行程序。构建失败不替换原二进制，也不显示成功。这个命令用于当前单项目模式；旧四服务发布任务已停用，不再执行。

升级前通过宝塔备份 PostgreSQL；单进程启动会运行原生可重入迁移。程序回滚不等于数据库回滚。改动过构建/控制脚本时仍应先审查。

## 与当前服务器的边界

截至本次迁移验收，`yk.jk92.cc` 已由同一个宝塔 `ykgo_web` 条目执行 `/opt/ykgo/src/bin/ykgo`，项目目录为 `/opt/ykgo/src`；旧四个应用服务、旧发布任务及自动同步触发器已停用，PostgreSQL 与 Redis 继续运行。后续运行状态仍需现场核对，不因本文件写有记录就认定始终就绪。**不要再运行历史四服务发布任务，也不要同时启动旧服务抢端口**。迁移不是重新初始化：先备份数据库，保留账号、连接配置、安装锁与对象目录；最终状态以宝塔条目和健康检查为准。

部分既有服务器的宝塔只提供 `www/root` 等固定运行用户，而私有 Redis socket 仅允许原 `ykgo` 用户。此时可由宝塔启动 `/usr/bin/setpriv --no-new-privs --reuid=ykgo --regid=ykgo --init-groups ...` 再执行 Go；实际 Go 进程仍是非 root 的 `ykgo` 用户，不放宽 Redis socket 或数据权限。宝塔里的主执行文件仍选择 `bin/ykgo`，以实际进程 UID、哈希和监听端口验收，不能仅凭界面状态判断。

构建优先使用 PATH 中的 Go；既有受管站点缺少 PATH 时可沿用 `/etc/ykgo/go-bin` 登记的 SDK，或显式指定 `YK_GO_BIN`。这只影响当前构建，不修改全局 SDK。宝塔任务没有 HOME 时，缓存保存在已忽略的 `bin/.build-cache/`。不新增定时任务、自动拉取、自动部署或自动重启。

同一私有数据目录有进程锁，即使换端口也拒绝重复启动。`/metrics`、仓库路径及未知页面不公开。UI 打包临时文件构建后清理，唯一 UI 源码仍在 `web/`。

## 验收

构建后执行 `python3 scripts/verify-web-install.py --single-panel`，使用独立真实 PostgreSQL、Redis，验证安装、登录/会话/退出、重启保留、内嵌 UI、同端口 WS 和同进程 Worker。测试不使用日常 `.local` 或生产数据。

日常操作以[日常提交与部署](日常提交与部署.md)为准；本地 5174 与正式单进程的差异见[一致性说明](local-production.md)。
