#!/bin/sh
set -eu

API_SERVER="${API_SERVER:-http://127.0.0.1:8080}"
case "$API_SERVER" in
    http://*|https://*) ;;
    *) echo "API_SERVER must be an absolute http(s) URL" >&2; exit 1 ;;
esac
case "$API_SERVER" in
    *'|'*|*'&'*|*'\'*) echo "API_SERVER contains unsupported characters" >&2; exit 1 ;;
esac

# Rebuild runtime assets from the immutable template on every start so a new
# API_SERVER also takes effect after container restarts.
cp -a /app/dist-template/. /app/dist/
sed -i "s|http://127.0.0.1:8080|$API_SERVER|g" /app/dist/*.js

exec /app/busuanzi -c /app/config.yaml -d /app/dist
