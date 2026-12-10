data "ripe_roa" "example" {
  asn    = "AS64496"
  prefix = "192.0.2.0/24"
}

output "roa_id" {
  value = data.ripe_roa.example.id
}
