# One resource for every scanning rule; each breaks exactly the rule in its comment.

# --- storage ---

resource "aws_s3_bucket" "public" {
  bucket = "acme-public"
  acl    = "public-read" # S3_PUBLIC_ACL (CRITICAL)
}

resource "aws_s3_bucket_public_access_block" "public" {
  bucket              = "acme-public"
  block_public_acls   = true
  block_public_policy = false # S3_PUBLIC_ACCESS_BLOCK_DISABLED (HIGH), also the two missing ones
}

resource "aws_s3_bucket_versioning" "public" {
  bucket = "acme-public"
  versioning_configuration {
    status = "Suspended" # S3_VERSIONING_DISABLED (LOW)
  }
}

# --- network ---

resource "aws_security_group" "ssh" {
  name = "ssh"
  ingress {
    from_port   = 22
    to_port     = 22
    protocol    = "tcp"
    cidr_blocks = ["0.0.0.0/0"] # SG_OPEN_TO_WORLD (HIGH)
  }
}

resource "aws_subnet" "public" {
  vpc_id                  = "vpc-123"
  cidr_block              = "10.0.1.0/24"
  map_public_ip_on_launch = true # SUBNET_PUBLIC_IP_ON_LAUNCH (MEDIUM)
}

resource "aws_lb_listener" "http" {
  load_balancer_arn = "arn:aws:elasticloadbalancing:eu-central-1:123456789012:loadbalancer/app/web/1"
  port              = 80
  protocol          = "HTTP" # LB_PLAIN_HTTP (MEDIUM)
  default_action {
    type             = "forward"
    target_group_arn = "arn:aws:elasticloadbalancing:eu-central-1:123456789012:targetgroup/web/1"
  }
}

resource "aws_lb_listener" "https" {
  load_balancer_arn = "arn:aws:elasticloadbalancing:eu-central-1:123456789012:loadbalancer/app/web/1"
  port              = 443
  protocol          = "HTTPS"
  ssl_policy        = "ELBSecurityPolicy-2016-08" # LB_OUTDATED_TLS (MEDIUM)
  certificate_arn   = "arn:aws:acm:eu-central-1:123456789012:certificate/1"
  default_action {
    type             = "forward"
    target_group_arn = "arn:aws:elasticloadbalancing:eu-central-1:123456789012:targetgroup/web/1"
  }
}

resource "aws_cloudfront_distribution" "site" {
  enabled = true
  default_cache_behavior {
    target_origin_id       = "site"
    viewer_protocol_policy = "allow-all" # CLOUDFRONT_ALLOWS_HTTP (MEDIUM)
    allowed_methods        = ["GET", "HEAD"]
    cached_methods         = ["GET", "HEAD"]
  }
}

# --- databases ---

resource "aws_db_instance" "public" {
  engine              = "postgres"
  instance_class      = "db.t3.micro"
  publicly_accessible = true # RDS_PUBLICLY_ACCESSIBLE (HIGH)
  storage_encrypted   = true
  password            = var.db_password
}

resource "aws_db_instance" "hardcoded" {
  engine            = "postgres"
  instance_class    = "db.t3.micro"
  storage_encrypted = true
  password          = "hunter2-change-me" # RDS_HARDCODED_PASSWORD (HIGH)
}

resource "aws_rds_cluster" "plain" {
  engine          = "aurora-postgresql"
  master_password = var.db_password
  # RDS_UNENCRYPTED (MEDIUM): storage_encrypted is missing
}

resource "aws_db_instance" "no_backup" {
  engine                  = "postgres"
  instance_class          = "db.t3.micro"
  storage_encrypted       = true
  password                = var.db_password
  backup_retention_period = 0 # RDS_NO_BACKUP (MEDIUM)
}

# --- compute ---

resource "aws_ebs_volume" "data" {
  availability_zone = "eu-central-1a"
  size              = 20 # EBS_UNENCRYPTED (MEDIUM): encrypted is missing
}

resource "aws_launch_template" "web" {
  name = "web"
  metadata_options {
    http_tokens = "optional" # EC2_IMDSV1 (MEDIUM)
  }
}

resource "aws_instance" "bastion" {
  ami                         = "ami-123"
  instance_type               = "t3.micro"
  associate_public_ip_address = true # EC2_PUBLIC_IP (LOW)
  metadata_options {
    http_tokens = "required"
  }
}

resource "aws_eks_cluster" "main" {
  name     = "main"
  role_arn = "arn:aws:iam::123456789012:role/eks"
  vpc_config {
    subnet_ids = ["subnet-1", "subnet-2"] # EKS_PUBLIC_ENDPOINT (HIGH): public and open to 0.0.0.0/0 by default
  }
}

# --- access ---

resource "aws_iam_policy" "admin" {
  name   = "admin"
  policy = <<-EOT
    {
      "Version": "2012-10-17",
      "Statement": [{ "Effect": "Allow", "Action": "*", "Resource": "*" }]
    }
  EOT
  # IAM_ADMIN_POLICY (CRITICAL)
}

resource "aws_lambda_function_url" "api" {
  function_name      = "api"
  authorization_type = "NONE" # LAMBDA_URL_NO_AUTH (HIGH)
}

# --- audit ---

resource "aws_kms_key" "data" {
  description = "data" # KMS_KEY_ROTATION_DISABLED (MEDIUM): enable_key_rotation is missing
}

resource "aws_cloudtrail" "main" {
  name           = "main"
  s3_bucket_name = "acme-trail"
  # CLOUDTRAIL_LOG_VALIDATION_DISABLED (MEDIUM): enable_log_file_validation is missing
}
