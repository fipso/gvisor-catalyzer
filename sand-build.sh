#!/bin/sh
# Builds this tree's gVisor release (runsc and its helper binaries) into ./bin,
# inside gVisor's own build image. Needs only Docker; rootless Docker works.
#
#   ./sand-build.sh
#   sand runtime add gvisor-fork -adapter runsc -bin "$PWD/bin/runsc" -platform kvm
set -eu
cd "$(dirname "$0")"
image=sand-gvisor-build
docker build -q -t "$image" images/default >/dev/null
docker run --rm --entrypoint "" -v "$PWD:/src" -v sand-gvisor-bazel:/root/.cache/bazel -w /src "$image" sh -euc '
	target=//debian:gvisor-release-tar-bz2
	bazel build -c opt --jobs="$(nproc)" "$target"
	rm -rf bin && mkdir bin
	tar -xjf "$(bazel cquery -c opt --output=files "$target" 2>/dev/null)" -C bin
'
bin/runsc --version
