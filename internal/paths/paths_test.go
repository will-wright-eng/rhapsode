package paths

import "testing"

func TestDir(t *testing.T) {
	t.Setenv("HOME", "/home/me")
	for base, want := range map[string]string{
		"":         "/home/me/.config/rhapsode",
		"relative": "/home/me/.config/rhapsode",
		"/xdg":     "/xdg/rhapsode",
	} {
		t.Setenv("XDG_CONFIG_HOME", base)
		if got, err := Dir(); err != nil || got != want {
			t.Fatalf("%q: got %q, %v", base, got, err)
		}
	}
}
