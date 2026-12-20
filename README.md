# YKGO · Go 设备管理项目

正式 UI 只有本仓库的 `web/`；正式服务器入口为 `cmd/panel` 构建的 **`bin/ykgo`**，同一 Go 进程承载 UI、API、WS 和 Worker。PostgreSQL、Redis 是独立基础服务，不随 Git 更新覆盖数据。

## 本地真实测试：5174

```sh
make ui-local
# 另一个终端，对已启动的入口检查
make ui-smoke
```

打开 **http://127.0.0.1:5174/**。本地使用真实 Go 服务、私有 PostgreSQL / Redis 和安装账号，不是 mock 或自动登录。首次在终端设置管理员口令，以后保留 `.local/` 数据；停止再启动不会重置密码。5173 的相邻旧工程和 9180 的历史演示都不是正式验收入口。

提交前按改动检查：`make ui-check`、`make test`；单 Go 安装/登录/持久化集成验收见[宝塔部署指南](docs/baota-go.md#验收)。依赖和本地、生产差异见[一致性说明](docs/local-production.md)。

## 首次部署：宝塔一个 Go 项目

在服务器准备 Go 1.26+、Node.js 22+（仅构建）、make、PostgreSQL 16+ 和 Redis：

```sh
git clone --branch main https://github.com/qqwq122825/myyk.git /opt/ykgo/src
cd /opt/ykgo/src
make panel-build
```

宝塔添加 Go 项目，执行文件 **`/opt/ykgo/src/bin/ykgo`**，端口 **9110**，参数 **`-origin https://你的域名`**，配置本站 HTTPS 到回环端口的普通反代。启动后访问 **`/install`**，验证私有安装口令并连接专用空库、创建管理员。没有默认后台密码；安装完成后锁定，不重新安装。

完整配置、运行用户和 Redis 说明见[宝塔单 Go 项目部署](docs/baota-go.md)。不需要 `./install server` 或四个 systemd 应用服务，不改全局 Nginx。

## 日常更新：一行拉取编译，然后宝塔点重启

本地测试通过，检查暂存内容并提交、推送 `main` 后，在服务器执行：

```sh
bash /opt/ykgo/src/update.sh
```

看到 **`UPDATE BUILD SUCCEEDED`** 后，到宝塔 Go 项目 **`ykgo_web` 点击重启**。只拉源码不会更新运行中的程序；UI 和 Go 逻辑一起嵌入新程序，在重启后生效。脚本不会重启服务、重置数据库、改 Nginx 或添加定时任务。工作区不干净、分支不对、非快进或构建失败会停止；不要强推或强制覆盖。

**当前采用手动更新，不启用自动部署。** 旧四服务发布任务、路径监听和同步 timer 已停用，不要再执行或启用。详细步骤与失败处理见[日常提交与部署](docs/日常提交与部署.md)。

## 目录与入口

| 路径 | 定位 |
| --- | --- |
| `cmd/panel/` | 当前正式单进程入口 |
| `internal/`、`pkg/` | 业务与共享 Go 模块；不另建第二套后端 |
| `web/` | 唯一正式 React / TypeScript UI 源码 |
| `scripts/`、`update.sh` | 本地启动、构建和验证；更新由人手动执行 |
| `deploy/` | 部署参考，含历史兼容脚本，不代表当前启用 |
| `bin/`、`web/dist/`、`web/node_modules/` | 忽略的构建产物、依赖，不提交 |
| `.local/`、`.panel/`、`.demo/` | 私有开发/生产/历史演示状态，不提交、不随意删除 |

运行角色和并发边界见[架构说明](docs/architecture.md)。`make help` 可查看入口。**`make build` 只是通用 Go 编译，不是正式 UI 打包；正式部署必须用 `make panel-build`。**

`cmd/api`、`cmd/ws`、`cmd/worker`、`cmd/web` 保留给开发及历史分进程兼容，不是额外的正式项目；`cmd/sim` 是回环测试工具。`scripts/democtl.sh` / `build-demo.sh` 属于历史演示，依赖相邻旧 UI，不用于 5174 或正式构建。保留它们以免破坏兼容测试，不再推荐运行。

## 验证与尚未完成的边界

- [本地与生产一致性](docs/local-production.md) · [安装与更新索引](docs/部署.md)
- [模块、任务与路由](docs/extensions.md) · [恢复演练](docs/operations.md)
- [性能记录](docs/performance.md) · [历史架构待补清单](docs/ARCHITECT-BACKLOG.md)

登录、权限、数据库、路由验收不等于真机业务或万台长连接验收；现有并发模块和本机 echo 结果不能证明共享生产机支持 10,000+ 真实设备。未接入的设备能力不伪造成功，不能用首页 200 或宝塔“运行中”代替完整验收。
