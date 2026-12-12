package config

import (
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
)

func TestPersistenceAndValidation(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings", "config.yml")
	cfg := &Config{SchemaVersion: 1, Appearance: Appearance{Appearance: "dark", ShowTraySpeed: true}, Servers: []Server{{ID: "server", Name: "Bastion", Host: "::1", Port: 22, Username: "deploy", Auth: Auth{Mode: "key_password", PrivateKeyPath: "~/.ssh/id_ed25519"}, Forwards: []Forward{{ID: "rule", Name: "Database", Type: "local", ListenHost: "127.0.0.1", ListenPort: 15432, TargetHost: "db.internal", TargetPort: 5432, Enabled: true}}}}}
	if err := Save(path, cfg); err != nil {
		t.Fatal(err)
	}
	loaded, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Appearance.Appearance != "dark" || !loaded.Appearance.ShowTraySpeed || !loaded.Servers[0].Forwards[0].Enabled {
		t.Fatal("preferences not preserved")
	}
	if loaded.Servers[0].Address() != "[::1]:22" {
		t.Fatal("IPv6 address not bracketed")
	}
	stat, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	// Windows reports the read-only attribute rather than Unix permission bits.
	if runtime.GOOS != "windows" && stat.Mode().Perm() != 0600 {
		t.Fatalf("permissions: %v", stat.Mode())
	}
	b, _ := os.ReadFile(path)
	if strings.Contains(string(b), "passphrase:") || strings.Contains(string(b), "password:") {
		t.Fatal("credentials persisted")
	}
	f := loaded.Servers[0].Forwards[0]
	f.ListenPort = 0
	if f.Validate() == nil {
		t.Fatal("accepted port zero")
	}
	f.ListenPort = 65536
	if f.Validate() == nil {
		t.Fatal("accepted invalid port")
	}
	os.WriteFile(path, []byte("appearance:\n  appearance: light\n"), 0600)
	legacy, err := Load(path)
	if err != nil || legacy.SchemaVersion != 1 {
		t.Fatalf("legacy config: %v", err)
	}
	os.WriteFile(path, []byte("schemaVersion: 2\n"), 0600)
	if _, err = Load(path); err == nil {
		t.Fatal("accepted future schema")
	}
}

func TestSSHOptionsPersistenceAndValidation(t *testing.T) {
	zero, negative := 0, -1
	defaults := SSHOptions{}
	if defaults.Timeout() != 10 || defaults.AliveInterval() != 30 || defaults.AliveCountMax() != 3 {
		t.Fatal("legacy SSH defaults changed")
	}
	options := SSHOptions{ConnectTimeout: 20, ServerAliveInterval: &zero, ServerAliveCountMax: 5, ExitOnForwardFailure: true, SOCKS5Address: "127.0.0.1:7890", SOCKS5Username: "admin"}
	file := filepath.Join(t.TempDir(), "config.yml")
	cfg := &Config{SchemaVersion: 1, Servers: []Server{{ID: "server", Name: "Proxy server", Host: "localhost", Port: 22, Username: "deploy", Auth: Auth{Mode: "password"}, SSH: options}}}
	if err := Save(file, cfg); err != nil {
		t.Fatal(err)
	}
	loaded, err := Load(file)
	if err != nil {
		t.Fatal(err)
	}
	if got := loaded.Servers[0].SSH; !reflect.DeepEqual(got, options) || got.AliveInterval() != 0 {
		t.Fatalf("SSH settings did not round trip: %+v", got)
	}
	for _, bad := range []SSHOptions{
		{ConnectTimeout: -1}, {ConnectTimeout: 86401}, {ServerAliveInterval: &negative},
		{ServerAliveCountMax: -1}, {ServerAliveCountMax: 101},
		{SOCKS5Address: "127.0.0.1"}, {SOCKS5Address: "localhost:0"}, {SOCKS5Address: "localhost:65536"},
		{SOCKS5Address: "nc -x 127.0.0.1:7890"}, {SOCKS5Address: "localhost:abc"},
	} {
		if err := bad.Validate(); err == nil {
			t.Errorf("invalid SSH options accepted: %+v", bad)
		}
	}
	for _, address := range []string{"", "127.0.0.1:7890", "localhost:1080", "[::1]:1080"} {
		if err := (SSHOptions{SOCKS5Address: address}).Validate(); err != nil {
			t.Errorf("valid SOCKS5 address rejected: %q: %v", address, err)
		}
	}
}

