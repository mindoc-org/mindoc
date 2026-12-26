#!/usr/bin/env bash
# Verify startup with only the six documented writable volumes.
set -euo pipefail
image=${1:?pass the MinDoc image tag}
mounts=()
for dir in conf static views runtime database uploads; do
    mounts+=(--tmpfs "/mindoc/$dir:uid=10001,gid=10001,mode=0750")
done
for mode in custom empty; do
    docker run --rm -i -e TEST_CONFIG="$mode" --network none --read-only --user 10001:10001 "${mounts[@]}" \
        --entrypoint /bin/bash "$image" -seu <<'EOF'
test -s /etc/ssl/certs/ca-certificates.crt
test -s lib/jieba/jieba.dict.utf8
test -s lib/time/zoneinfo.zip
sample=__default_assets__/conf/app.conf.example
if [[ "$TEST_CONFIG" = custom ]]; then
    sed 's|^db_database=.*|db_database=./database/custom.db|' "$sample" >conf/app.conf.example
    # Preserve the SMTP settings of an existing install without the new CA option.
    sed -i '/^smtp_ca_file=/d;s/^form_user_name=.*/form_user_name="MinDoc Docs"/' conf/app.conf.example
    mkdir -p views/blog
    echo custom-template >views/blog/manage_edit.tpl
    echo custom-theme >static/theme.css
    echo user-content >uploads/example.txt
fi
./start.sh >runtime/start.log 2>&1 &
pid=$!
trap 'kill "$pid" 2>/dev/null || true' EXIT
for attempt in {1..150}; do
    if (echo > /dev/tcp/127.0.0.1/8181) 2>/dev/null; then break; fi
    if ! kill -0 "$pid" 2>/dev/null || [ "$attempt" = 150 ]; then
        tail -30 runtime/start.log
        exit 1
    fi
    sleep 0.2
done
kill "$pid"
wait "$pid" || true
trap - EXIT
if [[ "$TEST_CONFIG" = empty ]]; then
    cmp "$sample" conf/app.conf
    test -s database/mindoc.db
    exit 0
fi
cmp conf/app.conf.example conf/app.conf
test -s database/custom.db
test ! -e database/mindoc.db
cp conf/app.conf runtime/original
cp "$sample" conf/app.conf.example
./start.sh reindex >runtime/reindex.log 2>&1 || { tail -30 runtime/reindex.log; exit 1; }
cmp runtime/original conf/app.conf
grep -qx custom-template views/blog/manage_edit.tpl
grep -qx custom-theme static/theme.css
grep -qx user-content uploads/example.txt
test ! -e database/mindoc.db
EOF
done
