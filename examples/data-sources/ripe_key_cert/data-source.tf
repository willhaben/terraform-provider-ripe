data "ripe_key_cert" "example" {
  key_cert = "PGPKEY-AABBCCDD"
}

output "key_cert_id" {
  value = data.ripe_key_cert.example.id
}