func TestParseAuthenticatedSOCKS5Address(t *testing.T) {
	for _, tc := range []struct{ input, address, username, password string }{
		{"", "", "", ""},
		{"127.0.0.1:7890", "127.0.0.1:7890", "", ""},
		{" admin:123456@127.0.0.1:7890 ", "127.0.0.1:7890", "admin", "123456"},
		{"admin:123456@[::1]:1080", "[::1]:1080", "admin", "123456"},
		{"admin:p@ss:word%23@proxy.local:1080", "proxy.local:1080", "admin", "p@ss:word%23"},
	} {
		address, username, password, err := ParseSOCKS5Address(tc.input)
		if err != nil || address != tc.address || username != tc.username || password != tc.password {
			t.Fatalf("proxy address parsing failed: %v", err)
		}
	}
	for _, input := range []string{"admin@localhost:1080", "admin:@localhost:1080", ":secret@localhost:1080", "admin:secret@localhost:0", "admin:secret@localhost", strings.Repeat("u", 256) + ":secret@localhost:1080", "admin:" + strings.Repeat("s", 256) + "@localhost:1080"} {
		_, _, _, err := ParseSOCKS5Address(input)
		if err == nil {
			t.Fatal("invalid authenticated proxy address accepted")
		}
		if strings.Contains(err.Error(), "secret") || strings.Contains(err.Error(), input) {
			t.Fatal("proxy validation error exposed credentials")
		}
	}
}

func TestCombinedAddresses(t *testing.T) {
	for _, value := range []string{"127.0.0.1:8080", "db.internal:5432", "[::1]:8080", "[2001:db8::1]:443"} {
		h, p, err := ParseAddress(value)
		if err != nil {
			t.Fatalf("%q: %v", value, err)
		}
		if Address(h, p) != value {
			t.Fatalf("address did not round trip: %q", value)
		}
	}
	for _, value := range []string{"127.0.0.1", "localhost:", ":8080", "::1:8080", "127.0.0.1:0", "localhost:65536", "https://host:80", "host:abc"} {
		if _, _, err := ParseAddress(value); err == nil {
			t.Errorf("accepted invalid endpoint %q", value)
		}
	}
}

func TestDynamicForwardPersistence(t *testing.T) {
	f := Forward{ID: "socks", Name: "SOCKS5", Type: "dynamic", ListenHost: "127.0.0.1", ListenPort: 1080, Enabled: true}
	if err := f.Validate(); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "config.yml")
	cfg := &Config{SchemaVersion: 1, Servers: []Server{{ID: "server", Name: "Bastion", Host: "localhost", Port: 22, Username: "test", Auth: Auth{Mode: "password"}, Forwards: []Forward{f}}}}
	if err := Save(file, cfg); err != nil {
		t.Fatal(err)
	}
	loaded, err := Load(file)
	if err != nil {
		t.Fatal(err)
	}
	if got := loaded.Servers[0].Forwards[0]; got != f {
		t.Fatalf("dynamic rule changed on save: %+v", got)
	}
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "targetHost:") || strings.Contains(string(data), "targetPort:") {
		t.Fatal("dynamic rule persisted an irrelevant target")
	}
	f.Type = "local"
	if f.Validate() == nil {
		t.Fatal("fixed forward accepted a missing target")
	}
	f.Type, f.ListenPort = "dynamic", 0
	if f.Validate() == nil {
		t.Fatal("dynamic forward accepted an invalid listener")
	}
}
