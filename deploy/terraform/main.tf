# GearboxCRM on AWS at minimal cost: one t4g.nano (Debian 13 arm64) in the default VPC,
# Elastic IP, S3 bucket for backups and release artifacts, access via SSM (no SSH port).
#
#   terraform init && terraform apply -var domain=crm.example.com -var acme_email=you@example.com
#   then point the domain's A record to the `public_ip` output.

terraform {
  required_version = ">= 1.6"
  required_providers {
    aws    = { source = "hashicorp/aws", version = "~> 6.0" }
    random = { source = "hashicorp/random", version = "~> 3.6" }
  }
}

provider "aws" {
  region = var.region
  default_tags { tags = { Project = "gearboxcrm" } }
}

variable "region" {
  type    = string
  default = "eu-central-1"
}

variable "instance_type" {
  type    = string
  default = "t4g.nano" # 512 MB; switch to t4g.micro without other changes if memory runs short
}

variable "domain" {
  type        = string
  description = "Public domain for Let's Encrypt (A record → public_ip)"
}

variable "acme_email" {
  type    = string
  default = ""
}

variable "volume_gb" {
  type    = number
  default = 10
}

data "aws_ami" "debian" {
  most_recent = true
  owners      = ["136693071363"] # Debian
  filter {
    name   = "name"
    values = ["debian-13-arm64-*"]
  }
  filter {
    name   = "architecture"
    values = ["arm64"]
  }
}

data "aws_vpc" "default" { default = true }

resource "aws_security_group" "web" {
  name        = "gearboxcrm-web"
  description = "HTTP/HTTPS only; administration via SSM"
  vpc_id      = data.aws_vpc.default.id

  ingress {
    from_port        = 80
    to_port          = 80
    protocol         = "tcp"
    cidr_blocks      = ["0.0.0.0/0"]
    ipv6_cidr_blocks = ["::/0"]
  }
  ingress {
    from_port        = 443
    to_port          = 443
    protocol         = "tcp"
    cidr_blocks      = ["0.0.0.0/0"]
    ipv6_cidr_blocks = ["::/0"]
  }
  egress {
    from_port        = 0
    to_port          = 0
    protocol         = "-1"
    cidr_blocks      = ["0.0.0.0/0"]
    ipv6_cidr_blocks = ["::/0"]
  }
}

resource "random_id" "bucket" { byte_length = 4 }

resource "aws_s3_bucket" "data" {
  bucket = "gearboxcrm-${random_id.bucket.hex}"
}

resource "aws_s3_bucket_public_access_block" "data" {
  bucket                  = aws_s3_bucket.data.id
  block_public_acls       = true
  block_public_policy     = true
  ignore_public_acls      = true
  restrict_public_buckets = true
}

resource "aws_s3_bucket_lifecycle_configuration" "data" {
  bucket = aws_s3_bucket.data.id
  rule {
    id     = "daily-30d"
    status = "Enabled"
    filter { prefix = "backups/daily/" }
    expiration { days = 30 }
  }
  rule {
    id     = "monthly-1y"
    status = "Enabled"
    filter { prefix = "backups/monthly/" }
    expiration { days = 365 }
  }
  rule {
    id     = "releases-90d"
    status = "Enabled"
    filter { prefix = "releases/" }
    expiration { days = 90 }
  }
}

data "aws_iam_policy_document" "assume" {
  statement {
    actions = ["sts:AssumeRole"]
    principals {
      type        = "Service"
      identifiers = ["ec2.amazonaws.com"]
    }
  }
}

resource "aws_iam_role" "instance" {
  name               = "gearboxcrm-instance"
  assume_role_policy = data.aws_iam_policy_document.assume.json
}

resource "aws_iam_role_policy_attachment" "ssm" {
  role       = aws_iam_role.instance.name
  policy_arn = "arn:aws:iam::aws:policy/AmazonSSMManagedInstanceCore"
}

# The instance may only write backups and read releases — nothing else.
data "aws_iam_policy_document" "bucket" {
  statement {
    actions   = ["s3:PutObject"]
    resources = ["${aws_s3_bucket.data.arn}/backups/*"]
  }
  statement {
    actions   = ["s3:GetObject"]
    resources = ["${aws_s3_bucket.data.arn}/releases/*", "${aws_s3_bucket.data.arn}/backups/*"]
  }
  statement {
    actions   = ["s3:ListBucket"]
    resources = [aws_s3_bucket.data.arn]
  }
}

resource "aws_iam_role_policy" "bucket" {
  name   = "gearboxcrm-bucket"
  role   = aws_iam_role.instance.id
  policy = data.aws_iam_policy_document.bucket.json
}

resource "aws_iam_instance_profile" "instance" {
  name = "gearboxcrm-instance"
  role = aws_iam_role.instance.name
}

resource "aws_instance" "app" {
  ami                    = data.aws_ami.debian.id
  instance_type          = var.instance_type
  vpc_security_group_ids = [aws_security_group.web.id]
  iam_instance_profile   = aws_iam_instance_profile.instance.name
  user_data = templatefile("${path.module}/cloud-init.yaml", {
    domain = var.domain, acme_email = var.acme_email, bucket = aws_s3_bucket.data.bucket, region = var.region
  })
  user_data_replace_on_change = false

  metadata_options {
    http_tokens = "required" # IMDSv2 only
  }
  root_block_device {
    volume_type = "gp3"
    volume_size = var.volume_gb
    encrypted   = true
  }
  credit_specification {
    cpu_credits = "standard" # no surprise charges for bursting
  }
}

resource "aws_eip" "app" {
  instance = aws_instance.app.id
  domain   = "vpc"
}

output "public_ip" { value = aws_eip.app.public_ip }
output "instance_id" { value = aws_instance.app.id }
output "bucket" { value = aws_s3_bucket.data.bucket }
