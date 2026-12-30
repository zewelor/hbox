package main

import (
	"bytes"
	"context"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
)

// UUIDv5 in the URL namespace, in the same compact form as existing profiles.
func (gw gateway) deviceKey(uid string) string {
	namespace := [16]byte{0x6b, 0xa7, 0xb8, 0x11, 0x9d, 0xad, 0x11, 0xd1, 0x80, 0xb4, 0, 0xc0, 0x4f, 0xd4, 0x30, 0xc8}
	sum := sha1.Sum(append(namespace[:], "hbox:"+string(gw)+":default:"+uid...))
	sum[6] = sum[6]&0x0f | 0x50
	sum[8] = sum[8]&0x3f | 0x80
	return hex.EncodeToString(sum[:16])
}

var errSymlink = errors.New("refusing to edit a symlink")

func readFile(path string) ([]byte, error) {
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return nil, fmt.Errorf("%w: %s", errSymlink, path)
	}
	return os.ReadFile(path)
}

// nil means absent, distinct from an existing empty file.
func unchanged(path string, before []byte) error {
	current, err := readFile(path)
	if err != nil {
		return err
	}
	if !bytes.Equal(current, before) || (current == nil) != (before == nil) {
		return fmt.Errorf("%s changed concurrently. Retry", path)
	}
	return nil
}

