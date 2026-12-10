data "ripe_route_set" "example" {
  route_set = "AS64496:RS-EXAMPLE"
}

output "route_set_id" {
  value = data.ripe_route_set.example.id
}
