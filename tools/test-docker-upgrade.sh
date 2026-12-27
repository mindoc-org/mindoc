#!/usr/bin/env bash
# Verify startup with only the six documented writable volumes.
set -euo pipefail
image=${1:?pass the MinDoc image tag}
# Exercise the bundled converter on the actual CPU, including its native libraries.
docker run --rm --network none --user 10001:10001 --entrypoint /bin/bash "$image" -ec '
    export HOME=/tmp
    LD_LIBRARY_PATH=/opt/calibre/lib ldd /opt/calibre/lib/libQt6WebEngineCore.so.6 > /tmp/pdf-libs
    if grep "not found" /tmp/pdf-libs; then exit 1; fi
    echo "<html><body>中文文档</body></html>" >/tmp/book.html
    ebook-convert /tmp/book.html /tmp/book.epub
    test -s /tmp/book.epub
    ebook-convert /tmp/book.epub /tmp/book.pdf
    test -s /tmp/book.pdf'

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

# Exercise the real entrypoint against the v2.3.0 snapshot on persistent mounts.
fixtures=internal/integration/testdata
site=$(mktemp -d)
container=
cleanup() {
    if [[ -n "$container" ]]; then
        docker logs --tail 30 "$container" >&2 || true
        docker rm -f "$container" >/dev/null
    fi
    rm -rf -- "$site"
}
trap cleanup EXIT
mounts=()
for dir in conf static views runtime database uploads; do
    mkdir "$site/$dir"
    mounts+=(-v "$site/$dir:/mindoc/$dir")
done
mkdir "$site/results"
sed 's|^db_database=.*|db_database=./database/legacy.db|' "$fixtures/v2.3.0-app.conf.txt" > "$site/original.conf"
cp "$site/original.conf" "$site/conf/app.conf"
mkdir "$site/static/js"
cp "$fixtures/v2.3.0-main.js.txt" "$site/static/js/main.js"
echo user-content > "$site/uploads/example.txt"
python3 - "$site/database/legacy.db" "$fixtures/v2.3.0.sql" <<'PY'
import pathlib, sqlite3, sys
with sqlite3.connect(sys.argv[1]) as db:
    db.executescript(pathlib.Path(sys.argv[2]).read_text())
    db.execute("UPDATE md_options SET option_value='false' WHERE option_name='ENABLED_CAPTCHA'")
    html = '<p>中文正文</p><img src="/static/images/book.jpg">'
    db.execute("UPDATE md_documents SET document_name='章节测试', markdown='v230-draft', "
               "published_markdown='中文正文', release=? WHERE document_id=1", (html,))
PY

for boot in 1 2 3 4; do
    echo "v2.3.0 upgrade, boot $boot"
    container=$(docker run -d --network none --read-only \
        -e MINDOC_ENABLE_EXPORT=true -e MINDOC_EXPORT_PROCESS_NUM=4 --user "$(id -u):$(id -g)" "${mounts[@]}" "$image")
    docker exec "$container" bash -ec '
        for i in {1..150}; do
            if (echo >/dev/tcp/127.0.0.1/8181) 2>/dev/null; then exit 0; fi
            sleep 0.2
        done
        exit 1'
    docker run --rm -i --network "container:$container" --read-only --user "$(id -u):$(id -g)" \
        -v "$site/results:/results" \
        python:3.13-slim-bookworm@sha256:e7eb637a371cde6969075753238611dfda78dc9eeea4b5790708ebf4f1addee7 \
        python - "$boot" < tools/test-docker-exports.py
    if [[ "$boot" == 1 ]]; then
        pdftotext "$site/results/book.pdf" "$site/results/book.txt"
        tr -d '[:space:]' < "$site/results/book.txt" | grep -F 中文正文
        docker exec -e HOME=/mindoc/runtime/calibre-home -e TMPDIR=/mindoc/runtime/tmp "$container" \
            ebook-convert runtime/cache/books/1/book.mobi runtime/check.txt
        grep -F 中文正文 "$site/runtime/check.txt"
    fi
    docker stop "$container" >/dev/null
    docker rm "$container" >/dev/null
    container=
    cmp "$site/original.conf" "$site/conf/app.conf"
    test ! -e "$site/database/mindoc.db"
    cmp static/js/main.js "$site/static/js/main.js"
    grep -qx user-content "$site/uploads/example.txt"
    python3 - "$site/database/legacy.db" <<'PY'
import sqlite3, sys
with sqlite3.connect(sys.argv[1]) as db:
    assert db.execute("SELECT markdown FROM md_documents WHERE document_id=1").fetchall() == [("v230-draft",)]
PY
done
