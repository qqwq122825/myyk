#!/bin/sh
set -eu
case "$1" in
 api) addr=${YK_API:-127.0.0.1:9101} ;;
 ws) addr=${YK_WS:-127.0.0.1:9102} ;;
 worker) addr=${YK_WORKER:-127.0.0.1:9103} ;;
 *) exit 2 ;;
esac
for address in $(echo "$addr"|tr ',' ' ');do
 case "$address" in 127.0.0.1:*) ;; *) exit 2 ;; esac
 n=0
 until curl --noproxy '*' -fs --max-time 2 "http://$address/readyz" >/dev/null;do
  if [ -n "${YK_PG_FILE:-}" ] && [ ! -f "$YK_PG_FILE" ] &&
     curl --noproxy '*' -fs --max-time 2 "http://$address/install-readyz" >/dev/null; then
   break
  fi
  n=$((n+1)); [ "$n" -lt 30 ] || exit 1
  sleep 0.2
 done
done
