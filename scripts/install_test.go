package scripts_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestInstallCarriesLedgerOver(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("the installer is for macOS")
	}
	dir := t.TempDir()
	bin := filepath.Join(dir, "bin")
	agents := filepath.Join(dir, "Library", "LaunchAgents")
	for _, path := range []string{bin, agents} {
		if err := os.MkdirAll(path, 0700); err != nil {
			t.Fatal(err)
		}
	}
	for name, body := range map[string]string{
		"go":        `[ "$1" = env ] && echo "` + bin + `"; exit 0`,
		"launchctl": `[ "$1" != print ]`,
		"rhap":      `exit 0`,
	} {
		if err := os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\n"+body+"\n"), 0700); err != nil {
			t.Fatal(err)
		}
	}
	env := append(os.Environ(), "HOME="+dir, "XDG_CONFIG_HOME=", "PATH="+bin+":/usr/bin:/bin")
	run := func(name string, args ...string) string {
		t.Helper()
		cmd := exec.Command(name, args...)
		cmd.Env = env
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%s %v: %v\n%s", name, args, err, out)
		}
		return strings.TrimSpace(string(out))
	}

	old := filepath.Join(dir, "old checkout.db")
	ledger := filepath.Join(dir, ".config", "rhapsode", "rhapsode.db")
	plist := filepath.Join(agents, "dev.rhapsode.server.plist")
	run("sqlite3", old, "CREATE TABLE t(x); INSERT INTO t VALUES('kept')")
	run("plutil", "-create", "xml1", plist)
	run("plutil", "-insert", "ProgramArguments", "-json", `["rhapsode-server", "-db", "`+old+`"]`, plist)

	run("./install-macos.sh")
	if got := run("sqlite3", ledger, "SELECT x FROM t"); got != "kept" {
		t.Fatal(got)
	}
	if got := run("plutil", "-extract", "ProgramArguments.2", "raw", "-o", "-", plist); got != ledger {
		t.Fatal(got)
	}

	run("sqlite3", ledger, "INSERT INTO t VALUES('newer')")
	run("./install-macos.sh")
	if got := run("sqlite3", ledger, "SELECT count(*) FROM t"); got != "2" {
		t.Fatal("reinstalling replaced the ledger")
	}
	if _, err := os.Stat(old); err != nil {
		t.Fatal(err)
	}
}
