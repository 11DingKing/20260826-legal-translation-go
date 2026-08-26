package security

import (
	"strings"
	"testing"
)

func TestPasswordHashAndVerify(t *testing.T) {
	password := "a-long-legal-password"
	encoded, err := HashPassword(password)
	if err != nil {
		t.Fatalf("HashPassword() error: %v", err)
	}
	if !strings.HasPrefix(encoded, "pbkdf2-sha256$") {
		t.Fatalf("unexpected hash format: %q", encoded)
	}
	if strings.Contains(encoded, password) {
		t.Fatal("encoded password contains plaintext")
	}
	if !VerifyPassword(encoded, password) {
		t.Fatal("VerifyPassword() rejected matching password")
	}
	if VerifyPassword(encoded, password+"-wrong") {
		t.Fatal("VerifyPassword() accepted mismatching password")
	}
	second, err := HashPassword(password)
	if err != nil {
		t.Fatalf("second HashPassword() error: %v", err)
	}
	if second == encoded {
		t.Fatal("two password hashes reused the same salt")
	}
	if !VerifyPassword(second, password) {
		t.Fatal("second independently salted hash did not verify")
	}
}

func TestPasswordHashRejectsShortInput(t *testing.T) {
	t.Parallel()
	for _, password := range []string{"", "short", "12345678901"} {
		if _, err := HashPassword(password); err == nil {
			t.Errorf("HashPassword(%q) unexpectedly succeeded", password)
		}
	}
}

func TestVerifyPasswordRejectsMalformedEncodings(t *testing.T) {
	t.Parallel()
	malformed := []string{
		"",
		"plain-text",
		"pbkdf2-sha256$120000$only-salt",
		"pbkdf2-sha1$120000$c2FsdA$a2V5",
		"pbkdf2-sha256$not-a-number$c2FsdA$a2V5",
		"pbkdf2-sha256$1$c2FsdA$a2V5",
		"pbkdf2-sha256$999999999$c2FsdA$a2V5",
		"pbkdf2-sha256$120000$%%%$a2V5",
		"pbkdf2-sha256$120000$c2FsdA$%%%",
		"pbkdf2-sha256$120000$c2FsdA$a2V5",
	}
	for _, encoded := range malformed {
		if VerifyPassword(encoded, "a-long-legal-password") {
			t.Errorf("VerifyPassword() accepted malformed encoding %q", encoded)
		}
	}
}

func TestPBKDF2KnownVector(t *testing.T) {
	t.Parallel()
	// PBKDF2-HMAC-SHA256 vector generated from the public algorithm definition.
	got := pbkdf2SHA256([]byte("password"), []byte("salt"), 1, 32)
	want := []byte{
		0x12, 0x0f, 0xb6, 0xcf, 0xfc, 0xf8, 0xb3, 0x2c,
		0x43, 0xe7, 0x22, 0x52, 0x56, 0xc4, 0xf8, 0x37,
		0xa8, 0x65, 0x48, 0xc9, 0x2c, 0xcc, 0x35, 0x48,
		0x08, 0x05, 0x98, 0x7c, 0xb7, 0x0b, 0xe1, 0x7b,
	}
	if string(got) != string(want) {
		t.Fatalf("PBKDF2 vector mismatch\n got: %x\nwant: %x", got, want)
	}
}
