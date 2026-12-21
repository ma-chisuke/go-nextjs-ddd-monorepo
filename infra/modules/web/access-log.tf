# The access log of the load balancer (TPL-0035): a line for every request
# that reaches the public entry of the system, in a bucket of this module,
# kept for access_log_retention_days.
#
# CloudWatch Logs delivers the log to the bucket, as the vended log
# ALB_ACCESS_LOGS (Elastic Load Balancing, "Access logs for your Application
# Load Balancer" and CloudWatch Logs, "Logs sent to Amazon S3", both read on
# 2026-12-21). The attribute access_logs of the load balancer, the older way,
# writes only to a bucket encrypted with keys that Amazon S3 manages, and
# Trivy requires a customer managed key for a bucket (AWS-0132). CloudWatch
# Logs writes to a bucket encrypted with a key of the account, so the bucket
# needs no exception, and the key keeps the log from a role that may read
# every bucket but decrypt nothing, such as the role that plans the pull
# requests (ReadOnlyAccess, the module github-oidc).
#
# The delivery leaves no field out, so the URL of each request is in the log
# with its query, also the code of a sign-in that /auth/callback receives.
# The documentation of AWS does not say whether a field can be left out.
# The code alone signs nobody in: the server exchanges it at once, once, and
# with the verifier of PKCE, which never leaves the server (TPL-0030). The
# log also holds the address of every client, so its retention is short
# (docs/guides/observe.md).

locals {
  account   = data.aws_caller_identity.current.account_id
  partition = data.aws_partition.current.partition

  # A bucket name is unique in the world, so it holds the account.
  access_log_bucket = "${local.name}-access-logs-${local.account}"

  # The delivery sources of CloudWatch Logs of this account and Region, as
  # the documentation of CloudWatch Logs names them in the policies.
  delivery_sources = "arn:${local.partition}:logs:${data.aws_region.current.region}:${local.account}:delivery-source:*"
}

data "aws_caller_identity" "current" {}

data "aws_partition" "current" {}

resource "aws_kms_key" "access_log" {
  description             = "Encrypts the access log of the load balancer of ${var.environment}."
  enable_key_rotation     = true
  deletion_window_in_days = 30
  policy                  = data.aws_iam_policy_document.access_log_key.json
}

resource "aws_kms_alias" "access_log" {
  name          = "alias/${local.name}-access-logs"
  target_key_id = aws_kms_key.access_log.key_id
}

# The account manages the key, as the default policy of a key lets it, and
# its roles decrypt the log when their policies let them. The log delivery
# of CloudWatch Logs encrypts what it writes, for a delivery source of this
# account and Region alone.
data "aws_iam_policy_document" "access_log_key" {
  statement {
    sid       = "TheAccountManagesTheKey"
    actions   = ["kms:*"]
    resources = ["*"]

    principals {
      type        = "AWS"
      identifiers = ["arn:${local.partition}:iam::${local.account}:root"]
    }
  }

  statement {
    sid       = "TheLogDeliveryEncrypts"
    actions   = ["kms:Encrypt", "kms:Decrypt", "kms:ReEncrypt*", "kms:GenerateDataKey*", "kms:DescribeKey"]
    resources = ["*"]

    principals {
      type        = "Service"
      identifiers = ["delivery.logs.amazonaws.com"]
    }

    condition {
      test     = "StringEquals"
      variable = "aws:SourceAccount"
      values   = [local.account]
    }

    condition {
      test     = "ArnLike"
      variable = "aws:SourceArn"
      values   = [local.delivery_sources]
    }
  }
}

# A bucket of stg goes with its objects when the environment is destroyed; one
# of prd, whose deletion_protection is on, refuses while it holds a log.
resource "aws_s3_bucket" "access_log" {
  bucket        = local.access_log_bucket
  force_destroy = !var.deletion_protection
}

resource "aws_s3_bucket_public_access_block" "access_log" {
  bucket = aws_s3_bucket.access_log.id

  block_public_acls       = true
  block_public_policy     = true
  ignore_public_acls      = true
  restrict_public_buckets = true
}

# No ACL: the policies alone decide who reads and writes.
resource "aws_s3_bucket_ownership_controls" "access_log" {
  bucket = aws_s3_bucket.access_log.id

  rule {
    object_ownership = "BucketOwnerEnforced"
  }
}

