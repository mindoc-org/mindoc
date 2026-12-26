#!/bin/sh
set -eu

export GOARCH=amd64
export GOOS=linux
export CC=/usr/local/musl/bin/musl-gcc
export CGO_ENABLED=1
TRAVIS_TAG=${TRAVIS_TAG:-$(git describe --tags --always)}
out=$(mktemp -d)
trap 'rm -f "$out/mindoc_linux_musl_amd64" "$out/LICENSE.md"; rmdir "$out"' EXIT
go build -tags mindoc_release -mod=readonly -o "$out/mindoc_linux_musl_amd64" -ldflags="-linkmode external -extldflags '-static' -w -X github.com/mindoc-org/mindoc/conf.VERSION=$TRAVIS_TAG -X 'github.com/mindoc-org/mindoc/conf.BUILD_TIME=$(date)' -X 'github.com/mindoc-org/mindoc/conf.GO_VERSION=$(go version)'" .
cp LICENSE.md "$out/"
zip -j -FS "../mindoc_linux_musl_amd64.zip" "$out/mindoc_linux_musl_amd64" "$out/LICENSE.md"
