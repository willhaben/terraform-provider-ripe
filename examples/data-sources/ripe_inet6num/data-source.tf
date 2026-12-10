data "ripe_inet6num" "example" {
  inet6num = "2001:db8::/32"
}

output "inet6num_id" {
  value = data.ripe_inet6num.example.id
}
