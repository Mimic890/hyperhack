package auth

import (
	"strings"
	"testing"
)

func TestLocalNext(t *testing.T) {
	for in, want := range map[string]string{
		"":                     "/",
		"/":                    "/",
		"/account":             "/account",
		"/posts/a?x=1":         "/posts/a?x=1",
		"//evil.example":       "/",
		"https://evil.example": "/",
		"/\\evil":              "/",
		"/ok\r\nSet-Cookie: x": "/",
		"/	/evil.example":      "/",
		"/ok\x7f":              "/",
		"/ok\x01/x":            "/",
		"account":              "/",
	} {
		if got := LocalNext(in); got != want {
			t.Errorf("LocalNext(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestMatchRecovery(t *testing.T) {
	secret := []byte(strings.Repeat("k", 32))
	plain, hashes := NewRecoveryCodes(secret, 3)
	rest, ok := matchRecovery(secret, hashes, " "+strings.ToLower(plain[1][:5])+"-"+plain[1][6:]+" ")
	if !ok || len(rest) != 2 {
		t.Fatalf("match = %v, rest = %d", ok, len(rest))
	}
	for _, h := range rest {
		if h == hashes[1] {
			t.Error("used code stayed in the list")
		}
	}
	if _, ok := matchRecovery(secret, rest, plain[1]); ok {
		t.Error("used code matched twice")
	}
	if _, ok := matchRecovery(secret, rest, ""); ok {
		t.Error("empty code matched")
	}
	if _, ok := matchRecovery(secret, hashes, plain[0]); !ok {
		t.Error("unused code did not match")
	}
}
