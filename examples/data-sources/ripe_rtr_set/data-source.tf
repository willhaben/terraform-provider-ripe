data "ripe_rtr_set" "example" {
  rtr_set = "AS64496:RTRS-EXAMPLE"
}

output "rtr_set_id" {
  value = data.ripe_rtr_set.example.id
}
