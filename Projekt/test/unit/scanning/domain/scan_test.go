package domain_test

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"iacscanner/internal/platform/apperr"
	"iacscanner/internal/scanning/domain"
)

var scannedAt = time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)

func expectKind(t *testing.T, err, kind error) {
	t.Helper()
	if !errors.Is(err, kind) {
		t.Errorf("err = %v, want %v", err, kind)
	}
}

func validRequest() domain.ScanRequest {
	return domain.ScanRequest{
		Repository: "acme/infra",
		Files: []domain.SourceFile{
			{Path: "main.tf", Content: `resource "aws_ebs_volume" "data" {}`},
			{Path: "network/sg.tf", Content: ""},
		},
	}
}

// --- request ---

func TestValidScanRequestIsAccepted(t *testing.T) {
	if err := validRequest().Validate(); err != nil {
		t.Errorf("Validate() = %v, want nil", err)
	}
}

func TestInvalidScanRequestIsRejected(t *testing.T) {
	for name, change := range map[string]func(*domain.ScanRequest){
		"no repository":   func(r *domain.ScanRequest) { r.Repository = " " },
		"no files":        func(r *domain.ScanRequest) { r.Files = nil },
		"file no path":    func(r *domain.ScanRequest) { r.Files[0].Path = "" },
		"same path twice": func(r *domain.ScanRequest) { r.Files[1].Path = r.Files[0].Path },
	} {
		t.Run(name, func(t *testing.T) {
			req := validRequest()
			change(&req)
			expectKind(t, req.Validate(), apperr.ErrInvalid)
		})
	}
}

func TestRequestHashIgnoresFileOrder(t *testing.T) {
	a := validRequest()
	b := validRequest()
	b.Files[0], b.Files[1] = b.Files[1], b.Files[0]
	if a.Hash() != b.Hash() {
		t.Error("the same files in another order give another hash")
	}
}

func TestRequestHashChangesWithContent(t *testing.T) {
	base := validRequest().Hash()
	for name, change := range map[string]func(*domain.ScanRequest){
		"repository": func(r *domain.ScanRequest) { r.Repository = "acme/other" },
		"path":       func(r *domain.ScanRequest) { r.Files[0].Path = "other.tf" },
		"content":    func(r *domain.ScanRequest) { r.Files[1].Content = "#" },
		// Moving text between path and content must not give the same hash.
		"boundary": func(r *domain.ScanRequest) {
			r.Files[1] = domain.SourceFile{Path: "network/sg.t", Content: "f"}
		},
	} {
		t.Run(name, func(t *testing.T) {
			req := validRequest()
			change(&req)
			if req.Hash() == base {
				t.Error("hash did not change")
			}
		})
	}
}

// --- scan ---

func TestNewScanRunsEveryRuleOnEveryResource(t *testing.T) {
	resources := []domain.Resource{
		{Type: "aws_ebs_volume", Name: "data", File: "main.tf", Line: 1},
		{
			Type: "aws_s3_bucket", Name: "logs", File: "main.tf", Line: 5,
			Body: domain.Body{Attributes: attrs{"acl": domain.String("public-read")}},
		},
		{Type: "aws_instance", Name: "web", File: "main.tf", Line: 9},
	}

	scan := domain.NewScan("scan-1", "acme/infra", 2, resources, domain.DefaultRules(), scannedAt)

	if scan.ID != "scan-1" || scan.Repository != "acme/infra" || !scan.ScannedAt.Equal(scannedAt) ||
		scan.Files != 2 || scan.Resources != 3 {
		t.Errorf("scan = %+v", scan)
	}
	if len(scan.Violations) != 2 ||
		scan.Violations[0].Resource != "aws_ebs_volume.data" || scan.Violations[1].Resource != "aws_s3_bucket.logs" {
		t.Errorf("violations = %+v, want EBS volume and S3 bucket", scan.Violations)
	}
}

func TestNewScanOrdersViolationsByFileLineAndRule(t *testing.T) {
	volume := func(file string, line int) domain.Resource {
		return domain.Resource{Type: "aws_ebs_volume", Name: file, File: file, Line: line}
	}
	resources := []domain.Resource{volume("b.tf", 1), volume("a.tf", 9), volume("a.tf", 2)}

	scan := domain.NewScan("scan-1", "acme/infra", 2, resources, domain.DefaultRules(), scannedAt)

	var got []string
	for _, v := range scan.Violations {
		got = append(got, fmt.Sprintf("%s:%d", v.File, v.Line))
	}
	if len(got) != 3 || got[0] != "a.tf:2" || got[1] != "a.tf:9" || got[2] != "b.tf:1" {
		t.Errorf("order = %v, want [a.tf:2 a.tf:9 b.tf:1]", got)
	}
}

func TestScanWithoutProblemsHasNoViolations(t *testing.T) {
	resources := []domain.Resource{{
		Type: "aws_ebs_volume", Name: "data", File: "main.tf",
		Body: domain.Body{Attributes: attrs{"encrypted": domain.Bool(true)}},
	}}

	scan := domain.NewScan("scan-1", "acme/infra", 1, resources, domain.DefaultRules(), scannedAt)

	if len(scan.Violations) != 0 {
		t.Errorf("violations = %+v, want none", scan.Violations)
	}
}

// --- idempotency ---

func TestIdempotencyKeyIsRequired(t *testing.T) {
	for _, key := range []string{"", "   "} {
		_, err := domain.NewIdempotencyKey(1, key)
		expectKind(t, err, apperr.ErrInvalid)
	}
}

func TestIdempotencyKeyHasMaximumLength(t *testing.T) {
	long := make([]byte, 256)
	for i := range long {
		long[i] = 'k'
	}
	_, err := domain.NewIdempotencyKey(1, string(long))
	expectKind(t, err, apperr.ErrInvalid)

	key, err := domain.NewIdempotencyKey(1, string(long[:255]))
	if err != nil || key.UserID != 1 || len(key.Key) != 255 {
		t.Errorf("NewIdempotencyKey(255 chars) = %+v, %v; want accepted", key, err)
	}
}

func TestSameRequestWithUsedKeyReplaysFirstScan(t *testing.T) {
	req := validRequest()
	rec := domain.IdempotencyRecord{RequestHash: req.Hash(), ScanID: "scan-1"}

	scanID, err := rec.Replay(req)

	if err != nil || scanID != "scan-1" {
		t.Errorf("Replay() = %q, %v; want scan-1", scanID, err)
	}
}

func TestOtherRequestWithUsedKeyIsConflict(t *testing.T) {
	rec := domain.IdempotencyRecord{RequestHash: validRequest().Hash(), ScanID: "scan-1"}
	other := validRequest()
	other.Files[0].Content = `resource "aws_s3_bucket" "logs" {}`

	_, err := rec.Replay(other)

	expectKind(t, err, apperr.ErrConflict)
}
