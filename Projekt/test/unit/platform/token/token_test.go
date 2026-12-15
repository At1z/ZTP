package token_test

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"iacscanner/internal/platform/apperr"
	"iacscanner/internal/platform/identity"
	"iacscanner/internal/platform/token"
)

var secret = []byte("unit-test-secret-0123456789abcdefgh")

func TestIssuedTokenVerifiesToTheSameIdentity(t *testing.T) {
	issuer := newIssuer(t, time.Minute)
	verifier := newVerifier(t, secret)
	want := identity.Identity{UserID: 42, Permissions: []string{"findings:read", "iam:manage"}}

	raw, err := issuer.Issue(want)
	if err != nil {
		t.Fatalf("Issue() error = %v", err)
	}
	got, err := verifier.Verify(raw)
	if err != nil {
		t.Fatalf("Verify() error = %v", err)
	}

	if got.UserID != want.UserID || !slices.Equal(got.Permissions, want.Permissions) {
		t.Errorf("Verify() = %+v, want %+v", got, want)
	}
}

func TestVerifyRejectsInvalidTokens(t *testing.T) {
	valid, err := newIssuer(t, time.Minute).Issue(identity.Identity{UserID: 1})
	if err != nil {
		t.Fatal(err)
	}

	tests := map[string]string{
		"garbage":          "not-a-jwt",
		"tampered payload": tamper(t, valid),
		"other secret":     mustIssue(t, []byte("another-secret-0123456789abcdefghij"), time.Minute),
		"expired":          sign(t, jwt.SigningMethodHS256, secret, claims("1", time.Now().Add(-time.Minute))),
		"without expiry":   sign(t, jwt.SigningMethodHS256, secret, jwt.MapClaims{"iss": "iacscanner-auth", "sub": "1"}),
		"foreign issuer":   sign(t, jwt.SigningMethodHS256, secret, jwt.MapClaims{"iss": "evil", "sub": "1", "exp": time.Now().Add(time.Minute).Unix()}),
		"alg none":         sign(t, jwt.SigningMethodNone, jwt.UnsafeAllowNoneSignatureType, claims("1", time.Now().Add(time.Minute))),
		"other HMAC alg":   sign(t, jwt.SigningMethodHS512, secret, claims("1", time.Now().Add(time.Minute))),
		"non-numeric sub":  sign(t, jwt.SigningMethodHS256, secret, claims("alice", time.Now().Add(time.Minute))),
		"non-positive sub": sign(t, jwt.SigningMethodHS256, secret, claims("0", time.Now().Add(time.Minute))),
	}
	verifier := newVerifier(t, secret)
	for name, raw := range tests {
		t.Run(name, func(t *testing.T) {
			if _, err := verifier.Verify(raw); !errors.Is(err, apperr.ErrUnauthenticated) {
				t.Errorf("Verify() error = %v, want unauthenticated", err)
			}
		})
	}
}

func TestIssuerAndVerifierRequireStrongSecret(t *testing.T) {
	short := []byte(strings.Repeat("s", token.MinSecretLength-1))

	if _, err := token.NewIssuer(short, time.Minute); err == nil {
		t.Error("NewIssuer() with short secret error = nil, want error")
	}
	if _, err := token.NewVerifier(short); err == nil {
		t.Error("NewVerifier() with short secret error = nil, want error")
	}
}

func TestIssuerRequiresPositiveTTL(t *testing.T) {
	if _, err := token.NewIssuer(secret, 0); err == nil {
		t.Error("NewIssuer() with zero ttl error = nil, want error")
	}
}

func newIssuer(t *testing.T, ttl time.Duration) *token.Issuer {
	t.Helper()
	issuer, err := token.NewIssuer(secret, ttl)
	if err != nil {
		t.Fatal(err)
	}
	return issuer
}

func newVerifier(t *testing.T, key []byte) *token.Verifier {
	t.Helper()
	verifier, err := token.NewVerifier(key)
	if err != nil {
		t.Fatal(err)
	}
	return verifier
}

func mustIssue(t *testing.T, key []byte, ttl time.Duration) string {
	t.Helper()
	issuer, err := token.NewIssuer(key, ttl)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := issuer.Issue(identity.Identity{UserID: 1})
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func claims(sub string, exp time.Time) jwt.MapClaims {
	return jwt.MapClaims{"iss": "iacscanner-auth", "sub": sub, "exp": exp.Unix()}
}

func sign(t *testing.T, method jwt.SigningMethod, key any, c jwt.MapClaims) string {
	t.Helper()
	raw, err := jwt.NewWithClaims(method, c).SignedString(key)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

// tamper swaps the payload for one granting iam:manage while keeping the original signature.
func tamper(t *testing.T, raw string) string {
	t.Helper()
	parts := strings.Split(raw, ".")
	forged := strings.Split(sign(t, jwt.SigningMethodHS256, []byte("x"), jwt.MapClaims{
		"iss": "iacscanner-auth", "sub": "1", "exp": time.Now().Add(time.Hour).Unix(), "perms": []string{"iam:manage"},
	}), ".")
	return parts[0] + "." + forged[1] + "." + parts[2]
}
