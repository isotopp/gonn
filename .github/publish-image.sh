#!/bin/sh
# Publishes the image of a release, for the release workflow:
#   publish-image.sh <image> <version> <directory> <amd64 digest> <arm64 digest>
# The directory holds gonn-amd64.tar and gonn-arm64.tar. Each must have the
# SHA-256 digest that the job which built it gave. The image gets the tags
# <version>, MAJOR.MINOR and latest. A version that is in the registry already
# is never replaced.
set -eu
image=$1 version=$2 directory=$3 amd64=$4 arm64=$5

# An empty digest fails too.
for file in "$amd64  $directory/gonn-amd64.tar" "$arm64  $directory/gonn-arm64.tar"; do
	if ! echo "$file" | sha256sum --check --strict -; then
		echo "not the image that was built: $file" >&2
		exit 1
	fi
done

# Only the registry's own "no" counts. After any other error we do not know.
if answer=$(skopeo inspect --raw "docker://$image:$version" 2>&1); then
	echo "$image:$version is published already. Make the next patch version." >&2
	exit 1
fi
case $answer in
*"manifest unknown"*) ;;
*)
	echo "cannot tell whether $image:$version is published already: $answer" >&2
	exit 1
	;;
esac

podman manifest create gonn
podman manifest add gonn "oci-archive:$directory/gonn-amd64.tar"
podman manifest add gonn "oci-archive:$directory/gonn-arm64.tar"
podman manifest push --all gonn "docker://$image:$version"
for name in "${version%.*}" latest; do
	skopeo copy --all "docker://$image:$version" "docker://$image:$name"
done
skopeo inspect --raw "docker://$image:$version"
