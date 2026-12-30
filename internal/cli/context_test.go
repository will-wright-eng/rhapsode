package cli_test

import (
	"bytes"
	"strings"
	"testing"

	"github.com/will-wright-eng/rhapsode/internal/api"
	"github.com/will-wright-eng/rhapsode/internal/cli"
)

func TestContext(t *testing.T) {
	f := setup(t)
	show := func(args ...string) string {
		t.Helper()
		var out, stderr bytes.Buffer
		if code := cli.Run(append([]string{"context"}, args...), &out, &stderr); code != 0 || stderr.Len() != 0 {
			t.Fatalf("exit %d, stderr %s", code, &stderr)
		}
		return out.String()
	}
	if got := show(); got != "" {
		t.Fatalf("unlinked folder printed %q", got)
	}
	git(t, "init", "-q", "-b", "main")
	git(t, "remote", "add", "origin", "git@github.com:org/widget.git")
	if got := show(); got != "" {
		t.Fatalf("unknown remote printed %q", got)
	}
	record := func(status, summary string, args ...string) string {
		var r api.RecordResponse
		f.run(0, &r, append([]string{"checkpoint", "--status", status, "--summary", summary}, args...)...)
		return r.Checkpoint.ID
	}
	record("active", "Oldest", "--at", "2025-01-01T00:00:00Z")
	record("active", "Started", "--at", "2025-01-02T00:00:00Z")
	mistake := record("shipped", "Mistake", "--at", "2025-01-03T00:00:00Z")
	record("blocked", "Waiting on\n\naccess", "--at", "2025-01-04T00:00:00Z", "--corrects", mistake)
	record("shipped", "Tag seen", "--at", "2025-01-05T00:00:00Z", "--inferred")
	want := `Rhapsode project ledger: widget (widget) is blocked.
Recent checkpoints, newest first:
- 2025-01-05, inferred by test-agent, shipped: Tag seen
- 2025-01-04, reported by test-agent, blocked: Waiting on access
- 2025-01-02, reported by test-agent, active: Started
`
	if got := show(); got != want {
		t.Fatalf("got %s", got)
	}
	if got := show("--server", "http://127.0.0.1:0"); got != "" {
		t.Fatalf("offline printed %q", got)
	}
	f.offline.Store(true)
	if got := strings.TrimSpace(show("--json")); got != `{"context":""}` {
		t.Fatal(got)
	}
}
