package provider

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/go-hclog"
	"github.com/hashicorp/go-plugin"
	"github.com/hashicorp/terraform-exec/tfexec"
	tfjson "github.com/hashicorp/terraform-json"
	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6/tf6server"
	"github.com/willhaben/terraform-provider-ripe/internal/ripe"
)

const guideProviderAddr = "registry.terraform.io/willhaben/ripe"

// serveProvider serves the provider in this process and returns the reattach info for Terraform.
func serveProvider(t *testing.T, f *fakeRIPE) tfexec.ReattachInfo {
	t.Helper()
	cfg := ripe.Config{BaseURL: f.srv.URL, Source: fakeSource, Passwords: []string{"secret"}, RetryWait: time.Millisecond}
	p := &ripeProvider{version: "test", ripeConfig: &cfg}
	configCh := make(chan *plugin.ReattachConfig)
	closeCh := make(chan struct{})
	ctx := t.Context()
	go func() {
		_ = tf6server.Serve(guideProviderAddr, func() tfprotov6.ProviderServer {
			return providerserver.NewProtocol6(p)()
		},
			tf6server.WithDebug(ctx, configCh, closeCh),
			// The sink follows TF_LOG like terraform-plugin-testing, so a test run prints no trace logs by default.
			tf6server.WithLoggingSink(t),
			tf6server.WithGoPluginLogger(hclog.NewNullLogger()),
		)
	}()
	select {
	case rc := <-configCh:
		return tfexec.ReattachInfo{guideProviderAddr: tfexec.ReattachConfig{
			Protocol:        string(rc.Protocol),
			ProtocolVersion: rc.ProtocolVersion,
			Pid:             rc.Pid,
			Test:            rc.Test,
			Addr:            tfexec.ReattachConfigAddr{Network: rc.Addr.Network(), String: rc.Addr.String()},
		}}
	case <-time.After(10 * time.Second):
		t.Fatal("provider server did not start")
		return nil
	}
}

// planFile runs a plan, saves it and returns the resource changes.
func planFile(t *testing.T, tf *tfexec.Terraform, ri tfexec.ReattachInfo, opts ...tfexec.PlanOption) []*tfjson.ResourceChange {
	t.Helper()
	opts = append(opts, tfexec.Reattach(ri), tfexec.Out("plan.out"))
	if _, err := tf.Plan(t.Context(), opts...); err != nil {
		t.Fatalf("plan: %v", err)
	}
	plan, err := tf.ShowPlanFile(t.Context(), "plan.out", tfexec.Reattach(ri))
	if err != nil {
		t.Fatalf("show plan: %v", err)
	}
	return plan.ResourceChanges
}

