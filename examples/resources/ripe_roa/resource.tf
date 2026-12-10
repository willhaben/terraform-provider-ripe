resource "ripe_roa" "example" {
  asn    = "AS64496"
  prefix = "192.0.2.0/24"
}

resource "ripe_roa" "longer_prefixes" {
  asn        = "AS64496"
  prefix     = "198.51.100.0/22"
  max_length = 24
}
