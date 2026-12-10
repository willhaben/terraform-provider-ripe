resource "ripe_inet_rtr" "example" {
  inet_rtr = "rtr.example.net"
  descr    = ["Example router"]
  local_as = "AS64496"
  ifaddr   = ["192.0.2.1 masklen 24"]
  admin_c  = ["AA1-RIPE"]
  tech_c   = ["AA1-RIPE"]
  mnt_by   = ["EXAMPLE-MNT"]
}
