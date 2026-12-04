package update

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
)

func TestSelectRelease(t *testing.T) {
	var releases []githubRelease
	err := json.Unmarshal([]byte(fmt.Sprintf(`[
		{"tag_name":"build-9","prerelease":true,"assets":[{"name":"Pulse-Soundboard-0.2.0~build9-Windows-x64.zip","size":1,"state":"uploaded","digest":%q}]},
		{"tag_name":"build-10","prerelease":true,"assets":[{"name":"Pulse-Soundboard-0.2.0~build10-Windows-x64.zip","size":1,"state":"uploaded","digest":%q}]},
		{"tag_name":"v0.1.1","assets":[{"name":"live-engine-soundboard-windows-amd64.zip","size":1,"state":"uploaded","digest":%q}]}
	]`, digest("a"), digest("b"), digest("c"))), &releases)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ current, want string }{
		{"0.1.0", "0.1.1"},
		{"0.2.0~build8", "0.2.0~build10"},
		{"0.2.0~build10", ""},
		{"dev", ""},
	} {
		got := selectRelease(tc.current, WindowsPortable, releases)
		if tc.want == "" && got == nil {
			continue
		}
		if got == nil || got.Version != tc.want {
			t.Errorf("selectRelease(%q) = %+v, want %q", tc.current, got, tc.want)
		}
	}
	if got := selectRelease("0.1.0", UbuntuDeb, releases); got != nil {
		t.Fatalf("selected incompatible asset: %+v", got)
	}
}

func TestStageAcceptedRelease(t *testing.T) {
	dir := t.TempDir()
	store, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	release := Release{"0.2.0", "v0.2.0", "live-engine-soundboard-windows-amd64.zip", 4, digest("good")}
	get := func(body string) func(context.Context, string) (*http.Response, error) {
		return func(_ context.Context, url string) (*http.Response, error) {
			if url != release.URL() {
				t.Fatalf("download URL = %q", url)
			}
			return &http.Response{Body: io.NopCloser(strings.NewReader(body))}, nil
		}
	}
	if err := store.download(t.Context(), nil, get("good")); err == nil {
		t.Fatal("download without consent succeeded")
	}
	if err := store.Accept(release); err != nil {
		t.Fatal(err)
	}
	if err := store.download(t.Context(), nil, get("evil")); err == nil {
		t.Fatal("download with the wrong digest succeeded")
	}
	if _, pending, err := store.Pending(); pending != nil || err != nil {
		t.Fatalf("invalid download became pending: %+v, %v", pending, err)
	}
	if err := store.download(t.Context(), nil, get("good")); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	path, pending, err := reopened.Pending()
	if err != nil || pending == nil || *pending != release {
		t.Fatalf("reopened Pending = %+v, %v", pending, err)
	}
	if err := os.WriteFile(path, []byte("evil"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := reopened.Pending(); err == nil {
		t.Fatal("modified package passed verification")
	}
}

func digest(content string) string {
	return fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(content)))
}
