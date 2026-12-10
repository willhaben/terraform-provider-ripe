resource "ripe_route" "example" {
  route  = "192.0.2.0/24"
  origin = "AS64496"
  descr  = ["Example route"]
  mnt_by = ["EXAMPLE-MNT"]
}
