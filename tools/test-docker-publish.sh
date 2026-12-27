#!/usr/bin/env bash
# Exercise both manifest writes without credentials or a remote registry.
set -euo pipefail
dest="$RUNNER_TEMP/mindoc"
gh() {
    [[ "$*" == "api repos/$GITHUB_REPOSITORY/releases/latest --jq .tag_name" ]]
    echo v3.0.0
}
podman() {
    # The archives are identical in this rehearsal, so check who writes latest too.
    if [[ "${!#}" == *:latest && "$TEST_VERSION" != v3.0.0 ]]; then
        return 1
    fi
    command podman "$@"
}
export -f gh podman

# Old and new releases can finish in either order. Model the serialized
# promotion section used in release.yml.
publish() {
    TEST_VERSION="$1" flock "$RUNNER_TEMP/latest.lock" bash tools/docker-publish.sh "$1" "dir:$dest"
}
publish v3.0.0 &
current=$!
publish v2.9.0 &
old=$!
wait "$current"
wait "$old"
for tag in v3.0.0 v2.9.0 latest; do
    jq -e '[.manifests[].platform.architecture] | sort == ["amd64","arm64"]' "$dest:$tag/manifest.json"
done
cmp "$dest:v3.0.0/manifest.json" "$dest:latest/manifest.json"
