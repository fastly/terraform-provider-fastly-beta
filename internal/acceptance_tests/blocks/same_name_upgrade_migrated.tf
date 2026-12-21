resource "fastly_tsig_key" "test" {
  name      = "{{.NAME}}"
  algorithm = "hmac-sha256"
  secret = {
    value = "{{.TSIG_SECRET}}"
  }
}

resource "fastly_tls_private_key" "test" {
  name = "{{.NAME}}"
  private_key = {
    pem = <<EOT
{{.KEY_PEM}}
EOT
  }
}

resource "fastly_object_storage_access_keys" "omitted_buckets" {
  description = "{{.NAME}} omitted buckets"
  permission  = "read-only-objects"
}

resource "fastly_object_storage_access_keys" "empty_buckets" {
  description = "{{.NAME}} empty buckets"
  permission  = "read-only-objects"
  buckets     = []
}

resource "fastly_custom_dashboard" "test" {
  name = "{{.NAME}}"

  dashboard_item {
    key      = "requests"
    title    = "Requests"
    subtitle = "All requests"

    data_source {
      type = "stats.edge"
      config {
        metrics = ["requests"]
      }
    }

    visualization {
      config {
        plot_type = "line"
      }
    }
  }
}

resource "fastly_integration" "datadog" {
  name = "{{.NAME}} datadog"
  type = "datadog"
  config = {
    site = "datadoghq.eu"
  }
  authentication = {
    apikey = "{{.DATADOG_KEY}}"
  }
}

resource "fastly_integration" "jira" {
  name = "{{.NAME}} jira"
  type = "jiraissue"
  config = {
    baseurl    = "https://my-org.atlassian.net"
    username   = "user@my-org.com"
    projectkey = "ABC"
    issuetype  = "Bug"
  }
  authentication = {
    token = "{{.JIRA_TOKEN}}"
  }
}

resource "fastly_integration" "empty_description" {
  name        = "{{.NAME}} empty description"
  description = ""
  type        = "datadog"
  config = {
    site = "datadoghq.eu"
  }
  authentication = {
    apikey = "{{.DATADOG_KEY}}"
  }
}
