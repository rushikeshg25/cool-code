package security

import (
	"strings"
	"testing"
)

func TestRedact(t *testing.T) {
	t.Setenv("COOLCODE_TEST_API_KEY", "environment-secret-value")
	input := strings.Join([]string{
		"key=environment-secret-value",
		"apiKey: hardcoded-secret-value",
		"token=sk-abcdefghijklmnopqrstuvwxyz",
		"github=ghp_abcdefghijklmnopqrstuvwxyz123456",
		"aws=AKIAIOSFODNN7EXAMPLE",
		"-----BEGIN PRIVATE KEY-----\nsecret\n-----END PRIVATE KEY-----",
	}, "\n")
	got := Redact(input)
	for _, secret := range []string{"environment-secret-value", "hardcoded-secret-value", "sk-abc", "ghp_abc", "AKIAIOSFODNN7EXAMPLE", "BEGIN PRIVATE KEY"} {
		if strings.Contains(got, secret) {
			t.Fatalf("secret %q was not redacted: %s", secret, got)
		}
	}
	if !strings.Contains(got, Replacement) {
		t.Fatalf("redaction marker missing: %s", got)
	}
}

func TestRedactWithoutAssignment(t *testing.T) {
	t.Setenv("MY_SECRET", "fresh-value-only")
	for _, s := range []string{"fresh-value-only", "ghr_abcdefghijklmnopqrstuvwxyz", "ASIAABCDEFGHIJKLMNOP", "sk-1234567890123456", "-----BEGIN EC PRIVATE KEY-----\ndata\n-----END EC PRIVATE KEY-----"} {
		if got := Redact("prefix " + s); got != "prefix "+Replacement {
			t.Fatal("missed credential without assignment")
		}
	}
	t.Setenv("MY_SECRET", "new-value-only")
	if Redact("new-value-only") != Replacement {
		t.Fatal("missed changed environment")
	}
}
