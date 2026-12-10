resource "ripe_domain" "example" {
  domain  = "100.51.198.in-addr.arpa"
  descr   = ["Example reverse delegation"]
  nserver = ["ns1.example.net", "ns2.example.net"]
  admin_c = ["AA1-RIPE"]
  tech_c  = ["AA1-RIPE"]
  zone_c  = ["AA1-RIPE"]
  mnt_by  = ["EXAMPLE-MNT"]
}