func writeFile(path string, before, after []byte) error {
	if bytes.Equal(before, after) && (before == nil) == (after == nil) {
		return nil
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".hbox-*")
	if err != nil {
		return err
	}
	defer func() { reportCleanup(os.Remove(f.Name())) }()
	_, err = f.Write(after)
	if closeErr := f.Close(); err != nil {
		return err
	} else if closeErr != nil {
		return closeErr
	}
	if before == nil {
		return os.Link(f.Name(), path)
	}
	if err := unchanged(path, before); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

// Sheprd's Core-only Add Device path uses the v1 SSH catalog, not hc machine ls.
func profileChange(path string, before []byte, key, alias, target string, remove bool) ([]byte, error) {
	if before == nil && remove {
		return nil, nil
	}
	catalog := map[string]json.RawMessage{"version": []byte("1"), "ssh": []byte("[]")}
	if before != nil {
		catalog = nil
		if err := json.Unmarshal(before, &catalog); err != nil {
			return nil, err
		}
	}
	var profiles []json.RawMessage
	if string(catalog["version"]) != "1" || json.Unmarshal(catalog["ssh"], &profiles) != nil || profiles == nil {
		return nil, fmt.Errorf("unsupported Sheprd catalog: %s", path)
	}
	profile := map[string]any{"id": key, "label": alias, "target": target, "session": "default", "enabled": true}
	match := -1
	for i, raw := range profiles {
		var p map[string]any
		if err := json.Unmarshal(raw, &p); err != nil {
			return nil, err
		}
		if p["id"] == nil || p["label"] == nil || p["target"] == nil {
			return nil, fmt.Errorf("incomplete Sheprd profile in %s", path)
		}
		if p["id"] == key || p["label"] == alias || p["target"] == target {
			if match != -1 || !reflect.DeepEqual(p, profile) {
				return nil, fmt.Errorf("conflicting or modified Sheprd device: %s", alias)
			}
			match = i
		}
	}
	if (match >= 0) != remove {
		return before, nil
	}
	if remove {
		profiles = slices.Delete(profiles, match, match+1)
	} else {
		raw, err := json.Marshal(profile)
		if err != nil {
			return nil, err
		}
		profiles = append(profiles, raw)
	}
	var err error
	catalog["ssh"], err = json.Marshal(profiles)
	if err != nil {
		return nil, err
	}
	return json.MarshalIndent(catalog, "", "  ")
}

func (gw gateway) device(name, uid string, remove bool) (string, error) {
	if uid == "" {
		return "", errors.New("missing sandbox ID")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	state := os.Getenv("XDG_STATE_HOME")
	if !filepath.IsAbs(state) {
		state = filepath.Join(home, ".local/state")
	}
	path := filepath.Join(state, "herdr/client/endpoints.json")
	before, err := readFile(path)
	if err != nil {
		return "", err
	}
	alias := "hbox-" + name
	key := gw.deviceKey(uid)
	target := alias + "." + key + ".invalid"
	after, err := profileChange(path, before, key, alias, target, remove)
	if err != nil {
		return "", err
	}

	entry := filepath.Join(home, ".ssh/config.d/hbox-openshell-"+name)
	existing, err := readFile(entry)
	if err != nil {
		return "", err
	}
	config := filepath.Join(home, ".ssh/config")
	include := "Include config.d/" + filepath.Base(entry) + "\n"
	section := "# hbox " + key + "\n" + include
	ssh, err := readFile(config)
	// A session may have started without a GUI. A regular file can still
	// contain our include after both the profile and entry were removed.
	if errors.Is(err, errSymlink) && remove && existing == nil && bytes.Equal(before, after) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	original := "\n" + string(ssh)
	included := strings.Contains(original, "\n"+include)
	if included && !strings.Contains(original, "\n"+section) {
		return "", fmt.Errorf("unmanaged SSH include: %s", entry)
	}
	header := func(body string) string { return fmt.Sprintf("# hbox %s %x", uid, sha256.Sum256([]byte(body))) }
	if existing != nil {
		first, body, ok := strings.Cut(string(existing), "\n")
		if !ok || first != header(body) || !strings.HasPrefix(body, "Host "+target+"\n") {
			return "", fmt.Errorf("unmanaged or edited SSH entry: %s", entry)
		}
	}
	if remove {
		if err := writeFile(path, before, after); err != nil {
			return "", err
		}
		if included {
			updated := strings.Replace(original, "\n"+section, "\n", 1)[1:]
			if err := writeFile(config, ssh, []byte(updated)); err != nil {
				return "", err
			}
		}
		if existing == nil {
			return "", nil
		}
		if err := unchanged(entry, existing); err != nil {
			return "", err
		}
		return "", os.Remove(entry)
	}

	block, err := output(gw.sandbox(context.Background(), "ssh-config", name))
	if err != nil {
		return "", err
	}
	host, options, _ := strings.Cut(block, "\n")
	if host != "Host openshell-"+name+".default" {
		return "", errors.New("unexpected OpenShell SSH alias")
	}
	options, err = hardenProxyCommand(options)
	if err != nil {
		return "", err
	}
	body := "Host " + target + `
    BatchMode yes
    PubkeyAuthentication no
    ForwardAgent no
    IdentityAgent none
    IdentitiesOnly yes
    IdentityFile none
    ForwardX11 no
` + options + "\n"
	if err := writeFile(entry, existing, []byte(header(body)+"\n"+body)); err != nil {
		return "", err
	}
	if !included {
		if err := writeFile(config, ssh, append([]byte(section), ssh...)); err != nil {
			return "", err
		}
	}
	return "ssh:" + key, writeFile(path, before, after)
}

func hardenProxyCommand(options string) (string, error) {
	lines := strings.Split(options, "\n")
	replaced := 0
	for i, line := range lines {
		trimmed := strings.TrimLeft(line, " \t")
		if len(trimmed) < len("ProxyCommand") || !strings.EqualFold(trimmed[:len("ProxyCommand")], "ProxyCommand") {
			continue
		}
		afterKey := trimmed[len("ProxyCommand"):]
		if afterKey == "" {
			return "", errors.New("empty OpenShell ProxyCommand")
		}
		if afterKey[0] != ' ' && afterKey[0] != '\t' && afterKey[0] != '=' {
			continue
		}
		rest := strings.TrimLeft(afterKey, " \t")
		if strings.HasPrefix(rest, "=") {
			rest = strings.TrimLeft(rest[1:], " \t")
		}
		if rest == "" || rest[0] == '#' || strings.EqualFold(strings.TrimSpace(rest), "none") {
			return "", errors.New("empty or disabled OpenShell ProxyCommand")
		}
		prefixLen := len(line) - len(rest)
		lines[i] = line[:prefixLen] + proxyEnv + rest
		replaced++
	}
	if replaced != 1 {
		return "", errors.New("missing or ambiguous OpenShell ProxyCommand")
	}
	return strings.Join(lines, "\n"), nil
}
