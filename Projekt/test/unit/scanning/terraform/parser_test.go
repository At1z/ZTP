package terraform_test

import (
	"errors"
	"strings"
	"testing"

	"iacscanner/internal/platform/apperr"
	"iacscanner/internal/scanning/domain"
	"iacscanner/internal/scanning/terraform"
)

func parse(t *testing.T, src string) []domain.Resource {
	t.Helper()
	resources, err := terraform.Parser{}.Parse("main.tf", []byte(src))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	return resources
}

func parseOne(t *testing.T, src string) domain.Resource {
	t.Helper()
	resources := parse(t, src)
	if len(resources) != 1 {
		t.Fatalf("got %d resources, want 1", len(resources))
	}
	return resources[0]
}

func attribute(t *testing.T, b domain.Body, name string) domain.Value {
	t.Helper()
	v, ok := b.Attribute(name)
	if !ok {
		t.Fatalf("attribute %q is not set", name)
	}
	return v
}

func TestParserSupportsOnlyTerraformFiles(t *testing.T) {
	p := terraform.Parser{}
	for _, path := range []string{"main.tf", "modules/s3/bucket.tf"} {
		if !p.Supports(path) {
			t.Errorf("Supports(%q) = false, want true", path)
		}
	}
	for _, path := range []string{"main.tf.json", "values.yaml", "README.md", "tf"} {
		if p.Supports(path) {
			t.Errorf("Supports(%q) = true, want false", path)
		}
	}
}

func TestParseReadsResourceTypeNameFileAndLine(t *testing.T) {
	r := parseOne(t, `
resource "aws_s3_bucket" "logs" {
}
`)
	if r.Type != "aws_s3_bucket" || r.Name != "logs" || r.File != "main.tf" || r.Line != 2 {
		t.Errorf("got %s %s in %s:%d, want aws_s3_bucket logs in main.tf:2", r.Type, r.Name, r.File, r.Line)
	}
	if got := r.Address(); got != "aws_s3_bucket.logs" {
		t.Errorf("Address() = %q, want aws_s3_bucket.logs", got)
	}
}

func TestParseReadsLiteralAttributes(t *testing.T) {
	r := parseOne(t, `
resource "aws_db_instance" "main" {
  engine              = "postgres"
  publicly_accessible = true
  allocated_storage   = 20
  cidr_blocks         = ["0.0.0.0/0", "10.0.0.0/8"]
  tags                = { team = "platform" }
}
`)
	if s, ok := attribute(t, r.Body, "engine").AsString(); !ok || s != "postgres" {
		t.Errorf("engine = %q, %v; want postgres", s, ok)
	}
	if b, ok := attribute(t, r.Body, "publicly_accessible").AsBool(); !ok || !b {
		t.Errorf("publicly_accessible = %v, %v; want true", b, ok)
	}
	if n, ok := attribute(t, r.Body, "allocated_storage").AsNumber(); !ok || n != 20 {
		t.Errorf("allocated_storage = %v, %v; want 20", n, ok)
	}
	list, ok := attribute(t, r.Body, "cidr_blocks").AsList()
	if !ok || len(list) != 2 {
		t.Fatalf("cidr_blocks = %v, %v; want 2 items", list, ok)
	}
	if s, _ := list[0].AsString(); s != "0.0.0.0/0" {
		t.Errorf("cidr_blocks[0] = %q, want 0.0.0.0/0", s)
	}
	tags, ok := attribute(t, r.Body, "tags").AsObject()
	if !ok {
		t.Fatal("tags is not an object")
	}
	if s, _ := tags["team"].AsString(); s != "platform" {
		t.Errorf("tags.team = %q, want platform", s)
	}
}

