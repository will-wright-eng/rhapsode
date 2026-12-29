package api

import "testing"

func TestRemote(t *testing.T) {
	for raw, want := range map[string]string{
		"https://name:token@GitHub.com:443/Acme/Widget.git?auth=x#ref": "github.com/acme/widget",
		"git@github.com:Acme/Widget.git":                               "github.com/acme/widget",
		"ssh://git@GITLAB.com:22/Acme/Widget/":                         "gitlab.com/acme/widget",
		"git://Example.org/Acme/Widget.git":                            "example.org/Acme/Widget",
		"bitbucket.org/Acme/Widget":                                    "bitbucket.org/acme/widget",
		"user:pass@example.org/path":                                   "",
		"file:///tmp/widget":                                           "",
		"/tmp/widget":                                                  "",
		"./widget":                                                     "",
		"../widget":                                                    "",
		"~/widget":                                                     "",
		"C:/local/repo":                                                "",
		"https://example.org":                                          "",
		"ssh://user@/path":                                             "",
		"":                                                             "",
	} {
		got, ok := Remote(raw)
		if got != want || ok != (want != "") {
			t.Errorf("got %q %v, want %q", got, ok, want)
		}
		if ok {
			if again, _ := Remote(got); again != got {
				t.Errorf("second normalization changed %q", got)
			}
		}
	}
}
