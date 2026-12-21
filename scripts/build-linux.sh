#!/bin/sh
# Builds Vicent for Linux, with the UI inside the executable, as Brine's
# "Install Vicent" takes it from this repository's GitHub Releases:
#
#   dist/vicent_<version>_linux_amd64.tar.gz
#   dist/vicent_<version>_linux_arm64.tar.gz
#   dist/SHA256SUMS
#   dist/ffmpeg-<version>.tar.xz, dist/x264-<commit>.tar.gz, dist/zlib-<version>.tar.xz
#
# Each archive holds, at its root: the executable `vicent` and its LICENSE,
# and `ffmpeg` and `ffprobe` (static, built here from source by
# scripts/build-ffmpeg.sh) with their LICENSE.ffmpeg. Brine puts that folder
# on the PATH; Vicent also looks next to itself. Without the two, Vicent
# works without video and says so.
#
# SHA256SUMS is what `sha256sum` writes for the two archives: check with
# `sha256sum -c SHA256SUMS`. The other files are the source ffmpeg and
# ffprobe were built from: the GPL asks that it be handed out with them, so
# all of dist/ goes into the same Release.
#
#   scripts/build-linux.sh [version]
#
# The version is the argument, or $VERSION, or the tag HEAD is at; a leading
# "v" goes ("v0.6.0" is version 0.6.0). `vicent version` prints it.
# Needs go, node and pnpm (the versions in go.mod and package.json), tar,
# gzip, sha256sum, and what scripts/build-ffmpeg.sh needs (curl, xz, make,
# nasm). The first build of ffmpeg takes a while; it is kept in
# .cache/ffmpeg (or $FFMPEG_CACHE) and reused while its versions stay.
set -eu

cd "$(dirname "$0")/.."

version=${1:-${VERSION:-}}
if [ -z "$version" ]; then
  version=$(git describe --tags --exact-match 2>/dev/null || true)
fi
version=${version#v}
if [ -z "$version" ]; then
  echo "build-linux: give a version (scripts/build-linux.sh 0.6.0): HEAD is at no tag" >&2
  exit 2
fi
case $version in
  *[!0-9A-Za-z.+-]* | [!0-9]*)
    echo "build-linux: \"$version\" is not a version (like 0.6.0 or 0.6.0-rc.1)" >&2
    exit 2
    ;;
esac

# The same bytes from the same commit: files dated by the commit, not by today.
epoch=${SOURCE_DATE_EPOCH:-$(git log -1 --format=%ct 2>/dev/null || date +%s)}

echo "build-linux: the UI"
pnpm install --frozen-lockfile
pnpm build

# ffmpeg and ffprobe for both, built once for a given build script.
cache=${FFMPEG_CACHE:-.cache/ffmpeg}
stamp=$(sha256sum scripts/build-ffmpeg.sh | cut -c1-16)
for arch in amd64 arm64; do
  if [ "$(cat "$cache/$arch/.built" 2>/dev/null)" != "$stamp" ]; then
    rm -rf "$cache/$arch"
    scripts/build-ffmpeg.sh "$arch" "$cache"
    echo "$stamp" >"$cache/$arch/.built"
  fi
done

rm -rf dist
mkdir -p dist
for arch in amd64 arm64; do
  echo "build-linux: vicent $version for linux/$arch"
  stage=dist/.stage-$arch
  mkdir -p "$stage"
  CGO_ENABLED=0 GOOS=linux GOARCH=$arch go build -trimpath -buildvcs=false \
    -ldflags "-s -w -X main.version=$version" -o "$stage/vicent" ./cmd/vicent
  cp LICENSE "$stage/LICENSE"
  cp "$cache/$arch/ffmpeg" "$cache/$arch/ffprobe" "$cache/LICENSE.ffmpeg" "$stage/"
  chmod 755 "$stage/vicent" "$stage/ffmpeg" "$stage/ffprobe"
  chmod 644 "$stage/LICENSE" "$stage/LICENSE.ffmpeg"
  tar -C "$stage" --sort=name --owner=0 --group=0 --numeric-owner --mtime="@$epoch" -cf - \
    LICENSE LICENSE.ffmpeg ffmpeg ffprobe vicent |
    gzip -n -9 >"dist/vicent_${version}_linux_${arch}.tar.gz"
  rm -rf "$stage"
done

(cd dist && sha256sum "vicent_${version}_linux_amd64.tar.gz" "vicent_${version}_linux_arm64.tar.gz" >SHA256SUMS)
# The source of ffmpeg and ffprobe, to publish next to them.
cp "$cache"/source/* dist/
echo "build-linux: done"
ls -l dist
