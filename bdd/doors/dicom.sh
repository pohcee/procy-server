#!/usr/bin/env bash
# Sends made-up DICOM studies through tunnels between devices (TestDicom), in a container with DCMTK and tcpdump.
# Needs Docker and about 6 GB of disk. The studies are generated: never use real patient data here.
set -euo pipefail
cd "$(dirname "$0")/../.."
image=procy-doors-dicom
docker build -q -t "$image" - >/dev/null <<DOCKERFILE
FROM golang:$(sed -n 's/^toolchain go//p' go.mod)-bookworm
RUN apt-get update -qq && apt-get install -y -qq --no-install-recommends dcmtk tcpdump >/dev/null
DOCKERFILE
exec docker run --rm --cap-add NET_ADMIN --cap-add NET_RAW \
  -v "$PWD:/src:ro" -v procy-doors-dicom-cache:/root/.cache -v procy-doors-dicom-mod:/go/pkg/mod \
  -w /src -e RPORT_TEST_DICOM=1 -e GOFLAGS=-buildvcs=false \
  "$image" go test -count=1 -timeout 60m -v -run '^TestDicom$' ./bdd/doors/
