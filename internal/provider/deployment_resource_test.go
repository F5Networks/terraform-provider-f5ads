package provider

import (
	"fmt"
	"os"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/compare"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
)

func googleCloudManagedPublicEndpointDeployment(nameSuffix int) string {
	return fmt.Sprintf(
		`
%s

%s

%s

resource "terraform_data" "acl" {
  input = [{
    source_prefixes = ["0.0.0.0/0"]
    port_range      = "80"
    protocol        = "tcp"
  }]
}

resource "f5ads_deployment" "test" {
  name = "nginxacc-%[4]d"
  description = "Acceptance test for nginxacc-%[4]d"
  capacity = 10
  nginx_config_id = f5ads_configuration.test.id
  nginx_config_version_id = f5ads_configuration.test.latest_version_id
  google_cloud_properties = {
	region = "us-east1"
	network_attachment = google_compute_network_attachment.default.id
	frontend = {
	  managed_public_endpoint = {
		acl = terraform_data.acl.output
	  }
	}
  }
}
`, baseGcpConfig(nameSuffix), providerConfig, baseNginxConfig(), nameSuffix)
}

func googleCloudPrivateEndpointDeployment(nameSuffix int) string {
	return fmt.Sprintf(
		`
%s

%s

%s

resource "f5ads_deployment" "test" {
  name = "nginxacc-%[4]d"
  description = "Acceptance test for nginxacc-%[4]d"
  capacity = 10
  nginx_config_id = f5ads_configuration.test.id
  nginx_config_version_id = f5ads_configuration.test.latest_version_id
  google_cloud_properties = {
	region = "us-east1"
	network_attachment = google_compute_network_attachment.default.id
	frontend = {
	  private_endpoint = {}
	}
  }
}
`, baseGcpConfig(nameSuffix), providerConfig, baseNginxConfig(), nameSuffix)
}

func googleCloudPrivateEndpointDeploymentUpdateAcceptList(nameSuffix int, gcpProject string) string {
	return fmt.Sprintf(
		`
%s

%s

%s

resource "terraform_data" "accept_list" {
  input = ["%[5]s"]
}

resource "f5ads_deployment" "test" {
  name = "nginxacc-%[4]d"
  description = "Acceptance test for nginxacc-%[4]d"
  capacity = 10
  nginx_config_id = f5ads_configuration.test.id
  nginx_config_version_id = f5ads_configuration.test.latest_version_id
  google_cloud_properties = {
	region = "us-east1"
	network_attachment = google_compute_network_attachment.default.id
	frontend = {
	  private_endpoint = {
		service_attachment_accept_list = terraform_data.accept_list.output
	  }
	}
  }
}
`, baseGcpConfig(nameSuffix), providerConfig, baseNginxConfig(), nameSuffix, gcpProject)
}

func googleCloudManagedPublicEndpointDeploymentUpdateCapacity(nameSuffix int) string {
	return fmt.Sprintf(
		`
%s

%s

%s

resource "f5ads_deployment" "test" {
  name = "nginxacc-%[4]d"
  description = "Acceptance test for nginxacc-%[4]d"
  capacity = 20
  nginx_config_id = f5ads_configuration.test.id
  nginx_config_version_id = f5ads_configuration.test.latest_version_id
  google_cloud_properties = {
	  region = "us-east1"
	network_attachment = google_compute_network_attachment.default.id
	frontend = {
	  managed_public_endpoint = {
		acl = [
		  {
			source_prefixes = [
			  "0.0.0.0/0",
			]
			port_range = "80"
			protocol = "tcp"
		  }
		]
	  }
	}
  }
}
`, baseGcpConfig(nameSuffix), providerConfig, baseNginxConfig(), nameSuffix)
}

func googleCloudManagedPublicEndpointDeploymentUpdateIdentityAndObservability(nameSuffix int) string {
	return fmt.Sprintf(
		`
%s

%s

%s

resource "f5ads_deployment" "test" {
  name = "nginxacc-%[4]d"
  description = "Acceptance test for nginxacc-%[4]d"
  capacity = 10
  nginx_config_id = f5ads_configuration.test.id
  nginx_config_version_id = f5ads_configuration.test.latest_version_id
  google_cloud_properties = {
	region = "us-east1"
	network_attachment = google_compute_network_attachment.default.id
	identity = {
	  workload_identity_pool_provider_name = "projects/my-project/locations/global/workloadIdentityPools/my-pool/providers/my-provider"
	}
	log_project_id = "my-log-project"
	metric_project_id = "my-metric-project"
	frontend = {
	  managed_public_endpoint = {
		acl = [
		  {
			source_prefixes = [
			  "0.0.0.0/0",
			]
			port_range = "80"
			protocol = "tcp"
		  }
		]
	  }
	}
  }
}
`, baseGcpConfig(nameSuffix), providerConfig, baseNginxConfig(), nameSuffix)
}

func googleCloudManagedPublicEndpointDeploymentUpdateWaf(nameSuffix int) string {
	return fmt.Sprintf(
		`
%s

%s

%s

resource "f5ads_deployment" "test" {
  name = "nginxacc-%[4]d"
  description = "Acceptance test for nginxacc-%[4]d"
  capacity = 10
  nginx_config_id = f5ads_configuration.test.id
  nginx_config_version_id = f5ads_configuration.test.latest_version_id
  waf_enabled = true
  google_cloud_properties = {
	region = "us-east1"
	network_attachment = google_compute_network_attachment.default.id
	identity = {
	  workload_identity_pool_provider_name = "projects/my-project/locations/global/workloadIdentityPools/my-pool/providers/my-provider"
	}
	log_project_id = "my-log-project"
	metric_project_id = "my-metric-project"
	frontend = {
	  managed_public_endpoint = {
		acl = [
		  {
			source_prefixes = [
			  "0.0.0.0/0",
			]
			port_range = "80"
			protocol = "tcp"
		  }
		]
	  }
	}
  }
}
`, baseGcpConfig(nameSuffix), providerConfig, baseNginxConfig(), nameSuffix)
}

