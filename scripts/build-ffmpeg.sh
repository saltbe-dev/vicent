#!/bin/sh
# Builds the ffmpeg and ffprobe that go into Vicent's Linux release
# (scripts/build-linux.sh), from source, as static executables that run on
# any Linux of that architecture:
#
#   scripts/build-ffmpeg.sh <amd64|arm64> <out-dir>
#
# leaves in <out-dir>:
#
#   <arch>/ffmpeg, <arch>/ffprobe    the executables
#   LICENSE.ffmpeg                   what they are made of and their licenses
#   source/                          the very source archives they were built from
#
# Why from source: ffmpeg with x264 is under the GPL, which asks whoever
# hands out the executables to hand out the source they came from. Built
# here, that source is exactly the archives below, fetched at a fixed
# version, checked against a fixed SHA-256, and published next to the
# executables in the same Release.
#
# What is in it: ffmpeg's own decoders, encoders, formats and filters,
# x264 for H.264, and zlib. No network protocols and nothing found on the machine that
# builds (--disable-autodetect), so two builds are made of the same things.
#
# Needs: a POSIX shell, curl, tar, xz, gzip, sha256sum, make, and nasm (for
# amd64). The C compiler is Zig's, fetched here at a fixed version, because
# it builds for both architectures and for musl (static) from any Linux.
#
# To move to a new version: change the version and the SHA-256 together
# (sha256sum of the archive from the URL below), build both architectures,
# and run Vicent's tests with VICENT_FFMPEG set to the new ffmpeg.
set -eu

FFMPEG_VERSION=8.1.4
FFMPEG_URL=https://ffmpeg.org/releases/ffmpeg-$FFMPEG_VERSION.tar.xz
FFMPEG_SHA256=8155bdaf6640bfcec206d543a152832d1737a225eb64edf7d9e4f912f0f04bac

# x264 has no releases: this is its "stable" branch at a fixed commit.
X264_COMMIT=b35605ace3ddf7c1a5d67a2eb553f034aef41d55
X264_URL=https://code.videolan.org/videolan/x264/-/archive/$X264_COMMIT/x264-$X264_COMMIT.tar.gz
X264_SHA256=cd71a7515b0e9a012e1ac9b1f8415bebcaf6fc97d4db32286642ac4c0fbe24f9

# zlib, for PNG (titles and captions are laid over the video as pictures).
ZLIB_VERSION=1.4
ZLIB_URL=https://github.com/madler/zlib/releases/download/v$ZLIB_VERSION/zlib-$ZLIB_VERSION.tar.xz
ZLIB_SHA256=4f11c512053d7bab8d9e9b89bde3575add3e4c50a383b42ef6cb837035fc5a7c

# The compiler (a build tool: nothing of Zig's own goes into the result but
# the C library it carries, musl, and the compiler's runtime).
ZIG_VERSION=0.17.1
ZIG_SHA256_x86_64=3581863e3cbcfd0fce0efc682ce7e9e93da96668a977791d356a26d2a7e9b17a
ZIG_SHA256_aarch64=a1546d5646eb184437918d6635ca6b762a0e889eac09cef720ee7a1ed3fe7795

arch=${1:-}
out=${2:-}
case $arch in
  amd64) cpu=x86_64 ;;
  arm64) cpu=aarch64 ;;
  *)
    echo "usage: scripts/build-ffmpeg.sh <amd64|arm64> <out-dir>" >&2
    exit 2
    ;;
esac
[ -n "$out" ] || {
  echo "usage: scripts/build-ffmpeg.sh <amd64|arm64> <out-dir>" >&2
  exit 2
}
mkdir -p "$out"
out=$(cd "$out" && pwd)

case $(uname -m) in
  x86_64 | amd64) host=x86_64 zig_sha=$ZIG_SHA256_x86_64 ;;
  aarch64 | arm64) host=aarch64 zig_sha=$ZIG_SHA256_aarch64 ;;
  *)
    echo "build-ffmpeg: this builds on x86_64 or aarch64 Linux" >&2
    exit 2
    ;;
esac
for tool in curl tar xz gzip sha256sum make; do
  command -v "$tool" >/dev/null || {
    echo "build-ffmpeg: $tool is needed" >&2
    exit 2
  }
