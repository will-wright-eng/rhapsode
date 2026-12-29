package api

import (
	"net/url"
	"regexp"
	"strings"
	"unicode"
)

var shorthand = regexp.MustCompile(`^(?:[^/@:]+@)?([^/:@]+):(.+)$`)

func Remote(raw string) (string, bool) {
	raw, _, _ = strings.Cut(raw, "?")
	raw, _, _ = strings.Cut(raw, "#")
	if strings.ContainsAny(raw, "\\") || strings.IndexFunc(raw, unicode.IsSpace) >= 0 {
		return "", false
	}
	if !strings.Contains(raw, "://") {
		if parts := shorthand.FindStringSubmatch(raw); parts != nil {
			if strings.Contains(parts[2], "@") {
				return "", false
			}
			if strings.HasPrefix(parts[2], "/") && (len(parts[1]) == 1 || parts[1] == "file") {
				return "", false
			}
			raw = parts[1] + "/" + parts[2]
		} else if strings.Contains(raw, "@") {
			return "", false
		}
		raw = "ssh://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" {
		return "", false
	}
	switch u.Scheme {
	case "git", "ssh", "http", "https":
	default:
		return "", false
	}
	host := strings.ToLower(u.Hostname())
	if host == "." || host == ".." || host == "~" || strings.HasPrefix(host, "-") {
		return "", false
	}
	if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	path := strings.Trim(u.EscapedPath(), "/")
	switch host {
	case "github.com", "gitlab.com", "bitbucket.org":
		path = strings.ToLower(path)
	}
	path = strings.TrimSuffix(path, ".git")
	for _, p := range strings.Split(path, "/") {
		if p == "" || p == "." || p == ".." {
			return "", false
		}
	}
	return host + "/" + path, true
}
