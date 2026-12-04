#!/bin/sh
set -eu
umask 022

cd "$(dirname "$0")/.."
mkdir -p dist
stage=$(mktemp -d dist/.package.XXXXXX)
trap 'rm -rf -- "$stage"' EXIT
trap 'exit 1' HUP INT TERM

linux_binary=soundboard-probe-linux
linux_ui=pulse-soundboard
legacy_linux_ui=live-engine-soundboard-ui
windows_binary=soundboard-probe.exe
windows_ui=Pulse-Soundboard.exe
linux_archive=live-engine-soundboard-linux-amd64.tar.gz
windows_archive=live-engine-soundboard-windows-amd64.zip
version=${1:-0.1.0~probe3}
dpkg --validate-version "$version"
deb=live-engine-soundboard_${version}_amd64.deb

export CGO_ENABLED=0 GOARCH=amd64 GOAMD64=v1
ldflags="-s -w -X github.com/tomihq/live-engine-soundboard/internal/version.Version=$version"
win_ldflags="-X github.com/tomihq/live-engine-soundboard/internal/version.Version=$version"
GOOS=linux go build -trimpath -ldflags "$ldflags" -o "$stage/$linux_binary" ./cmd/soundboard
GOOS=linux CGO_ENABLED=1 go build -trimpath -ldflags "$ldflags" -o "$stage/$linux_ui" ./cmd/soundboard-ui
GOOS=windows go build -trimpath -ldflags "$win_ldflags" -o "$stage/$windows_binary" ./cmd/soundboard
GOOS=windows go build -trimpath -ldflags "$win_ldflags -H windowsgui" -o "$stage/$windows_ui" ./cmd/soundboard-ui

install -m644 packaging/THIRD-PARTY-LICENSES.txt "$stage/THIRD-PARTY-LICENSES.txt"
ln -s "$linux_ui" "$stage/$legacy_linux_ui"
tar -czf "$stage/$linux_archive" -C "$stage" "$linux_ui" "$legacy_linux_ui" "$linux_binary" THIRD-PARTY-LICENSES.txt
install -Dm755 "$stage/$windows_ui" "$stage/windows/$windows_ui"
install -m644 packaging/LEEME-Windows.txt "$stage/windows/LEEME.txt"
install -m644 packaging/THIRD-PARTY-LICENSES.txt "$stage/windows/THIRD-PARTY-LICENSES.txt"
(cd "$stage/windows" && zip -q "../$windows_archive" "$windows_ui" LEEME.txt THIRD-PARTY-LICENSES.txt)

pkg="$stage/deb"
install -Dm755 "$stage/$linux_binary" "$pkg/usr/bin/live-engine-soundboard"
install -Dm755 "$stage/$linux_ui" "$pkg/usr/bin/$linux_ui"
ln -s "$linux_ui" "$pkg/usr/bin/$legacy_linux_ui"
install -Dm644 packaging/live-engine-soundboard.desktop \
    "$pkg/usr/share/applications/live-engine-soundboard.desktop"
install -Dm644 packaging/assets/icon.png \
    "$pkg/usr/share/icons/hicolor/256x256/apps/live-engine-soundboard.png"
install -Dm644 packaging/live-engine-soundboard.metainfo.xml \
    "$pkg/usr/share/metainfo/live-engine-soundboard.metainfo.xml"
install -Dm644 packaging/THIRD-PARTY-LICENSES.txt "$pkg/usr/share/doc/live-engine-soundboard/THIRD-PARTY-LICENSES.txt"
installed_kb=$(du -sk "$pkg" | cut -f1)
mkdir -p "$pkg/DEBIAN"
cat > "$pkg/DEBIAN/control" <<CONTROL
Package: live-engine-soundboard
Version: $version
Section: sound
Priority: optional
Architecture: amd64
Installed-Size: $installed_kb
Homepage: https://github.com/tomihq/live-engine-soundboard
Maintainer: tomihq
Depends: pipewire, pipewire-bin, libc6 (>= 2.34), libgtk-3-0t64 | libgtk-3-0
Recommends: pkexec
Description: Lightweight offline soundboard for gaming and OBS
 Drag and drop audio files, assign shortcuts with LiveSplit-style key
 detection, and trigger clips without stealing keys from your game.
CONTROL
dpkg-deb --root-owner-group --build "$pkg" "$stage/$deb"

for artifact in "$linux_binary" "$linux_ui" "$windows_binary" "$linux_archive" "$windows_archive" "$deb"; do
    mv -f -- "$stage/$artifact" "dist/$artifact"
done

downloads=dist/downloads
ubuntu_installer="$downloads/Ubuntu/Pulse-Soundboard-Ubuntu-x64.deb"
ubuntu_portable="$downloads/Ubuntu/Pulse-Soundboard-Ubuntu-x64.tar.gz"
windows_portable="$downloads/Windows/Pulse-Soundboard-Windows-x64.zip"
install -Dm644 "dist/$deb" "$ubuntu_installer"
install -Dm644 "dist/$linux_archive" "$ubuntu_portable"
install -Dm644 "dist/$windows_archive" "$windows_portable"
printf '%s\n' "Ubuntu installer: $ubuntu_installer" \
    "Ubuntu portable: $ubuntu_portable" "Windows portable: $windows_portable"
