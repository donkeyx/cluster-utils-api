package main

import (
	"encoding/base64"
	"testing"
)

func TestGenerateRandomTokenCrypto(t *testing.T) {
	seen := map[string]bool{}
	for i := 0; i < 50; i++ {
		tok := generateRandomToken(32)
		b, err := base64.RawURLEncoding.DecodeString(tok)
		if err != nil {
			t.Fatalf("token %q is not base64url: %v", tok, err)
		}
		if len(b) != 32 {
			t.Fatalf("want 32 random bytes, got %d", len(b))
		}
		if seen[tok] {
			t.Fatalf("duplicate token generated: %q", tok)
		}
		seen[tok] = true
	}
}