func TestAccDeploymentResourceGoogleManagedPublicEndpoint(t *testing.T) {
	nameSuffix := randomNameSuffix()
	gcpProject := os.Getenv("GOOGLE_PROJECT")
	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		ExternalProviders: map[string]resource.ExternalProvider{
			"google": {
				Source:            "hashicorp/google",
				VersionConstraint: googleProviderVersion,
			},
		},
		Steps: []resource.TestStep{
			{
				Config: googleCloudManagedPublicEndpointDeployment(nameSuffix),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectUnknownValue("f5ads_deployment.test", tfjsonpath.New("google_cloud_properties").
							AtMapKey("frontend").AtMapKey("managed_public_endpoint").AtMapKey("acl")),
					},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("f5ads_deployment.test", "name", fmt.Sprintf("nginxacc-%d", nameSuffix)),
					resource.TestCheckResourceAttr("f5ads_deployment.test", "description", fmt.Sprintf("Acceptance test for nginxacc-%d", nameSuffix)),
					resource.TestCheckResourceAttrSet("f5ads_deployment.test", "nginx_version"),
					resource.TestCheckResourceAttr("f5ads_deployment.test", "capacity", "10"),
					resource.TestCheckNoResourceAttr("f5ads_deployment.test", "waf_enabled"),
					resource.TestCheckNoResourceAttr("f5ads_deployment.test", "waf_version"),
					resource.TestCheckResourceAttr("f5ads_deployment.test", "google_cloud_properties.region", "us-east1"),
					resource.TestCheckResourceAttrSet("f5ads_deployment.test", "google_cloud_properties.project_id"),
					resource.TestCheckResourceAttr(
						"f5ads_deployment.test",
						"google_cloud_properties.network_attachment",
						fmt.Sprintf("projects/%s/regions/us-east1/networkAttachments/nginxacc-na-%d", gcpProject, nameSuffix),
					),
					resource.TestCheckResourceAttr("f5ads_deployment.test", "google_cloud_properties.frontend.managed_public_endpoint.acl.#", "1"),
					resource.TestCheckResourceAttrSet("f5ads_deployment.test", "id"),
					resource.TestCheckResourceAttrSet("f5ads_deployment.test", "google_cloud_properties.frontend.managed_public_endpoint.service_endpoint"),
				),
			},
			{
				ResourceName:      "f5ads_deployment.test",
				ImportState:       true,
				ImportStateVerify: true,
				// network_attachment is not populated on import.
				ImportStateVerifyIgnore: []string{"google_cloud_properties.network_attachment"},
			},
			{
				Config: googleCloudManagedPublicEndpointDeploymentUpdateCapacity(nameSuffix),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectKnownValue("f5ads_deployment.test", tfjsonpath.New("waf_version"), knownvalue.Null()),
						plancheck.ExpectKnownValue("f5ads_deployment.test", tfjsonpath.New("private_link_service_endpoint_name"), knownvalue.Null()),
					},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("f5ads_deployment.test", "name", fmt.Sprintf("nginxacc-%d", nameSuffix)),
					resource.TestCheckResourceAttr("f5ads_deployment.test", "capacity", "20"),
					resource.TestCheckResourceAttr("f5ads_deployment.test", "google_cloud_properties.region", "us-east1"),
					resource.TestCheckResourceAttr(
						"f5ads_deployment.test",
						"google_cloud_properties.network_attachment",
						fmt.Sprintf("projects/%s/regions/us-east1/networkAttachments/nginxacc-na-%d", gcpProject, nameSuffix),
					),
					resource.TestCheckResourceAttr("f5ads_deployment.test", "google_cloud_properties.frontend.managed_public_endpoint.acl.#", "1"),
				),
			},
			{
				Config: googleCloudManagedPublicEndpointDeploymentUpdateIdentityAndObservability(nameSuffix),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("f5ads_deployment.test", "name", fmt.Sprintf("nginxacc-%d", nameSuffix)),
					resource.TestCheckResourceAttr("f5ads_deployment.test", "google_cloud_properties.identity.workload_identity_pool_provider_name", "projects/my-project/locations/global/workloadIdentityPools/my-pool/providers/my-provider"),
					resource.TestCheckResourceAttrSet("f5ads_deployment.test", "google_cloud_properties.identity.f5ads_service_account_unique_id"),
					resource.TestCheckResourceAttr("f5ads_deployment.test", "google_cloud_properties.log_project_id", "my-log-project"),
					resource.TestCheckResourceAttr("f5ads_deployment.test", "google_cloud_properties.metric_project_id", "my-metric-project"),
					resource.TestCheckResourceAttr(
						"f5ads_deployment.test",
						"google_cloud_properties.network_attachment",
						fmt.Sprintf("projects/%s/regions/us-east1/networkAttachments/nginxacc-na-%d", gcpProject, nameSuffix),
					),
					resource.TestCheckResourceAttr("f5ads_deployment.test", "google_cloud_properties.frontend.managed_public_endpoint.acl.#", "1"),
				),
			},
			{
				Config: googleCloudManagedPublicEndpointDeploymentUpdateWaf(nameSuffix),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("f5ads_deployment.test", "waf_enabled", "true"),
				),
			},
		},
	})
}

func awsManagedPublicEndpointDeployment(nameSuffix int) string {
	return fmt.Sprintf(
		`
%s

%s

variable "allowed_source_prefixes" {
  type    = list(string)
  default = ["0.0.0.0/0"]
}

resource "terraform_data" "source_prefixes" {
  input = var.allowed_source_prefixes
}

resource "f5ads_deployment" "test" {
  name = "nginxacc-%[3]d"
  capacity = 10
  nginx_config_id = f5ads_configuration.test.id
  nginx_config_version_id = f5ads_configuration.test.latest_version_id
  aws_cloud_properties = {
	region = "us-east-1"
	ipv4_cidr_block = "10.0.0.0/24"
	frontend = {
	  managed_public_endpoint = {
		acl = [
		  {
			source_prefixes = terraform_data.source_prefixes.output
			port_range = "80"
			protocol = "tcp"
		  }
		]
	  }
	}
  }
}
`, providerConfig, baseNginxConfig(), nameSuffix)
}

func awsManagedPublicEndpointDeploymentWithDescription(nameSuffix int) string {
	return fmt.Sprintf(
		`
%s

%s

resource "f5ads_deployment" "test" {
  name = "nginxacc-%[3]d"
  description = "Acceptance test for nginxacc-%[3]d"
  capacity = 10
  nginx_config_id = f5ads_configuration.test.id
  nginx_config_version_id = f5ads_configuration.test.latest_version_id
  aws_cloud_properties = {
	region = "us-east-1"
	ipv4_cidr_block = "10.0.0.0/24"
	frontend = {
	  managed_public_endpoint = {
		acl = [
		  {
			source_prefixes = [
			  "0.0.0.0/0",
			]
			port_range = "80"
			protocol = "tcp"
		  }
		]
	  }
	}
  }
}
`, providerConfig, baseNginxConfig(), nameSuffix)
}

