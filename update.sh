#!/bin/bash
# Single-project update only: never restart processes or change runtime data.
set -euo pipefail

# Parse the whole function before pulling: Git may replace this script on disk.
main() {
    if [[ $# == 1 && $1 == --help ]]; then
        echo 'Usage: bash /PATH/TO/ykgo/update.sh'
        echo 'Pull main (fast-forward only), build UI + Go into bin/ykgo, then restart this Go project in BaoTa yourself.'
        echo 'For the new single-project mode only; no automatic restart, Nginx edits or database reset.'
        return
    fi
    [[ $# == 0 ]] || { echo 'Only --help is supported; no restart command is accepted.' >&2; exit 2; }
    local root branch lock revision
    root=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd -P)
    cd "$root"
    [[ $(git rev-parse --show-toplevel) == "$root" ]] || { echo 'Run the update script from the ykgo repository root.' >&2; exit 1; }
    branch=$(git symbolic-ref --quiet --short HEAD) || { echo 'Detached HEAD: switch to main first; nothing built.' >&2; exit 1; }
    [[ $branch == main ]] || { echo 'This update command only publishes main; nothing built.' >&2; exit 1; }
    lock=$(git rev-parse --git-path ykgo-panel-update.lock)
    mkdir "$lock" 2>/dev/null || { echo 'Another update is running (or its lock needs inspection); nothing changed.' >&2; exit 1; }
    UPDATE_LOCK_DIR=$lock
    trap 'rmdir -- "$UPDATE_LOCK_DIR"' EXIT
    trap 'exit 130' INT
    trap 'exit 143' TERM
    [[ -z $(git status --porcelain --untracked-files=normal) ]] || { echo 'Worktree has local changes/untracked files; preserve or commit them before updating. No reset/clean performed.' >&2; exit 1; }
    [[ ! -e bin/.panel-build-lock ]] || { echo 'A panel build is already running; wait before pulling source.' >&2; exit 1; }
    command -v make >/dev/null || { echo 'make is required; nothing pulled.' >&2; exit 1; }
    echo '1/2 Pulling main (fast-forward only)...'
    git pull --ff-only origin main
    revision=$(git rev-parse HEAD)
    [[ $revision == $(git rev-parse refs/remotes/origin/main) ]] || { echo 'Local main differs from origin/main; no reset and no build performed.' >&2; exit 1; }
    echo '2/2 Building production UI + Go...'
    make panel-build
    echo "UPDATE BUILD SUCCEEDED: $revision"
    echo "Executable: $root/bin/ykgo"
    echo '下一步：宝塔 → 对应的单 Go 项目（bin/ykgo）→ 重启。尚未重启/切换运行版本。'
    echo '数据库、账号与私有数据未重置；本脚本不修改 Nginx。旧分进程线上站仍使用原有手动发布任务。'
}

main "$@"
