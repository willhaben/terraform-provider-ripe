data "ripe_route" "example" {
  route  = "192.0.2.0/24"
  origin = "AS64496"
}

output "route_id" {
  value = data.ripe_route.example.id
}
