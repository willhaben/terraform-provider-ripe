variable "irt_auth" {
  type      = string
  ephemeral = true
  # Set it to a line that must stay out of the state, such as "SSO person@example.net", from the environment or from a secret store.
}

resource "ripe_irt" "example" {
  irt     = "irt-EXAMPLE-IRT"
  address = ["Example Street 1", "1010 Vienna", "Austria"]
  e_mail  = ["irt@example.net"]
  admin_c = ["AA1-RIPE"]
  tech_c  = ["AA1-RIPE"]
  mnt_by  = ["EXAMPLE-MNT"]

  auth_wo         = [var.irt_auth]
  auth_wo_version = 1
}
