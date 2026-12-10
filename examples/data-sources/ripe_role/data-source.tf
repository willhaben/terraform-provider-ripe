data "ripe_role" "example" {
  nic_hdl = "EN1-RIPE"
}

output "role_id" {
  value = data.ripe_role.example.id
}
