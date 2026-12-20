package domain

import (
	"strings"

	"iacscanner/internal/platform/apperr"
)

const maxIdempotencyKeyLength = 255

// IdempotencyKey names one scan request of a caller, so that a retried request
// does not start a second scan. Keys of different callers never clash.
type IdempotencyKey struct {
	UserID int64
	Key    string
}

// NewIdempotencyKey checks the key sent by a caller.
func NewIdempotencyKey(userID int64, key string) (IdempotencyKey, error) {
	key = strings.TrimSpace(key)
	if key == "" {
		return IdempotencyKey{}, apperr.Invalid("Idempotency-Key header is required")
	}
	if len(key) > maxIdempotencyKeyLength {
		return IdempotencyKey{}, apperr.Invalid("Idempotency-Key must be at most 255 characters")
	}
	return IdempotencyKey{UserID: userID, Key: key}, nil
}

// IdempotencyRecord is what a used key remembers: the request content and the scan it started.
type IdempotencyRecord struct {
	RequestHash string
	ScanID      string
}

// Replay returns the scan the key already started when req is the same request again.
// The same key with a different content is a conflict: the caller reused a key by mistake.
func (rec IdempotencyRecord) Replay(req ScanRequest) (string, error) {
	if rec.RequestHash != req.Hash() {
		return "", apperr.Conflict("Idempotency-Key was already used for a different scan request")
	}
	return rec.ScanID, nil
}
