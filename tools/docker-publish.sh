#!/usr/bin/env bash
# release.yml serializes this whole operation, including the latest lookup.
set -euo pipefail
version=$1
destination=$2
podman manifest push --all mindoc-release "$destination:$version"
latest=$(gh api "repos/$GITHUB_REPOSITORY/releases/latest" --jq .tag_name)
if [[ "$latest" == "$version" ]]; then
    podman manifest push --all mindoc-release "$destination:latest"
fi
