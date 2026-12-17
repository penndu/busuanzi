package jwtutil

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"strings"

	"github.com/spf13/viper"
)

// Generate signs an identity with HMAC-SHA256. This is an opaque identity
// token, not a JWT; keeping the identity stable preserves UV semantics.
func Generate(userIdentity string) string {
	mac := hmac.New(sha256.New, []byte(viper.GetString("bsz.secret")))
	_, _ = mac.Write([]byte(userIdentity))
	return userIdentity + "." + hex.EncodeToString(mac.Sum(nil))
}

func Check(token string) string {
	if len(token) == 0 || len(token) > 4096 {
		return ""
	}
	arr := strings.Split(token, ".")
	if len(arr) != 2 || arr[0] == "" {
		return ""
	}

	expected := Generate(arr[0])
	if subtle.ConstantTimeCompare([]byte(expected), []byte(token)) != 1 {
		return ""
	}
	return arr[0]
}
