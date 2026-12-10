resource "ripe_person" "example" {
  person  = "Example Person"
  address = ["Example Street 1", "1010 Vienna", "Austria"]
  phone   = ["+43 1 0000000"]
  e_mail  = ["person@example.net"]
  mnt_by  = ["EXAMPLE-MNT"]
}
