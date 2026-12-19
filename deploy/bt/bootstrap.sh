#!/bin/bash
# One host, isolated PostgreSQL/Redis sockets. No public ports or firewall changes.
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
if [[ "$mode" == web ]]; then command -v openssl >/dev/null || die '需要 openssl 生成安装码'; fi
[[ $(git branch --show-current) == main && -z $(git status --porcelain) ]] || die '要求干净的 main 分支'
[[ -e .git/logs/refs/heads/main ]] || die '需要本地 main reflog'
for tool in go postgres initdb pg_dump pg_restore redis-server psql curl runuser systemctl flock ss tar pg_isready; do
    command -v "$tool" >/dev/null || die "缺少 $tool，先按部署文档安装依赖"
done
[[ $(postgres --version) == *" 16."* ]] || die '需 PostgreSQL 16'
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
install -d -m 700 -o postgres "$data/pg"
install -d -m 700 /var/backups/ykgo
command -v go > /etc/ykgo/go-bin
runuser -u ykbuild -- env -i HOME=/var/cache/ykbuild PATH=/usr/bin:/bin GOTOOLCHAIN=local "$(cat /etc/ykgo/go-bin)" version
if [[ ! -f /etc/ykgo/stack.env ]]; then
    cat > /etc/ykgo/stack.env <<ENV
YK_POSTGRES=postgres://ykgo@localhost/ykgo?host=/run/ykgo-pg&sslmode=disable
YK_REDIS=unix:///run/ykgo-redis/redis.sock
YK_SCHEMA=ykgo
YK_OBJECT_ROOT=$data/objects
YK_ORIGINS=https://$host
YK_SECURE_COOKIES=true
ENV
fi
install -m 755 deploy/ready.sh deploy/bt/{pg-ready,release}.sh "$base/deploy/"
install -m 644 deploy/ykgo@.service deploy/bt/ykgo-*.{service,path} "$units/"
install -m 644 deploy/bt/dependencies.conf "$units/ykgo@.service.d/"
if [[ "$mode" == web ]]; then
    install -d -m 700 -o ykgo "$webdir"
    install -d -m 755 "${webconf%/*}"
    cat > "$webconf" <<ENV
[Service]
Environment=YK_INSTALL_DIR=$webdir
Environment=YK_INSTALL_ORIGIN=https://$host
ReadWritePaths=$webdir
ENV
fi
if [[ ! -f "$data/pg/PG_VERSION" ]]; then
    runuser -u postgres -- initdb -D "$data/pg" --auth-local=peer --auth-host=reject --no-locale -E UTF8
fi
systemctl daemon-reload
systemctl enable --now ykgo-pg.service ykgo-redis.service
pg=(runuser -u postgres -- psql -X -h /run/ykgo-pg -d postgres -v ON_ERROR_STOP=1 -Atc)
if [[ -z $("${pg[@]}" "SELECT 1 FROM pg_roles WHERE rolname='ykgo'") ]]; then "${pg[@]}" 'CREATE ROLE ykgo LOGIN'; fi
if [[ -z $("${pg[@]}" "SELECT 1 FROM pg_database WHERE datname='ykgo'") ]]; then "${pg[@]}" 'CREATE DATABASE ykgo OWNER ykgo'; fi
systemctl start ykgo-deploy.service
existing=$(runuser -u ykgo -- psql -X -h /run/ykgo-pg -d ykgo -v ON_ERROR_STOP=1 -Atc "SELECT username FROM ykgo.users WHERE id='00000000-0000-0000-0000-000000000001' AND role='superadmin'")
create_admin() {
    runuser -u ykgo -- env -i YK_POSTGRES='postgres://ykgo@localhost/ykgo?host=/run/ykgo-pg&sslmode=disable' YK_SCHEMA=ykgo YK_INIT_USERNAME="$name" "$base/bin/api" init-admin
}
if [[ "$mode" == cli ]]; then ensure_admin "$existing"; fi
systemctl enable --now ykgo@api ykgo@ws ykgo@worker
for role in api ws worker; do "$base/deploy/ready.sh" "$role"; done
if [[ "$mode" == web ]]; then
    if [[ -z "$existing" ]]; then
        runuser -u ykgo -- sh "$base/src/scripts/issue-install-key.sh" "$webdir"
        echo "请在站点 HTTPS 配置完成后打开 https://$host/install"
        echo "一次性安装码文件：$webdir/install.key"
    else
        echo '已有超级管理员，未发放安装码。'
    fi
else
    finish_lock
fi
echo '已在本机启动。自动更新监听和 HTTPS 反向代理需按文档单独开启。'
