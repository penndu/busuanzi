#!/bin/sh
set -eu

IMAGE="${IMAGE:-busuanzi:dusays-candidate}"
REDIS_IMAGE="${REDIS_IMAGE:-redis:8.12.2}"
PORT="${PORT:-18081}"
SUFFIX="$$"
NETWORK="busuanzi-smoke-net-$SUFFIX"
APP="busuanzi-smoke-app-$SUFFIX"
REDIS="busuanzi-smoke-redis-$SUFFIX"
SECRET="0123456789abcdef0123456789abcdef"
TEST_PASSWORD="isolated-test-only"

cleanup() {
    docker rm -f "$APP" "$REDIS" >/dev/null 2>&1 || true
    docker network rm "$NETWORK" >/dev/null 2>&1 || true
}
trap cleanup EXIT INT TERM

docker network create "$NETWORK" >/dev/null
docker run -d --name "$REDIS" --network "$NETWORK" \
    "$REDIS_IMAGE" redis-server --requirepass "$TEST_PASSWORD" >/dev/null

docker run -d --name "$APP" --network "$NETWORK" \
    -p "127.0.0.1:$PORT:8080" \
    --read-only \
    --tmpfs /app/dist:rw,noexec,nosuid,size=4m,uid=10001,gid=10001,mode=0755 \
    --cap-drop ALL --security-opt no-new-privileges \
    -e API_SERVER=https://bsz.dusays.com \
    -e WEB_ADDRESS=0.0.0.0:8080 \
    -e WEB_CORS='*' \
    -e WEB_LOG=false \
    -e WEB_TRUSTEDPROXIES=127.0.0.1,::1 \
    -e REDIS_ADDRESS="$REDIS:6379" \
    -e REDIS_PASSWORD="$TEST_PASSWORD" \
    -e REDIS_PREFIX=bsz_smoke \
    -e BSZ_SECRET="$SECRET" \
    -e BSZ_EXPIRE=0 \
    "$IMAGE" >/dev/null

attempt=0
until curl -fsS "http://127.0.0.1:$PORT/readyz" >/dev/null 2>&1; do
    attempt=$((attempt + 1))
    if [ "$attempt" -ge 30 ]; then
        docker logs "$APP"
        echo "application did not become ready" >&2
        exit 1
    fi
    sleep 1
done

post1=$(curl -fsS -X POST "http://127.0.0.1:$PORT/api" \
    -H 'Origin: https://example.com' \
    -H 'x-bsz-referer: https://example.com/post/1')
post2=$(curl -fsS -X POST "http://127.0.0.1:$PORT/api" \
    -H 'Origin: https://example.com' \
    -H 'x-bsz-referer: https://example.com/post/1')
get=$(curl -fsS "http://127.0.0.1:$PORT/api" \
    -H 'Origin: https://example.com' \
    -H 'x-bsz-referer: https://example.com/post/1')
put_status=$(curl -sS -o /dev/null -w '%{http_code}' -X PUT "http://127.0.0.1:$PORT/api" \
    -H 'x-bsz-referer: https://example.com/post/1')
jsonp=$(curl -fsS "http://127.0.0.1:$PORT/jsonp?callback=smokeCallback" \
    -H 'Referer: https://example.com/post/1')
invalid_jsonp_status=$(curl -sS -o /dev/null -w '%{http_code}' \
    "http://127.0.0.1:$PORT/jsonp?callback=bad%29%3Balert%281%29" \
    -H 'Referer: https://example.com/post/1')
preflight=$(curl -fsS -D - -o /dev/null -X OPTIONS "http://127.0.0.1:$PORT/api" \
    -H 'Origin: https://example.com' \
    -H 'Access-Control-Request-Method: PUT')
js=$(curl -fsS "http://127.0.0.1:$PORT/js")
home=$(curl -fsS "http://127.0.0.1:$PORT/")

python3 - "$post1" "$post2" "$get" "$jsonp" <<'PY'
import json
import re
import sys

post1, post2, get, jsonp = sys.argv[1:]
p1 = json.loads(post1)["data"]
p2 = json.loads(post2)["data"]
g = json.loads(get)["data"]
match = re.fullmatch(r"try\{smokeCallback\((\{.*\})\);\}catch\(e\)\{\}", jsonp)
assert match, jsonp
j = json.loads(match.group(1))
assert p1 == {"site_pv": 1, "site_uv": 1, "page_pv": 1, "page_uv": 1}, p1
assert p2 == {"site_pv": 2, "site_uv": 1, "page_pv": 2, "page_uv": 1}, p2
assert g == p2, (g, p2)
assert j == {"site_pv": 4, "site_uv": 1, "page_pv": 4, "page_uv": 1}, j
PY

[ "$put_status" = "204" ]
[ "$invalid_jsonp_status" = "400" ]
case "$preflight" in *"Access-Control-Allow-Methods: GET, POST, PUT, HEAD, OPTIONS"*) ;; *) exit 1 ;; esac
case "$preflight" in *"Access-Control-Allow-Origin: *"*) ;; *) exit 1 ;; esac
case "$js" in *"https://bsz.dusays.com/api"*) ;; *) exit 1 ;; esac
case "$home" in *"杜老师说 · BSZ"*) ;; *) exit 1 ;; esac
[ "$(docker inspect -f '{{.Config.User}}' "$APP")" = "10001:10001" ]

if docker logs "$APP" 2>&1 | grep -Eq "$TEST_PASSWORD|$SECRET"; then
    echo "sensitive value found in application logs" >&2
    exit 1
fi

echo "Smoke tests passed: POST, PUT, GET, JSONP, CORS, static assets, non-root, redacted logs."
