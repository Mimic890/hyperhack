package auth

import (
	"bytes"
	"encoding/base64"
	"image/png"
	"strings"
	"testing"
	"time"
)

func TestRandomToken(t *testing.T) {
	a, b := RandomToken(), RandomToken()
	if len(a) != 43 {
		t.Fatalf("len = %d, want 43", len(a))
	}
	if a == b {
		t.Fatal("two tokens are equal")
	}
	if _, err := base64.RawURLEncoding.DecodeString(a); err != nil {
		t.Fatalf("not raw url base64: %v", err)
	}
}

func TestTokenHash(t *testing.T) {
	const want = "a0623130e0c24d768c3c515c0cc3012826cb47f77b146e811cb97a69fbe59946"
	secret := []byte("secret")
	if got := TokenHash(secret, "session", "abc123"); got != want {
		t.Fatalf("hash = %q, want %q", got, want)
	}
	if TokenHash(secret, "session", "abc123") != want {
		t.Fatal("hash is not deterministic")
	}
	if TokenHash(secret, "reset", "abc123") == want {
		t.Fatal("different purposes gave the same hash")
	}
	if TokenHash(secret, "session", "abc124") == want {
		t.Fatal("different tokens gave the same hash")
	}
}

func TestRecoveryCodesRoundTrip(t *testing.T) {
	secret := []byte("recovery-secret")
	plain, hashes := NewRecoveryCodes(secret, 8)
	if len(plain) != 8 || len(hashes) != 8 {
		t.Fatalf("got %d plain and %d hashes", len(plain), len(hashes))
	}
	seen := map[string]bool{}
	for i, code := range plain {
		if len(code) != 11 || code[5] != '-' {
			t.Fatalf("code %q has wrong shape", code)
		}
		for _, r := range strings.ReplaceAll(code, "-", "") {
			if !strings.ContainsRune(recoveryAlphabet, r) {
				t.Fatalf("code %q has forbidden rune %q", code, r)
			}
		}
		if seen[code] {
			t.Fatalf("duplicate code %q", code)
		}
		seen[code] = true
		if hashes[i] != HashRecoveryCode(secret, code) {
			t.Fatalf("hash %d does not match code", i)
		}
		typed := " " + strings.ToLower(strings.ReplaceAll(code, "-", " ")) + " "
		if HashRecoveryCode(secret, typed) != hashes[i] {
			t.Fatalf("normalisation changed hash for %q", code)
		}
	}
	if p, h := NewRecoveryCodes(secret, 0); len(p) != 0 || len(h) != 0 {
		t.Fatalf("n=0 returned %d plain, %d hashes", len(p), len(h))
	}
	if got := HashRecoveryCode([]byte("secret"), "CODE"); got != "bc5c1537e9ad84b5a5fd98f91a9b890320b9f917a23769599be221bf195ca242" {
		t.Fatalf("known hash = %q", got)
	}
}

