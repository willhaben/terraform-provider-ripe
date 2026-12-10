variable "ripe_api_key" {
  type      = string
  sensitive = true
}

variable "ripe_rpki_api_key" {
  type      = string
  sensitive = true
}

variable "ripe_password" {
  type      = string
  sensitive = true
}

# Every setting is optional. Each one has an environment variable as a fallback.
provider "ripe" {
  # Use the TEST database while you try the provider.
  endpoint       = "https://rest-test.db.ripe.net"
  default_source = "TEST"

  # An API key, a list of maintainer passwords, or both. Write calls need one of them.
  api_key   = var.ripe_api_key
  passwords = [var.ripe_password]

  # Only ripe_roa uses these settings. Use the RPKI pilot while you try the provider.
  rpki_endpoint = "https://localcert.ripe.net/api/rpki"
  rpki_api_key  = var.ripe_rpki_api_key
}
