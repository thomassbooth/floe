package release

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

var linuxArm = Platform{OS: "linux", Arch: "arm64"}

const linuxArmArchive = "floe_1.2.3_linux_arm64.tar.gz"

func pack(t *testing.T, name, text string) []byte {
	t.Helper()
	var out bytes.Buffer
	z := gzip.NewWriter(&out)
	w := tar.NewWriter(z)
	for _, f := range [][2]string{{"README.md", "read me"}, {name, text}} {
		if err := w.WriteHeader(&tar.Header{Name: f[0], Mode: 0o755, Size: int64(len(f[1]))}); err != nil {
			t.Fatal(err)
		}
		_, _ = w.Write([]byte(f[1]))
	}
	if err := errors.Join(w.Close(), z.Close()); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

// github serves files as a release page does, by path.
func github(t *testing.T, files map[string][]byte) Source {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("User-Agent"); got != "floe" {
			t.Errorf("User-Agent = %q", got)
		}
		for h := range r.Header {
			if h != "User-Agent" && h != "Accept-Encoding" {
				t.Errorf("it sent %s: %s", h, r.Header.Get(h))
			}
		}
		raw, ok := files[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write(raw)
	}))
	t.Cleanup(server.Close)
	return at(server.URL)
}

func sumOf(raw []byte, name string) []byte {
	return fmt.Appendf(nil, "%064d  floe_1.2.3_darwin_arm64.tar.gz\n%x  %s\n", 0, sha256.Sum256(raw), name)
}

func get(s Source) ([]byte, error) {
	return s.Binary(context.Background(), "v1.2.3", linuxArm, func(int64, int64) {})
}

func TestTheBinaryForAPlatformIsDownloaded(t *testing.T) {
	raw := pack(t, "floe", strings.Repeat("the binary ", 100_000))
	s := github(t, map[string][]byte{"/v1.2.3/checksums.txt": sumOf(raw, linuxArmArchive), "/v1.2.3/" + linuxArmArchive: raw})
	var last, of int64
	got, err := s.Binary(context.Background(), "v1.2.3", linuxArm, func(g, o int64) { last, of = g, o })
	if err != nil || len(got) != 1_100_000 || !strings.HasPrefix(string(got), "the binary") {
		t.Fatalf("got %d bytes, %v", len(got), err)
	}
	if last != int64(len(raw)) || of != 0 && of != last {
		t.Errorf("progress ended at %d of %d, want %d", last, of, len(raw))
	}
}

func TestOnlyWhatTheReleaseVouchesForIsTaken(t *testing.T) {
	good := pack(t, "floe", "the binary")
	for name, tt := range map[string]struct {
		sums, archive []byte
		says          string
	}{
		"no release":       {nil, nil, "there is no release v1.2.3 of floe"},
		"another checksum": {sumOf([]byte("else"), linuxArmArchive), good, "does not match its checksum"},
		"cut short":        {sumOf(good, linuxArmArchive), good[:len(good)/2], "does not match its checksum"},
		"no checksum":      {sumOf(good, "floe_1.2.3_linux_amd64.tar.gz"), good, "has no checksum for " + linuxArmArchive},
		"no archive":       {sumOf(good, linuxArmArchive), nil, "has no " + linuxArmArchive},
		"not an archive":   {sumOf([]byte("hello"), linuxArmArchive), []byte("hello"), "unpack"},
		"no floe in it":    {sumOf(pack(t, "flow", "x"), linuxArmArchive), pack(t, "flow", "x"), "there is no floe in"},
	} {
		files := map[string][]byte{}
		if tt.sums != nil {
			files["/v1.2.3/checksums.txt"] = tt.sums
		}
		if tt.archive != nil {
			files["/v1.2.3/"+linuxArmArchive] = tt.archive
		}
		if got, err := get(github(t, files)); err == nil || got != nil || !strings.Contains(err.Error(), tt.says) {
			t.Errorf("%s: %v, want it to say %q", name, err, tt.says)
		}
	}
	if _, err := at("http://127.0.0.1:1").Binary(context.Background(), "v1.2.3-dirty", linuxArm, nil); err == nil || !strings.Contains(err.Error(), "is not a release") {
		t.Errorf("a build that is no release: %v", err)
	}
	if _, err := get(at("http://127.0.0.1:1")); err == nil || !strings.Contains(err.Error(), "download checksums.txt") {
		t.Errorf("no connection: %v", err)
	}
}

func TestADownloadThatStopsIsGivenUp(t *testing.T) {
	good := pack(t, "floe", strings.Repeat("x", 1000))
	started, over := make(chan struct{}, 2), make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "checksums.txt") {
			_, _ = w.Write(sumOf(good, linuxArmArchive))
			return
		}
		w.Header().Set("Content-Length", fmt.Sprint(len(good)))
		_, _ = w.Write(good[:10])
		w.(http.Flusher).Flush()
		started <- struct{}{}
		<-over
	}))
	defer server.Close()
	defer close(over)
	s := at(server.URL)
	s.stallLimit = 200 * time.Millisecond
	if _, err := get(s); err == nil || !strings.Contains(err.Error(), "nothing came for 200ms") {
		t.Errorf("err = %v", err)
	}
	<-started

	s.stallLimit = time.Minute
	ctx, cancel := context.WithCancel(context.Background())
	go func() { <-started; cancel() }()
	if _, err := s.Binary(ctx, "v1.2.3", linuxArm, func(int64, int64) {}); !errors.Is(err, context.Canceled) {
		t.Errorf("err = %v", err)
	}
}

func TestAConnectionThatBreaksIsNoDownload(t *testing.T) {
	good := pack(t, "floe", strings.Repeat("x", 1000))
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "checksums.txt") {
			_, _ = w.Write(sumOf(good, linuxArmArchive))
			return
		}
		w.Header().Set("Content-Length", fmt.Sprint(len(good)))
		_, _ = w.Write(good[:10])
	}))
	defer server.Close()
	if _, err := get(at(server.URL)); err == nil || !strings.Contains(err.Error(), "download "+linuxArmArchive) {
		t.Errorf("err = %v", err)
	}
}

func TestPlatformsAreThoseOfTheReleases(t *testing.T) {
	for _, tt := range []struct{ system, processor, want string }{
		{"Linux", "x86_64", "Linux amd64"},
		{"Linux", "aarch64", "Linux arm64"},
		{"Darwin", "arm64", "macOS arm64"},
		{"FreeBSD", "amd64", ""},
		{"Linux", "armv7l", ""},
		{"", "", ""},
	} {
		p, err := PlatformOf(tt.system, tt.processor)
		if (err != nil) != (tt.want == "") || err == nil && p.String() != tt.want {
			t.Errorf("%s %s: %v, %v", tt.system, tt.processor, p, err)
		}
		if err != nil && tt.system != "" && !strings.Contains(err.Error(), tt.system+" "+tt.processor) {
			t.Errorf("it does not say which: %v", err)
		}
	}
	if got := archive("v0.15.0", Platform{OS: "darwin", Arch: "amd64"}); got != "floe_0.15.0_darwin_amd64.tar.gz" {
		t.Errorf("archive = %q", got)
	}
	if got := Package("v0.15.0", "arm64", "deb"); got != "floe_0.15.0_arm64.deb" {
		t.Errorf("package = %q", got)
	}
}
