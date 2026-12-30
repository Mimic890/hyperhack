// Package auth contains low-level account helpers: tokens, recovery codes,
// TOTP, QR codes and input validation.
package auth

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base32"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"math/big"
	"net/mail"
	"net/url"
	"strings"
	"time"
	"unicode"

	qrcode "github.com/skip2/go-qrcode"
)

// recoveryAlphabet excludes 0, O, 1 and I so codes are easy to read aloud.
const recoveryAlphabet = "23456789ABCDEFGHJKLMNPQRSTUVWXYZ"

// RandomToken returns 32 random bytes encoded with base64.RawURLEncoding.
func RandomToken() string {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return base64.RawURLEncoding.EncodeToString(b)
}

// TokenHash returns hex(HMAC-SHA256(secret, purpose + "\x00" + token)).
func TokenHash(secret []byte, purpose, token string) string {
	m := hmac.New(sha256.New, secret)
	m.Write([]byte(purpose))
	m.Write([]byte{0})
	m.Write([]byte(token))
	return hex.EncodeToString(m.Sum(nil))
}

// NewRecoveryCodes returns n plain xxxxx-xxxxx codes and their hashes.
func NewRecoveryCodes(secret []byte, n int) (plain, hashes []string) {
	if n <= 0 {
		return nil, nil
	}
	plain = make([]string, n)
	hashes = make([]string, n)
	for i := range plain {
		code := newRecoveryCode()
		plain[i] = code
		hashes[i] = HashRecoveryCode(secret, code)
	}
	return plain, hashes
}

func newRecoveryCode() string {
	var b strings.Builder
	b.Grow(11)
	for i := range 10 {
		if i == 5 {
			b.WriteByte('-')
		}
		b.WriteByte(recoveryAlphabet[randomBelow(len(recoveryAlphabet))])
	}
	return b.String()
}

// HashRecoveryCode returns hex(HMAC-SHA256(secret, NormalizeRecovery(code))).
func HashRecoveryCode(secret []byte, code string) string {
	m := hmac.New(sha256.New, secret)
	m.Write([]byte(NormalizeRecovery(code)))
	return hex.EncodeToString(m.Sum(nil))
}

// NormalizeRecovery lower-cases a code and removes spaces and dashes.
func NormalizeRecovery(code string) string {
	return strings.Map(func(r rune) rune {
		if r == '-' || unicode.IsSpace(r) {
			return -1
		}
		return unicode.ToLower(r)
	}, code)
}

// NormalizeCode removes spaces and dashes from a one-time code.
func NormalizeCode(code string) string {
	return strings.Map(func(r rune) rune {
		if r == '-' || unicode.IsSpace(r) {
			return -1
		}
		return r
	}, code)
}

var base32NoPad = base32.StdEncoding.WithPadding(base32.NoPadding)

// NewTOTPSecret returns 20 random bytes as unpadded upper-case base32.
func NewTOTPSecret() string {
	b := make([]byte, 20)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return strings.ToUpper(base32NoPad.EncodeToString(b))
}

// TOTPCode computes the RFC 6238 code (HMAC-SHA1, 6 digits, 30 s step).
func TOTPCode(secret string, t time.Time) (string, error) {
	secret = strings.ToUpper(strings.TrimSpace(secret))
	key, err := base32NoPad.DecodeString(secret)
	if err != nil {
		key, err = base32.StdEncoding.DecodeString(secret)
		if err != nil {
			return "", fmt.Errorf("totp: invalid secret: %w", err)
		}
	}
	if len(key) == 0 {
		return "", errors.New("totp: empty secret")
	}
	counter := t.Unix() / 30
	if counter < 0 {
		return "", errors.New("totp: time before Unix epoch")
	}
	var msg [8]byte
	binary.BigEndian.PutUint64(msg[:], uint64(counter))
	m := hmac.New(sha1.New, key)
	m.Write(msg[:])
	sum := m.Sum(nil)
	off := sum[len(sum)-1] & 0x0f
	bin := uint32(sum[off]&0x7f)<<24 | uint32(sum[off+1])<<16 | uint32(sum[off+2])<<8 | uint32(sum[off+3])
	return fmt.Sprintf("%06d", bin%1_000_000), nil
}

// ValidTOTPStep accepts the code for ±1 time step, compares every window in
// constant time and returns the matched time step (counter) so the caller can
// refuse a second use of the same code.
func ValidTOTPStep(secret, code string, t time.Time) (int64, bool) {
	code = NormalizeCode(code)
	var match int
	var matched int64
	base := t.Unix() / 30
	for delta := int64(-1); delta <= 1; delta++ {
		step := base + delta
		want, err := TOTPCode(secret, time.Unix(step*30, 0))
		if err != nil {
			return 0, false
		}
		eq := subtle.ConstantTimeCompare([]byte(code), []byte(want))
		match |= eq
		if eq == 1 {
			matched = step
		}
	}
	return matched, match == 1
}

// ValidTOTP accepts the code for ±1 time step.
func ValidTOTP(secret, code string, t time.Time) bool {
	_, ok := ValidTOTPStep(secret, code, t)
	return ok
}

// QRPng renders an otpauth:// URI as a 280 px PNG with medium error
// correction.
func QRPng(secret, account, issuer string) ([]byte, error) {
	label := account
	if issuer != "" {
		label = issuer + ":" + account
	}
	uri := "otpauth://totp/" + url.PathEscape(label) +
		"?secret=" + url.QueryEscape(secret) +
		"&issuer=" + url.QueryEscape(issuer)
	png, err := qrcode.Encode(uri, qrcode.Medium, 280)
	if err != nil {
		return nil, fmt.Errorf("totp qr: %w", err)
	}
	return png, nil
}

// EmailCode returns six random digits.
func EmailCode() string {
	n, err := rand.Int(rand.Reader, big.NewInt(1_000_000))
	if err != nil {
		panic(err)
	}
	return fmt.Sprintf("%06d", n.Int64())
}

// ValidEmail reports whether s is a bare address, already trimmed, at most
// 254 bytes and free of whitespace or control characters.
func ValidEmail(s string) bool {
	if s == "" || len(s) > 254 || s != strings.TrimSpace(s) {
		return false
	}
	for _, r := range s {
		if unicode.IsSpace(r) || unicode.IsControl(r) {
			return false
		}
	}
	addr, err := mail.ParseAddress(s)
	return err == nil && addr.Address == s
}

// ValidName reports whether s is a trimmed 1..40 rune name without control
// characters.
func ValidName(s string) bool {
	if s != strings.TrimSpace(s) {
		return false
	}
	n := 0
	for _, r := range s {
		if unicode.IsControl(r) {
			return false
		}
		n++
	}
	return n >= 1 && n <= 40
}

// ValidPassword reports whether s is 8..71 bytes without control characters.
// PocketBase/bcrypt refuses passwords longer than 71 bytes (72 fails validation).
func ValidPassword(s string) bool {
	if len(s) < 8 || len(s) > 71 {
		return false
	}
	for _, r := range s {
		if unicode.IsControl(r) {
			return false
		}
	}
	return true
}

func randomBelow(n int) int {
	v, err := rand.Int(rand.Reader, big.NewInt(int64(n)))
	if err != nil {
		panic(err)
	}
	return int(v.Int64())
}
