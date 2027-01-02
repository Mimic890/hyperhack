package auth

import (
	"fmt"
	"strings"
	"testing"
	"time"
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

func TestFailureMapBounded(t *testing.T) {
	s := New(nil, nil, nil, Options{})
	now := time.Now()
	s.now = func() time.Time { return now }
	for i := range maxFailureEntries {
		s.fails[fmt.Sprintf("login:u%d@example.com", i)] = failureEntry{n: 1, since: now.Add(-time.Minute)}
	}
	s.addFailure("login", "new@example.com")
	if n := len(s.fails); n > maxFailureEntries {
		t.Fatalf("failure map grew to %d entries, limit %d", n, maxFailureEntries)
	}
	if _, ok := s.fails["login:new@example.com"]; !ok {
		t.Error("new failure was not recorded")
	}
	// The oldest entries go first, so a recently blocked account keeps its counter.
	s.fails = map[string]failureEntry{}
	s.fails["login:new"] = failureEntry{n: maxAccountFailures, since: now.Add(time.Hour)}
	s.fails["login:old"] = failureEntry{n: maxAccountFailures, since: now.Add(-failureWindow + time.Second)}
	for i := range maxFailureEntries {
		s.fails[fmt.Sprintf("login:flood%d", i)] = failureEntry{n: 1, since: now.Add(time.Minute)}
	}
	s.addFailure("login", "other")
	if !s.failureBlocked("login", "new") {
		t.Error("recent lockout was evicted before older entries")
	}
	if s.failureBlocked("login", "old") {
		t.Error("oldest entry was not evicted")
	}
}
