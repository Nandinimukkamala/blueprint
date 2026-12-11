package auth

import (
	"testing"
	"time"
)

const secret = "0123456789012345678901234567890123"

func TestPassword(t *testing.T) {
	h, err := HashPassword("correct horse")
	if err != nil {
		t.Fatal(err)
	}
	if !CheckPassword("correct horse", h) || CheckPassword("wrong", h) || CheckPassword("x", "garbage") {
		t.Fatal("password check wrong")
	}
}

func TestToken(t *testing.T) {
	tok, _ := IssueToken(secret, "u1", time.Hour)
	if id, err := ParseToken(secret, tok); err != nil || id != "u1" {
		t.Fatalf("got %q %v", id, err)
	}
	if _, err := ParseToken("another-secret-another-secret-123456", tok); err == nil {
		t.Fatal("wrong secret accepted")
	}
	expired, _ := IssueToken(secret, "u1", -time.Hour)
	if _, err := ParseToken(secret, expired); err == nil {
		t.Fatal("expired accepted")
	}
	if _, err := ParseToken(secret, "nope"); err == nil {
		t.Fatal("garbage accepted")
	}
}
