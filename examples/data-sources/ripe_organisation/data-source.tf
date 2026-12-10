data "ripe_organisation" "example" {
  organisation = "ORG-EX1-RIPE"
}

output "organisation_id" {
  value = data.ripe_organisation.example.id
}
