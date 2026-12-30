package main

import (
	"encoding/json"
	"errors"
	"os"
	"reflect"
	"strings"
	"testing"

	"pgregory.net/rapid"
)

const (
	uid = "4f3eb9f2-4cf0-66ff-7292-d04dfc4e599e"
	// UUIDv5 for hbox:dev-west:default:<uid> in the URL namespace.
	key             = "4075c9cf4c605991930d140b0d53bce0"
	catalog         = "state/herdr/client/endpoints.json"
	config          = ".ssh/config"
	entry           = ".ssh/config.d/hbox-openshell-demo"
	originalSSH     = "Include config.d/home\n# Include config.d/hbox-openshell-demo\n"
	otherProfile    = `{"id":"other","target":"other","label":"other","enabled":true,"session":"default"}`
	originalCatalog = `{"version":1,"selected_profile":"other","ssh":[` + otherProfile + `]}`
	sshConfig       = `echo 'Host openshell-demo.default
    User sandbox
    StrictHostKeyChecking yes
    ProxyCommand /usr/bin/openshell ssh-proxy --gateway-name '"$4"' --name demo --workspace default --known-hosts /tmp/pin'`
)

func setupDevice(test *testing.T) *fixture {
	test.Helper()
	t := setup(test)
	t.useProcess()
	put(t, config, originalSSH)
	put(t, catalog, originalCatalog)
	// Rapid calls this simple stub for each registration.
	shellTool(t, "/bin/sh", "openshell", sshConfig)
	return t
}

func addDevice(t *fixture) {
	t.Helper()
	host, err := testGateway.device("demo", uid, false)
	if err != nil {
		t.Fatal(err)
	}
	check(t, host, "ssh:"+key)
}

func TestDeviceRoundTrip(test *testing.T) {
	t := setupDevice(test)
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

func TestDeviceLifecycle(test *testing.T) {
	t := setupDevice(test)
	addDevice(t)
	// TestDeviceRoundTrip checks the SSH options. Retries must restore the same entry.
	registeredEntry := read(t, entry)
	initialSSH, initialCatalog := read(t, config), read(t, catalog)
	const registeredSSH = "# hbox " + key + "\nInclude config.d/hbox-openshell-demo\n" + originalSSH
	const registeredCatalog = `{"version":1,"selected_profile":"other","ssh":[` + otherProfile + `,{
		"id":"` + key + `","label":"hbox-demo","target":"hbox-demo.` + key + `.invalid",
		"session":"default","enabled":true
	}]}`
	var removed, registered any
	if err := json.Unmarshal([]byte(originalCatalog), &removed); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(registeredCatalog), &registered); err != nil {
		t.Fatal(err)
	}

	rapid.Check(t, func(rt *rapid.T) {
		put(t, entry, registeredEntry)
		put(t, config, initialSSH)
		put(t, catalog, initialCatalog)
		wantEntry := []byte(registeredEntry)
		wantSSH, wantCatalog := registeredSSH, registered

		rt.Repeat(map[string]func(*rapid.T){
			"register": func(rt *rapid.T) {
				if host, err := testGateway.device("demo", uid, false); err != nil || host != "ssh:"+key {
					rt.Fatalf("register returned %q, %v", host, err)
				}
				wantEntry = []byte(registeredEntry)
				wantSSH, wantCatalog = registeredSSH, registered
			},
			"remove": func(rt *rapid.T) {
				if _, err := testGateway.device("demo", uid, true); err != nil {
					rt.Fatal(err)
				}
				wantEntry = nil
				wantSSH, wantCatalog = originalSSH, removed
			},
			"interrupt cleanup": func(rt *rapid.T) {
				if wantEntry == nil {
					rt.Skip()
				}
				wantCatalog = removed
				put(t, catalog, originalCatalog)
				if rapid.Bool().Draw(rt, "include removed") {
					wantSSH = originalSSH
					put(t, config, wantSSH)
				}
			},
			"reuse name": func(rt *rapid.T) {
				if wantEntry == nil {
					rt.Skip()
				}
				remove := rapid.Bool().Draw(rt, "remove")
				if _, err := testGateway.device("demo", "new-id", remove); err == nil {
					rt.Fatal("accepted a different sandbox ID")
				}
			},
			"": func(rt *rapid.T) {
				if body, err := readFile(entry); err != nil || !reflect.DeepEqual(body, wantEntry) {
					rt.Fatalf("SSH entry = %q, want %q, error %v", body, wantEntry, err)
				}
				if got, err := os.ReadFile(config); err != nil || string(got) != wantSSH {
					rt.Fatalf("SSH config = %q, want %q, error %v", got, wantSSH, err)
				}
				data, err := os.ReadFile(catalog)
				if err != nil {
					rt.Fatal(err)
				}
				var got any
				if err := json.Unmarshal(data, &got); err != nil {
					rt.Fatal(err)
				}
				if !reflect.DeepEqual(got, wantCatalog) {
					rt.Fatalf("catalog = %v, want %v", got, wantCatalog)
				}
			},
		})
	})
}

