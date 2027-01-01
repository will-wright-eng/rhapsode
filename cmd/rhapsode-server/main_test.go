package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/will-wright-eng/rhapsode/internal/server"
)

func TestRefuseNonLoopback(t *testing.T) {
	for _, addr := range []string{":0", "0.0.0.0:0", "[::]:0", "192.0.2.1:0"} {
		if l, err := listen(addr); err == nil {
			l.Close()
			t.Fatalf("accepted %s", addr)
		}
	}
}

func TestLoopback(t *testing.T) {
	l, err := listen("127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
}

func TestTailnetSettings(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	if got, err := loadTailnet(); err != nil || got != (server.Tailnet{}) {
		t.Fatal(got, err)
	}
	if err := os.Mkdir(filepath.Join(dir, "rhapsode"), 0700); err != nil {
		t.Fatal(err)
	}
	for content, ok := range map[string]bool{
		`{"tailnet_host": "ledger.example.ts.net", "tailnet_user": "owner@example.org"}`: true,
		`{}`: true,
		`{"tailnet_host": "ledger.example.ts.net"}`:                                     false,
		`{"tailnet_host": "ledger.example.ts.net", "tailnet_usr": "owner@example.org"}`: false,
		`{"tailnet_host": `: false,
	} {
		if err := os.WriteFile(filepath.Join(dir, "rhapsode", "server.json"), []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := loadTailnet(); (err == nil) != ok {
			t.Errorf("%s: %v", content, err)
		}
	}
}
