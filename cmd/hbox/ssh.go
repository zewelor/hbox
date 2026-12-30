package main

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Herdr needs a streaming transport. OpenShell sandbox exec buffers stdin
// and caps it at 4 MiB. Keep SSH private to this sandbox on this gateway.
func (gw gateway) machine(name, id string, remove bool) error {
	if id == "" {
		return errors.New("missing sandbox ID")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	key := sha256.Sum256([]byte(string(gw) + "\x00" + id))
	path := filepath.Join(home, ".local/state/hbox/ssh", fmt.Sprintf("%s-%x", name, key[:16]))
	host := "openshell-" + name + ".default"
	via := proxyEnv + "ssh -T -F '" + strings.ReplaceAll(path, "'", "'\\''") + "' " + host
	alias := "hbox-" + name
	var list struct {
		Machines []struct {
			Name, Target   string
			Temporary, Via bool
		}
	}
	if err := data(command("herdr-core", "machine", "ls"), &list); err != nil {
		return err
	}
	if list.Machines == nil {
		return errors.New("missing Herdr machine list")
	}
	var current string
	for _, m := range list.Machines {
		if m.Name != alias {
			continue
		}
		old := strings.Join(gw.remote(context.Background(), name, "/bin/sh", "-c").Args, " ")
		legacy := m.Target == old || m.Target == "env -u OPENSHELL_GATEWAY_ENDPOINT "+old || m.Target == proxyEnv+old
		if !m.Temporary || !m.Via || (!legacy && m.Target != via) {
			return fmt.Errorf("unrelated Herdr machine already uses %s", alias)
		}
		current = m.Target
		break
	}
	if !remove {
		if err := gw.writeSSHConfig(name, host, path); err != nil {
			return err
		}
		if current == via {
			return nil
		}
	}
	if current != "" {
		if _, err := output(command("herdr-core", "machine", "rm", alias)); err != nil {
			return err
		}
	}
	if remove {
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return nil
	}
	_, err = output(command("herdr-core", "machine", "add", "--temp", "--name", alias, "--via", via))
	return err
}

func (gw gateway) writeSSHConfig(name, host, path string) error {
	block, err := output(gw.sandbox(context.Background(), "ssh-config", name))
	if err != nil {
		return err
	}
	header, options, _ := strings.Cut(block, "\n")
	if header != "Host "+host {
		return errors.New("unexpected OpenShell SSH alias")
	}
	// Leave OpenShell's proxy command, host key pin and keepalives intact.
	proxies := 0
	for line := range strings.SplitSeq(options, "\n") {
		fields := strings.FieldsFunc(line, func(r rune) bool { return r == ' ' || r == '\t' || r == '=' })
		if len(fields) == 0 || !strings.EqualFold(fields[0], "ProxyCommand") {
			continue
		}
		if len(fields) < 2 || strings.HasPrefix(fields[1], "#") || strings.EqualFold(fields[1], "none") {
			return errors.New("empty or disabled OpenShell ProxyCommand")
		}
		proxies++
	}
	if proxies != 1 {
		return errors.New("missing or ambiguous OpenShell ProxyCommand")
	}
	body := header + `
    BatchMode yes
    PubkeyAuthentication no
    ForwardAgent no
    IdentityAgent none
    IdentitiesOnly yes
    IdentityFile none
    ForwardX11 no
` + options + "\n"
	before, err := readFile(path)
	if err != nil {
		return err
	}
	return writeFile(path, before, []byte(body))
}
