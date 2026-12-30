package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const (
	uid         = "4f3eb9f2-4cf0-66ff-7292-d04dfc4e599e"
	catalog     = "state/herdr/client/endpoints.json"
	config      = ".ssh/config"
	entry       = ".ssh/config.d/hbox-openshell-demo"
	originalSSH = "Include config.d/home\n"
	sshConfig   = `echo "Host openshell-$7.default
    User sandbox
    StrictHostKeyChecking yes
    ProxyCommand /usr/bin/openshell ssh-proxy --gateway-name $4 --name $7 --workspace default --known-hosts /tmp/pin"`
)

func machineFixture(test *testing.T) *fixture {
	test.Helper()
	t := setup(test)
	put(t, config, originalSSH)
	put(t, catalog, "existing catalog")
	tool(t, "openshell", `case "$2" in
 get) echo "$BOX";;
 exec) echo '{"terminals":[{"name":"codex","state":"live","address":"t7"}]}';;
 ssh-config) `+sshConfig+`;;
 delete) [[ ! -e "$HOME/target" ]];;
 *) exit 99;;
esac`)
	tool(t, "herdr-core", `case "$*" in
 "machine ls")
   if [[ -f "$HOME/target" ]]; then
     printf '{"machines":[{"name":"hbox-demo","temporary":%s,"via":%s,"target":"%s"}]}' "${TEMPORARY:-true}" "${VIA:-true}" "$(<"$HOME/target")"
   else echo '{"machines":[]}'; fi;;
 "machine rm hbox-demo") rm "$HOME/target";;
 "machine add --temp --name hbox-demo --via "*) printf %s "$7" > "$HOME/target";;
 "attach --history 1000 hbox-demo/t7") ;;
 *) exit 98;;
esac`)
	return t
}

func TestPrivateSSH(test *testing.T) {
	test.Parallel()
	t := machineFixture(test)
	cli(t, "", 0, "attach", "demo")
	via := read(t, "target")
	contains(t, via, proxyEnv+"ssh -T -F ", " openshell-demo.default")
	tool(t, "ssh", `[[ -z ${OPENSHELL_GATEWAY+x}${OPENSHELL_GATEWAY_ENDPOINT+x}${OPENSHELL_GATEWAY_INSECURE+x} ]]
 [[ $1 == -T && $2 == -F && $4 == openshell-demo.default && $5 == "remote command" ]]
 printf %s "$3"`)
	b, err := t.command(".", "sh", "-c", via+" 'remote command'").Output()
	if err != nil {
		t.Fatal(err)
	}
	path := string(b)
	if filepath.Dir(path) != t.path(".local/state/hbox/ssh") {
		t.Fatal(path)
	}
	contains(t, read(t, path), "Host openshell-demo.default", "BatchMode yes", "ForwardAgent no", "PubkeyAuthentication no", "StrictHostKeyChecking yes", "IdentityAgent none", "IdentityFile none", "ForwardX11 no", "ssh-proxy --gateway-name dev-west --name demo")
	for file, mode := range map[string]os.FileMode{path: 0600, filepath.Dir(path): 0700} {
		info, err := os.Stat(file)
		if err != nil || info.Mode().Perm() != mode {
			t.Fatalf("%v: %v", info, err)
		}
	}
	put(t, "calls", "")
	cli(t, "", 0, "attach", "demo")
	excludes(t, read(t, "calls"), "machine rm", "machine add")
	t.env["BOX"] = strings.Replace(managedBox, "one", "other", 1)
	cli(t, "demo\n", 1, "destroy", "demo")
	excludes(t, read(t, "calls"), "machine rm", "sandbox delete")
	check(t, read(t, "target"), via)
	t.env["BOX"] = managedBox
	cli(t, "demo\n", 0, "destroy", "demo")
	absent(t, path)
	absent(t, "target")
	check(t, read(t, config), originalSSH)
	check(t, read(t, catalog), "existing catalog")
	absent(t, entry)
}

