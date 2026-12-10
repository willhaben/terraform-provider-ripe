data "ripe_peering_set" "example" {
  peering_set = "AS64496:PRNG-EXAMPLE"
}

output "peering_set_id" {
  value = data.ripe_peering_set.example.id
}
