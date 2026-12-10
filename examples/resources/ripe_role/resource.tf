resource "ripe_role" "example" {
  role    = "Example Network Operations"
  address = ["Example Street 1", "1010 Vienna", "Austria"]
  phone   = ["+43 1 0000000"]
  e_mail  = ["noc@example.net"]
  admin_c = ["AA1-RIPE"]
  tech_c  = ["AA1-RIPE"]
  mnt_by  = ["EXAMPLE-MNT"]
}
