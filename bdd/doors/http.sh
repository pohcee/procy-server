#!/usr/bin/env bash
# Runs TestHTTP: a web server (nginx) and a client (curl) talk through tunnels between devices, in a container with
# nginx, curl and tcpdump. Needs Docker and about 4 GB of disk. The files are generated test data.
set -euo pipefail
cd "$(dirname "$0")/../.."
image=procy-doors-http
docker build -q -t "$image" - >/dev/null <<DOCKERFILE
FROM golang:$(sed -n 's/^toolchain go//p' go.mod)-bookworm
RUN apt-get update -qq && apt-get install -y -qq --no-install-recommends nginx curl tcpdump >/dev/null
DOCKERFILE
exec docker run --rm --cap-add NET_ADMIN --cap-add NET_RAW \
  -v "$PWD:/src:ro" -v procy-doors-http-cache:/root/.cache -v procy-doors-http-mod:/go/pkg/mod \
  -w /src -e RPORT_TEST_HTTP=1 -e GOFLAGS=-buildvcs=false \
  "$image" go test -count=1 -timeout 60m -v -run '^TestHTTP$' ./bdd/doors/
