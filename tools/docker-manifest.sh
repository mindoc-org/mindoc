#!/usr/bin/env bash
# Assemble the exact archives tested on the native runners. No registry access.
set -euo pipefail
podman manifest create mindoc-release
for arch in amd64 arm64; do
    podman manifest add mindoc-release "docker-archive:$PWD/images/$arch.tar"
done
podman manifest inspect mindoc-release | jq -e '
    [.manifests[].platform | .os + "/" + .architecture] | sort == ["linux/amd64","linux/arm64"]
'
