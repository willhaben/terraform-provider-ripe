variable "mntner_auth" {
  type      = string
  ephemeral = true
  # Set it to a line such as "MD5-PW $1$..." from the environment or from a secret store.
}

resource "ripe_mntner" "example" {
  mntner  = "EXAMPLE-MNT"
  descr   = ["Example maintainer"]
  admin_c = ["AA1-RIPE"]
  upd_to  = ["noc@example.net"]
  mnt_by  = ["EXAMPLE-MNT"]

  # Lines that are not secret go in auth. Secret lines go in auth_wo, so they never reach the state.
  auth            = ["SSO person@example.net"]
  auth_wo         = [var.mntner_auth]
  auth_wo_version = 1
}