func TestSSHConfigPathQuoting(test *testing.T) {
	test.Parallel()
	t := machineFixture(test)
	home := t.path("user's home $(touch unexpected)")
	t.env["HOME"] = home
	cli(t, "", 0, "attach", "demo")
	tool(t, "ssh", `[[ $3 == "$HOME"/.local/state/hbox/ssh/demo-* && -f $3 && $4 == openshell-demo.default ]]`)
	if err := t.command(".", "sh", "-c", read(t, home+"/target")).Run(); err != nil {
		t.Fatal(err)
	}
	absent(t, "unexpected")
}

func TestMachineMigration(test *testing.T) {
	test.Parallel()
	const old = "openshell sandbox exec -g dev-west --workspace default -n demo --no-tty --no-login-shell -- /bin/sh -c"
	for _, prefix := range []string{"", "env -u OPENSHELL_GATEWAY_ENDPOINT ", proxyEnv} {
		t := machineFixture(test)
		put(t, "target", prefix+old)
		cli(t, "", 0, "attach", "demo")
		contains(t, read(t, "calls"), "machine rm hbox-demo\nherdr-core machine add --temp --name hbox-demo --via "+proxyEnv+"ssh -T -F")
		excludes(t, read(t, "calls"), "herdr-core run")
	}
	for _, key := range []string{"TEMPORARY", "VIA", "gateway"} {
		t := machineFixture(test)
		target := proxyEnv + old
		if key == "gateway" {
			target = strings.Replace(target, "dev-west", "other", 1)
		} else {
			t.env[key] = "false"
		}
		put(t, "target", target)
		cli(t, "", 1, "attach", "demo")
		cli(t, "demo\n", 1, "destroy", "demo")
		excludes(t, read(t, "calls"), "machine rm", "machine add", "sandbox delete")
		check(t, read(t, "target"), target)
	}
}

func TestInvalidSSHConfig(test *testing.T) {
	test.Parallel()
	for _, block := range []string{
		"Host unexpected\n ProxyCommand openshell",
		"Host openshell-demo.default\n User sandbox",
		"Host openshell-demo.default\n ProxyCommand none",
		"Host openshell-demo.default\n ProxyCommand a\n ProxyCommand b",
	} {
		t := machineFixture(test)
		tool(t, "openshell", `case "$2" in
 get) echo "$BOX";;
 exec) echo '{"terminals":[{"name":"codex","state":"live","address":"t7"}]}';;
 ssh-config) echo '`+block+`';;
 *) exit 99;;
esac`)
		cli(t, "", 1, "attach", "demo")
		excludes(t, read(t, "calls"), "machine add", "herdr-core attach")
	}
}

func TestSharedFileProtection(test *testing.T) {
	t := setup(test)
	t.useProcess()
	put(t, config, originalSSH)
	if err := writeFile(config, nil, []byte("changed")); !errors.Is(err, os.ErrExist) {
		t.Fatal(err)
	}
	check(t, read(t, config), originalSSH)
	put(t, config, "edited")
	if err := writeFile(config, []byte(originalSSH), []byte("changed")); err == nil {
		t.Fatal("overwrote concurrent edit")
	}
	check(t, read(t, config), "edited")
	if err := os.Symlink("config", ".ssh/link"); err != nil {
		t.Fatal(err)
	}
	if _, err := readFile(".ssh/link"); err == nil {
		t.Fatal("followed symlink")
	}
}

func TestSessionReplacedDuringRegistration(test *testing.T) {
	test.Parallel()
	for _, action := range []string{"attach", "shell", "spawn"} {
		test.Run(action, func(test *testing.T) {
			t := localSession(test)
			t.env["MODE"] = "existing"
			args := []string{action, "demo"}
			if action == "spawn" {
				t.env["MODE"] = "new"
				args = append(args, "--empty", "private task")
			}
			tool(t, "herdr-core", `case "$*" in
 "machine ls") echo '{"machines":[]}';;
 "machine add "*) echo replacement > "$HOME/box-id";;
 *) exit 98;;
esac`)
			_, msg := cli(t, "", 1, args...)
			contains(t, msg, "Sandbox changed")
			excludes(t, read(t, t.home+"/calls"), "herdr-core attach", "herdr-core read", "herdr-core run", "private task")
		})
	}
}
