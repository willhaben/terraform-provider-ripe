data "ripe_mntner" "example" {
  mntner = "EXAMPLE-MNT"
}

output "mntner_id" {
  value = data.ripe_mntner.example.id
}