func awsManagedPublicEndpointDeploymentUpdateCapacity(nameSuffix int) string {
	return fmt.Sprintf(
		`
%s

%s

resource "f5ads_deployment" "test" {
  name = "nginxacc-%[3]d"
  capacity = 20
  nginx_config_id = f5ads_configuration.test.id
  nginx_config_version_id = f5ads_configuration.test.latest_version_id
  aws_cloud_properties = {
	region = "us-east-1"
	ipv4_cidr_block = "10.0.0.0/24"
	frontend = {
	  managed_public_endpoint = {
		acl = [
		  {
			source_prefixes = [
			  "0.0.0.0/0",
			]
			port_range = "80"
			protocol = "tcp"
		  }
		]
	  }
	}
  }
}
`, providerConfig, baseNginxConfig(), nameSuffix)
}

func awsManagedPublicEndpointDeploymentUpdateWaf(nameSuffix int) string {
	return fmt.Sprintf(
		`
%s

%s

resource "f5ads_deployment" "test" {
  name = "nginxacc-%[3]d"
  capacity = 20
  nginx_config_id = f5ads_configuration.test.id
  nginx_config_version_id = f5ads_configuration.test.latest_version_id
  waf_enabled = true
  aws_cloud_properties = {
	region = "us-east-1"
	ipv4_cidr_block = "10.0.0.0/24"
	frontend = {
	  managed_public_endpoint = {
		acl = [
		  {
			source_prefixes = [
			  "0.0.0.0/0",
			]
			port_range = "80"
			protocol = "tcp"
		  }
		]
	  }
	}
  }
}
`, providerConfig, baseNginxConfig(), nameSuffix)
}

func awsManagedPublicEndpointDeploymentUpdateIdentity(nameSuffix int, customerRoleArn string) string {
	return fmt.Sprintf(
		`
%s

%s

resource "f5ads_deployment" "test" {
  name = "nginxacc-%[3]d"
  capacity = 20
  nginx_config_id = f5ads_configuration.test.id
  nginx_config_version_id = f5ads_configuration.test.latest_version_id
  waf_enabled = true
  aws_cloud_properties = {
	region = "us-east-1"
	ipv4_cidr_block = "10.0.0.0/24"
	identity = {
	  customer_role_arn = "%s"
	}
	frontend = {
	  managed_public_endpoint = {
		acl = [
		  {
			source_prefixes = [
			  "0.0.0.0/0",
			]
			port_range = "80"
			protocol = "tcp"
		  }
		]
	  }
	}
  }
}
`, providerConfig, baseNginxConfig(), nameSuffix, customerRoleArn)
}

func awsManagedPublicEndpointDeploymentRemoveIdentity(nameSuffix int) string {
	return fmt.Sprintf(
		`
%s

%s

resource "f5ads_deployment" "test" {
  name = "nginxacc-%[3]d"
  capacity = 20
  nginx_config_id = f5ads_configuration.test.id
  nginx_config_version_id = f5ads_configuration.test.latest_version_id
  waf_enabled = true
  aws_cloud_properties = {
	region = "us-east-1"
	ipv4_cidr_block = "10.0.0.0/24"
	frontend = {
	  managed_public_endpoint = {
		acl = [
		  {
			source_prefixes = [
			  "0.0.0.0/0",
			]
			port_range = "80"
			protocol = "tcp"
		  }
		]
	  }
	}
  }
}
`, providerConfig, baseNginxConfig(), nameSuffix)
}

func TestAccDeploymentResourceAWSManagedPublicEndpoint(t *testing.T) {
	nameSuffix := randomNameSuffix()
	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: awsManagedPublicEndpointDeployment(nameSuffix),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectUnknownValue("f5ads_deployment.test", tfjsonpath.New("aws_cloud_properties").
							AtMapKey("frontend").AtMapKey("managed_public_endpoint").AtMapKey("acl").
							AtSliceIndex(0).AtMapKey("source_prefixes")),
					},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrPair("f5ads_deployment.test", "nginx_config_id", "f5ads_configuration.test", "id"),
					resource.TestCheckResourceAttrPair("f5ads_deployment.test", "nginx_config_version_id", "f5ads_configuration.test", "latest_version_id"),
					resource.TestCheckResourceAttr("f5ads_deployment.test", "name", fmt.Sprintf("nginxacc-%d", nameSuffix)),
					resource.TestCheckResourceAttr("f5ads_deployment.test", "capacity", "10"),
					resource.TestCheckNoResourceAttr("f5ads_deployment.test", "description"),
					resource.TestCheckNoResourceAttr("f5ads_deployment.test", "waf_enabled"),
					resource.TestCheckNoResourceAttr("f5ads_deployment.test", "waf_version"),
					resource.TestCheckResourceAttr("f5ads_deployment.test", "cloud", "aws"),
					resource.TestCheckResourceAttr("f5ads_deployment.test", "aws_cloud_properties.region", "us-east-1"),
					resource.TestCheckResourceAttr("f5ads_deployment.test", "aws_cloud_properties.ipv4_cidr_block", "10.0.0.0/24"),
					resource.TestCheckResourceAttrSet("f5ads_deployment.test", "aws_cloud_properties.vpc_id"),
					resource.TestCheckResourceAttrSet("f5ads_deployment.test", "aws_cloud_properties.account_id"),
					resource.TestCheckResourceAttr("f5ads_deployment.test", "aws_cloud_properties.frontend.managed_public_endpoint.acl.#", "1"),
					resource.TestCheckResourceAttrSet("f5ads_deployment.test", "id"),
					resource.TestCheckResourceAttrSet("f5ads_deployment.test", "aws_cloud_properties.frontend.managed_public_endpoint.service_endpoint"),
				),
			},
			{
				ResourceName:      "f5ads_deployment.test",
				ImportState:       true,
				ImportStateVerify: true,
			},
			{
				Config: awsManagedPublicEndpointDeploymentWithDescription(nameSuffix),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("f5ads_deployment.test", "description", fmt.Sprintf("Acceptance test for nginxacc-%d", nameSuffix)),
				),
			},
			{
				Config: awsManagedPublicEndpointDeployment(nameSuffix),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckNoResourceAttr("f5ads_deployment.test", "description"),
				),
			},
			{
				Config: awsManagedPublicEndpointDeploymentUpdateCapacity(nameSuffix),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrPair("f5ads_deployment.test", "nginx_config_id", "f5ads_configuration.test", "id"),
					resource.TestCheckResourceAttrPair("f5ads_deployment.test", "nginx_config_version_id", "f5ads_configuration.test", "latest_version_id"),
					resource.TestCheckResourceAttr("f5ads_deployment.test", "name", fmt.Sprintf("nginxacc-%d", nameSuffix)),
					resource.TestCheckResourceAttr("f5ads_deployment.test", "capacity", "20"),
					resource.TestCheckResourceAttr("f5ads_deployment.test", "aws_cloud_properties.region", "us-east-1"),
					resource.TestCheckResourceAttr("f5ads_deployment.test", "aws_cloud_properties.ipv4_cidr_block", "10.0.0.0/24"),
					resource.TestCheckResourceAttr("f5ads_deployment.test", "aws_cloud_properties.frontend.managed_public_endpoint.acl.#", "1"),
				),
			},
			{
				Config: awsManagedPublicEndpointDeploymentUpdateWaf(nameSuffix),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrPair("f5ads_deployment.test", "nginx_config_id", "f5ads_configuration.test", "id"),
					resource.TestCheckResourceAttrPair("f5ads_deployment.test", "nginx_config_version_id", "f5ads_configuration.test", "latest_version_id"),
					resource.TestCheckResourceAttr("f5ads_deployment.test", "waf_enabled", "true"),
					resource.TestCheckNoResourceAttr("f5ads_deployment.test", "aws_cloud_properties.identity"),
				),
			},
			{
				Config: awsManagedPublicEndpointDeploymentUpdateIdentity(nameSuffix, "arn:aws:iam::123456789012:role/F5-ADS-CloudWatch-Role"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(
						"f5ads_deployment.test",
						"aws_cloud_properties.identity.customer_role_arn",
						"arn:aws:iam::123456789012:role/F5-ADS-CloudWatch-Role",
					),
				),
			},
			{
				Config: awsManagedPublicEndpointDeploymentUpdateIdentity(nameSuffix, "arn:aws:iam::123456789012:role/F5-ADS-SecretsManager-Role"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(
						"f5ads_deployment.test",
						"aws_cloud_properties.identity.customer_role_arn",
						"arn:aws:iam::123456789012:role/F5-ADS-SecretsManager-Role",
					),
				),
			},
			{
				Config: awsManagedPublicEndpointDeploymentRemoveIdentity(nameSuffix),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckNoResourceAttr("f5ads_deployment.test", "aws_cloud_properties.identity"),
				),
			},
		},
	})
}

