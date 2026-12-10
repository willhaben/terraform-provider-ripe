data "ripe_irt" "example" {
  irt = "irt-EXAMPLE-IRT"
}

output "irt_id" {
  value = data.ripe_irt.example.id
}