# A bucket key lets S3 ask KMS for a key once for many objects, rather than
# once for each.
resource "aws_s3_bucket_server_side_encryption_configuration" "access_log" {
  bucket = aws_s3_bucket.access_log.id

  rule {
    apply_server_side_encryption_by_default {
      sse_algorithm     = "aws:kms"
      kms_master_key_id = aws_kms_key.access_log.arn
    }
    bucket_key_enabled = true
  }
}

# An object of the log is never written twice; a version keeps one that
# somebody deleted or overwrote until the lifecycle removes it a day later.
resource "aws_s3_bucket_versioning" "access_log" {
  bucket = aws_s3_bucket.access_log.id

  versioning_configuration {
    status = "Enabled"
  }
}

# An object expires access_log_retention_days after it was written, and its
# version goes a day later. Expiring an object of a bucket with versions
# leaves a delete marker, which the second rule removes.
resource "aws_s3_bucket_lifecycle_configuration" "access_log" {
  bucket = aws_s3_bucket.access_log.id

  rule {
    id     = "expire-the-log"
    status = "Enabled"

    filter {}

    expiration {
      days = var.access_log_retention_days
    }

    noncurrent_version_expiration {
      noncurrent_days = 1
    }

    abort_incomplete_multipart_upload {
      days_after_initiation = 1
    }
  }

  rule {
    id     = "remove-the-delete-markers"
    status = "Enabled"

    filter {}

    expiration {
      expired_object_delete_marker = true
    }
  }

  depends_on = [aws_s3_bucket_versioning.access_log]
}

resource "aws_s3_bucket_policy" "access_log" {
  bucket = aws_s3_bucket.access_log.id
  policy = data.aws_iam_policy_document.access_log_bucket.json

  depends_on = [aws_s3_bucket_public_access_block.access_log]
}

# The log delivery of CloudWatch Logs may write the log of a delivery source
# of this account and Region, and nothing else: the statement that CloudWatch
# Logs would add to the bucket itself, word for word, so that it adds none.
# Every request must use TLS.
data "aws_iam_policy_document" "access_log_bucket" {
  statement {
    sid       = "AWSLogDeliveryWrite"
    actions   = ["s3:PutObject"]
    resources = ["${aws_s3_bucket.access_log.arn}/AWSLogs/${local.account}/*"]

    principals {
      type        = "Service"
      identifiers = ["delivery.logs.amazonaws.com"]
    }

    condition {
      test     = "StringEquals"
      variable = "s3:x-amz-acl"
      values   = ["bucket-owner-full-control"]
    }

    condition {
      test     = "StringEquals"
      variable = "aws:SourceAccount"
      values   = [local.account]
    }

    condition {
      test     = "ArnLike"
      variable = "aws:SourceArn"
      values   = [local.delivery_sources]
    }
  }

  statement {
    sid       = "OnlyTLS"
    effect    = "Deny"
    actions   = ["s3:*"]
    resources = [aws_s3_bucket.access_log.arn, "${aws_s3_bucket.access_log.arn}/*"]

    principals {
      type        = "*"
      identifiers = ["*"]
    }

    condition {
      test     = "Bool"
      variable = "aws:SecureTransport"
      values   = ["false"]
    }
  }
}

# The load balancer is the source of the log, the bucket its destination. A
# line is a JSON object, which jq reads (docs/guides/observe.md).
resource "aws_cloudwatch_log_delivery_source" "access_log" {
  name         = "${local.name}-access-log"
  log_type     = "ALB_ACCESS_LOGS"
  resource_arn = aws_lb.this.arn
}

resource "aws_cloudwatch_log_delivery_destination" "access_log" {
  name          = "${local.name}-access-log"
  output_format = "json"

  delivery_destination_configuration {
    destination_resource_arn = aws_s3_bucket.access_log.arn
  }
}

resource "aws_cloudwatch_log_delivery" "access_log" {
  delivery_source_name     = aws_cloudwatch_log_delivery_source.access_log.name
  delivery_destination_arn = aws_cloudwatch_log_delivery_destination.access_log.arn

  # The first object arrives only where the policies and the encryption
  # already let the log delivery write.
  depends_on = [
    aws_s3_bucket_policy.access_log,
    aws_s3_bucket_server_side_encryption_configuration.access_log,
    aws_s3_bucket_ownership_controls.access_log,
  ]
}
