#!/bin/sh
set -eu

if [ "$#" -ne 1 ] || [ ! -x "$1" ]; then
    printf 'Usage: %s /path/to/linux-gonn-binary\n' "$0" >&2
    exit 2
fi

fixture=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
binary=$(CDPATH= cd -- "$(dirname -- "$1")" && pwd)/$(basename -- "$1")
store=$(mktemp -d /var/tmp/gonn-inn-checkpoint.XXXXXX)
trap 'rm -rf -- "$store"' EXIT

podman_fixture() {
    podman --root "$store/root" --runroot "$store/run" --storage-driver=vfs "$@"
}

image=localhost/gonn-inn-checkpoint:local
podman_fixture build --quiet --tag "$image" --file "$fixture/Containerfile" "$fixture"
podman_fixture run --rm --network none --security-opt label=disable \
    --volume "$binary:/usr/local/bin/gonn:ro" "$image"
