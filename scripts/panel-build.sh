#!/bin/bash
# Build the real production UI into ONE Go executable. No service/config changes.
set -euo pipefail
cd "$(dirname "$0")/.."
mkdir -p bin
chmod 755 bin
# Resolve SDK for this build only; do not change the host's selected Go version.
if ! command -v go >/dev/null 2>&1; then
 go_bin=${YK_GO_BIN:-}
 if [[ -z $go_bin && -r /etc/ykgo/go-bin ]]; then
  IFS= read -r go_bin < /etc/ykgo/go-bin || true
 fi
 [[ $go_bin == /* && ${go_bin##*/} == go && -x $go_bin ]] || {
  echo 'Go SDK not in PATH; select the BaoTa command-line SDK or set YK_GO_BIN=/SDK/bin/go.' >&2
  exit 1
 }
 export PATH="$(dirname "$go_bin"):$PATH"
fi
# BaoTa manual tasks may have no HOME. Keep fallback caches inside ignored bin/.
if [[ -z ${HOME:-} ]]; then
 export GOMODCACHE=${GOMODCACHE:-"$PWD/bin/.build-cache/gomod"}
 export GOCACHE=${GOCACHE:-"$PWD/bin/.build-cache/go"}
fi
lock=bin/.panel-build-lock
mkdir "$lock" 2>/dev/null || { echo 'Panel build already running; inspect before removing its lock' >&2; exit 1; }
cleanup() { rm -f internal/panelui/static/{index.html,app.js,app.css,favicon.svg} bin/.ykgo-new; rmdir "$lock"; }
trap cleanup EXIT
npm --prefix web ci --include=dev --ignore-scripts --no-audit --no-fund
npm --prefix web run build
for name in index.html app.js app.css favicon.svg; do cp "web/dist/$name" "internal/panelui/static/$name"; done
[[ "$PWD" != *"'"* && "$PWD" != *$'\n'* ]] || { echo 'Use a project path without apostrophes/newlines' >&2; exit 1; }
go build -trimpath -ldflags "-X 'main.defaultDataDir=$PWD/.panel'" -o bin/.ykgo-new ./cmd/panel
chmod 755 bin/.ykgo-new
mv -f bin/.ykgo-new bin/ykgo
if [[ ! -e .panel ]]; then
 mkdir -m 700 .panel
 # BaoTa's normal www runner can write only the fresh private data directory.
 if [[ $EUID == 0 && $(uname -s) == Linux ]] && id www >/dev/null 2>&1; then chown www:www .panel; fi
fi
echo 'Built bin/ykgo: one process/port with embedded UI, API, WS and Worker.'
echo 'BaoTa Go executable: PROJECT/bin/ykgo ; port: 9110 ; command args: -origin https://YOUR_DOMAIN'
