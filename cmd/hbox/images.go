package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode"
)

const (
	catalogURL     = "https://raw.githubusercontent.com/zewelor/codex-images/catalog/images.json"
	defaultVariant = "lean"
)

type imageVariant struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Image       string `json:"image,omitempty"`
}

func listImages(ctx context.Context, refresh, asJSON bool) error {
	entries, err := imageCatalog(ctx, refresh, fetchImages)
	if err != nil {
		return err
	}
	if asJSON {
		for i := range entries {
			entries[i].Image = ""
		}
		return json.NewEncoder(os.Stdout).Encode(entries)
	}
	for _, entry := range entries {
		if _, err := fmt.Printf("%-12s %s\n", entry.Name, entry.Description); err != nil {
			return err
		}
	}
	return nil
}

func variantImage(ctx context.Context, name string) (string, error) {
	entries, err := imageCatalog(ctx, false, fetchImages)
	if err != nil {
		return "", err
	}
	for _, entry := range entries {
		if entry.Name == name {
			return entry.Image, nil
		}
	}
	return "", fmt.Errorf("unknown image variant %q. Check hbox images --refresh", name)
}

func fetchImages(ctx context.Context) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, catalogURL, nil)
	if err != nil {
		return nil, err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { reportCleanup(resp.Body.Close()) }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("image catalog returned HTTP %d", resp.StatusCode)
	}
	const limit = 1 << 20
	body, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, err
	}
	if len(body) > limit {
		return nil, errors.New("image catalog exceeds 1 MiB")
	}
	return body, nil
}

var variantName = regexp.MustCompile(`^[a-z][a-z0-9-]*$`)

const (
	registryLabel  = "[a-zA-Z0-9]([a-zA-Z0-9-]*[a-zA-Z0-9])?"
	registryHost   = "(" + registryLabel + `\.)+` + registryLabel + "(:[0-9]+)?"
	repositoryPath = `(/[a-z0-9]+(([._]|__|-+)[a-z0-9]+)*)+`
	imageDigest    = `@sha256:[a-f0-9]{64}`
	imageTag       = `:[a-zA-Z0-9_][a-zA-Z0-9_.-]{0,127}`
)

// Catalog entries require a lowercase dotted registry host and an immutable digest.
var pinnedImage = regexp.MustCompile("^" + registryHost + repositoryPath + imageDigest + "$")

// Custom images also allow localhost or a private registry with an explicit port.
var customImage = regexp.MustCompile("^((" + registryHost + "|localhost|" + registryLabel + ":[0-9]+)" +
	repositoryPath + ")(" + imageDigest + "|" + imageTag + ")?$")

// OpenShell interprets an existing file with one of these suffixes as a rootfs
// archive, even if its path also looks like a registry image.
var rootfsArchive = regexp.MustCompile(`(?i)\.(tar|tar\.gz|tgz)$`)

func validImage(ref string) bool {
	match := customImage.FindStringSubmatch(ref)
	return match != nil && len(match[1]) <= 255 && !rootfsArchive.MatchString(ref)
}

func parseImages(body []byte) ([]imageVariant, error) {
	var entries []imageVariant
	if err := json.Unmarshal(body, &entries); err != nil {
		return nil, fmt.Errorf("decode image catalog: %w", err)
	}
	if len(entries) == 0 {
		return nil, errors.New("empty image catalog")
	}
	seen := make(map[string]bool, len(entries))
	for _, entry := range entries {
		if !variantName.MatchString(entry.Name) || seen[entry.Name] {
			return nil, fmt.Errorf("invalid or duplicate image variant %q", entry.Name)
		}
		seen[entry.Name] = true
		if !pinnedImage.MatchString(entry.Image) || entry.Image != strings.ToLower(entry.Image) {
			return nil, fmt.Errorf("invalid pinned image for %s", entry.Name)
		}
		if strings.TrimSpace(entry.Description) == "" || strings.IndexFunc(entry.Description, unicode.IsControl) >= 0 {
			return nil, fmt.Errorf("invalid description for %s", entry.Name)
		}
	}
	return entries, nil
}

func imageCatalog(ctx context.Context, refresh bool, fetch func(context.Context) ([]byte, error)) ([]imageVariant, error) {
	dir, err := os.UserCacheDir()
	if err != nil {
		return nil, err
	}
	path := filepath.Join(dir, "hbox", "images.json")
	before, err := readFile(path)
	if err != nil {
		return nil, err
	}
	var cached []imageVariant
	var age time.Duration
	if !refresh && before != nil {
		info, err := os.Stat(path)
		switch {
		case errors.Is(err, os.ErrNotExist):
			before = nil
		case err != nil:
			return nil, err
		default:
			age = time.Since(info.ModTime())
			cached, err = parseImages(before)
			if err != nil {
				fmt.Fprintf(os.Stderr, "hbox: ignoring invalid cached image catalog: %v\n", err)
			} else if age >= 0 && age < 24*time.Hour {
				return cached, nil
			}
		}
	}
	body, err := fetch(ctx)
	var entries []imageVariant
	if err == nil {
		entries, err = parseImages(body)
	}
	if err != nil {
		if cached == nil || ctx.Err() != nil {
			return nil, fmt.Errorf("refresh image catalog: %w", err)
		}
		fmt.Fprintf(os.Stderr, "hbox: using cached images (%s old), refresh failed: %v\n", age.Round(time.Minute), err)
		return cached, nil
	}
	if bytes.Equal(before, body) {
		// writeFile skips unchanged data. Renew freshness even for identical releases.
		now := time.Now()
		err = os.Chtimes(path, now, now)
	} else {
		err = writeFile(path, before, body)
		if err != nil {
			// Another caller may have already installed this same release.
			if current, readErr := readFile(path); readErr == nil && bytes.Equal(current, body) {
				return entries, nil
			}
		}
	}
	if err != nil {
		return nil, fmt.Errorf("save image catalog: %w", err)
	}
	return entries, nil
}
