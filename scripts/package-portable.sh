#!/bin/sh
set -eu
umask 022

cd "$(dirname "$0")/.."
mkdir -p dist
stage=$(mktemp -d dist/.package.XXXXXX)
trap 'rm -rf -- "$stage"' EXIT
trap 'exit 1' HUP INT TERM

linux_binary=soundboard-probe-linux
windows_binary=soundboard-probe.exe
linux_archive=live-engine-soundboard-linux-amd64.tar.gz
windows_archive=live-engine-soundboard-windows-amd64.zip
version=${1:-0.1.0~probe2}
dpkg --validate-version "$version"
deb=live-engine-soundboard_${version}_amd64.deb

export CGO_ENABLED=0 GOARCH=amd64 GOAMD64=v1
GOOS=linux go build -trimpath -ldflags '-s -w' -o "$stage/$linux_binary" ./cmd/soundboard
GOOS=windows go build -trimpath -ldflags '-s -w' -o "$stage/$windows_binary" ./cmd/soundboard

tar -czf "$stage/$linux_archive" -C "$stage" "$linux_binary"
install -Dm755 "$stage/$windows_binary" "$stage/windows/Live Engine Soundboard.exe"
install -m644 packaging/LEEME-Windows.txt "$stage/windows/LEEME.txt"
(cd "$stage/windows" && zip -q "../$windows_archive" "Live Engine Soundboard.exe" LEEME.txt)

pkg="$stage/deb"
install -Dm755 "$stage/$linux_binary" "$pkg/usr/bin/live-engine-soundboard"
install -Dm644 packaging/live-engine-soundboard.desktop \
    "$pkg/usr/share/applications/live-engine-soundboard.desktop"
mkdir -p "$pkg/DEBIAN"
cat > "$pkg/DEBIAN/control" <<CONTROL
Package: live-engine-soundboard
Version: $version
Section: sound
Priority: optional
Architecture: amd64
Maintainer: Live Engine Soundboard contributors
Depends: pipewire, pipewire-bin
Description: Offline soundboard console probe
 Play a preloaded sound clip from the terminal using the local PipeWire session.
CONTROL
dpkg-deb --root-owner-group --build "$pkg" "$stage/$deb"

for artifact in "$linux_binary" "$windows_binary" "$linux_archive" "$windows_archive" "$deb"; do
    mv -f -- "$stage/$artifact" "dist/$artifact"
    printf '%s\n' "dist/$artifact"
done
