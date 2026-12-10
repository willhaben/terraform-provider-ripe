data "ripe_route6" "example" {
  route6 = "2001:db8::/32"
  origin = "AS64496"
}

output "route6_id" {
  value = data.ripe_route6.example.id
}
