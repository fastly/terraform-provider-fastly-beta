variable "iam_role" {
  type = string
}

resource "fastly_service_vcl" "demo" {
  name = "demo"

  domain {
    name = "demo.example.com"
  }

  backend {
    name            = "bucket"
    address         = "example.s3.us-east-1.amazonaws.com"
    port            = 443
    use_ssl         = true
    iam_vendor      = "aws"
    iam_product     = "s3"
    iam_region      = "us-east-1"
    iam_role        = "arn:aws:iam::123456789012:role/fastly-origin"
    iam_external_id = "SYNTHETIC_EXTERNAL_ID"
  }

  backend {
    name       = "expression"
    address    = "example.s3.eu-west-1.amazonaws.com"
    iam_vendor = "aws"
    iam_region = "eu-west-1"
    iam_role   = var.iam_role
  }

  backend {
    name    = "plain"
    address = "example.com"
  }
}
