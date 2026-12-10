resource "ripe_route_set" "example" {
  route_set = "AS64496:RS-EXAMPLE"
  descr     = ["Example route set"]
  members   = ["192.0.2.0/24", "198.51.100.0/24"]
  admin_c   = ["AA1-RIPE"]
  tech_c    = ["AA1-RIPE"]
  mnt_by    = ["EXAMPLE-MNT"]
}