// awsCloudWatchMonitoringConfig creates the CloudWatch log groups that the deployment exports to,
// plus a deployment with the given monitoring block.
func awsCloudWatchMonitoringConfig(nameSuffix int, roleArn, monitoring string) string {
	const region = "us-east-2"
	return fmt.Sprintf(`
%[1]s

%[2]s

%[3]s

resource "aws_cloudwatch_log_group" "logs" {
  name              = "nginxacc-logs-%[4]d"
  retention_in_days = 1
  tags = {
    Name = "nginxacc-logs-%[4]d"
  }
}

resource "aws_cloudwatch_log_group" "metrics" {
  name              = "nginxacc-metrics-%[4]d"
  retention_in_days = 1
  tags = {
    Name = "nginxacc-metrics-%[4]d"
  }
}

resource "f5ads_deployment" "test" {
  name                    = "nginxacc-%[4]d"
  capacity                = 10
  nginx_config_id         = f5ads_configuration.test.id
  nginx_config_version_id = f5ads_configuration.test.latest_version_id
  aws_cloud_properties = {
    region          = %[7]q
    ipv4_cidr_block = "10.0.0.0/24"
    identity = {
      customer_role_arn = %[5]q
    }
    frontend = {
      managed_public_endpoint = {
        acl = [
          {
            source_prefixes = ["0.0.0.0/0"]
            port_range      = "80"
            protocol        = "tcp"
          }
        ]
      }
    }
    %[6]s
  }
}
`, providerConfig, baseNginxConfig(), awsAcceptanceProviderConfig(region), nameSuffix, roleArn, monitoring, region)
}

const awsMonitoringLogsAndMetrics = `monitoring = {
      logs = {
        cloudwatch_group = aws_cloudwatch_log_group.logs.name
      }
      metrics = {
        cloudwatch_group = aws_cloudwatch_log_group.metrics.name
      }
    }`

const awsMonitoringGroupsSwapped = `monitoring = {
      logs = {
        cloudwatch_group = aws_cloudwatch_log_group.metrics.name
      }
      metrics = {
        cloudwatch_group = aws_cloudwatch_log_group.logs.name
      }
    }`

const awsMonitoringLogsOnly = `monitoring = {
      logs = {
        cloudwatch_group = aws_cloudwatch_log_group.logs.name
      }
    }`

