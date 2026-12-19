package provider

import (
	"fmt"
	"os"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

// googleUpstreamNetworkAttachmentConfig builds the test configuration. With inline set, the
// attachment accepts all projects and is also set inline on the deployment, which must conflict.
func googleUpstreamNetworkAttachmentConfig(nameSuffix int, attach, inline bool) string {
	networkAttachment := "null"
	attachmentAccess := `connection_preference = "ACCEPT_MANUAL"
  producer_accept_lists = [f5ads_deployment.test.google_cloud_properties.project_id]`
	if inline {
		networkAttachment = "google_compute_network_attachment.default.id"
		attachmentAccess = `connection_preference = "ACCEPT_AUTOMATIC"`
	}
	config := fmt.Sprintf(`
%s

%s

// Google provider is configured with environment variables, so we don't need to configure it here.
provider "google" {
  region = "us-east1"
}

resource "google_compute_network" "default" {
  name                    = "nginxacc-vpc-%[3]d"
  auto_create_subnetworks = false
}

resource "google_compute_subnetwork" "default" {
  name          = "nginxacc-subnet-%[3]d"
  region        = "us-east1"
  network       = google_compute_network.default.id
  ip_cidr_range = "10.0.0.0/16"
}

resource "f5ads_deployment" "test" {
  name                    = "nginxacc-%[3]d"
  capacity                = 10
  nginx_config_id         = f5ads_configuration.test.id
  nginx_config_version_id = f5ads_configuration.test.latest_version_id
  google_cloud_properties = {
    region             = "us-east1"
    network_attachment = %[4]s
    frontend = {
      private_endpoint = {}
    }
  }
}

resource "google_compute_network_attachment" "default" {
  name                  = "nginxacc-na-%[3]d"
  subnetworks           = [google_compute_subnetwork.default.id]
  %[5]s
}
`, providerConfig, baseNginxConfig(), nameSuffix, networkAttachment, attachmentAccess)
	if attach {
		config += `
resource "f5ads_google_upstream_network_attachment" "test" {
  deployment_id      = f5ads_deployment.test.id
  network_attachment = google_compute_network_attachment.default.id
}
`
	}
	return config
}

func TestAccGoogleUpstreamNetworkAttachment(t *testing.T) {
	nameSuffix := randomNameSuffix()
	gcpProject := os.Getenv("GOOGLE_PROJECT")
	attachment := fmt.Sprintf("projects/%s/regions/us-east1/networkAttachments/nginxacc-na-%d", gcpProject, nameSuffix)
	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		ExternalProviders: map[string]resource.ExternalProvider{
			"google": {Source: "hashicorp/google", VersionConstraint: "~> 7.40"},
		},
		Steps: []resource.TestStep{
			{
				Config: googleUpstreamNetworkAttachmentConfig(nameSuffix, false, false),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrSet("f5ads_deployment.test", "google_cloud_properties.project_id"),
					resource.TestCheckNoResourceAttr("f5ads_deployment.test", "google_cloud_properties.network_attachment"),
				),
			},
			{
				Config: googleUpstreamNetworkAttachmentConfig(nameSuffix, true, false),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrPair("f5ads_google_upstream_network_attachment.test", "id", "f5ads_deployment.test", "id"),
					resource.TestCheckResourceAttr("f5ads_google_upstream_network_attachment.test", "network_attachment", attachment),
					resource.TestCheckNoResourceAttr("f5ads_deployment.test", "google_cloud_properties.network_attachment"),
				),
			},
			{
				ResourceName:      "f5ads_google_upstream_network_attachment.test",
				ImportState:       true,
				ImportStateVerify: true,
			},
			{
				// Importing the deployment while the upstream resource owns the attachment must not
				// record network_attachment, otherwise the next plan would detach it.
				ResourceName:      "f5ads_deployment.test",
				ImportState:       true,
				ImportStateVerify: true,
			},
			{
				Config: googleUpstreamNetworkAttachmentConfig(nameSuffix, false, false),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckNoResourceAttr("f5ads_deployment.test", "google_cloud_properties.network_attachment"),
				),
			},
			{
				// Setting the same attachment inline and on the upstream resource is rejected.
				Config:      googleUpstreamNetworkAttachmentConfig(nameSuffix, true, true),
				ExpectError: regexp.MustCompile(`deployment already uses network attachment`),
			},
		},
	})
}
