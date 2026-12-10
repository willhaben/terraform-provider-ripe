package provider

import (
	"fmt"
	"os"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

// TestAccRoa runs against the RPKI pilot environment. It needs TF_ACC=1, RIPE_RPKI_ENDPOINT=https://localcert.ripe.net/api/rpki,
// RIPE_RPKI_API_KEY and RIPE_TEST_ROA_PREFIX, a prefix that the pilot account holds.
func TestAccRoa(t *testing.T) {
	prefix := os.Getenv("RIPE_TEST_ROA_PREFIX")
	if os.Getenv("TF_ACC") != "" && (prefix == "" || os.Getenv(envRPKIAPIKey) == "" || os.Getenv(envRPKIEndpoint) == "") {
		t.Skip("set RIPE_RPKI_ENDPOINT, RIPE_RPKI_API_KEY and RIPE_TEST_ROA_PREFIX to run this test")
	}
	config := fmt.Sprintf("resource \"ripe_roa\" \"test\" {\n  asn    = \"AS64496\"\n  prefix = %q\n}\n", prefix)
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: map[string]func() (tfprotov6.ProviderServer, error){
			"ripe": providerserver.NewProtocol6WithError(New("test")()),
		},
		Steps: []resource.TestStep{
			{Config: config},
			{ResourceName: "ripe_roa.test", ImportState: true, ImportStateVerify: true},
		},
	})
}
