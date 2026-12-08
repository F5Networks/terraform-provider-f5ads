package provider

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

func awsUpstreamNetworkPeerConfig(nameSuffix int, withPeers bool) string {
	config := baseAWSPrivateDeploymentConfig(nameSuffix) + baseAWSCustomerVPCConfig(nameSuffix)
	if !withPeers {
		return config
	}
	for _, peer := range []string{"first", "second"} {
		config += fmt.Sprintf(`
resource "aws_vpc_peering_connection" %[1]q {
  vpc_id        = aws_vpc.%[1]s.id
  peer_vpc_id   = f5ads_deployment.test.aws_cloud_properties.vpc_id
  peer_owner_id = f5ads_deployment.test.aws_cloud_properties.account_id
  tags = {
    Name = "nginxacc-peer-%[1]s-%[2]d"
  }
}

resource "f5ads_aws_upstream_network_peer" %[1]q {
  deployment_id         = f5ads_deployment.test.id
  peering_connection_id = aws_vpc_peering_connection.%[1]s.id
}
`, peer, nameSuffix)
	}
	return config
}

func TestAccAWSUpstreamNetworkPeer(t *testing.T) {
	nameSuffix := randomNameSuffix()
	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		ExternalProviders: map[string]resource.ExternalProvider{
			"aws": {Source: "hashicorp/aws", VersionConstraint: awsProviderVersion},
		},
		Steps: []resource.TestStep{
			{
				Config: awsUpstreamNetworkPeerConfig(nameSuffix, true),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrPair("f5ads_aws_upstream_network_peer.first", "deployment_id", "f5ads_deployment.test", "id"),
					resource.TestCheckResourceAttrPair("f5ads_aws_upstream_network_peer.first", "peering_connection_id", "aws_vpc_peering_connection.first", "id"),
					resource.TestCheckResourceAttrSet("f5ads_aws_upstream_network_peer.first", "id"),
					resource.TestCheckResourceAttrPair("f5ads_aws_upstream_network_peer.second", "deployment_id", "f5ads_deployment.test", "id"),
					resource.TestCheckResourceAttrPair("f5ads_aws_upstream_network_peer.second", "peering_connection_id", "aws_vpc_peering_connection.second", "id"),
					resource.TestCheckResourceAttrSet("f5ads_aws_upstream_network_peer.second", "id"),
				),
			},
			{
				ResourceName:      "f5ads_aws_upstream_network_peer.first",
				ImportState:       true,
				ImportStateVerify: true,
			},
			{
				ResourceName:      "f5ads_aws_upstream_network_peer.second",
				ImportState:       true,
				ImportStateVerify: true,
			},
			{
				Config: awsUpstreamNetworkPeerConfig(nameSuffix, false),
			},
		},
	})
}
