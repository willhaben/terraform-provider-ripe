data "ripe_object" "example" {
  type = "route"
  key  = "192.0.2.0/24AS64496"
}

output "route_attributes" {
  value = data.ripe_object.example.attributes
}
