[.values.root_module.resources[]?
   | select(.address==$address and .values.id==$id)] |
  if length != 1 then error("expected exactly one managed service") else .[0].values end |
  . as $service |
  {id, active_version, endpoints: ($endpoints | map(. as $endpoint | {key: $endpoint, value:
    [($service[$endpoint] // [])[] |
      # Legacy keeps credentials flat; the target nests them. Values stay private.
      (. + (.authentication // {}) | del(.authentication)) |
      # SDKv2 stores "" for an omitted optional credential; the target stores null.
      (if .secret_key == "" then .secret_key = null else . end) |
      (if .password == "" then .password = null else . end) |
      # SDKv2 has no project_id default and keeps "" when omitted; the target
      # reads back the API default, logplex.
      (if $endpoint == "logging_scalyr" and .project_id == "" then .project_id = "logplex" else . end) |
      if $endpoint == "logging_fos" then
        {name, bucket_name, region, path, format, format_version, message_type}
      elif $endpoint == "logging_newrelicotlp" then
        {name, url, region, processing_region, token}
      elif $endpoint == "logging_papertrail" then
        {name, address, port, format, format_version}
      elif $endpoint == "logging_ftp" then
        {name, address, user, password, path, port, period, gzip_level, message_type, timestamp_format, processing_region}
      elif $endpoint == "logging_sftp" then
        {name, address, user, password, secret_key, path, port, ssh_known_hosts, period, message_type, timestamp_format, processing_region}
      elif $endpoint == "logging_grafanacloudlogs" then
        {name, url, user, index, token, processing_region}
      elif $endpoint == "logging_honeycomb" then
        {name, dataset, token, processing_region}
      elif $endpoint == "logging_scalyr" then
        {name, token, region, project_id, processing_region}
      elif $endpoint == "logging_heroku" or $endpoint == "logging_logshuttle" then
        {name, url, token, processing_region}
      else
        # Datadog, Loggly and New Relic.
        {name, token, region, processing_region}
      end
    ] | sort_by(.name)}) | from_entries)}
