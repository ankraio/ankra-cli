package cmd

import (
	"strings"
	"testing"
)

// The OVH managed gateway carries the cluster's egress, and resizing it
// later can interrupt that, so its model is picked at create. The bastion
// flavor goes out under the platform's own name, gateway_flavor_id.
func TestOvhCreateSendsGatewayModelBastionFlavorAndDescription(t *testing.T) {
	resetOvhCommandFlags(t, ovhCreateCmd)
	t.Cleanup(func() { resetOvhCommandFlags(t, ovhCreateCmd) })
	mock := &ovhCreateZonesMock{}
	setMockClient(t, mock)

	if output, err := executeCommand("cluster", "ovh", "create", "--name", "ci", "--credential-id", "cred-1",
		"--region", "GRA11", "--gateway-model", "m", "--bastion-flavor-id", " b3-8 ",
		"--description", "CI runners"); err != nil {
		t.Fatalf("create failed: %v\n%s", err, output)
	}
	members := wireKeys(t, mock.gotRequest)
	assertSent(t, members, "gateway_model", "m")
	assertSent(t, members, "gateway_flavor_id", "b3-8")
	assertSent(t, members, "description", "CI runners")
}

// --gateway-flavor-id keeps working for one minor and says what replaced it.
func TestOvhCreateDeprecatedGatewayFlavorIDStillSizesTheBastion(t *testing.T) {
	resetOvhCommandFlags(t, ovhCreateCmd)
	t.Cleanup(func() { resetOvhCommandFlags(t, ovhCreateCmd) })
	mock := &ovhCreateZonesMock{}
	setMockClient(t, mock)

	output, err := executeCommand("cluster", "ovh", "create", "--name", "old", "--credential-id", "cred-1",
		"--region", "GRA11", "--gateway-flavor-id", "c3-8")
	if err != nil {
		t.Fatalf("create failed: %v\n%s", err, output)
	}
	assertSent(t, wireKeys(t, mock.gotRequest), "gateway_flavor_id", "c3-8")
	if !strings.Contains(output, "gateway-flavor-id has been deprecated") || !strings.Contains(output, "--bastion-flavor-id") {
		t.Errorf("the old flag must warn and name its replacement, got:\n%s", output)
	}
	flag := ovhCreateCmd.Flags().Lookup("gateway-flavor-id")
	if flag == nil || !flag.Hidden {
		t.Error("--gateway-flavor-id must stay registered and hidden until its removal")
	}
}

// Two different bastion flavors are refused before anything is created.
func TestOvhCreateRefusesDisagreeingBastionFlavors(t *testing.T) {
	resetOvhCommandFlags(t, ovhCreateCmd)
	t.Cleanup(func() { resetOvhCommandFlags(t, ovhCreateCmd) })
	mock := &ovhCreateZonesMock{}
	setMockClient(t, mock)

	_, err := executeCommand("cluster", "ovh", "create", "--name", "both", "--credential-id", "cred-1",
		"--region", "GRA11", "--gateway-flavor-id", "c3-8", "--bastion-flavor-id", "b3-8")
	if err == nil || exitCodeFor(err) != exitUsage {
		t.Fatalf("err = %v (exit %d), want a usage error", err, exitCodeFor(err))
	}
	if !strings.Contains(err.Error(), "--gateway-model") {
		t.Errorf("the refusal should say the gateway is sized with --gateway-model: %v", err)
	}
	if mock.gotRequest.Name != "" {
		t.Fatal("nothing may be created when the flavors disagree")
	}
}

// UpCloud takes the NAT gateway and ingress load balancer plans at create,
// so a cluster need not start on the defaults and be resized later.
func TestUpcloudCreateSendsGatewayAndLoadBalancerPlansAndDescription(t *testing.T) {
	resetOvhCommandFlags(t, upcloudCreateCmd)
	t.Cleanup(func() { resetOvhCommandFlags(t, upcloudCreateCmd) })
	mock := &upcloudCreateMock{}
	captureStdout(t, func() {
		if output, err := runWithInput(t, mock, "", "cluster", "upcloud", "create", "--name", "ci",
			"--credential-id", "cred-1", "--zone", "fi-hel2", "--gateway-plan", "production",
			"--load-balancer-plan", "production-small", "--description", "CI runners"); err != nil {
			t.Fatalf("create failed: %v\n%s", err, output)
		}
	})
	members := wireKeys(t, mock.gotRequest)
	assertSent(t, members, "gateway_plan", "production")
	assertSent(t, members, "load_balancer_plan", "production-small")
	assertSent(t, members, "description", "CI runners")
}

// Hetzner and DigitalOcean carried a description field the CLI never set.
func TestHetznerAndDigitaloceanCreateSendTheDescription(t *testing.T) {
	t.Run("hetzner", func(t *testing.T) {
		resetOvhCommandFlags(t, hetznerCreateCmd)
		t.Cleanup(func() { resetOvhCommandFlags(t, hetznerCreateCmd) })
		mock := &hetznerCreateMock{}
		captureStdout(t, func() {
			if output, err := runWithInput(t, mock, "", "cluster", "hetzner", "create", "--name", "described",
				"--credential-id", "cred-1", "--location", "hel1", "--description", "Edge cache"); err != nil {
				t.Fatalf("create failed: %v\n%s", err, output)
			}
		})
		assertSent(t, wireKeys(t, mock.gotRequest), "description", "Edge cache")
	})
	t.Run("digitalocean", func(t *testing.T) {
		resetOvhCommandFlags(t, digitaloceanCreateCmd)
		t.Cleanup(func() { resetOvhCommandFlags(t, digitaloceanCreateCmd) })
		mock := &digitaloceanCreateMock{}
		captureStdout(t, func() {
			if output, err := runWithInput(t, mock, "", "cluster", "digitalocean", "create", "--name", "described",
				"--credential-id", "cred-1", "--region", "fra1", "--description", "  Edge cache\n"); err != nil {
				t.Fatalf("create failed: %v\n%s", err, output)
			}
		})
		assertSent(t, wireKeys(t, mock.gotRequest), "description", "Edge cache")
	})
	t.Run("unset stays off the wire", func(t *testing.T) {
		resetOvhCommandFlags(t, hetznerCreateCmd)
		t.Cleanup(func() { resetOvhCommandFlags(t, hetznerCreateCmd) })
		mock := &hetznerCreateMock{}
		captureStdout(t, func() {
			if output, err := runWithInput(t, mock, "", "cluster", "hetzner", "create", "--name", "plain",
				"--credential-id", "cred-1", "--location", "hel1"); err != nil {
				t.Fatalf("create failed: %v\n%s", err, output)
			}
		})
		assertOmitted(t, wireKeys(t, mock.gotRequest), "description")
	})
	t.Run("blank stays off the wire", func(t *testing.T) {
		resetOvhCommandFlags(t, hetznerCreateCmd)
		t.Cleanup(func() { resetOvhCommandFlags(t, hetznerCreateCmd) })
		mock := &hetznerCreateMock{}
		captureStdout(t, func() {
			if output, err := runWithInput(t, mock, "", "cluster", "hetzner", "create", "--name", "blank",
				"--credential-id", "cred-1", "--location", "hel1", "--description", "   "); err != nil {
				t.Fatalf("create failed: %v\n%s", err, output)
			}
		})
		assertOmitted(t, wireKeys(t, mock.gotRequest), "description")
	})
}
