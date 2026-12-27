#!/bin/bash
set -eu
cd /mindoc
if [[ -d /mindoc-sync-host ]]; then
    echo "检测到旧版 /mindoc-sync-host 挂载。请先备份旧容器 /mindoc 下的实际数据，按 README 切换为直接挂载后重试。" >&2
    exit 1
fi
# Beego 在 Go 包初始化时读取会话配置，必须先准备全新站点的配置。
if [[ ! -e conf/app.conf && ! -L conf/app.conf ]]; then
    mkdir -p conf
    template=conf/app.conf.example
    if [[ ! -e "$template" && ! -L "$template" ]]; then
        template=__default_assets__/conf/app.conf.example
    fi
    (umask 077; cp --no-clobber "$template" conf/app.conf)
fi
# Only the six data mounts may be writable. Keep temporary exports off public mounts.
if [[ -z ${TMPDIR:-} && ! -w /tmp ]]; then
    export TMPDIR=/mindoc/runtime/tmp
    (umask 077; mkdir -p "$TMPDIR")
fi
if [[ -z ${HOME:-} || ! -w $HOME ]]; then
    export HOME=/mindoc/runtime/calibre-home
    (umask 077; mkdir -p "$HOME")
fi
if [[ "${1:-}" == "reindex" ]]; then
    exec ./mindoc "$@"
fi

# 同一进程先迁移资源和数据库，再启动服务。仅空库初始化管理员和示例项目。
exec ./mindoc -bootstrap "$@"
