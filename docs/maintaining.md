# Maintaining Live Engine Soundboard

## Run from source

Use Go 1.24 or later and a desktop session with PipeWire. On Ubuntu, the `pipewire-bin` package provides `pw-play`. Run the following command from the repository root to play the built-in tone once.

```bash
go run ./cmd/soundboard -play
```

Run `go run ./cmd/soundboard` to open the interactive library. Pass `-wav "/path/to/clip.wav"` to replace the built-in tone for the one-shot mode or the plain `play` command. The startup clip accepts a local 48 kHz PCM16 WAV file.

## Build from source

With Go 1.24 or later installed, run these commands in PowerShell from the repository root.

```powershell
$env:CGO_ENABLED = '0'
$env:GOOS = 'windows'
$env:GOARCH = 'amd64'
go test ./...
go build -trimpath -ldflags '-s -w' -o dist/soundboard-probe.exe ./cmd/soundboard
```

Run `go test ./...` with the host's default Go target to execute the portable tests on Linux. See the Windows endpoint test and idle acceptance checks in [benchmarking.md](benchmarking.md). The [architecture plan](architecture.md) records the platform boundaries, dependency assessment, and milestones.

To regenerate the x64 portable archives and Ubuntu installer on Ubuntu, run `./scripts/package-portable.sh` with Go, `tar`, `zip`, and `dpkg-deb` installed. The script writes the packages to `dist/`.

## Publish a release

Run **Build release packages** from GitHub Actions to build and inspect the downloads for the current branch. That manual run produces an Actions artifact.

To publish the version to Releases, push an annotated version tag on the commit you want to ship. The workflow waits for the Windows checks and Ubuntu packages before publishing. A tag with a suffix such as `-probe3` becomes a GitHub prerelease.

```bash
git tag -a v0.1.0-probe3 -m "Live Engine Soundboard v0.1.0-probe3"
git push origin v0.1.0-probe3
```

