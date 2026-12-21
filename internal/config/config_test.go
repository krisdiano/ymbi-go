package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestLoad(t *testing.T) {
	dir := t.TempDir()
	b, err := os.ReadFile("../../configs/config.yaml")
	if err != nil {
		t.Fatal(err)
	}
	b = []byte(strings.Replace(string(b), `salt: ""`, `salt: "test-only"`, 1))
	path := filepath.Join(dir, "config.yaml")
	write := func(name, body string) {
		t.Helper()
		if err := os.WriteFile(name, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write(path, string(b))
	accounts := filepath.Join(dir, "accounts.yaml")
	write(accounts, "accounts:\n  - username: admin\n    password: test\n    role: admin\n  - username: super\n    password: initial\n")
	c, list, err := Load(path)
	if err != nil || c.Auth.TTL != 72*time.Hour || list[0].Password != "test" || list[0].Role != "operator" {
		t.Fatal(err)
	}
	write(path, strings.Replace(string(b), "port: 8001", "port: 0", 1))
	if _, _, err = Load(path); err == nil {
		t.Fatal("invalid port accepted")
	}
	write(path, string(b)+"unknown: true\n")
	if _, _, err = Load(path); err == nil {
		t.Fatal("unknown key accepted")
	}
}
