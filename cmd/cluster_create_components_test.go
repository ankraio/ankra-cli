package cmd

import (
	"reflect"
	"strings"
	"testing"
)

// --cni-features reaches cni_features on every create whose request takes it,
// and Proxmox VE and HPE Morpheus, whose requests do not, have no such flag.
func TestCreateSendsCNIFeatures(t *testing.T) {
	for _, testCase := range createParityCases() {
		t.Run(testCase.provider, func(subtest *testing.T) {
			flag := testCase.command.Flags().Lookup("cni-features")
			if !testCase.cniFeatures {
				if flag != nil {
					subtest.Fatalf("%s create takes --cni-features, which its request cannot carry", testCase.provider)
				}
				return
			}
			if flag == nil || !strings.Contains(flag.Usage, "kube_proxy_replacement, hubble, wireguard_encryption, ebpf_dataplane") {
				subtest.Fatalf("--cni-features is missing or worded otherwise: %v", flag)
			}
			mock := &createParityMock{}
			if runError := runCreateParity(subtest, mock, testCase, "--cni-features", "hubble,kube_proxy_replacement"); runError != nil {
				subtest.Fatalf("create: %v", runError)
			}
			want := map[string]any{"hubble": true, "kube_proxy_replacement": true}
			if !reflect.DeepEqual(mock.body["cni_features"], want) {
				subtest.Errorf("cni_features = %v, want %v", mock.body["cni_features"], want)
			}

			none := &createParityMock{}
			if runError := runCreateParity(subtest, none, testCase); runError != nil {
				subtest.Fatalf("create: %v", runError)
			}
			if features, present := none.body["cni_features"]; present {
				subtest.Errorf("cni_features = %v, want it left out when no feature is named", features)
			}

			refused := &createParityMock{}
			runError := runCreateParity(subtest, refused, testCase, "--cni-features", "hubble,wireguard")
			expectCreateRefused(subtest, refused, runError, `unknown --cni-features value "wireguard"`)
		})
	}
}

// --k3s-disabled-components reaches k3s_disabled_components on all nine
// creates, and is refused (exit 2) where the platform refuses it: on kubeadm,
// for a component k3s cannot disable, and for one named twice.
func TestCreateSendsK3sDisabledComponents(t *testing.T) {
	for _, testCase := range createParityCases() {
		t.Run(testCase.provider, func(subtest *testing.T) {
			mock := &createParityMock{}
			if runError := runCreateParity(subtest, mock, testCase,
				"--distribution", "k3s", "--k3s-disabled-components", "traefik, servicelb"); runError != nil {
				subtest.Fatalf("create: %v", runError)
			}
			if want := []any{"traefik", "servicelb"}; !reflect.DeepEqual(mock.body["k3s_disabled_components"], want) {
				subtest.Errorf("k3s_disabled_components = %v, want %v", mock.body["k3s_disabled_components"], want)
			}
			for name, refusal := range map[string]struct {
				arguments []string
				want      string
			}{
				"on kubeadm":                {[]string{"--distribution", "kubeadm", "--k3s-disabled-components", "traefik"}, "needs --distribution k3s"},
				"an unknown one":            {[]string{"--distribution", "k3s", "--k3s-disabled-components", "traefik,ingress"}, `unknown --k3s-disabled-components value "ingress"`},
				"one named twice":           {[]string{"--distribution", "k3s", "--k3s-disabled-components", "traefik,traefik"}, `names "traefik" twice`},
				"left on kubeadm's default": {[]string{"--k3s-disabled-components", "servicelb"}, "needs --distribution k3s"},
			} {
				refused := &createParityMock{}
				runError := runCreateParity(subtest, refused, testCase, refusal.arguments...)
				if runError == nil {
					subtest.Errorf("%s: not refused", name)
					continue
				}
				expectCreateRefused(subtest, refused, runError, refusal.want)
			}
		})
	}
}

// --cni reaches cni on the Hetzner, OVHcloud and DigitalOcean creates, which
// had no such flag although their requests take one.
func TestCreateSendsCNIOnHetznerOvhAndDigitalocean(t *testing.T) {
	for _, provider := range []string{"hetzner", "ovh", "digitalocean"} {
		t.Run(provider, func(subtest *testing.T) {
			mock := &createParityMock{}
			if runError := runCreateParity(subtest, mock, createParityCaseFor(subtest, provider),
				"--distribution", "k3s", "--cni", "cilium"); runError != nil {
				subtest.Fatalf("create: %v", runError)
			}
			if mock.body["cni"] != "cilium" {
				subtest.Errorf("cni = %v, want cilium", mock.body["cni"])
			}
			none := &createParityMock{}
			if runError := runCreateParity(subtest, none, createParityCaseFor(subtest, provider)); runError != nil {
				subtest.Fatalf("create: %v", runError)
			}
			if cni, present := none.body["cni"]; present {
				subtest.Errorf("cni = %v, want it left out for the server default", cni)
			}
		})
	}
}
