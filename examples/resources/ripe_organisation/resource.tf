resource "ripe_organisation" "example" {
  org_name = "Example Organisation"
  org_type = "OTHER"
  address  = ["Example Street 1", "1010 Vienna", "Austria"]
  e_mail   = ["org@example.net"]
  mnt_ref  = ["EXAMPLE-MNT"]
  mnt_by   = ["EXAMPLE-MNT"]
}
