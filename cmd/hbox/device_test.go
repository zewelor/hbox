package main

import (
	"encoding/json"
	"errors"
	"os"
	"reflect"
	"strings"
	"testing"
)

const (
	uid = "4f3eb9f2-4cf0-66ff-7292-d04dfc4e599e"
	// UUIDv5 for hbox:dev-west:default:<uid> in the URL namespace.
	key             = "4075c9cf4c605991930d140b0d53bce0"
	catalog         = "state/herdr/client/endpoints.json"
	config          = ".ssh/config"
	entry           = ".ssh/config.d/hbox-openshell-demo"
	originalSSH     = "Include config.d/home\n# Include config.d/hbox-openshell-demo\n"
	originalCatalog = `{"version":1,"selected_profile":"other","ssh":[{"id":"other","target":"other","label":"other","enabled":true,"session":"default"}]}`
	sshConfig       = `echo 'Host openshell-demo.default
    User sandbox
    StrictHostKeyChecking yes
    ProxyCommand /usr/bin/openshell ssh-proxy --gateway-name '"$4"' --name demo --workspace default --known-hosts /tmp/pin'`
)

func setupDevice(t *testing.T) {
	setup(t)
	put(t, config, originalSSH)
	put(t, catalog, originalCatalog)
	tool(t, "openshell", sshConfig)
}

func addDevice(t *testing.T) {
	t.Helper()
	host, err := testGateway.device("demo", uid, false)
	if err != nil {
		t.Fatal(err)
	}
	check(t, host, "ssh:"+key)
}

func TestDeviceRoundTrip(t *testing.T) {
	setupDevice(t)
	addDevice(t)
	addDevice(t)
	var got struct {
		SSH []struct{ ID, Label, Target string }
	}
	if err := json.Unmarshal([]byte(read(t, catalog)), &got); err != nil || len(got.SSH) != 2 {
		t.Fatalf("%v: %+v", err, got)
	}
	check(t, got.SSH[1].ID, key)
	check(t, got.SSH[1].Label, "hbox-demo")
	check(t, got.SSH[1].Target, "hbox-demo."+key+".invalid")
	contains(t, read(t, entry),
		"ProxyCommand env -u OPENSHELL_GATEWAY -u OPENSHELL_GATEWAY_ENDPOINT -u OPENSHELL_GATEWAY_INSECURE /usr/bin/openshell",
		"ForwardAgent no", "PubkeyAuthentication no", "StrictHostKeyChecking yes", "IdentityAgent none", "IdentityFile none", "ForwardX11 no")
	if strings.Count("\n"+read(t, config), "\nInclude config.d/hbox-openshell-demo\n") != 1 {
		t.Fatal("expected one active hbox SSH include")
	}
	info, err := os.Stat(entry)
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatalf("%v: %v", info, err)
	}
	if _, err := testGateway.device("demo", uid, true); err != nil {
		t.Fatal(err)
	}
	check(t, read(t, config), originalSSH)
	absent(t, entry)
	var want, after any
	if json.Unmarshal([]byte(originalCatalog), &want) != nil || json.Unmarshal([]byte(read(t, catalog)), &after) != nil || !reflect.DeepEqual(want, after) {
		t.Fatalf("catalog changed: %v", after)
	}
}

func TestOrphanedInclude(t *testing.T) {
	setupDevice(t)
	addDevice(t)
	put(t, catalog, originalCatalog)
	if err := os.Remove(entry); err != nil {
		t.Fatal(err)
	}
	if _, err := testGateway.device("demo", uid, true); err != nil {
		t.Fatal(err)
	}
	check(t, read(t, config), originalSSH)
	if _, err := testGateway.device("demo", "new-id", false); err != nil {
		t.Fatal(err)
	}
}

func TestDeviceConflictStopsDestroy(t *testing.T) {
	for _, tc := range []struct{ name, id, path, value string }{
		{"reused name", "different", "", ""},
		{"edited entry", uid, entry, "Host personal\n"},
		{"modified profile", uid, catalog, `{"version":1,"ssh":[{"label":"hbox-demo","id":"other","target":"other"}]}`},
		{"null profile", uid, catalog, `{"version":1,"ssh":[null]}`},
		{"no id", uid, catalog, `{"version":1,"ssh":[{"label":"other","target":"other"}]}`},
		{"no label", uid, catalog, `{"version":1,"ssh":[{"id":"other","target":"other"}]}`},
		{"no target", uid, catalog, `{"version":1,"ssh":[{"id":"other","label":"other"}]}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			setupDevice(t)
			addDevice(t)
			if tc.path != "" {
				put(t, tc.path, tc.value)
			}
			prior, ssh, body := read(t, catalog), read(t, config), read(t, entry)
			t.Setenv("BOX", strings.Replace(managedBox, "one", tc.id, 1))
			tool(t, "openshell", `echo "$BOX"`)
			cli(t, "demo\n", 1, "destroy", "demo")
			excludes(t, read(t, "calls"), "delete", "machine")
			check(t, read(t, catalog), prior)
			check(t, read(t, config), ssh)
			check(t, read(t, entry), body)
		})
	}
}

func TestOtherGatewaySSHEntry(t *testing.T) {
	setupDevice(t)
	addDevice(t)
	// An interrupted registration can leave just the SSH file.
	put(t, config, originalSSH)
	put(t, catalog, originalCatalog)
	before := read(t, entry)
	if _, err := gateway("other").device("demo", uid, true); err == nil {
		t.Fatal("removed an SSH entry belonging to another gateway")
	}
	check(t, read(t, entry), before)
}

func TestForeignFiles(t *testing.T) {
	for _, tc := range []struct{ path, value string }{
		{catalog, `{"version":2,"ssh":[]}`},
		{catalog, `{"version":1,"ssh":null}`},
		{config, "Include config.d/hbox-openshell-demo\n"},
	} {
		setupDevice(t)
		put(t, tc.path, tc.value)
		if _, err := testGateway.device("demo", uid, false); err == nil {
			t.Fatal("expected conflict")
		}
		check(t, read(t, tc.path), tc.value)
		absent(t, entry)
		check(t, read(t, "calls"), "")
	}
}

func TestSharedFileProtection(t *testing.T) {
	setupDevice(t)
	if err := writeFile(config, nil, []byte("changed")); !errors.Is(err, os.ErrExist) {
		t.Fatal(err)
	}
	check(t, read(t, config), originalSSH)
	put(t, catalog, "edited")
	if err := writeFile(catalog, []byte(originalCatalog), []byte("changed")); err == nil {
		t.Fatal("overwrote concurrent edit")
	}
	check(t, read(t, catalog), "edited")
	if err := os.Symlink("config", ".ssh/link"); err != nil {
		t.Fatal(err)
	}
	if _, err := readFile(".ssh/link"); err == nil {
		t.Fatal("followed symlink")
	}
}
