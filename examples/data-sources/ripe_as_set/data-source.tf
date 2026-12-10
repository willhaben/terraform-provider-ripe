data "ripe_as_set" "example" {
  as_set = "AS64496:AS-EXAMPLE"
}

output "as_set_id" {
  value = data.ripe_as_set.example.id
}