func TestNormalizeRecovery(t *testing.T) {
	for in, want := range map[string]string{
		"ABCDE-FGHJK":      "abcdefghjk",
		" abc de-fg ":      "abcdefg",
		"AB\tCD\nEF-GH-JK": "abcdefghjk",
		"":                 "",
	} {
		if got := NormalizeRecovery(in); got != want {
			t.Errorf("NormalizeRecovery(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestTOTPRFC(t *testing.T) {
	const secret = "GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ"
	cases := []struct {
		unix int64
		want string
	}{
		{59, "287082"},
		{1111111109, "081804"},
		{1111111111, "050471"},
		{1234567890, "005924"},
		{2000000000, "279037"},
	}
	for _, c := range cases {
		got, err := TOTPCode(secret, time.Unix(c.unix, 0).UTC())
		if err != nil {
			t.Fatalf("t=%d: %v", c.unix, err)
		}
		if got != c.want {
			t.Errorf("t=%d: code = %q, want %q", c.unix, got, c.want)
		}
	}
	if _, err := TOTPCode("not base32!", time.Unix(59, 0)); err == nil {
		t.Error("invalid secret accepted")
	}
	if _, err := TOTPCode("", time.Unix(59, 0)); err == nil {
		t.Error("empty secret accepted")
	}
}

func TestValidTOTPSteps(t *testing.T) {
	const secret = "GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ"
	now := time.Unix(1234567890, 0).UTC()
	code, err := TOTPCode(secret, now)
	if err != nil {
		t.Fatal(err)
	}
	if !ValidTOTP(secret, code, now) {
		t.Error("current code rejected")
	}
	if !ValidTOTP(secret, code, now.Add(30*time.Second)) {
		t.Error("previous step code rejected")
	}
	if !ValidTOTP(secret, code, now.Add(-30*time.Second)) {
		t.Error("next step code rejected")
	}
	if ValidTOTP(secret, code, now.Add(60*time.Second)) {
		t.Error("code accepted two steps later")
	}
	if ValidTOTP(secret, code, now.Add(-60*time.Second)) {
		t.Error("code accepted two steps earlier")
	}
	if !ValidTOTP(secret, "005 924", now) {
		t.Error("normalised code rejected")
	}
	if ValidTOTP(secret, "000000", now) {
		t.Error("wrong code accepted")
	}
}

func TestQRPng(t *testing.T) {
	pngData, err := QRPng("GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ", "alice@example.com", "hyperchat.ru")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(pngData, []byte("\x89PNG\r\n\x1a\n")) {
		t.Fatal("not a PNG signature")
	}
	img, err := png.Decode(bytes.NewReader(pngData))
	if err != nil {
		t.Fatalf("decode png: %v", err)
	}
	b := img.Bounds()
	if b.Dx() == 0 || b.Dy() == 0 || b.Dx() != b.Dy() {
		t.Fatalf("bad size %dx%d", b.Dx(), b.Dy())
	}
	if b.Dx() < 256 || b.Dx() > 320 {
		t.Fatalf("size %d outside 256..320", b.Dx())
	}
	if _, err := QRPng("secret", "alice@example.com", ""); err != nil {
		t.Fatalf("empty issuer: %v", err)
	}
}

func TestEmailCode(t *testing.T) {
	for range 20 {
		code := EmailCode()
		if len(code) != 6 {
			t.Fatalf("len = %d", len(code))
		}
		for _, r := range code {
			if r < '0' || r > '9' {
				t.Fatalf("code %q has non-digit", code)
			}
		}
	}
}

func TestValidEmail(t *testing.T) {
	cases := map[string]bool{
		"alice@example.com":         true,
		"a.b+tag@sub.example.org":   true,
		"":                          false,
		" alice@example.com":        false,
		"alice@example.com ":        false,
		"alice@exam ple.com":        false,
		"Alice <alice@example.com>": false,
		"not-an-email":              false,
		"alice@example.com\n":       false,
		"alice\x00@example.com":     false,
		strings.Repeat("a", 245) + "@example.com": false,
	}
	for in, want := range cases {
		if got := ValidEmail(in); got != want {
			t.Errorf("ValidEmail(%q) = %v, want %v", in, got, want)
		}
	}
}

func TestValidName(t *testing.T) {
	cases := map[string]bool{
		"A":                     true,
		"Alice":                 true,
		"Иван Петров":           true,
		strings.Repeat("я", 40): true,
		strings.Repeat("я", 41): false,
		"":                      false,
		" ":                     false,
		" Alice":                false,
		"Alice ":                false,
		"Ali\nce":               false,
		"Ali\x00ce":             false,
	}
	for in, want := range cases {
		if got := ValidName(in); got != want {
			t.Errorf("ValidName(%q) = %v, want %v", in, got, want)
		}
	}
}

func TestValidPassword(t *testing.T) {
	cases := map[string]bool{
		"12345678":              true,
		"password with spaces":  true,
		strings.Repeat("a", 71): true,
		strings.Repeat("a", 80): false, // over PocketBase's 71-byte limit
		strings.Repeat("я", 35): true,  // 70 bytes
		"":                      false,
		"1234567":               false,
		strings.Repeat("a", 72): false,
		strings.Repeat("я", 36): false, // 72 bytes
		"pass\nword":            false,
		"pass\x00word":          false,
		"pass\tword":            false,
	}
	for in, want := range cases {
		if got := ValidPassword(in); got != want {
			t.Errorf("ValidPassword(%q) = %v, want %v", in, got, want)
		}
	}
}
