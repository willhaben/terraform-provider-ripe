resource "ripe_as_set" "example" {
  as_set  = "AS64496:AS-EXAMPLE"
  descr   = ["Example AS set"]
  members = ["AS64496", "AS64497"]
  admin_c = ["AA1-RIPE"]
  tech_c  = ["AA1-RIPE"]
  mnt_by  = ["EXAMPLE-MNT"]
}
