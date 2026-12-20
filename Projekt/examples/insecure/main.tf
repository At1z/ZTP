# Every resource breaks one scanning rule.
resource "aws_s3_bucket" "logs" {
  bucket = "acme-logs"
  acl    = "public-read" # S3_PUBLIC_ACL (CRITICAL)
}

resource "aws_security_group" "web" {
  name = "web"

  ingress {
    from_port   = 22
    to_port     = 22
    protocol    = "tcp"
    cidr_blocks = ["0.0.0.0/0"] # SG_OPEN_TO_WORLD (HIGH)
  }
}

resource "aws_ebs_volume" "data" {
  availability_zone = "eu-central-1a"
  size              = 20 # EBS_UNENCRYPTED (MEDIUM): reported, does not block the gate
}
