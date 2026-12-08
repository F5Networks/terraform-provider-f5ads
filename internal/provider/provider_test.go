package provider

import (
	"fmt"
	"math/rand"

	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
)

const (
	// providerConfig is a shared configuration to combine with the actual
	// test configuration so the f5ads client can be properly configured.
	// It is also possible to use F5ADS_ environment variables to set these values,
	// and running the tests.
	providerConfig = `
provider "f5ads" {
  geo = "us"
}
`
)

var (
	// testAccProtoV6ProviderFactories are used to instantiate a provider during acceptance
	// testing. The factory function is invoked everytime a TF CLI command is invoked  to create a
	// new provider server that the CLI can reattach to.
	testAccProtoV6ProviderFactories = map[string]func() (tfprotov6.ProviderServer, error){
		"f5ads": providerserver.NewProtocol6WithError(New("test")()),
	}
)

// awsProviderVersion pins the hashicorp/aws provider used by acceptance tests.
const awsProviderVersion = "6.74.0"

// googleProviderVersion pins the hashicorp/google provider used by acceptance tests.
const googleProviderVersion = "8.12.0"

// randomNameSuffix returns a random suffix used to uniquely name test resources.
// The F5 ADS API constrains a deployment name to at most 30 characters
// Bounding the suffix to at most 8 digits keeps every test name within the limit.
func randomNameSuffix() int {
	return rand.Intn(100000000)
}

func awsAcceptanceProviderConfig(region string) string {
	return fmt.Sprintf(`
provider "aws" {
  region = %q
}

data "aws_caller_identity" "current" {}
`, region)
}

func baseAWSPrivateDeploymentConfig(nameSuffix int) string {
	const region = "us-east-2"
	return fmt.Sprintf(`
%s

%s

%s

resource "f5ads_deployment" "test" {
  name                    = "nginxacc-%d"
  capacity                = 10
  nginx_config_id         = f5ads_configuration.test.id
  nginx_config_version_id = f5ads_configuration.test.latest_version_id
  aws_cloud_properties = {
    region          = %q
    ipv4_cidr_block = "10.0.0.0/24"
    frontend = {
      private_endpoint = {}
    }
  }
}
`, providerConfig, baseNginxConfig(), awsAcceptanceProviderConfig(region), nameSuffix, region)
}

func baseAWSCustomerVPCConfig(nameSuffix int) string {
	return fmt.Sprintf(`
resource "aws_vpc" "first" {
  cidr_block = "10.1.0.0/16"
  tags = {
    Name = "nginxacc-vpc-first-%[1]d"
  }
}

resource "aws_vpc" "second" {
  cidr_block = "10.2.0.0/16"
  tags = {
    Name = "nginxacc-vpc-second-%[1]d"
  }
}
`, nameSuffix)
}

func baseGcpConfig(nameSuffix int) string {
	return fmt.Sprintf(
		`
// Google provider is configured with environment variables, so we don't need to configure it here.
provider "google" {
	region = "us-east1"
}

resource "google_compute_network" "default" {
    name = "nginxacc-vpc-%[1]d"
    auto_create_subnetworks = false
}

resource "google_compute_subnetwork" "default" {
    name = "nginxacc-subnet-%[1]d"
    region = "us-east1"

    network = google_compute_network.default.id
    ip_cidr_range = "10.0.0.0/16"
}

resource "google_compute_network_attachment" "default" {
    name   = "nginxacc-na-%[1]d"

    subnetworks = [google_compute_subnetwork.default.id]
    connection_preference = "ACCEPT_AUTOMATIC"
}
`,
		nameSuffix,
	)
}
