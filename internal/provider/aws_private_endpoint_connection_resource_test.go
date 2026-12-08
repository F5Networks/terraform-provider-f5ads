package provider

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

func awsPrivateEndpointConnectionConfig(nameSuffix int, connectionType string) string {
	config := baseAWSPrivateDeploymentConfig(nameSuffix)
	switch connectionType {
	case "account":
		config += `
resource "f5ads_aws_private_endpoint_connection" "first" {
  deployment_id = f5ads_deployment.test.id
  endpoint_id   = data.aws_caller_identity.current.account_id
}
`
	case "endpoint":
		config += baseAWSCustomerVPCConfig(nameSuffix)
		for i, endpoint := range []string{"first", "second"} {
			config += fmt.Sprintf(`
resource "aws_subnet" %[1]q {
  vpc_id     = aws_vpc.%[1]s.id
  cidr_block = "10.%[2]d.1.0/24"
  tags = {
    Name = "nginxacc-subnet-%[1]s-%[3]d"
  }
}

resource "aws_vpc_endpoint" %[1]q {
  vpc_id            = aws_vpc.%[1]s.id
  subnet_ids        = [aws_subnet.%[1]s.id]
  service_name      = f5ads_deployment.test.private_link_service_endpoint_name
  vpc_endpoint_type = "Interface"
  tags = {
    Name = "nginxacc-endpoint-%[1]s-%[3]d"
  }
}

resource "f5ads_aws_private_endpoint_connection" %[1]q {
  deployment_id = f5ads_deployment.test.id
  endpoint_id   = aws_vpc_endpoint.%[1]s.id
}
`, endpoint, i+1, nameSuffix)
		}
	}
	return config
}

func TestAccAWSPrivateEndpointConnection(t *testing.T) {
	nameSuffix := randomNameSuffix()
	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		ExternalProviders: map[string]resource.ExternalProvider{
			"aws": {Source: "hashicorp/aws", VersionConstraint: awsProviderVersion},
		},
		Steps: []resource.TestStep{
			{
				Config: awsPrivateEndpointConnectionConfig(nameSuffix, "account"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrPair("f5ads_aws_private_endpoint_connection.first", "deployment_id", "f5ads_deployment.test", "id"),
					resource.TestCheckResourceAttrPair("f5ads_aws_private_endpoint_connection.first", "endpoint_id", "data.aws_caller_identity.current", "account_id"),
					resource.TestCheckResourceAttrSet("f5ads_aws_private_endpoint_connection.first", "id"),
				),
			},
			{
				ResourceName:      "f5ads_aws_private_endpoint_connection.first",
				ImportState:       true,
				ImportStateVerify: true,
			},
			{
				Config: awsPrivateEndpointConnectionConfig(nameSuffix, ""),
			},
			{
				Config: awsPrivateEndpointConnectionConfig(nameSuffix, "endpoint"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrPair("f5ads_aws_private_endpoint_connection.first", "deployment_id", "f5ads_deployment.test", "id"),
					resource.TestCheckResourceAttrPair("f5ads_aws_private_endpoint_connection.first", "endpoint_id", "aws_vpc_endpoint.first", "id"),
					resource.TestCheckResourceAttrSet("f5ads_aws_private_endpoint_connection.first", "id"),
					resource.TestCheckResourceAttrPair("f5ads_aws_private_endpoint_connection.second", "deployment_id", "f5ads_deployment.test", "id"),
					resource.TestCheckResourceAttrPair("f5ads_aws_private_endpoint_connection.second", "endpoint_id", "aws_vpc_endpoint.second", "id"),
					resource.TestCheckResourceAttrSet("f5ads_aws_private_endpoint_connection.second", "id"),
				),
			},
			{
				ResourceName:      "f5ads_aws_private_endpoint_connection.first",
				ImportState:       true,
				ImportStateVerify: true,
			},
			{
				ResourceName:      "f5ads_aws_private_endpoint_connection.second",
				ImportState:       true,
				ImportStateVerify: true,
			},
			{
				Config: awsPrivateEndpointConnectionConfig(nameSuffix, ""),
			},
		},
	})
}
