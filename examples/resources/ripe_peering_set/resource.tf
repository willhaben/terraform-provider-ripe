resource "ripe_peering_set" "example" {
  peering_set = "AS64496:PRNG-EXAMPLE"
  descr       = ["Example peering set"]
  peering     = ["AS64497 at 192.0.2.1"]
  admin_c     = ["AA1-RIPE"]
  tech_c      = ["AA1-RIPE"]
  mnt_by      = ["EXAMPLE-MNT"]
}
