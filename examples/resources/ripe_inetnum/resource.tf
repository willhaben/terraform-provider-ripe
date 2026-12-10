resource "ripe_inetnum" "example" {
  inetnum = "198.51.100.0 - 198.51.100.255"
  netname = "EXAMPLE-NET"
  descr   = ["Example network"]
  country = ["AT"]
  status  = "ASSIGNED PA"
  admin_c = ["AA1-RIPE"]
  tech_c  = ["AA1-RIPE"]
  mnt_by  = ["EXAMPLE-MNT"]
}
