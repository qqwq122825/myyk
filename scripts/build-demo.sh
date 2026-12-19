#!/bin/bash
# Vite receives a private staging copy. Never write to the original UI or its output.
set -euo pipefail
cd "$(dirname "$0")/.."
umask 077
root="$(pwd -P)"
legacy="$(cd "${YK_UI_SOURCE:-../远控/device-console}" && pwd -P)"
test -x "$legacy/node_modules/.bin/vite" || { echo "Install the UI dependencies first" >&2; exit 1; }
[[ ! -L "$root/.demo" ]] || exit 1
mkdir -p "$root/.demo"
stage=$(mktemp -d "$root/.demo/build.XXXXXXXX")
trap 'rm -rf "$stage"' EXIT
cp -R "$legacy/src" "$legacy/public" "$legacy/index.html" "$legacy/package.json" "$legacy/tsconfig.json" "$stage/"
ln -s "$legacy/node_modules" "$stage/node_modules"
cat > "$stage/vite.config.ts" <<'VITE'
import { defineConfig } from 'vite';
import react from '@vitejs/plugin-react';
export default defineConfig({plugins:[react()],define:{__GO_INVENTORY__:false},build:{sourcemap:false}});
VITE
cd "$stage"
# The Go demo uses the original console UI, including its control panel.
diff -qr "$legacy/src" "$stage/src"
node_modules/.bin/tsc --noEmit
node_modules/.bin/vite build
test -s dist/index.html
if [[ -d "$root/.demo/ui" ]]; then mv "$root/.demo/ui" "$stage/old"; fi
mv dist "$root/.demo/ui"
