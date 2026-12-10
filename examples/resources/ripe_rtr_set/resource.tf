resource "ripe_rtr_set" "example" {
  rtr_set = "AS64496:RTRS-EXAMPLE"
  descr   = ["Example router set"]
  members = ["rtr.example.net"]
  admin_c = ["AA1-RIPE"]
  tech_c  = ["AA1-RIPE"]
  mnt_by  = ["EXAMPLE-MNT"]
}