// TestImportGuideGenerateConfig follows the import guide: import blocks, then plan with -generate-config-out, then plan again with the generated file.
func TestImportGuideGenerateConfig(t *testing.T) {
	tfPath, err := exec.LookPath("terraform")
	if err != nil {
		t.Skip("terraform binary not found")
	}
	f := newFakeRIPE(t)
	f.seed(fakeSource, "aut-num", "AS64496",
		ripe.Attribute{Name: "aut-num", Value: "AS64496"},
		ripe.Attribute{Name: "as-name", Value: "EXAMPLE-AS"},
		ripe.Attribute{Name: "descr", Value: "Example network"},
		ripe.Attribute{Name: "remarks", Value: "first", Comment: "note"},
		ripe.Attribute{Name: "remarks", Value: "second"},
		ripe.Attribute{Name: "admin-c", Value: "AA1-TEST"},
		ripe.Attribute{Name: "tech-c", Value: "AA1-TEST"},
		ripe.Attribute{Name: "status", Value: "ASSIGNED"},
		ripe.Attribute{Name: "mnt-by", Value: "TEST-MNT"},
		ripe.Attribute{Name: "created", Value: "2026-01-01T00:00:00Z"},
		ripe.Attribute{Name: "last-modified", Value: "2026-01-02T00:00:00Z"},
		ripe.Attribute{Name: "source", Value: fakeSource},
	)
	f.seed(fakeSource, "route", "192.0.2.0/24AS64496",
		ripe.Attribute{Name: "route", Value: "192.0.2.0/24"},
		ripe.Attribute{Name: "origin", Value: "AS64496"},
		ripe.Attribute{Name: "mnt-by", Value: "TEST-MNT"},
		ripe.Attribute{Name: "created", Value: "2026-01-01T00:00:00Z"},
		ripe.Attribute{Name: "last-modified", Value: "2026-01-02T00:00:00Z"},
		ripe.Attribute{Name: "source", Value: fakeSource},
	)
	f.seed(fakeSource, "person", "AA1-TEST",
		ripe.Attribute{Name: "person", Value: "Example Person"},
		ripe.Attribute{Name: "address", Value: "Example Street 1"},
		ripe.Attribute{Name: "phone", Value: "+43 1 2345678"},
		ripe.Attribute{Name: "e-mail", Value: "person@example.net"},
		ripe.Attribute{Name: "nic-hdl", Value: "AA1-TEST"},
		ripe.Attribute{Name: "mnt-by", Value: "TEST-MNT"},
		ripe.Attribute{Name: "created", Value: "2026-01-01T00:00:00Z"},
		ripe.Attribute{Name: "last-modified", Value: "2026-01-02T00:00:00Z"},
		ripe.Attribute{Name: "source", Value: fakeSource},
	)
	ri := serveProvider(t, f)

	dir := t.TempDir()
	const main = `terraform {
  required_providers {
    ripe = {
      source = "willhaben/ripe"
    }
  }
}

provider "ripe" {}

import {
  to = ripe_aut_num.o_AS64496
  id = "AS64496"
}

import {
  to = ripe_route.o_192_0_2_0_24AS64496
  id = "192.0.2.0/24AS64496"
}

import {
  to = ripe_person.o_AA1_TEST
  id = "AA1-TEST"
}
`
	if err := os.WriteFile(filepath.Join(dir, "main.tf"), []byte(main), 0o600); err != nil {
		t.Fatal(err)
	}
	tf, err := tfexec.NewTerraform(dir, tfPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := tf.Init(t.Context(), tfexec.Reattach(ri)); err != nil {
		t.Fatalf("init: %v", err)
	}

	check := func(step string, changes []*tfjson.ResourceChange) {
		t.Helper()
		if len(changes) != 3 {
			t.Fatalf("%s: got %d resource changes, want 3", step, len(changes))
		}
		for _, c := range changes {
			if c.Change.Importing == nil || !c.Change.Actions.NoOp() {
				t.Errorf("%s: %s: actions %v, importing %v, want no-op import", step, c.Address, c.Change.Actions, c.Change.Importing)
			}
		}
	}

	check("generate", planFile(t, tf, ri, tfexec.GenerateConfigOut("generated.tf")))
	gen, err := os.ReadFile(filepath.Join(dir, "generated.tf"))
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("generated.tf:\n%s", gen)
	if !strings.Contains(string(gen), `resource "ripe_aut_num" "o_AS64496"`) {
		t.Errorf("generated.tf has no aut-num resource")
	}
	check("generated file", planFile(t, tf, ri))
}

// TestImportGuideMntnerNeedsAuth checks the caveat in the guide: the generated mntner has no auth, so the user must add it.
func TestImportGuideMntnerNeedsAuth(t *testing.T) {
	tfPath, err := exec.LookPath("terraform")
	if err != nil {
		t.Skip("terraform binary not found")
	}
	f := newFakeRIPE(t)
	f.seed(fakeSource, "mntner", "TEST-MNT",
		ripe.Attribute{Name: "mntner", Value: "TEST-MNT"},
		ripe.Attribute{Name: "admin-c", Value: "AA1-TEST"},
		ripe.Attribute{Name: "upd-to", Value: "noc@example.net"},
		ripe.Attribute{Name: "auth", Value: "MD5-PW", Comment: "Filtered"},
		ripe.Attribute{Name: "mnt-by", Value: "TEST-MNT"},
		ripe.Attribute{Name: "created", Value: "2026-01-01T00:00:00Z"},
		ripe.Attribute{Name: "last-modified", Value: "2026-01-02T00:00:00Z"},
		ripe.Attribute{Name: "source", Value: fakeSource},
	)
	ri := serveProvider(t, f)
	dir := t.TempDir()
	const main = `terraform {
  required_providers {
    ripe = {
      source = "willhaben/ripe"
    }
  }
}

provider "ripe" {}

import {
  to = ripe_mntner.o_TEST_MNT
  id = "TEST-MNT"
}
`
	if err := os.WriteFile(filepath.Join(dir, "main.tf"), []byte(main), 0o600); err != nil {
		t.Fatal(err)
	}
	tf, err := tfexec.NewTerraform(dir, tfPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := tf.Init(t.Context(), tfexec.Reattach(ri)); err != nil {
		t.Fatalf("init: %v", err)
	}
	_, err = tf.Plan(t.Context(), tfexec.GenerateConfigOut("generated.tf"), tfexec.Reattach(ri))
	if err == nil {
		t.Fatal("plan of a generated mntner without auth succeeded, want an error")
	}
	if !strings.Contains(err.Error(), "auth") {
		t.Errorf("error does not name auth: %v", err)
	}
	t.Logf("plan error: %v", err)
}