func TestParseReadsNestedBlocksInFileOrder(t *testing.T) {
	r := parseOne(t, `
resource "aws_security_group" "web" {
  ingress {
    from_port   = 443
    cidr_blocks = ["0.0.0.0/0"]
  }
  egress {
    from_port = 0
  }
  ingress {
    from_port = 22
  }
}
`)
	if len(r.Blocks) != 3 {
		t.Fatalf("got %d blocks, want 3", len(r.Blocks))
	}
	ingress := r.NestedBlocks("ingress")
	if len(ingress) != 2 {
		t.Fatalf("got %d ingress blocks, want 2", len(ingress))
	}
	if ingress[0].Line != 3 {
		t.Errorf("first ingress line = %d, want 3", ingress[0].Line)
	}
	if n, _ := attribute(t, ingress[1].Body, "from_port").AsNumber(); n != 22 {
		t.Errorf("second ingress from_port = %v, want 22", n)
	}
	if got := r.NestedBlocks("timeouts"); len(got) != 0 {
		t.Errorf("NestedBlocks(timeouts) = %v, want none", got)
	}
}

func TestParseReadsEveryResourceAndSkipsOtherBlocks(t *testing.T) {
	resources := parse(t, `
provider "aws" {
  region = "eu-central-1"
}

variable "acl" {}

resource "aws_s3_bucket" "logs" {}

module "network" {
  source = "./network"
}

resource "aws_ebs_volume" "data" {}

output "bucket" {
  value = aws_s3_bucket.logs.id
}
`)
	var got []string
	for _, r := range resources {
		got = append(got, r.Address())
	}
	if strings.Join(got, ",") != "aws_s3_bucket.logs,aws_ebs_volume.data" {
		t.Errorf("got %v, want [aws_s3_bucket.logs aws_ebs_volume.data]", got)
	}
}

func TestParseMarksComputedValuesAsUnknown(t *testing.T) {
	r := parseOne(t, `
resource "aws_s3_bucket" "logs" {
  acl       = var.acl
  bucket    = "${var.prefix}-logs"
  policy    = jsonencode({ Version = "2012-10-17" })
  kms_key   = aws_kms_key.main.arn
}
`)
	for _, name := range []string{"acl", "bucket", "policy", "kms_key"} {
		if attribute(t, r.Body, name).IsKnown() {
			t.Errorf("%s is known, want Unknown", name)
		}
	}
}

func TestParseKeepsKnownItemsOfListWithReference(t *testing.T) {
	r := parseOne(t, `
resource "aws_security_group" "web" {
  cidr_blocks = ["0.0.0.0/0", var.office_cidr]
}
`)
	list, ok := attribute(t, r.Body, "cidr_blocks").AsList()
	if !ok || len(list) != 2 {
		t.Fatalf("cidr_blocks = %v, %v; want a known list of 2", list, ok)
	}
	if s, ok := list[0].AsString(); !ok || s != "0.0.0.0/0" {
		t.Errorf("cidr_blocks[0] = %q, %v; want 0.0.0.0/0", s, ok)
	}
	if list[1].IsKnown() {
		t.Error("cidr_blocks[1] is known, want Unknown")
	}
}

func TestParseTreatsNullAsNotSet(t *testing.T) {
	r := parseOne(t, `
resource "aws_ebs_volume" "data" {
  encrypted = null
}
`)
	if _, ok := r.Attribute("encrypted"); ok {
		t.Error("encrypted = null is set, want not set")
	}
}

func TestParseRejectsSyntaxError(t *testing.T) {
	_, err := terraform.Parser{}.Parse("broken.tf", []byte(`resource "aws_s3_bucket" "logs" {`))
	if !errors.Is(err, apperr.ErrInvalid) {
		t.Fatalf("err = %v, want ErrInvalid", err)
	}
	if !strings.Contains(err.Error(), "broken.tf") {
		t.Errorf("err = %q, want it to name the file", err)
	}
}

func TestParseRejectsResourceWithoutTypeAndName(t *testing.T) {
	_, err := terraform.Parser{}.Parse("main.tf", []byte(`resource "aws_s3_bucket" {}`))
	if !errors.Is(err, apperr.ErrInvalid) {
		t.Fatalf("err = %v, want ErrInvalid", err)
	}
	if !strings.Contains(err.Error(), "main.tf:1") {
		t.Errorf("err = %q, want it to name main.tf:1", err)
	}
}

func TestParseEmptyFileHasNoResources(t *testing.T) {
	if got := parse(t, ""); len(got) != 0 {
		t.Errorf("got %d resources, want none", len(got))
	}
}
