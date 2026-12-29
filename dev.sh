#!/bin/sh
# Runs a command with Go in a container, so nothing has to be installed. Example: ./dev.sh go test ./...
exec nice podman run --rm --cpus 2 -v "$(dirname "$(realpath "$0")")":/src -v wirewatch-go:/go -v wirewatch-cache:/root/.cache \
  -w /src -e CGO_ENABLED=0 docker.io/library/golang:1.27-alpine "$@"
