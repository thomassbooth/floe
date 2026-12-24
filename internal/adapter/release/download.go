package release

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// downloads is where the files of each release are. Tests link another one in.
var downloads = project + "/releases/download"

const (
	// timeLimit is for a whole download, and stallLimit for hearing nothing.
	timeLimit  = 10 * time.Minute
	stallLimit = 30 * time.Second

	maxChecksums = 1 << 20
	maxArchive   = 200 << 20
	maxBinary    = 500 << 20
)

// Source is where releases come from.
type Source struct {
	base       string
	client     *http.Client
	stallLimit time.Duration
}

// Default is the project's page on GitHub.
func Default() Source { return at(downloads) }

func at(base string) Source {
	return Source{base: base, stallLimit: stallLimit, client: &http.Client{
		CheckRedirect: func(next *http.Request, via []*http.Request) error {
			if len(via) >= 10 {
				return errors.New("too many redirects")
			}
			if via[0].URL.Scheme == "https" && next.URL.Scheme != "https" {
				return errors.New("redirected to a connection that is not secure")
			}
			next.Header.Del("Referer")
			return nil
		},
	}}
}

// Binary downloads floe of a release for a platform. It fails if that is not
// what the release's checksums say. progress hears how much of the archive is
// here, and of how much, which is 0 if that is not known.
func (s Source) Binary(ctx context.Context, version string, p Platform, progress func(got, of int64)) ([]byte, error) {
	if !Released(version) {
		return nil, fmt.Errorf("floe %s is not a release", version)
	}
	ctx, cancel := context.WithTimeout(ctx, timeLimit)
	defer cancel()
	sums, err := s.fetch(ctx, version, "checksums.txt", maxChecksums, func(int64, int64) {})
	if errors.Is(err, errNotFound) {
		return nil, fmt.Errorf("there is no release %s of floe to download", version)
	}
	if err != nil {
		return nil, err
	}
	name := archive(version, p)
	want, ok := checksum(sums, name)
	if !ok {
		return nil, fmt.Errorf("release %s of floe has no checksum for %s", version, name)
	}
	raw, err := s.fetch(ctx, version, name, maxArchive, progress)
	if errors.Is(err, errNotFound) {
		return nil, fmt.Errorf("release %s of floe has no %s", version, name)
	}
	if err != nil {
		return nil, err
	}
	if got := sha256.Sum256(raw); hex.EncodeToString(got[:]) != want {
		return nil, fmt.Errorf("%s does not match its checksum; try again", name)
	}
	return unpack(raw, name)
}

var errNotFound = errors.New("not found")

func (s Source) fetch(ctx context.Context, version, name string, limit int64, progress func(got, of int64)) ([]byte, error) {
	fail := func(err error) ([]byte, error) {
		if cause := context.Cause(ctx); cause != nil {
			err = cause
		}
		return nil, fmt.Errorf("download %s: %w", name, err)
	}
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	stalled := time.AfterFunc(s.stallLimit, func() { cancel(fmt.Errorf("nothing came for %v", s.stallLimit)) })
	defer stalled.Stop()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.base+"/"+version+"/"+name, nil)
	if err != nil {
		return fail(err)
	}
	// Nothing about the user or this machine.
	req.Header.Set("User-Agent", "floe")
	resp, err := s.client.Do(req)
	if err != nil {
		return fail(err)
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusNotFound:
		return nil, errNotFound
	case resp.StatusCode != http.StatusOK:
		return fail(fmt.Errorf("the server answered %s", resp.Status))
	}
	var out bytes.Buffer
	body := io.LimitReader(resp.Body, limit+1)
	for {
		n, err := io.CopyN(&out, body, 64<<10)
		if n > 0 {
			stalled.Reset(s.stallLimit)
			progress(int64(out.Len()), max(resp.ContentLength, 0))
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return fail(err)
		}
	}
	if int64(out.Len()) > limit {
		return fail(errors.New("it is far too big"))
	}
	return out.Bytes(), nil
}

// checksum finds a file in what sha256sum prints.
func checksum(sums []byte, name string) (string, bool) {
	for line := range strings.Lines(string(sums)) {
		if f := strings.Fields(line); len(f) == 2 && strings.TrimPrefix(f[1], "*") == name {
			return strings.ToLower(f[0]), true
		}
	}
	return "", false
}

func unpack(raw []byte, name string) ([]byte, error) {
	z, err := gzip.NewReader(bytes.NewReader(raw))
	if err != nil {
		return nil, fmt.Errorf("unpack %s: %w", name, err)
	}
	for files := tar.NewReader(z); ; {
		h, err := files.Next()
		if err == io.EOF {
			return nil, fmt.Errorf("there is no floe in %s", name)
		}
		if err != nil {
			return nil, fmt.Errorf("unpack %s: %w", name, err)
		}
		if h.Name != "floe" || h.Typeflag != tar.TypeReg {
			continue
		}
		if h.Size > maxBinary {
			return nil, fmt.Errorf("floe in %s is far too big", name)
		}
		out, err := io.ReadAll(files)
		if err != nil {
			return nil, fmt.Errorf("unpack %s: %w", name, err)
		}
		return out, nil
	}
}
