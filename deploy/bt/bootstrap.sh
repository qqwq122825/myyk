#!/bin/bash
# Default: panel-managed PostgreSQL, private Redis socket. No firewall changes.
set +x
set -euo pipefail
umask 077
cd "$(dirname "$0")/../.."
source scripts/install-lib.sh
[[ $EUID == 0 && $(pwd -P) == /opt/ykgo/src ]] || die '须在 /opt/ykgo/src 使用 root 执行'
[[ $(stat -c %u .) == 0 && $(stat -c %u ..) == 0 ]] || die '发布目录须由 root 持有'
lock=/etc/ykgo/install.lock
webdir=/var/lib/ykgo/install
webconf=/etc/systemd/system/ykgo@api.service.d/installer.conf
if [[ -f "$webconf" ]]; then
    if runuser -u ykgo -- test -f "$webdir/install.lock"; then
        echo "网页安装已锁定：$webdir/install.lock"
        exit 0
    fi
    if [[ "${1:-}" == status ]]; then
        echo '未检测到完成锁，请查看 /install 的实际状态。'
        exit 0
    fi
    [[ "${1:-}" != configure && "${1:-}" != --cli ]] || die '不能从网页安装切换为命令行初始化。'
fi
if [[ "${1:-}" == status ]]; then show_lock; exit; fi
if [[ "${1:-}" == configure ]]; then
    install -d -m 700 /etc/ykgo
    new_lock
    exit
fi
mode=web
if [[ "${1:-}" == --cli ]]; then mode=cli; shift; fi
if [[ -e "$lock" || -L "$lock" ]]; then
    read_lock
    if [[ "$state" == ready ]]; then show_lock; exit 0; fi
    [[ "$mode" == cli ]] || die '发现未完成的命令行配置，请用 --cli 或先备份并移走该配置。'
