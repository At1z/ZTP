// Package app holds the scanning use cases and the ports they depend on.
package app

import "iacscanner/internal/scanning/domain"

// Parser reads the resources of one IaC format. A new format, e.g. Kubernetes YAML,
// is a new Parser; rules and use cases stay unchanged.
type Parser interface {
	// Supports reports whether the parser reads the file with this path.
	Supports(path string) bool
	// Parse reads the resources of one file. Malformed content is an apperr.Invalid error.
	Parse(path string, content []byte) ([]domain.Resource, error)
}
