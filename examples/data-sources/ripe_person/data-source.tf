data "ripe_person" "example" {
  nic_hdl = "AA1-RIPE"
}

output "person_id" {
  value = data.ripe_person.example.id
}
