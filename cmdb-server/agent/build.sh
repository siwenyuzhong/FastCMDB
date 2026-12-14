#!/usr/bin/env bash
# 一键构建 cmdb-agent 各平台二进制（agent 源码已迁移至 cmdb-server/agent，与服务端在线编译共用同一目录）。
# 产物: cmdb-agent-<os>-<arch>[.exe] 及对应 .version 版本戳，与 CMDB 下载/自更新接口约定一致。
set -euo pipefail

cd "$(dirname "$0")"
VERSION="$(cat VERSION)"
PLATFORMS="${*:-linux/amd64 linux/arm64 darwin/amd64 darwin/arm64 windows/amd64}"

export GOFLAGS=-mod=vendor
for p in $PLATFORMS; do
  os="${p%%/*}"; arch="${p##*/}"
  out="cmdb-agent-${os}-${arch}"
  [ "$os" = "windows" ] && out="${out}.exe"
  echo "building ${out} (${VERSION}) ..."
  CGO_ENABLED=0 GOOS="$os" GOARCH="$arch" go build -trimpath \
    -ldflags "-X main.version=${VERSION}" -o "$out" ./cmd/agent/
  printf '%s' "$VERSION" > "${out}.version"
done
echo "done: agent binaries stamped with version ${VERSION}"