done
if [ "$cpu" = x86_64 ] && ! command -v nasm >/dev/null; then
  echo "build-ffmpeg: nasm is needed to build for amd64" >&2
  exit 2
fi

src=$out/source
tools=$out/.tools
work=$out/.work-$arch
rm -rf "$work"
mkdir -p "$src" "$tools" "$work/bin" "$out/$arch"

# fetch <url> <sha256> <file>: the file, only if it is the one expected.
fetch() {
  if [ ! -f "$3" ] || ! echo "$2  $3" | sha256sum -c --status; then
    echo "build-ffmpeg: fetching $(basename "$3")"
    curl -fsSL --retry 3 -o "$3.part" "$1"
    mv "$3.part" "$3"
  fi
  echo "$2  $3" | sha256sum -c --status || {
    echo "build-ffmpeg: $(basename "$3") is not the file expected (SHA-256 differs): not used" >&2
    exit 1
  }
}

ffmpeg_tar=$src/ffmpeg-$FFMPEG_VERSION.tar.xz
x264_tar=$src/x264-$X264_COMMIT.tar.gz
zlib_tar=$src/zlib-$ZLIB_VERSION.tar.xz
zig_tar=$tools/zig-$host-linux-$ZIG_VERSION.tar.xz
fetch "$FFMPEG_URL" "$FFMPEG_SHA256" "$ffmpeg_tar"
fetch "$X264_URL" "$X264_SHA256" "$x264_tar"
fetch "$ZLIB_URL" "$ZLIB_SHA256" "$zlib_tar"
fetch "https://ziglang.org/download/$ZIG_VERSION/zig-$host-linux-$ZIG_VERSION.tar.xz" "$zig_sha" "$zig_tar"

zig=$tools/zig-$host-linux-$ZIG_VERSION/zig
[ -x "$zig" ] || tar -C "$tools" -xJf "$zig_tar"

# The compiler under the names the two build systems ask for.
target=$cpu-linux-musl
wrap() {
  printf '#!/bin/sh\nexec "%s" %s "$@"\n' "$zig" "$2" >"$work/bin/$1"
  chmod +x "$work/bin/$1"
}
wrap cc "cc -target $target"
wrap hostcc "cc"
wrap ar "ar"
wrap ranlib "ranlib"
# x264 looks at an object file with `strings` to tell the byte order; this
# does as much where binutils is not installed.
if ! command -v strings >/dev/null; then
  cat >"$work/bin/strings" <<'EOF2'
#!/bin/sh
for f; do
  case $f in -*) ;; *) LC_ALL=C tr -c '[:print:]' '\n' <"$f" ;; esac
done
EOF2
  chmod +x "$work/bin/strings"
fi
# ffmpeg asks pkg-config where x264 and zlib are; the answer is always the
# ones built here.
prefix=$work/prefix
cat >"$work/bin/pkg-config" <<EOF
#!/bin/sh
for a; do
  case \$a in
    --version) echo 0.29.2; exit 0 ;;
    --atleast-pkgconfig-version) exit 0 ;;
  esac
done
case " \$* " in
  *" x264 "* | *" x264>"* | *" libx264 "*) libs="-lx264 -lpthread -lm" ;;
  *" zlib "*) libs="-lz" ;;
  *) exit 1 ;;
esac
for a; do
  case \$a in
    --cflags) printf '%s ' "-I$prefix/include" ;;
    --libs) printf '%s ' "-L$prefix/lib \$libs" ;;
    --modversion) printf '%s ' "1" ;;
  esac
done
echo
EOF
chmod +x "$work/bin/pkg-config"
PATH=$work/bin:$PATH
export PATH
jobs=$(getconf _NPROCESSORS_ONLN 2>/dev/null || echo 2)

echo "build-ffmpeg: x264 for $arch"
mkdir "$work/x264"
tar -C "$work/x264" --strip-components=1 -xzf "$x264_tar"
(
  cd "$work/x264"
  CC=cc AR=ar RANLIB=ranlib STRIP=true ./configure --host="$cpu-linux" --prefix="$prefix" \
    --enable-static --enable-pic --disable-cli --disable-opencl \
    --disable-avs --disable-swscale --disable-lavf --disable-ffms --disable-gpac --disable-lsmash
  make -j"$jobs"
  make install
) >"$work/x264.log" 2>&1 || {
  tail -n 40 "$work/x264.log" >&2
  echo "build-ffmpeg: x264 did not build (the whole log: $work/x264.log)" >&2
  exit 1
}

