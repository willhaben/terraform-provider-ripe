variable "ripe_api_key" {
  type      = string
  sensitive = true
}

variable "ripe_rpki_api_key" {
  type      = string
  sensitive = true
}

# Every setting is optional. Each one has an environment variable as a fallback.
provider "ripe" {
  # Use the TEST database while you try the provider.
  endpoint       = "https://rest-test.db.ripe.net"
  default_source = "TEST"

  # Write calls need an API key. The maintainer of each object must have an SSO auth line for the account of the key.
  api_key = var.ripe_api_key

  # Only ripe_roa uses these settings. Use the RPKI pilot while you try the provider.
  rpki_endpoint = "https://localcert.ripe.net/api/rpki"
  rpki_api_key  = var.ripe_rpki_api_key
}
