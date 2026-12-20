package scanning_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"iacscanner/internal/platform/identity"
	"iacscanner/test/integration/apitest"
	"iacscanner/test/integration/scanningserver"
)

// Callers with the permissions of the built-in roles.
var (
	ciBot   = identity.Identity{UserID: 30, Permissions: []string{"scans:create", "scans:read", "gates:read"}}
	analyst = identity.Identity{UserID: 10, Permissions: []string{"scans:create", "scans:read", "findings:read"}}
	reader  = identity.Identity{UserID: 40, Permissions: []string{"findings:read"}}
)

const repo = "acme/infra"

// Terraform with one violation of S3_PUBLIC_ACL, SG_OPEN_TO_WORLD and RDS_PUBLICLY_ACCESSIBLE each,
// and a value the scanner cannot compute.
const insecureTerraform = `
resource "aws_s3_bucket" "logs" {
  acl = "public-read"
}

resource "aws_security_group" "web" {
  ingress {
    cidr_blocks = ["0.0.0.0/0"]
  }
}

resource "aws_db_instance" "main" {
  publicly_accessible = true
  storage_encrypted   = true
}

resource "aws_ebs_volume" "data" {
  encrypted = var.encrypt_volumes # unknown: not reported
}
`

const secureTerraform = `
resource "aws_ebs_volume" "data" {
  encrypted = true
}
`

type file struct {
	Path    string `json:"path"`
	Content string `json:"content"`
}

type scanRequest struct {
	Repository string `json:"repository"`
	Files      []file `json:"files"`
}

func request(files ...file) scanRequest { return scanRequest{Repository: repo, Files: files} }

type violation struct {
	RuleID   string `json:"rule_id"`
	Severity string `json:"severity"`
	File     string `json:"file"`
	Line     int    `json:"line"`
	Resource string `json:"resource"`
	Message  string `json:"message"`
}

type scan struct {
	ID         string      `json:"id"`
	Repository string      `json:"repository"`
	Files      int         `json:"files"`
	Resources  int         `json:"resources"`
	Violations []violation `json:"violations"`
}

type (
	rawBody  = apitest.RawBody
	response = apitest.Response
)

func scanOf(t *testing.T, r response) scan {
	t.Helper()
	var s scan
	r.Decode(t, &s)
	return s
}

type api struct {
	*scanningserver.Server
}

// newAPI starts scanning with events going to findingsURL.
func newAPI(t *testing.T, findingsURL string) *api {
	t.Helper()
	return &api{scanningserver.Start(t, findingsURL)}
}

var keySeq atomic.Int64

// newKey returns an Idempotency-Key not used before.
func newKey() string { return fmt.Sprintf("key-%d", keySeq.Add(1)) }

// startScan sends POST /scans with the key; caller nil sends no identity.
func (a *api) startScan(t *testing.T, caller *identity.Identity, key string, body any) response {
	t.Helper()
	header := http.Header{}
	if key != "" {
		header.Set("Idempotency-Key", key)
	}
	return a.call(t, http.MethodPost, "/scans", body, caller, header)
}

func (a *api) call(t *testing.T, method, path string, body any, caller *identity.Identity, header http.Header) response {
	t.Helper()
	return apitest.Call(t, a.URL, method, path, body, caller, header)
}

// count returns the number of rows in a table of the scanning schema.
func (a *api) count(t *testing.T, table string) int {
	t.Helper()
	var n int
	if err := a.Pool.QueryRow(context.Background(), "SELECT count(*) FROM scanning."+table).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// outboxRow is the delivery state of one outbox event.
type outboxRow struct {
	attempts  int
	delivered bool
	rejected  bool
}

func (a *api) outbox(t *testing.T) []outboxRow {
	t.Helper()
	rows, err := a.Pool.Query(context.Background(), `
		SELECT attempts, delivered_at IS NOT NULL, rejected_at IS NOT NULL FROM scanning.outbox ORDER BY created_at`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var got []outboxRow
	for rows.Next() {
		var r outboxRow
		if err := rows.Scan(&r.attempts, &r.delivered, &r.rejected); err != nil {
			t.Fatal(err)
		}
		got = append(got, r)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return got
}

// unreachable is a findings URL nobody listens on.
func unreachable(t *testing.T) string {
	t.Helper()
	srv := httptest.NewServer(http.NotFoundHandler())
	srv.Close()
	return srv.URL
}
