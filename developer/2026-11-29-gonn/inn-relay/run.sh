#!/bin/sh
set -eu

if [ "$#" -lt 1 ] || [ "$#" -gt 3 ] || [ ! -x "$1" ]; then
    printf 'Usage: %s /path/to/linux-gonn-binary [relay|release|posting|load [seconds]]\n' "$0" >&2
    exit 2
fi

fixture=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
binary=$(CDPATH= cd -- "$(dirname -- "$1")" && pwd)/$(basename -- "$1")
mode=${2:-relay}
target=relay
case "$mode" in
    relay|load) ;;
    release|posting) target=$mode ;;
    *) printf 'Unknown fixture mode %s\n' "$mode" >&2; exit 2 ;;
esac

store=$(mktemp -d /var/tmp/gonn-inn-checkpoint.XXXXXX)
trap 'rm -rf -- "$store"' EXIT
podman_fixture() {
    podman --root "$store/root" --runroot "$store/run" --storage-driver=vfs "$@"
}

image=localhost/gonn-inn-checkpoint:local
podman_fixture build --quiet --target "$target" --tag "$image" --file "$fixture/Containerfile" "$fixture"
if [ "$mode" = load ]; then
    printf 'Linux guest %s\n' "$(uname -srm)"
    df -Th "$store"
    podman_fixture run --rm --network none --security-opt label=disable \
        --volume "$binary:/usr/local/bin/gonn:ro" --entrypoint python3 "$image" \
        /fixture/load.py "${3:-15}"
else
    if [ "$mode" = posting ]; then
        set -- --hostname gonn-posting.checkpoint.test
    else
        set --
    fi
    podman_fixture run --rm --network none --security-opt label=disable "$@" \
        --volume "$binary:/usr/local/bin/gonn:ro" "$image" "$mode"
fi