func TestAccDeploymentResourceAWSCloudWatchMonitoring(t *testing.T) {
	nameSuffix := randomNameSuffix()
	roleArn := os.Getenv("AWS_LOGGING_ROLE_ARN")
	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		ExternalProviders: map[string]resource.ExternalProvider{
			"aws": {Source: "hashicorp/aws", VersionConstraint: "~> 6.0"},
		},
		Steps: []resource.TestStep{
			// Create with logs and metrics export enabled.
			{
				Config: awsCloudWatchMonitoringConfig(nameSuffix, roleArn, awsMonitoringLogsAndMetrics),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("aws_cloudwatch_log_group.logs", "tags.Name", fmt.Sprintf("nginxacc-logs-%d", nameSuffix)),
					resource.TestCheckResourceAttr("aws_cloudwatch_log_group.metrics", "tags.Name", fmt.Sprintf("nginxacc-metrics-%d", nameSuffix)),
					resource.TestCheckResourceAttr("f5ads_deployment.test", "cloud", "aws"),
					resource.TestCheckResourceAttr("f5ads_deployment.test", "aws_cloud_properties.region", "us-east-2"),
					resource.TestCheckResourceAttr("f5ads_deployment.test", "aws_cloud_properties.identity.customer_role_arn", roleArn),
					resource.TestCheckResourceAttrPair("f5ads_deployment.test", "aws_cloud_properties.monitoring.logs.cloudwatch_group", "aws_cloudwatch_log_group.logs", "name"),
					resource.TestCheckResourceAttrPair("f5ads_deployment.test", "aws_cloud_properties.monitoring.metrics.cloudwatch_group", "aws_cloudwatch_log_group.metrics", "name"),
					resource.TestCheckResourceAttrSet("f5ads_deployment.test", "id"),
				),
			},
			{
				ResourceName:      "f5ads_deployment.test",
				ImportState:       true,
				ImportStateVerify: true,
			},
			{
				Config: awsCloudWatchMonitoringConfig(nameSuffix, roleArn, awsMonitoringGroupsSwapped),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrPair("f5ads_deployment.test", "aws_cloud_properties.monitoring.logs.cloudwatch_group", "aws_cloudwatch_log_group.metrics", "name"),
					resource.TestCheckResourceAttrPair("f5ads_deployment.test", "aws_cloud_properties.monitoring.metrics.cloudwatch_group", "aws_cloudwatch_log_group.logs", "name"),
				),
			},
			// Logs only, metrics export disabled by omission.
			{
				Config: awsCloudWatchMonitoringConfig(nameSuffix, roleArn, awsMonitoringLogsOnly),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrPair("f5ads_deployment.test", "aws_cloud_properties.monitoring.logs.cloudwatch_group", "aws_cloudwatch_log_group.logs", "name"),
					resource.TestCheckNoResourceAttr("f5ads_deployment.test", "aws_cloud_properties.monitoring.metrics"),
				),
			},
			{
				ResourceName:      "f5ads_deployment.test",
				ImportState:       true,
				ImportStateVerify: true,
			},
			// Removing the monitoring block disables telemetry export.
			{
				Config: awsCloudWatchMonitoringConfig(nameSuffix, roleArn, ""),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckNoResourceAttr("f5ads_deployment.test", "aws_cloud_properties.monitoring"),
				),
			},
		},
	})
}

func TestAccDeploymentResourceGooglePrivateEndpoint(t *testing.T) {
	nameSuffix := randomNameSuffix()
	gcpProject := os.Getenv("GOOGLE_PROJECT")
	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		ExternalProviders: map[string]resource.ExternalProvider{
			"google": {
				Source:            "hashicorp/google",
				VersionConstraint: googleProviderVersion,
			},
		},
		Steps: []resource.TestStep{
			{
				Config: googleCloudPrivateEndpointDeployment(nameSuffix),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("f5ads_deployment.test", "name", fmt.Sprintf("nginxacc-%d", nameSuffix)),
					resource.TestCheckResourceAttr("f5ads_deployment.test", "description", fmt.Sprintf("Acceptance test for nginxacc-%d", nameSuffix)),
					resource.TestCheckResourceAttrSet("f5ads_deployment.test", "google_cloud_properties.frontend.private_endpoint.service_attachment"),
					resource.TestCheckNoResourceAttr("f5ads_deployment.test", "google_cloud_properties.frontend.private_endpoint.service_attachment_accept_list"),
				),
			},
			{
				ResourceName:      "f5ads_deployment.test",
				ImportState:       true,
				ImportStateVerify: true,
				// network_attachment is not populated on import.
				ImportStateVerifyIgnore: []string{"google_cloud_properties.network_attachment"},
			},
			{
				Config: googleCloudPrivateEndpointDeploymentUpdateAcceptList(nameSuffix, gcpProject),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectUnknownValue("f5ads_deployment.test", tfjsonpath.New("google_cloud_properties").
							AtMapKey("frontend").AtMapKey("private_endpoint").AtMapKey("service_attachment_accept_list")),
					},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("f5ads_deployment.test", "google_cloud_properties.frontend.private_endpoint.service_attachment_accept_list.#", "1"),
					resource.TestCheckResourceAttr("f5ads_deployment.test", "google_cloud_properties.frontend.private_endpoint.service_attachment_accept_list.0", gcpProject),
				),
			},
		},
	})
}

func googleCloudDeploymentWithoutFrontendEndpoint() string {
	return fmt.Sprintf(
		`
%s

%s

%s

resource "f5ads_deployment" "test" {
  name = "nginxacc-without-frontend"
  capacity = 10
  nginx_config_id = f5ads_configuration.test.id
  nginx_config_version_id = f5ads_configuration.test.latest_version_id
  google_cloud_properties = {
	region = "us-east1"
	network_attachment = google_compute_network_attachment.default.id
	frontend = {
	}
  }
}
`, baseGcpConfig(1), providerConfig, baseNginxConfig())
}

func googleCloudDeploymentWithBothFrontendEndpoints() string {
	return fmt.Sprintf(
		`
%s

%s

%s

resource "f5ads_deployment" "test" {
  name = "nginxacc-with-both-frontends"
  capacity = 10
  nginx_config_id = f5ads_configuration.test.id
  nginx_config_version_id = f5ads_configuration.test.latest_version_id
  google_cloud_properties = {
	region = "us-east1"
	network_attachment = google_compute_network_attachment.default.id
	frontend = {
	  managed_public_endpoint = {
		acl = []
	  }
	  private_endpoint = {}
	}
  }
}
`, baseGcpConfig(1), providerConfig, baseNginxConfig())
}

func deploymentWithoutCloudProperties() string {
	return fmt.Sprintf(
		`
%s

%s

resource "f5ads_deployment" "test" {
  name                    = "nginxacc-without-cloud"
  capacity                = 10
  nginx_config_id         = f5ads_configuration.test.id
  nginx_config_version_id = f5ads_configuration.test.latest_version_id
}
`, providerConfig, baseNginxConfig())
}

func deploymentWithBothCloudProperties() string {
	return fmt.Sprintf(
		`
%s

%s

resource "f5ads_deployment" "test" {
  name                    = "nginxacc-with-both-clouds"
  capacity                = 10
  nginx_config_id         = f5ads_configuration.test.id
  nginx_config_version_id = f5ads_configuration.test.latest_version_id

  google_cloud_properties = {
    region             = "us-east1"
    network_attachment = "projects/my-project/regions/us-east1/networkAttachments/my-network-attachment"
    frontend = {
      managed_public_endpoint = {
        acl = []
      }
    }
  }

  aws_cloud_properties = {
    region          = "us-east-1"
    ipv4_cidr_block = "10.0.0.0/24"
    frontend = {
      managed_public_endpoint = {
        acl = []
      }
    }
  }
}
`, providerConfig, baseNginxConfig())
}

