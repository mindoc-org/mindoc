FROM golang:1.27.5-bookworm@sha256:d545147393d9f53226bb60624f0f53a6173493c9d3eb456ec800e15b9152036e AS toolchain

# Build natively on each platform: sqlite and gojieba require C and C++.
FROM toolchain AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
ARG TAG
RUN arch=$(go env GOARCH) && TAG="${TAG:-$(cat VERSION)}" && \
    CGO_ENABLED=1 go build -mod=readonly -tags mindoc_release -o "/out/mindoc_linux_$arch" \
      -ldflags "-w -s -X github.com/mindoc-org/mindoc/conf.VERSION=$TAG" .

FROM toolchain AS calibre
RUN apt-get update && apt-get install -y --no-install-recommends xz-utils && rm -rf /var/lib/apt/lists/*
RUN set -eu; \
    case "$(dpkg --print-architecture)" in \
      amd64) arch=x86_64; sha=170e9d92f522a9fa0f9d4f66598d0431ebf5fed81c4874131117d132f2d470de ;; \
      arm64) arch=arm64; sha=903d7b97ae6eadb3a052139f12aac5747a2f20a28a0cf5a4c1eb106a1a46c4ba ;; \
      *) exit 1 ;; \
    esac; \
    curl -fsSL --retry 3 -o calibre.txz "https://github.com/kovidgoyal/calibre/releases/download/v9.21.0/calibre-9.21.0-$arch.txz"; \
    echo "$sha  calibre.txz" | sha256sum -c -; \
    mkdir /opt/calibre; tar -xJf calibre.txz -C /opt/calibre; rm calibre.txz

FROM ubuntu:24.04@sha256:541f4bc68ba6724c7bbf055e3f8e9fd1be134f690a5521a22e7904249ed82f09
WORKDIR /mindoc
ENV TZ=Asia/Shanghai
RUN export DEBIAN_FRONTEND=noninteractive && \
    apt-get update && apt-get upgrade -y && \
    apt-get install -y --no-install-recommends \
      ca-certificates tzdata fonts-wqy-microhei fonts-wqy-zenhei locales language-pack-zh-hans-base \
      libglx0 libegl1 libnss3 libxcomposite1 libxkbcommon-x11-0 libxdamage1 libxrandr2 libopengl0 \
      libxfixes3 libdbus-1-3 libxtst6 libasound2t64 libxkbfile1 libxcb-cursor0 libgbm1 libxkbcommon0 libstdc++6 && \
    ln -snf "/usr/share/zoneinfo/$TZ" /etc/localtime && echo "$TZ" > /etc/timezone && \
    locale-gen zh_CN.UTF-8 && rm -rf /var/lib/apt/lists/*

ENV LANG=zh_CN.UTF-8 LANGUAGE=zh_CN:en LC_ALL=zh_CN.UTF-8 \
    PATH="/opt/calibre:$PATH" QTWEBENGINE_CHROMIUM_FLAGS="--no-sandbox" QT_QPA_PLATFORM=offscreen \
    ZONEINFO=/mindoc/lib/time/zoneinfo.zip
COPY --from=calibre /opt/calibre /opt/calibre
RUN ebook-convert --version

# Required before startup even with a read-only root filesystem.
COPY lib/jieba /mindoc/lib/jieba
COPY lib/time/zoneinfo.zip /mindoc/lib/time/zoneinfo.zip
COPY conf/app.conf.example /mindoc/__default_assets__/conf/app.conf.example
COPY LICENSE.md /mindoc/
COPY start.sh /mindoc/
COPY --from=build /out/ /mindoc/
RUN chmod 755 start.sh && ln -s "mindoc_linux_$(dpkg --print-architecture)" mindoc && test -x ./mindoc

VOLUME ["/mindoc/conf","/mindoc/static","/mindoc/views","/mindoc/uploads","/mindoc/runtime","/mindoc/database"]
EXPOSE 8181/tcp
ENTRYPOINT ["/bin/bash", "/mindoc/start.sh"]
