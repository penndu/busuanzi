package controller

import (
	"strings"
	"testing"
)

func TestParseRefererCompatibility(t *testing.T) {
	host, path, ok := parseReferer("https://Example.com:443/a/b?x=1#section")
	if !ok || host != "Example.com:443" || path != "/a/b" {
		t.Fatalf("parseReferer() = %q, %q, %v", host, path, ok)
	}

	host, path, ok = parseReferer("http://localhost:4000")
	if !ok || host != "localhost:4000" || path != "" {
		t.Fatalf("empty path compatibility changed: %q, %q, %v", host, path, ok)
	}
}

func TestParseRefererRejectsInvalidInput(t *testing.T) {
	cases := []string{
		"",
		"/relative/path",
		"javascript:alert(1)",
		"ftp://example.com/file",
		"https://" + strings.Repeat("a", maxRefererLength),
		"https://example.com/" + strings.Repeat("a", maxPathLength+1),
	}
	for _, input := range cases {
		if host, path, ok := parseReferer(input); ok {
			t.Errorf("invalid referer accepted: host=%q path=%q input=%q", host, path, input)
		}
	}
}

func TestJSONPCallbackValidation(t *testing.T) {
	valid := []string{"BszCallback_123_45678", "$", "namespace.callback", "_private.$callback2"}
	for _, callback := range valid {
		if !jsonpCallbackPattern.MatchString(callback) {
			t.Errorf("valid callback rejected: %q", callback)
		}
	}

	invalid := []string{"", "1callback", "foo-bar", "foo);alert(1)//", "foo..bar", "回调"}
	for _, callback := range invalid {
		if jsonpCallbackPattern.MatchString(callback) {
			t.Errorf("invalid callback accepted: %q", callback)
		}
	}
}
