data "ripe_domain" "example" {
  domain = "100.51.198.in-addr.arpa"
}

output "domain_id" {
  value = data.ripe_domain.example.id
}