func TestAccDeploymentResourceCloudExclusivityValidation(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:      deploymentWithoutCloudProperties(),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`Either google_cloud_properties or aws_cloud_properties must be specified`),
			},
			{
				Config:      deploymentWithBothCloudProperties(),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`Only one of google_cloud_properties or aws_cloud_properties can be specified`),
			},
		},
	})
}
func awsDeploymentWithMonitoringWithoutIdentity() string {
	return fmt.Sprintf(`
%s

%s

resource "f5ads_deployment" "test" {
  name                    = "nginxacc-monitoring-no-identity"
  capacity                = 10
  nginx_config_id         = f5ads_configuration.test.id
  nginx_config_version_id = f5ads_configuration.test.latest_version_id

  aws_cloud_properties = {
    region          = "us-east-1"
    ipv4_cidr_block = "10.0.0.0/24"
    frontend = {
      managed_public_endpoint = {
        acl = []
      }
    }
    monitoring = {
      logs = {
        cloudwatch_group = "/f5ads/acc/logs"
      }
      metrics = {
        cloudwatch_group = "/f5ads/acc/metrics"
      }
    }
  }
}
`, providerConfig, baseNginxConfig())
}

func TestAccDeploymentResourceAWSMonitoringValidation(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:      awsDeploymentWithMonitoringWithoutIdentity(),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`monitoring\.logs requires\s+identity\.customer_role_arn`),
			},
			{
				Config:      awsDeploymentWithMonitoringWithoutIdentity(),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`monitoring\.metrics requires\s+identity\.customer_role_arn`),
			},
		},
	})
}

func googleCloudDeploymentWithUnknownIdentity() string {
	return fmt.Sprintf(`
%s

%s

resource "terraform_data" "identity" {
  input = "projects/my-project/locations/global/workloadIdentityPools/my-pool/providers/my-provider"
}

resource "f5ads_deployment" "test" {
  name = "nginxacc-unknown-identity"
  capacity = 10
  nginx_config_id = f5ads_configuration.test.id
  nginx_config_version_id = f5ads_configuration.test.latest_version_id
  google_cloud_properties = {
	region = "us-east1"
	network_attachment = "projects/my-project/regions/us-east1/networkAttachments/my-na"
	identity = terraform_data.identity.output != "" ? {
	  workload_identity_pool_provider_name = terraform_data.identity.output
	} : null
	frontend = {
	  managed_public_endpoint = {
		acl = []
	  }
	}
  }
}
`, providerConfig, baseNginxConfig())
}

func TestAccDeploymentResourceGoogleFrontendValidation(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		ExternalProviders: map[string]resource.ExternalProvider{
			"google": {
				Source:            "hashicorp/google",
				VersionConstraint: googleProviderVersion,
			},
		},
		Steps: []resource.TestStep{
			{
				Config:      googleCloudDeploymentWithoutFrontendEndpoint(),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`Either managed_public_endpoint or private_endpoint must be specified within\s*the frontend block of google_cloud_properties`),
			},
			{
				Config:      googleCloudDeploymentWithBothFrontendEndpoints(),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`Only one of managed_public_endpoint or private_endpoint can be specified\s*within the frontend block of google_cloud_properties`),
			},
			{
				// Unknown conditional identity object must plan without a conversion error.
				Config:             googleCloudDeploymentWithUnknownIdentity(),
				PlanOnly:           true,
				ExpectNonEmptyPlan: true,
			},
		},
	})
}

// awsTransitGatewayOnCreateConfig shares a new gateway with every F5 ADS deployment account,
// then creates a deployment attached to it and accepts the attachment.
func awsTransitGatewayOnCreateConfig(nameSuffix int, deploymentAccountIDs string, capacity int) string {
	const region = "us-west-2"
	return fmt.Sprintf(`
%[1]s
%[2]s
%[3]s

resource "aws_ec2_transit_gateway" "test" {
  tags = { Name = "nginxacc-tgw-%[4]d" }
}

resource "aws_ram_resource_share" "test" {
  name                      = "nginxacc-tgw-%[4]d"
  allow_external_principals = true
  tags = {
    Name = "nginxacc-tgw-%[4]d"
  }
}

resource "aws_ram_resource_association" "test" {
  resource_arn       = aws_ec2_transit_gateway.test.arn
  resource_share_arn = aws_ram_resource_share.test.arn
}

# The deployment account is assigned by F5 ADS on create, so share with all of them up front.
# count is used because the test framework does not support for_each instances.
locals {
  deployment_account_ids = distinct([for id in split(",", %[6]q) : trimspace(id) if trimspace(id) != ""])
}

resource "aws_ram_principal_association" "deployment_accounts" {
  count              = length(local.deployment_account_ids)
  principal          = local.deployment_account_ids[count.index]
  resource_share_arn = aws_ram_resource_share.test.arn
}

resource "f5ads_deployment" "test" {
  name                    = "nginxacc-%[4]d"
  capacity                = %[7]d
  nginx_config_id         = f5ads_configuration.test.id
  nginx_config_version_id = f5ads_configuration.test.latest_version_id
  aws_cloud_properties = {
    region          = %[5]q
    ipv4_cidr_block = "10.0.0.0/24"
    frontend        = { private_endpoint = {} }
    transit_gateway_vpc_attachment = {
      transit_gateway_id = aws_ec2_transit_gateway.test.id
      resource_share_arn = aws_ram_resource_share.test.arn
    }
  }

  depends_on = [
    aws_ram_resource_association.test,
    aws_ram_principal_association.deployment_accounts,
  ]
}

resource "aws_ec2_transit_gateway_vpc_attachment_accepter" "test" {
  transit_gateway_attachment_id = f5ads_deployment.test.aws_cloud_properties.transit_gateway_vpc_attachment.vpc_attachment_id
}
`, providerConfig, baseNginxConfig(), awsAcceptanceProviderConfig(region), nameSuffix, region, deploymentAccountIDs, capacity)
}

