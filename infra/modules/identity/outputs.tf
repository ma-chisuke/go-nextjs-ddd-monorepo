output "environment_variables" {
  description = <<-EOT
    The variables of the web tasks that name the provider, for `environment_variables` of the module web:
    `OIDC_ISSUER_URL`, the issuer of the user pool; `OIDC_CLIENT_ID`, the client of the web server; `OIDC_ROLES_CLAIM`, `cognito:groups`; `OIDC_SIGN_OUT_URL`, the sign-out of managed login with the client and the origin to come back to; and `WEB_ORIGIN`, the origin from which the client allows the callback and the sign-out.
    There is no `OIDC_CLIENT_SECRET`: the client is public.
  EOT
  value = {
    OIDC_ISSUER_URL  = "https://${aws_cognito_user_pool.this.endpoint}"
    OIDC_CLIENT_ID   = aws_cognito_user_pool_client.web.id
    OIDC_ROLES_CLAIM = "cognito:groups"
    # The logout endpoint of Amazon Cognito takes logout_uri where OpenID
    # Connect has post_logout_redirect_uri, so the module builds the whole
    # address, and the server sends a person there as it is.
    OIDC_SIGN_OUT_URL = "https://${local.domain}/logout?client_id=${aws_cognito_user_pool_client.web.id}&logout_uri=${urlencode(local.sign_out_url)}"
    WEB_ORIGIN        = var.web_origin
  }
}

output "user_pool_id" {
  description = "The ID of the user pool, with which an operator adds a person to a group: `aws cognito-idp admin-add-user-to-group --user-pool-id <ID> --username <email address> --group-name staff`."
  value       = aws_cognito_user_pool.this.id
}
