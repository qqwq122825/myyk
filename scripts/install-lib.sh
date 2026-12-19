# Shared by local and server installation. Never source an editable lock.
die() { echo "$*" >&2; exit 1; }
new_lock() {
    [[ ! -e "$lock" && ! -L "$lock" ]] || die "已有 $lock，不覆盖。"
    (set -C; printf 'state=pending\nusername=admin\npassword_file=\n' > "$lock")
    echo "已生成 ${lock}；可改 username，密码留到初始化时隐藏输入。"
}
private_file() {
    [[ -f "$1" && ! -L "$1" && -O "$1" ]] || die '要求当前账号拥有的普通文件'
    local mode
    case "$(uname -s)" in
        Darwin) mode=$(stat -f '%Lp' "$1");;
        *) mode=$(stat -c '%a' "$1");;
    esac
    [[ "$mode" == 600 || "$mode" == 400 ]] || die "文件权限须为 600 或 400：$1"
}
read_lock() {
    private_file "$lock"
    state= name= password_file=
    local k v
    while IFS='=' read -r k v || [[ -n "$k" ]]; do
        case "$k" in
            state) state=$v ;;
            username) name=$v ;;
            password_file) password_file=$v ;;
            completed_at|revision|steps|'') ;;
            *) die '配置字段不支持。不要把明文密码或命令写进 install.lock。' ;;
        esac
    done < "$lock"
    [[ "$state" == pending || "$state" == ready ]] || die '安装状态无效'
    [[ "$name" =~ ^[A-Za-z0-9_.-]{2,32}$ ]] || die '用户名须是 2–32 位字母、数字、点、下划线或短线'
    [[ -z "$password_file" || "$password_file" == install.password ]] || die '只支持同目录 install.password'
}
show_lock() {
    [[ -f "$lock" ]] || die '没有安装记录。'
    read_lock
    printf 'state=%s username=%s lock=%s\n' "$state" "$name" "$lock"
}
# Caller supplies the database query result and a create_admin function.
ensure_admin() {
    local existing=$1 secret confirm
    unset secret confirm
    if [[ -e "$lock" || -L "$lock" ]]; then
        read_lock
        [[ "$state" != ready || -n "$existing" ]] || die '锁已完成但库内缺管理员，请先核对数据，不自动重建。'
        [[ -z "$existing" || "$existing" == "$name" ]] || die '已有管理员与填写的用户名不同，未改动账号。'
    else
        name=${existing:-admin}
        password_file=
        if [[ -z "$existing" && -t 0 ]]; then
            read -r -p '超级管理员用户名 [admin]：' name
            name=${name:-admin}
        fi
    fi
    [[ -z "$existing" ]] || return 0
    if [[ -n "$password_file" ]]; then
        local file="${lock%/*}/$password_file"
        private_file "$file"
        create_admin < "$file"
        rm -- "$file"
    elif [[ -t 0 ]]; then
        IFS= read -rs -p '超级管理员密码（8–128 字符）：' secret; echo
        IFS= read -rs -p '再次输入密码：' confirm; echo
        [[ "$secret" == "$confirm" ]] || die '两次密码不一致'
        printf '%s\n' "$secret" | create_admin
        unset secret confirm
    else
        create_admin
    fi
}
finish_lock() {
    local tmp
    tmp=$(mktemp "$lock.tmp.XXXXXX")
    printf 'state=ready\nusername=%s\nrevision=%s\ncompleted_at=%s\nsteps=migrate,admin,api,ws,worker,readyz\n' \
        "$name" "$(git rev-parse --short HEAD 2>/dev/null || echo local)" "$(date -u +%FT%TZ)" > "$tmp"
    mv -f "$tmp" "$lock"
    show_lock
}
