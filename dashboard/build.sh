#!/bin/sh
# Builds the helper for Linux, on Intel and ARM, into deploy/bin.
# Name one of them, amd64 or arm64, to build only that.
set -eu
cd "$(dirname "$0")"
for arch in ${1:-amd64 arm64}; do
	CGO_ENABLED=0 GOOS=linux GOARCH=$arch go build -trimpath -ldflags "-s -w -X main.version=1.0" -o "deploy/bin/mcdash-$arch" .
done