fi
[[ $# == 1 && $1 =~ ^[a-z0-9][a-z0-9.-]+[.][a-z]{2,63}$ ]] || die '用法：./install server 网站域名'
host=$1
[[ $(git branch --show-current) == main && -z $(git status --porcelain) ]] || die '要求干净的 main 分支'
[[ -e .git/logs/refs/heads/main ]] || die '需要本地 main reflog'
tools=(go node npm pg_dump pg_restore redis-server curl runuser systemctl flock ss tar)
if [[ "$mode" == cli ]]; then tools+=(postgres initdb psql pg_isready); fi
for tool in "${tools[@]}"; do
    command -v "$tool" >/dev/null || die "缺少 $tool，先按部署文档安装依赖"
done
if [[ "$mode" == cli ]]; then
    [[ $(postgres --version) == *" 16."* ]] || die '需 PostgreSQL 16'
fi
base=/opt/ykgo
data=/var/lib/ykgo
units=/etc/systemd/system
if [[ ! -f /etc/ykgo/managed-v1 ]]; then
    for path in "$data" /var/cache/ykbuild /var/backups/ykgo "$base"/{bin,deploy,releases} "$units"/ykgo* /etc/ykgo/{stack.env,go-bin}; do
        [[ ! -e "$path" && ! -L "$path" ]] || die "已有目录或服务：$path，停止以免覆盖"
    done
    for user in ykgo ykbuild; do
        if getent passwd "$user" >/dev/null || getent group "$user" >/dev/null; then die "已有账号或组：$user"; fi
    done
    [[ -z $(ss -H -ltn 'sport = :9101 or sport = :9102 or sport = :9103') ]] || die '默认端口已占用'
    install -d -m 700 /etc/ykgo
    echo "$host" > /etc/ykgo/managed-v1
fi
[[ $(cat /etc/ykgo/managed-v1) == "$host" ]] || die '已初始化其他域名，停止'
for user in ykgo ykbuild; do
    id "$user" &>/dev/null || useradd -r -U -M -s /sbin/nologin "$user"
done
install -d -m 755 "$base"/{deploy,releases} "$data" "$units/ykgo@.service.d"
install -d -m 700 -o ykbuild /var/cache/ykbuild
install -d -m 700 -o ykgo "$data/objects"
if [[ "$mode" == cli ]]; then install -d -m 700 -o postgres "$data/pg"; fi
install -d -m 700 /var/backups/ykgo
command -v go > /etc/ykgo/go-bin
node_dir=$(dirname "$(command -v node)")
[[ -x "$node_dir/npm" ]] || die '请把 node 和 npm 安装到同一个 bin 目录'
runuser -u ykbuild -- env -i HOME=/var/cache/ykbuild PATH="$node_dir:/usr/bin:/bin" node -e 'process.exit(parseInt(process.versions.node,10)>=22?0:1)' || die 'ykbuild 需要 Node.js 22 或更新版本'
printf '%s\n' "$node_dir" > /etc/ykgo/node-dir
runuser -u ykbuild -- env -i HOME=/var/cache/ykbuild PATH=/usr/bin:/bin GOTOOLCHAIN=local "$(cat /etc/ykgo/go-bin)" version
if [[ "$mode" == web && -f /etc/ykgo/stack.env ]] && ! grep -q '^YK_PG_FILE=' /etc/ykgo/stack.env; then
    die '已有旧部署，不能自动替换数据库。请先备份并单独迁移。'
fi
if [[ ! -f /etc/ykgo/stack.env ]]; then
    cat > /etc/ykgo/stack.env <<ENV
YK_REDIS=unix:///run/ykgo-redis/redis.sock
YK_SCHEMA=ykgo
YK_OBJECT_ROOT=$data/objects
YK_ORIGINS=https://$host
YK_SECURE_COOKIES=true
ENV
    if [[ "$mode" == web ]]; then
        printf 'YK_PG_FILE=%s/database.json\nYK_PG_ENDPOINTS=127.0.0.1:5432\n' "$webdir" >> /etc/ykgo/stack.env
    else
        echo 'YK_POSTGRES=postgres://ykgo@localhost/ykgo?host=/run/ykgo-pg&sslmode=disable' >> /etc/ykgo/stack.env
    fi
fi
install -m 755 deploy/ready.sh deploy/bt/release.sh deploy/bt/sync.sh scripts/check-ui.py "$base/deploy/"
install -m 644 deploy/bt/installer.conf.example "$base/deploy/nginx-install.conf"
install -m 644 deploy/ykgo@.service deploy/bt/ykgo-deploy.{service,path} deploy/bt/ykgo-sync.{service,timer} deploy/bt/ykgo-web.service deploy/bt/ykgo-redis.service "$units/"
install -d -m 700 /var/cache/ykgo-sync
if [[ ! -f /etc/ykgo/source-origin ]]; then
    git remote get-url origin > /etc/ykgo/source-origin
fi
if [[ "$mode" == cli ]]; then
    install -m 755 deploy/bt/pg-ready.sh "$base/deploy/"
    install -m 644 deploy/bt/ykgo-pg.service "$units/"
    printf '[Unit]\nWants=ykgo-pg.service\nAfter=ykgo-pg.service\n' > "$units/ykgo@.service.d/private-pg.conf"
fi
install -m 644 deploy/bt/dependencies.conf "$units/ykgo@.service.d/"
if [[ "$mode" == web ]]; then
    install -d -m 700 -o ykgo "$webdir"
    install -d -m 755 "${webconf%/*}"
    cat > "$webconf" <<ENV
[Service]
Environment=YK_INSTALL_DIR=$webdir
Environment=YK_INSTALL_ORIGIN=https://$host
Environment=YK_INSTALL_ACCESS=bootstrap-token
ReadWritePaths=$webdir
ENV
fi
systemctl daemon-reload
systemctl enable --now ykgo-redis.service
if [[ "$mode" == cli ]]; then
    if [[ ! -f "$data/pg/PG_VERSION" ]]; then
        runuser -u postgres -- initdb -D "$data/pg" --auth-local=peer --auth-host=reject --no-locale -E UTF8
    fi
    systemctl enable --now ykgo-pg.service
    pg=(runuser -u postgres -- psql -X -h /run/ykgo-pg -d postgres -v ON_ERROR_STOP=1 -Atc)
    if [[ -z $("${pg[@]}" "SELECT 1 FROM pg_roles WHERE rolname='ykgo'") ]]; then "${pg[@]}" 'CREATE ROLE ykgo LOGIN'; fi
    if [[ -z $("${pg[@]}" "SELECT 1 FROM pg_database WHERE datname='ykgo'") ]]; then "${pg[@]}" 'CREATE DATABASE ykgo OWNER ykgo'; fi
fi
systemctl start ykgo-deploy.service
if [[ "$mode" == cli ]]; then
    existing=$(runuser -u ykgo -- psql -X -h /run/ykgo-pg -d ykgo -v ON_ERROR_STOP=1 -Atc "SELECT username FROM ykgo.users WHERE id='00000000-0000-0000-0000-000000000001' AND role='superadmin'")
    create_admin() {
        runuser -u ykgo -- env -i YK_POSTGRES='postgres://ykgo@localhost/ykgo?host=/run/ykgo-pg&sslmode=disable' YK_SCHEMA=ykgo YK_INIT_USERNAME="$name" "$base/bin/api" init-admin
    }
    ensure_admin "$existing"
else
    export YK_PG_FILE="$webdir/database.json"
fi
systemctl enable --now ykgo@api ykgo@ws ykgo@worker ykgo-web.service
for role in api ws worker; do "$base/deploy/ready.sh" "$role"; done
if [[ "$mode" == web ]]; then
    echo "请在宝塔 PgSQL 创建专用空库，并仅在本站点 include /opt/ykgo/deploy/nginx-install.conf"
    echo "首次访问 https://$host/install：验证用户名 install；在私人终端 cat $webdir/install-access.token 查看口令。不要分享或提交口令。"
else
    finish_lock
fi
echo '已在本机启动。自动更新监听和 HTTPS 反向代理需按文档单独开启。'
