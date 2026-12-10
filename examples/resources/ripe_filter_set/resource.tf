resource "ripe_filter_set" "example" {
  filter_set = "AS64496:FLTR-EXAMPLE"
  descr      = ["Example filter set"]
  filter     = "{ 192.0.2.0/24 }"
  admin_c    = ["AA1-RIPE"]
  tech_c     = ["AA1-RIPE"]
  mnt_by     = ["EXAMPLE-MNT"]
}
