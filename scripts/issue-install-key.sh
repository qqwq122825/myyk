#!/bin/sh
# Run as the application user after readiness checks. Never print the key.
set -eu
umask 077
cd "$1"
if [ ! -e install.key ]; then
    tmp=$(mktemp .key.XXXXXXXX)
    trap 'rm -f "$tmp"' EXIT
    openssl rand -hex 24 > "$tmp"
    ln "$tmp" install.key
fi
test ! -L install.key && test -s install.key
