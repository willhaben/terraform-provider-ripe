data "ripe_filter_set" "example" {
  filter_set = "AS64496:FLTR-EXAMPLE"
}

output "filter_set_id" {
  value = data.ripe_filter_set.example.id
}
