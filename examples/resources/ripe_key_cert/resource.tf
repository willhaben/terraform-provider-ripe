resource "ripe_key_cert" "example" {
  key_cert = "PGPKEY-AABBCCDD"
  certif = [
    "-----BEGIN PGP PUBLIC KEY BLOCK-----",
    "",
    "<the armored public key>",
    "-----END PGP PUBLIC KEY BLOCK-----",
  ]
  mnt_by = ["EXAMPLE-MNT"]
}