echo "build-ffmpeg: zlib for $arch"
mkdir "$work/zlib"
tar -C "$work/zlib" --strip-components=1 -xJf "$zlib_tar"
(
  cd "$work/zlib"
  CC=cc AR=ar RANLIB=ranlib CHOST="$cpu-linux" ./configure --static --prefix="$prefix"
  make -j"$jobs" libz.a
  make install
) >"$work/zlib.log" 2>&1 || {
  tail -n 40 "$work/zlib.log" >&2
  echo "build-ffmpeg: zlib did not build (the whole log: $work/zlib.log)" >&2
  exit 1
}

echo "build-ffmpeg: ffmpeg $FFMPEG_VERSION for $arch"
mkdir "$work/ffmpeg"
tar -C "$work/ffmpeg" --strip-components=1 -xJf "$ffmpeg_tar"
(
  cd "$work/ffmpeg"
  ./configure --prefix=/usr/local \
    --enable-cross-compile --arch="$cpu" --target-os=linux \
    --cc=cc --host-cc=hostcc --ar=ar --ranlib=ranlib --pkg-config=pkg-config --pkg-config-flags=--static \
    --enable-gpl --enable-libx264 --enable-zlib \
    --extra-cflags="-I$prefix/include" \
    --enable-static --disable-shared --disable-autodetect \
    --disable-doc --disable-debug --disable-ffplay --disable-network --disable-stripping \
    --extra-ldflags="-static -s -L$prefix/lib" --extra-version=vicent
  make -j"$jobs" ffmpeg ffprobe
) >"$work/ffmpeg.log" 2>&1 || {
  tail -n 40 "$work/ffmpeg.log" >&2
  echo "build-ffmpeg: ffmpeg did not build (the whole log: $work/ffmpeg.log)" >&2
  exit 1
}
cp "$work/ffmpeg/ffmpeg" "$work/ffmpeg/ffprobe" "$out/$arch/"
chmod 755 "$out/$arch/ffmpeg" "$out/$arch/ffprobe"

# What goes with the executables wherever they go.
musl=$tools/zig-$host-linux-$ZIG_VERSION/lib/libc/musl/COPYRIGHT
{
  cat <<EOF
ffmpeg and ffprobe, as they come with Vicent
============================================

These two executables are FFmpeg $FFMPEG_VERSION built with the x264 library
(commit $X264_COMMIT) and zlib $ZLIB_VERSION, linked
statically with the musl C library. Together they are under the GNU General Public License, version 2 or (at
your option) any later version. Its text is below.

The source they were built from is published with them, in the same release
of Vicent (https://github.com/saltbe-dev/vicent/releases):

  ffmpeg-$FFMPEG_VERSION.tar.xz
    sha256 $FFMPEG_SHA256
    from   $FFMPEG_URL
  x264-$X264_COMMIT.tar.gz
    sha256 $X264_SHA256
    from   $X264_URL
  zlib-$ZLIB_VERSION.tar.xz
    sha256 $ZLIB_SHA256
    from   $ZLIB_URL

and the script that builds them, scripts/build-ffmpeg.sh, is in Vicent's own
source at the release's tag, with the options used. Nothing was changed in
these sources. Vicent runs them as separate programs; Vicent itself is under
the AGPL-3.0 (see LICENSE).

FFmpeg is a trademark of Fabrice Bellard, originator of the FFmpeg project.

----------------------------------------------------------------------------
GNU GENERAL PUBLIC LICENSE, version 2 (FFmpeg's COPYING.GPLv2)
----------------------------------------------------------------------------

EOF
  cat "$work/ffmpeg/COPYING.GPLv2"
  cat <<EOF

----------------------------------------------------------------------------
zlib (zlib license)
----------------------------------------------------------------------------

EOF
  cat "$work/zlib/LICENSE"
  if [ -f "$musl" ]; then
    cat <<EOF

----------------------------------------------------------------------------
musl, the C library inside the executables (MIT license)
----------------------------------------------------------------------------

EOF
    cat "$musl"
  fi
} >"$out/LICENSE.ffmpeg"

rm -rf "$work"
echo "build-ffmpeg: done"
ls -l "$out/$arch"
