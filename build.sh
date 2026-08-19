#!/usr/bin/env bash
set -euo pipefail

version="${VERSION:-dev}"
commit="${COMMIT:-$(git rev-parse --short HEAD 2>/dev/null || printf unknown)}"
goos="$(go env GOOS)"
goarch="$(go env GOARCH)"

case "$goos" in
  linux) extension="so" ;;
  darwin) extension="dylib" ;;
  windows) extension="dll" ;;
  *) echo "unsupported GOOS: $goos" >&2; exit 1 ;;
esac

mkdir -p dist
output="dist/agentrouter-usagefix-${goos}-${goarch}.${extension}"
CGO_ENABLED=1 go build -buildmode=c-shared \
	-buildvcs=false \
  -trimpath \
  -ldflags="-s -w -X main.version=${version} -X main.commit=${commit}" \
  -o "$output" .

echo "$output"
