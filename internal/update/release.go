// Package update discovers releases and stages updates authorized by the user.
package update

import (
	"cmp"
	"context"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/tomihq/live-engine-soundboard/internal/version"
)

const releasesURL = "https://api.github.com/repos/tomihq/live-engine-soundboard/releases?per_page=100"
const maxPackageSize = 128 << 20

type Package int

const (
	WindowsPortable Package = iota + 1
	UbuntuPortable
	UbuntuDeb
)

type Release struct {
	Version string
	Tag     string
	Asset   string
	Size    int64
	Digest  string
}

func (r Release) URL() string {
	return version.RepoURL + "/releases/download/" + r.Tag + "/" + r.Asset
}

type githubRelease struct {
	Tag        string `json:"tag_name"`
	Draft      bool
	Prerelease bool
	Assets     []struct {
		Name   string
		Size   int64
		Digest string
		State  string
	}
}

var versionPattern = regexp.MustCompile(`^([0-9]+)\.([0-9]+)\.([0-9]+)(?:~([0-9A-Za-z]+(?:[.-][0-9A-Za-z]+)*))?$`)
var buildPattern = regexp.MustCompile(`^build[0-9]+$`)
var numericPart = regexp.MustCompile(`[0-9]+|[^0-9]+`)

// Check returns a newer release for the installed package, if one exists.
func Check(ctx context.Context, installed string, pkg Package) (*Release, error) {
	if !versionPattern.MatchString(installed) {
		return nil, nil
	}
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	response, err := fetch(ctx, releasesURL)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	var releases []githubRelease
	if err := json.NewDecoder(io.LimitReader(response.Body, 8<<20)).Decode(&releases); err != nil {
		return nil, err
	}
	return selectRelease(installed, pkg, releases), nil
}

func selectRelease(installed string, pkg Package, releases []githubRelease) *Release {
	current := versionPattern.FindStringSubmatch(installed)
	if current == nil {
		return nil
	}
	autoBuild := buildPattern.MatchString(current[4])
	var best *Release
	for _, release := range releases {
		if release.Draft || (release.Prerelease && current[4] == "") {
			continue
		}
		for _, asset := range release.Assets {
			candidate := Release{Version: packageVersion(release.Tag, asset.Name, pkg), Tag: release.Tag,
				Asset: asset.Name, Size: asset.Size, Digest: asset.Digest}
			if asset.State != "uploaded" || !validRelease(candidate) {
				continue
			}
			next := versionPattern.FindStringSubmatch(candidate.Version)
			if release.Prerelease && strings.HasPrefix(release.Tag, "build-") != autoBuild {
				continue
			}
			if compareVersions(next, current) > 0 &&
				(best == nil || compareVersions(next, versionPattern.FindStringSubmatch(best.Version)) > 0) {
				best = &candidate
			}
		}
	}
	return best
}

func packageVersion(tag, asset string, pkg Package) string {
	var suffix, stableName string
	switch pkg {
	case WindowsPortable:
		suffix, stableName = "-Windows-x64.zip", "live-engine-soundboard-windows-amd64.zip"
	case UbuntuPortable:
		suffix, stableName = "-Ubuntu-x64.tar.gz", "live-engine-soundboard-linux-amd64.tar.gz"
	case UbuntuDeb:
		suffix = "-Ubuntu-x64.deb"
	default:
		return ""
	}
	if run, ok := strings.CutPrefix(tag, "build-"); ok {
		name, ok := strings.CutPrefix(asset, "Pulse-Soundboard-")
		installed, matching := strings.CutSuffix(name, suffix)
		parts := versionPattern.FindStringSubmatch(installed)
		if ok && matching && parts != nil && buildPattern.MatchString(parts[4]) && parts[4] == "build"+run {
			return installed
		}
		return ""
	}
	tagVersion, ok := strings.CutPrefix(tag, "v")
	if !ok {
		return ""
	}
	installed := strings.Replace(tagVersion, "-", "~", 1)
	if pkg == UbuntuDeb {
		stableName = "live-engine-soundboard_" + installed + "_amd64.deb"
	}
	if asset == stableName && versionPattern.MatchString(installed) {
		return installed
	}
	return ""
}

func validRelease(r Release) bool {
	if r.Size <= 0 || r.Size > maxPackageSize || !strings.HasPrefix(r.Digest, "sha256:") || len(r.Digest) != 71 {
		return false
	}
	if _, err := hex.DecodeString(r.Digest[len("sha256:"):]); err != nil {
		return false
	}
	for _, pkg := range []Package{WindowsPortable, UbuntuPortable, UbuntuDeb} {
		if r.Version != "" && packageVersion(r.Tag, r.Asset, pkg) == r.Version {
			return true
		}
	}
	return false
}

func compareVersions(a, b []string) int {
	for i := 1; i <= 3; i++ {
		if order := compareNumbers(a[i], b[i]); order != 0 {
			return order
		}
	}
	if a[4] == "" || b[4] == "" {
		return cmp.Compare(b[4], a[4])
	}
	left, right := numericPart.FindAllString(a[4], -1), numericPart.FindAllString(b[4], -1)
	for i := 0; i < min(len(left), len(right)); i++ {
		order := cmp.Compare(left[i], right[i])
		if isDigit(left[i][0]) && isDigit(right[i][0]) {
			order = compareNumbers(left[i], right[i])
		}
		if order != 0 {
			return order
		}
	}
	return cmp.Compare(len(left), len(right))
}

func compareNumbers(a, b string) int {
	a, b = strings.TrimLeft(a, "0"), strings.TrimLeft(b, "0")
	if order := cmp.Compare(len(a), len(b)); order != 0 {
		return order
	}
	return cmp.Compare(a, b)
}

func isDigit(c byte) bool { return c >= '0' && c <= '9' }

var client = &http.Client{
	CheckRedirect: func(req *http.Request, via []*http.Request) error {
		switch req.URL.Host {
		case "api.github.com", "github.com", "release-assets.githubusercontent.com", "objects.githubusercontent.com":
			if req.URL.Scheme == "https" && len(via) < 10 {
				return nil
			}
		}
		return fmt.Errorf("unexpected update redirect to %s", req.URL.Host)
	},
}

func fetch(ctx context.Context, url string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	if req.URL.Host == "api.github.com" {
		req.Header.Set("Accept", "application/vnd.github+json")
	}
	response, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	if response.StatusCode != http.StatusOK {
		response.Body.Close()
		return nil, fmt.Errorf("update server returned HTTP %d", response.StatusCode)
	}
	return response, nil
}
