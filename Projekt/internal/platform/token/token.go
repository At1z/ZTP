// Package token issues and verifies JWT access tokens signed with HS256.
package token

import (
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"iacscanner/internal/platform/apperr"
	"iacscanner/internal/platform/identity"
)

const issuerName = "iacscanner-auth"

// MinSecretLength is the shortest accepted HS256 secret, in bytes.
const MinSecretLength = 32

type claims struct {
	Permissions []string `json:"perms"`
	jwt.RegisteredClaims
}

// Issuer signs access tokens.
type Issuer struct {
	secret []byte
	ttl    time.Duration
}

// NewIssuer creates an issuer of tokens valid for ttl.
func NewIssuer(secret []byte, ttl time.Duration) (*Issuer, error) {
	if err := checkSecret(secret); err != nil {
		return nil, err
	}
	if ttl <= 0 {
		return nil, errors.New("token ttl must be positive")
	}
	return &Issuer{secret: secret, ttl: ttl}, nil
}

// TTL is how long an issued token stays valid.
func (i *Issuer) TTL() time.Duration { return i.ttl }

// Issue returns a signed token carrying the caller's id and permissions.
func (i *Issuer) Issue(id identity.Identity) (string, error) {
	now := time.Now()
	c := claims{
		Permissions: id.Permissions,
		RegisteredClaims: jwt.RegisteredClaims{
			Issuer:    issuerName,
			Subject:   strconv.FormatInt(id.UserID, 10),
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(now.Add(i.ttl)),
		},
	}
	return jwt.NewWithClaims(jwt.SigningMethodHS256, c).SignedString(i.secret)
}

// Verifier checks token signature, algorithm, issuer and expiry.
type Verifier struct {
	secret []byte
	parser *jwt.Parser
}

// NewVerifier creates a verifier for tokens signed with secret.
func NewVerifier(secret []byte) (*Verifier, error) {
	if err := checkSecret(secret); err != nil {
		return nil, err
	}
	return &Verifier{
		secret: secret,
		parser: jwt.NewParser(
			jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}),
			jwt.WithIssuer(issuerName),
			jwt.WithExpirationRequired(),
		),
	}, nil
}

// Verify returns the identity carried by a valid token.
func (v *Verifier) Verify(raw string) (identity.Identity, error) {
	var c claims
	if _, err := v.parser.ParseWithClaims(raw, &c, func(*jwt.Token) (any, error) { return v.secret, nil }); err != nil {
		return identity.Identity{}, apperr.Unauthenticated("invalid or expired token")
	}
	userID, err := strconv.ParseInt(c.Subject, 10, 64)
	if err != nil || userID <= 0 {
		return identity.Identity{}, apperr.Unauthenticated("invalid token subject")
	}
	return identity.Identity{UserID: userID, Permissions: c.Permissions}, nil
}

func checkSecret(secret []byte) error {
	if len(secret) < MinSecretLength {
		return fmt.Errorf("jwt secret must be at least %d bytes", MinSecretLength)
	}
	return nil
}
