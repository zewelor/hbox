package main

import (
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type catalogTransport struct {
	t            *testing.T
	status, size int
}

func (c catalogTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	check(c.t, req.Method, http.MethodGet)
	check(c.t, req.URL.String(), "https://raw.githubusercontent.com/zewelor/codex-images/catalog/images.json")
	return &http.Response{
		StatusCode: c.status,
		Body:       io.NopCloser(strings.NewReader(strings.Repeat("x", c.size))),
	}, nil
}

func TestFetchImages(t *testing.T) {
	client := http.DefaultClient
	t.Cleanup(func() { http.DefaultClient = client })
	for _, tc := range []struct {
		status, size int
		wantErr      string
	}{
		{500, 1, "HTTP 500"},
		{200, 1 << 20, ""},
		{200, 1<<20 + 1, "exceeds 1 MiB"},
	} {
		http.DefaultClient = &http.Client{Transport: catalogTransport{t: t, status: tc.status, size: tc.size}}
		body, err := fetchImages(t.Context())
		if tc.wantErr == "" {
			if err != nil || len(body) != tc.size {
				t.Fatalf("got %d bytes, %v, want %d bytes", len(body), err, tc.size)
			}
		} else if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
			t.Fatalf("got %v, want %q", err, tc.wantErr)
		}
	}
}

func TestImageCatalog(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", dir)
	path := filepath.Join(dir, "hbox", "images.json")
	ctx := t.Context()
	body := `[{"name":"rust","description":"Cargo tests","image":"registry.example.org:5000/org/group/build-tools@sha256:` + strings.Repeat("a", 64) + `"}]`
	var calls int
	var failure error
	fetch := func(context.Context) ([]byte, error) {
		calls++
		return []byte(body), failure
	}
	check := func(refresh bool, wantCalls int) {
		t.Helper()
		entries, err := imageCatalog(ctx, refresh, fetch)
		if err != nil || len(entries) != 1 || entries[0].Name != "rust" || calls != wantCalls {
			t.Fatalf("got %v, %v, fetches %d, want rust and %d fetches", entries, err, calls, wantCalls)
		}
	}
	check(false, 1)
	check(false, 1)
	check(true, 2)
	old := time.Now().Add(-25 * time.Hour)
	if err := os.Chtimes(path, old, old); err != nil {
		t.Fatal(err)
	}
	check(false, 3)
	check(false, 3) // Unchanged content must still renew the cache.
	if err := os.Chtimes(path, old, old); err != nil {
		t.Fatal(err)
	}
	failure = errors.New("offline")
	check(false, 4)
	if _, err := imageCatalog(ctx, true, fetch); !errors.Is(err, failure) {
		t.Fatalf("forced refresh error: %v", err)
	}
	canceled, cancel := context.WithCancel(ctx)
	defer cancel()
	_, err := imageCatalog(canceled, false, func(ctx context.Context) ([]byte, error) {
		cancel()
		return nil, ctx.Err()
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled refresh with stale cache: %v", err)
	}
	failure = nil
	if err := os.WriteFile(path, []byte("broken"), 0600); err != nil {
		t.Fatal(err)
	}
	check(false, 6)
	check(false, 6) // The next lookup must reuse the repaired cache.
	original := body
	for name, bad := range map[string]string{
		"empty":             "[]",
		"invalid JSON":      "broken",
		"invalid name":      strings.Replace(original, "rust", "bad name", 1),
		"control character": strings.Replace(original, "Cargo tests", `Cargo\ntests`, 1),
		"bare digest":       strings.Replace(original, "registry.example.org:5000/org/group/build-tools@", "", 1),
		"uppercase host":    strings.Replace(original, "registry.example.org", "REGISTRY.example.org", 1),
		"private host":      strings.Replace(original, "registry.example.org", "registry", 1),
		"short name":        strings.Replace(original, "registry.example.org:5000/", "", 1),
		"tag":               strings.Replace(original, "@sha256:", ":latest", 1),
		"empty component":   strings.Replace(original, "/org/", "//", 1),
		"URL":               strings.Replace(original, "registry.", "https://registry.", 1),
		"invalid digest":    strings.Replace(original, "sha256:", "other:", 1),
		"blank description": strings.Replace(original, "Cargo tests", " ", 1),
		"duplicate name":    original[:len(original)-1] + "," + original[1:],
	} {
		t.Run(name, func(t *testing.T) {
			body = bad
			if _, err := imageCatalog(ctx, true, fetch); err == nil {
				t.Fatalf("accepted %q", bad)
			}
		})
	}
	data, err := os.ReadFile(path)
	if err != nil || string(data) != original {
		t.Fatalf("lost previous catalog: %s %v", data, err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	failure = errors.New("offline")
	if _, err := imageCatalog(ctx, false, fetch); !errors.Is(err, failure) {
		t.Fatalf("cold cache error: %v", err)
	}
}

func TestConcurrentCatalogRefresh(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", dir)
	ctx := t.Context()
	body := []byte(`[{"name":"full","description":"Go builds","image":"registry.example.org:5000/org/group/build-tools@sha256:` + strings.Repeat("b", 64) + `"}]`)
	// A second process finishes a cold fetch while our own download is in flight.
	fetch := func(context.Context) ([]byte, error) {
		path := filepath.Join(dir, "hbox", "images.json")
		if err := writeFile(path, nil, body); err != nil {
			t.Fatal(err)
		}
		return body, nil
	}
	if _, err := imageCatalog(ctx, false, fetch); err != nil {
		t.Fatal(err)
	}
}
