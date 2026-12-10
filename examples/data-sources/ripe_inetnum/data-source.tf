data "ripe_inetnum" "example" {
  inetnum = "198.51.100.0 - 198.51.100.255"
}

output "inetnum_id" {
  value = data.ripe_inetnum.example.id
}