func TestOrphanedInclude(test *testing.T) {
	t := setupDevice(test)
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

func TestDeviceConflictStopsDestroy(test *testing.T) {
	for _, tc := range []struct{ name, id, path, value string }{
		{"reused name", "different", "", ""},
		{"edited entry", uid, entry, "Host personal\n"},
		{"modified profile", uid, catalog, `{"version":1,"ssh":[{"label":"hbox-demo","id":"other","target":"other"}]}`},
		{"null profile", uid, catalog, `{"version":1,"ssh":[null]}`},
		{"no id", uid, catalog, `{"version":1,"ssh":[{"label":"other","target":"other"}]}`},
		{"no label", uid, catalog, `{"version":1,"ssh":[{"id":"other","target":"other"}]}`},
		{"no target", uid, catalog, `{"version":1,"ssh":[{"id":"other","label":"other"}]}`},
	} {
		test.Run(tc.name, func(test *testing.T) {
			t := setupDevice(test)
			addDevice(t)
			if tc.path != "" {
				put(t, tc.path, tc.value)
			}
			prior, ssh, body := read(t, catalog), read(t, config), read(t, entry)
			t.env["BOX"] = strings.Replace(managedBox, "one", tc.id, 1)
			tool(t, "openshell", `echo "$BOX"`)
			cli(t, "demo\n", 1, "destroy", "demo")
			excludes(t, read(t, "calls"), "delete", "machine")
			check(t, read(t, catalog), prior)
			check(t, read(t, config), ssh)
			check(t, read(t, entry), body)
		})
	}
}

func TestOtherGatewaySSHEntry(test *testing.T) {
	t := setupDevice(test)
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

func TestForeignFiles(test *testing.T) {
	for _, tc := range []struct{ path, value string }{
		{catalog, `{"version":2,"ssh":[]}`},
		{catalog, `{"version":1,"ssh":null}`},
		{config, "Include config.d/hbox-openshell-demo\n"},
	} {
		t := setupDevice(test)
		put(t, tc.path, tc.value)
		if _, err := testGateway.device("demo", uid, false); err == nil {
			t.Fatal("expected conflict")
		}
		check(t, read(t, tc.path), tc.value)
		absent(t, entry)
		check(t, read(t, "calls"), "")
	}
}

func TestSharedFileProtection(test *testing.T) {
	t := setupDevice(test)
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

func TestDeviceProxyCommandHardening(test *testing.T) {
	test.Run("tab separator and comment", func(test *testing.T) {
		t := setupDevice(test)
		shellTool(t, "/bin/sh", "openshell", `printf 'Host openshell-demo.default\n    # ProxyCommand ignored\n    ProxyCommand\t/usr/bin/openshell ssh-proxy\n'`)
		addDevice(t)
		got := read(t, entry)
		contains(t, got, "# ProxyCommand ignored\n", "ProxyCommand\tenv -u OPENSHELL_GATEWAY -u OPENSHELL_GATEWAY_ENDPOINT -u OPENSHELL_GATEWAY_INSECURE /usr/bin/openshell")
	})
	test.Run("spaces around equals", func(test *testing.T) {
		t := setupDevice(test)
		shellTool(t, "/bin/sh", "openshell", `printf 'Host openshell-demo.default\n    ProxyCommand = /usr/bin/openshell ssh-proxy\n'`)
		addDevice(t)
		got := read(t, entry)
		contains(t, got, "ProxyCommand = env -u OPENSHELL_GATEWAY -u OPENSHELL_GATEWAY_ENDPOINT -u OPENSHELL_GATEWAY_INSECURE /usr/bin/openshell")
	})
	test.Run("duplicate ProxyCommand rejected", func(test *testing.T) {
		t := setupDevice(test)
		shellTool(t, "/bin/sh", "openshell", `printf 'Host openshell-demo.default\n    ProxyCommand /usr/bin/openshell ssh-proxy\n    ProxyCommand /usr/bin/other\n'`)
		if _, err := testGateway.device("demo", uid, false); err == nil {
			t.Fatal("accepted SSH config with duplicate ProxyCommand")
		}
		absent(t, entry)
	})
	test.Run("missing ProxyCommand rejected", func(test *testing.T) {
		t := setupDevice(test)
		shellTool(t, "/bin/sh", "openshell", `printf 'Host openshell-demo.default\n    User sandbox\n'`)
		if _, err := testGateway.device("demo", uid, false); err == nil {
			t.Fatal("accepted SSH config without ProxyCommand")
		}
		absent(t, entry)
	})
}

func TestDeviceRejectsDisabledProxyCommand(t *testing.T) {
	for _, line := range []string{"ProxyCommand =   ", "ProxyCommand\tnone", "ProxyCommand = NONE  ", "ProxyCommand # disabled"} {
		if _, err := hardenProxyCommand(line); err == nil {
			t.Errorf("accepted %q", line)
		}
	}
}
