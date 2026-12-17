package jwtutil

import (
	"strings"
	"testing"

	"github.com/spf13/viper"
)

func TestTokenRoundTripAndTamperRejection(t *testing.T) {
	viper.Set("bsz.secret", "test-only-secret-with-at-least-32-characters")
	identity := "0123456789abcdef0123456789abcdef"
	token := Generate(identity)

	if got := Check(token); got != identity {
		t.Fatalf("Check() = %q, want %q", got, identity)
	}
	if len(strings.Split(token, ".")) != 2 {
		t.Fatalf("token has unexpected format: %q", token)
	}

	tampered := token[:len(token)-1] + "0"
	if tampered == token {
		tampered = token[:len(token)-1] + "1"
	}
	if got := Check(tampered); got != "" {
		t.Fatalf("tampered token accepted with identity %q", got)
	}
	if got := Check(identity + "."); got != "" {
		t.Fatalf("token with empty signature accepted: %q", got)
	}
	if got := Check(strings.Repeat("a", 4097)); got != "" {
		t.Fatal("oversized token accepted")
	}
}
