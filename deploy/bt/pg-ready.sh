#!/bin/sh
for i in $(seq 1 30); do
    pg_isready -q -h /run/ykgo-pg -d postgres && exit 0
    sleep 1
done
exit 1
