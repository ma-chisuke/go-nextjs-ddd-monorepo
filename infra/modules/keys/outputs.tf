output "session_secrets" {
  description = "The secrets of the sessions, for the tasks of web: `SESSION_KEY_1`, the ARN of the secret of the first generation of `generations.session`, which seals the sessions and opens them, and `SESSION_KEY_2`, the ARN of the second while there is one, which opens them alone. Pass the map in `secrets` of the module web."
  value       = local.session_secrets
}

output "signing_secrets" {
  description = "The private key of each caller, by the name of the caller, for the tasks of the processes that sign its calls: `API_TOKEN_SIGNING_KEY`, the ARN of the private key of the first generation of the caller in `generations.api_token`. A name that calls no API, such as a context that is called alone, has an empty map. Pass the map of a caller in the secrets of its process that calls: `secrets` of the module web, or of the API or the worker in the module context-service."
  value       = local.signing_secrets
}

output "verifying_secrets" {
  description = "The public keys of the callers of each API, by the name of its context, for the tasks of the API: `API_TOKEN_PUBLIC_KEY_<place>_<CALLER>`, the ARN of the public key of each generation of each caller whose list names the API, in the place of the generation, with the name of the caller in upper case and each hyphen an underscore. A name that no caller names, such as web or a context without an API, has an empty map. Pass the map of a context in `secrets` of its API, in the module context-service."
  value       = local.verifying_secrets
}
