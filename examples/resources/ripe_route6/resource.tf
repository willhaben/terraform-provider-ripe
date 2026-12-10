resource "ripe_route6" "example" {
  route6 = "2001:db8::/32"
  origin = "AS64496"
  descr  = ["Example IPv6 route"]
  mnt_by = ["EXAMPLE-MNT"]
}