// A create-time attachment needs a gateway shared before the deployment exists.
func TestAccDeploymentResourceAWSTransitGatewayOnCreate(t *testing.T) {
	deploymentAccountIDs := os.Getenv("AWS_DEPLOYMENT_ACCOUNT_IDS")
	if deploymentAccountIDs == "" {
		t.Skip("AWS_DEPLOYMENT_ACCOUNT_IDS is required to share the gateway before create")
	}
	nameSuffix := randomNameSuffix()
	const attachmentPath = "aws_cloud_properties.transit_gateway_vpc_attachment"
	vpcAttachmentIDPath := tfjsonpath.New("aws_cloud_properties").AtMapKey("transit_gateway_vpc_attachment").AtMapKey("vpc_attachment_id")

	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		ExternalProviders: map[string]resource.ExternalProvider{
			"aws": {Source: "hashicorp/aws", VersionConstraint: awsProviderVersion},
		},
		Steps: []resource.TestStep{
			// Create the deployment with the attachment. It is Ready with a pending attachment, which is accepted in the same apply.
			// Leave the attachment in place for the test harness to destroy with the deployment.
			{
				Config: awsTransitGatewayOnCreateConfig(nameSuffix, deploymentAccountIDs, 10),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction("f5ads_deployment.test", plancheck.ResourceActionCreate),
						plancheck.ExpectUnknownValue("f5ads_deployment.test", vpcAttachmentIDPath),
						plancheck.ExpectResourceAction("aws_ec2_transit_gateway_vpc_attachment_accepter.test", plancheck.ResourceActionCreate),
					},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrPair("f5ads_deployment.test", attachmentPath+".transit_gateway_id", "aws_ec2_transit_gateway.test", "id"),
					resource.TestCheckResourceAttrPair("f5ads_deployment.test", attachmentPath+".resource_share_arn", "aws_ram_resource_share.test", "arn"),
					resource.TestMatchResourceAttr("f5ads_deployment.test", attachmentPath+".vpc_attachment_id", regexp.MustCompile(`^tgw-attach-.+`)),
					resource.TestCheckResourceAttrPair("aws_ec2_transit_gateway_vpc_attachment_accepter.test", "transit_gateway_id", "aws_ec2_transit_gateway.test", "id"),
					resource.TestCheckResourceAttrPair("aws_ec2_transit_gateway_vpc_attachment_accepter.test", "id", "f5ads_deployment.test", attachmentPath+".vpc_attachment_id"),
					resource.TestCheckResourceAttrPair("aws_ec2_transit_gateway_vpc_attachment_accepter.test", "vpc_id", "f5ads_deployment.test", "aws_cloud_properties.vpc_id"),
					resource.TestCheckResourceAttrPair("aws_ec2_transit_gateway_vpc_attachment_accepter.test", "vpc_owner_id", "f5ads_deployment.test", "aws_cloud_properties.account_id"),
				),
			},
			{
				ResourceName:      "f5ads_deployment.test",
				ImportState:       true,
				ImportStateVerify: true,
			},
			// An unrelated change (capacity) must keep vpc_attachment_id known, so the accepter does not drift.
			{
				Config:             awsTransitGatewayOnCreateConfig(nameSuffix, deploymentAccountIDs, 20),
				PlanOnly:           true,
				ExpectNonEmptyPlan: true,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PostApplyPreRefresh: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction("f5ads_deployment.test", plancheck.ResourceActionUpdate),
						plancheck.ExpectKnownValue("f5ads_deployment.test", vpcAttachmentIDPath, knownvalue.StringRegexp(regexp.MustCompile(`^tgw-attach-.+`))),
						plancheck.ExpectResourceAction("aws_ec2_transit_gateway_vpc_attachment_accepter.test", plancheck.ResourceActionNoop),
					},
				},
			},
		},
	})
}

const awsTGWShareARN = "aws_ram_resource_share.tgw.arn"

func awsTransitGatewayConfig(nameSuffix int, tgw, shareARNExpr string, capacity int) string {
	const region = "us-west-2"
	attachment, accepter := "", ""
	if tgw != "" {
		attachment = fmt.Sprintf(`transit_gateway_vpc_attachment = {
      resource_share_arn = %s
      transit_gateway_id = aws_ec2_transit_gateway.%s.id
    }`, shareARNExpr, tgw)
		accepter = `
resource "aws_ec2_transit_gateway_vpc_attachment_accepter" "test" {
  transit_gateway_attachment_id = f5ads_deployment.test.aws_cloud_properties.transit_gateway_vpc_attachment.vpc_attachment_id
}
`
	}
	return fmt.Sprintf(`
%[1]s

%[2]s

%[3]s

resource "aws_ec2_transit_gateway" "first" {
  tags = { Name = "nginxacc-tgw-first-%[4]d" }
}

resource "aws_ec2_transit_gateway" "second" {
  tags = { Name = "nginxacc-tgw-second-%[4]d" }
}

resource "aws_ram_resource_share" "tgw" {
  name                      = "nginxacc-tgw-%[4]d"
  allow_external_principals = true
  tags = {
    Name = "nginxacc-tgw-%[4]d"
  }
}

resource "aws_ram_resource_association" "first" {
  resource_arn       = aws_ec2_transit_gateway.first.arn
  resource_share_arn = aws_ram_resource_share.tgw.arn
}

resource "aws_ram_resource_association" "second" {
  resource_arn       = aws_ec2_transit_gateway.second.arn
  resource_share_arn = aws_ram_resource_share.tgw.arn
}

resource "aws_ram_principal_association" "dataplane" {
  principal          = f5ads_deployment.test.aws_cloud_properties.account_id
  resource_share_arn = aws_ram_resource_share.tgw.arn
}

# A second share of the first gateway, used to change only resource_share_arn.
resource "aws_ram_resource_share" "tgw_alt" {
  name                      = "nginxacc-tgw-alt-%[4]d"
  allow_external_principals = true
  tags = {
    Name = "nginxacc-tgw-alt-%[4]d"
  }
}

resource "aws_ram_resource_association" "first_alt" {
  resource_arn       = aws_ec2_transit_gateway.first.arn
  resource_share_arn = aws_ram_resource_share.tgw_alt.arn
}

resource "aws_ram_principal_association" "dataplane_alt" {
  principal          = f5ads_deployment.test.aws_cloud_properties.account_id
  resource_share_arn = aws_ram_resource_share.tgw_alt.arn
}

resource "f5ads_deployment" "test" {
  name                    = "nginxacc-%[4]d"
  capacity                = %[8]d
  nginx_config_id         = f5ads_configuration.test.id
  nginx_config_version_id = f5ads_configuration.test.latest_version_id
  aws_cloud_properties = {
    region          = %[5]q
    ipv4_cidr_block = "10.0.0.0/24"
    frontend = {
      private_endpoint = {}
    }
    %[6]s
  }
}
%[7]s
`, providerConfig, baseNginxConfig(), awsAcceptanceProviderConfig(region), nameSuffix, region, attachment, accepter, capacity)
}

