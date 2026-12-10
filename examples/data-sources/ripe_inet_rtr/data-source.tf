data "ripe_inet_rtr" "example" {
  inet_rtr = "rtr.example.net"
}

output "inet_rtr_id" {
  value = data.ripe_inet_rtr.example.id
}
