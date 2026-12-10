resource "ripe_aut_num" "example" {
  aut_num = "AS64496"
  as_name = "EXAMPLE-AS"
  descr   = ["Example autonomous system"]
  admin_c = ["AA1-RIPE"]
  tech_c  = ["AA1-RIPE"]
  mnt_by  = ["EXAMPLE-MNT"]
  import  = ["from AS64497 accept ANY"]
  export  = ["to AS64497 announce AS64496"]
}