func TestAccDeploymentResourceAWSTransitGateway(t *testing.T) {
	nameSuffix := randomNameSuffix()
	attachmentPath := "aws_cloud_properties.transit_gateway_vpc_attachment"
	vpcAttachmentIDPath := tfjsonpath.New("aws_cloud_properties").AtMapKey("transit_gateway_vpc_attachment").AtMapKey("vpc_attachment_id")
	attachmentIDSame := statecheck.CompareValue(compare.ValuesSame())
	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		ExternalProviders: map[string]resource.ExternalProvider{
			"aws": {Source: "hashicorp/aws", VersionConstraint: awsProviderVersion},
		},
		Steps: []resource.TestStep{
			// Ready deployment without a Transit Gateway; both gateways are shared with its dataplane account.
			{
				Config: awsTransitGatewayConfig(nameSuffix, "", awsTGWShareARN, 10),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckNoResourceAttr("f5ads_deployment.test", attachmentPath),
					resource.TestCheckResourceAttrPair("aws_ram_principal_association.dataplane", "principal", "f5ads_deployment.test", "aws_cloud_properties.account_id"),
				),
			},
			// Attach the existing deployment. It is Ready with a pending attachment, which is accepted in the same apply.
			{
				Config: awsTransitGatewayConfig(nameSuffix, "first", awsTGWShareARN, 10),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction("f5ads_deployment.test", plancheck.ResourceActionUpdate),
						plancheck.ExpectUnknownValue("f5ads_deployment.test", vpcAttachmentIDPath),
					},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrPair("f5ads_deployment.test", attachmentPath+".transit_gateway_id", "aws_ec2_transit_gateway.first", "id"),
					resource.TestCheckResourceAttrPair("f5ads_deployment.test", attachmentPath+".resource_share_arn", "aws_ram_resource_share.tgw", "arn"),
					resource.TestCheckResourceAttrSet("f5ads_deployment.test", attachmentPath+".vpc_attachment_id"),
					resource.TestCheckResourceAttrPair("aws_ec2_transit_gateway_vpc_attachment_accepter.test", "id", "f5ads_deployment.test", attachmentPath+".vpc_attachment_id"),
					resource.TestCheckResourceAttrPair("aws_ec2_transit_gateway_vpc_attachment_accepter.test", "vpc_id", "f5ads_deployment.test", "aws_cloud_properties.vpc_id"),
					resource.TestCheckResourceAttrPair("aws_ec2_transit_gateway_vpc_attachment_accepter.test", "vpc_owner_id", "f5ads_deployment.test", "aws_cloud_properties.account_id"),
				),
				ConfigStateChecks: []statecheck.StateCheck{
					attachmentIDSame.AddStateValue("f5ads_deployment.test", vpcAttachmentIDPath),
				},
			},
			{
				ResourceName:      "f5ads_deployment.test",
				ImportState:       true,
				ImportStateVerify: true,
			},
			// Changing only resource_share_arn keeps the existing attachment, so the accepter is untouched.
			{
				Config: awsTransitGatewayConfig(nameSuffix, "first", "aws_ram_resource_share.tgw_alt.arn", 10),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction("f5ads_deployment.test", plancheck.ResourceActionUpdate),
						plancheck.ExpectKnownValue("f5ads_deployment.test", vpcAttachmentIDPath, knownvalue.StringRegexp(regexp.MustCompile(`^tgw-attach-.+`))),
						plancheck.ExpectResourceAction("aws_ec2_transit_gateway_vpc_attachment_accepter.test", plancheck.ResourceActionNoop),
					},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrPair("f5ads_deployment.test", attachmentPath+".resource_share_arn", "aws_ram_resource_share.tgw_alt", "arn"),
					resource.TestCheckResourceAttrPair("f5ads_deployment.test", attachmentPath+".transit_gateway_id", "aws_ec2_transit_gateway.first", "id"),
					resource.TestCheckResourceAttrPair("aws_ec2_transit_gateway_vpc_attachment_accepter.test", "id", "f5ads_deployment.test", attachmentPath+".vpc_attachment_id"),
				),
				ConfigStateChecks: []statecheck.StateCheck{
					attachmentIDSame.AddStateValue("f5ads_deployment.test", vpcAttachmentIDPath),
				},
			},
			{
				ResourceName:      "f5ads_deployment.test",
				ImportState:       true,
				ImportStateVerify: true,
			},
			// An unrelated change (capacity) must keep vpc_attachment_id known, so the accepter does not drift.
			// Keep the share from the previous step so capacity is the only change.
			{
				Config:             awsTransitGatewayConfig(nameSuffix, "first", "aws_ram_resource_share.tgw_alt.arn", 20),
				PlanOnly:           true,
				ExpectNonEmptyPlan: true,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PostApplyPreRefresh: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction("f5ads_deployment.test", plancheck.ResourceActionUpdate),
						plancheck.ExpectKnownValue("f5ads_deployment.test", vpcAttachmentIDPath, knownvalue.StringRegexp(regexp.MustCompile(`^tgw-attach-.+`))),
						plancheck.ExpectResourceAction("aws_ec2_transit_gateway_vpc_attachment_accepter.test", plancheck.ResourceActionNoop),
					},
				},
			},
			// Changing transit_gateway_id marks vpc_attachment_id unknown so the accepter is replaced.
			{
				Config: awsTransitGatewayConfig(nameSuffix, "second", awsTGWShareARN, 10),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction("f5ads_deployment.test", plancheck.ResourceActionUpdate),
						plancheck.ExpectUnknownValue("f5ads_deployment.test", vpcAttachmentIDPath),
						plancheck.ExpectResourceAction("aws_ec2_transit_gateway_vpc_attachment_accepter.test", plancheck.ResourceActionDestroyBeforeCreate),
					},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrPair("f5ads_deployment.test", attachmentPath+".transit_gateway_id", "aws_ec2_transit_gateway.second", "id"),
					resource.TestCheckResourceAttrPair("aws_ec2_transit_gateway_vpc_attachment_accepter.test", "id", "f5ads_deployment.test", attachmentPath+".vpc_attachment_id"),
					resource.TestCheckResourceAttrPair("aws_ec2_transit_gateway_vpc_attachment_accepter.test", "transit_gateway_id", "aws_ec2_transit_gateway.second", "id"),
				),
			},
			// Removing the block removes the Transit Gateway connection.
			{
				Config: awsTransitGatewayConfig(nameSuffix, "", awsTGWShareARN, 10),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckNoResourceAttr("f5ads_deployment.test", attachmentPath),
				),
			},
		},
	})
}
