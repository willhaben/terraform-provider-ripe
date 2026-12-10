data "ripe_aut_num" "example" {
  aut_num = "AS64496"
}

output "aut_num_id" {
  value = data.ripe_aut_num.example.id
}
