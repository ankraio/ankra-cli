package client

import (
	"net/http"
	"testing"
)

// Each catalog read under a cluster, and the Morpheus placement and image
// reads, hit the route and query the platform serves them on.
func TestCatalogReadsRequestTheirRoutes(t *testing.T) {
	for _, testCase := range []struct {
		name      string
		wantPath  string
		wantQuery string
		answer    any
		invoke    func(c *Client) error
	}{
		{"hetzner cluster server types", "/api/v1/clusters/hetzner/cluster-1/server-types", "", []HetznerServerType{},
			func(c *Client) error { _, listError := c.ListHetznerClusterServerTypes("cluster-1"); return listError }},
		{"digitalocean cluster sizes", "/api/v1/clusters/digitalocean/cluster-1/sizes", "", []DigitaloceanSize{},
			func(c *Client) error { _, listError := c.ListDigitaloceanClusterSizes("cluster-1"); return listError }},
		{"scaleway cluster instance types", "/api/v1/clusters/scaleway/cluster-1/instance-types", "", ScalewayCatalogResult{},
			func(c *Client) error {
				_, listError := c.ListScalewayClusterInstanceTypes("cluster-1")
				return listError
			}},
		{"scaleway cluster gateway types", "/api/v1/clusters/scaleway/cluster-1/gateway-types", "", ScalewayCatalogResult{},
			func(c *Client) error {
				_, listError := c.ListScalewayClusterGatewayTypes("cluster-1")
				return listError
			}},
		{"morpheus cluster plans", "/api/v1/clusters/morpheus/cluster-1/plans", "provisionable=true", []MorpheusPlan{},
			func(c *Client) error {
				_, listError := c.ListMorpheusClusterProvisionablePlans("cluster-1")
				return listError
			}},
		{"morpheus placement plans", "/api/v1/clusters/morpheus/plans",
			"cloud_id=7&credential_id=cred-1&group_id=3&layout_id=11", []MorpheusPlan{},
			func(c *Client) error {
				_, listError := c.ListMorpheusPlacementPlans("cred-1", 7, 3, 11)
				return listError
			}},
		{"morpheus virtual images", "/api/v1/clusters/morpheus/virtual-images",
			"credential_id=cred-1&filter_type=synced&phrase=ubuntu+24", []MorpheusVirtualImage{},
			func(c *Client) error {
				_, listError := c.ListMorpheusVirtualImages("cred-1", "synced", "ubuntu 24")
				return listError
			}},
		{"morpheus virtual images unfiltered", "/api/v1/clusters/morpheus/virtual-images", "credential_id=cred-1", []MorpheusVirtualImage{},
			func(c *Client) error { _, listError := c.ListMorpheusVirtualImages("cred-1", "", ""); return listError }},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			testClient := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.Path != testCase.wantPath || r.URL.RawQuery != testCase.wantQuery {
					t.Errorf("request = %s %s?%s, want GET %s?%s", r.Method, r.URL.Path, r.URL.RawQuery, testCase.wantPath, testCase.wantQuery)
				}
				jsonResponse(t, w, http.StatusOK, testCase.answer)
			})
			if invokeError := testCase.invoke(testClient); invokeError != nil {
				t.Fatalf("%s: %v", testCase.name, invokeError)
			}
		})
	}
}

func TestListMorpheusVirtualImagesKeepsUnsentFieldsNil(t *testing.T) {
	testClient := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`[{"id":12,"name":"ubuntu","image_type":"vmware","os_type":null,"platform":null,` +
			`"visibility":null,"status":null,"system_image":false,"cloud_ids":[7,9]},` +
			`{"id":3,"name":"alpine","image_type":null,"os_type":null,"platform":null,"visibility":null,` +
			`"status":null,"system_image":null,"cloud_ids":null}]`))
	})
	images, listError := testClient.ListMorpheusVirtualImages("cred-1", "", "")
	if listError != nil {
		t.Fatalf("ListMorpheusVirtualImages: %v", listError)
	}
	if len(images) != 2 || images[0].ImageType == nil || *images[0].ImageType != "vmware" ||
		images[0].SystemImage == nil || *images[0].SystemImage || len(images[0].CloudIDs) != 2 {
		t.Fatalf("first image = %+v", images[0])
	}
	if images[1].SystemImage != nil || images[1].CloudIDs != nil || images[1].ImageType != nil {
		t.Fatalf("fields the platform sent as null must stay nil: %+v", images[1])
	}
}
