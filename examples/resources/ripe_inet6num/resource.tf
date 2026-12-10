resource "ripe_inet6num" "example" {
  inet6num = "2001:db8::/32"
  netname  = "EXAMPLE-NET6"
  descr    = ["Example IPv6 network"]
  country  = ["AT"]
  status   = "ASSIGNED"
  admin_c  = ["AA1-RIPE"]
  tech_c   = ["AA1-RIPE"]
  mnt_by   = ["EXAMPLE-MNT"]
}
