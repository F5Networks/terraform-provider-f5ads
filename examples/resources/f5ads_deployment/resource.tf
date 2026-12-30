# Example F5 ADS configuration.

locals {
  nginx_conf = <<-EOT
    user nginx;
    worker_processes auto;
    pid /run/nginx/nginx.pid;
    worker_rlimit_nofile 524288;
    events {
        worker_connections 150000;
    }

    http {
        server {
            listen 80 backlog=2048 default_server;
            http2 on;
            server_name _;

            location / {
                return 200 "Hello from F5 ADS!";
            }
        }
    }
  EOT
}

resource "f5ads_configuration" "example" {
  name = "example-config"
  description = "Example F5 ADS configuration managed by Terraform."

  # The provider always uses "/etc/nginx/nginx.conf" as the main F5 ADS
  # configuration file, so that file must exist in the configs group below.
  configs = [
    {
      name = "/etc/nginx"
      files = [
        {
          name     = "nginx.conf"
          contents = base64encode(local.nginx_conf)
        },
      ]
    },
  ]
}

# Example F5 ADS Google deployment with Managed Public Endpoint.
resource "f5ads_deployment" "managed_public_endpoint" {
  name        = "mpe-deployment"
  description = "Example F5 ADS deployment managed by Terraform."
  capacity    = 20
  waf_enabled = true
  nginx_config_id         = f5ads_configuration.example.id
  nginx_config_version_id = f5ads_configuration.example.latest_version_id

  google_cloud_properties = {
    region             = "us-east1"
    network_attachment = "projects/my-project/regions/us-east1/networkAttachments/my-network-attachment"
    log_project_id     = "my-logging-project"
    metric_project_id  = "my-metrics-project"
    identity = {
      workload_identity_pool_provider_name = "projects/my-project/locations/global/workloadIdentityPools/my-pool/providers/my-provider"
    }
    frontend = {
      managed_public_endpoint = {
        acl = [
          {
            source_prefixes = ["0.0.0.0/0"]
            port_range      = "80"
            protocol        = "tcp"
          },
          {
            source_prefixes = ["0.0.0.0/0"]
            port_range      = "443"
            protocol        = "tcp"
          },
        ]
      }
    }
  }
}

# Example F5 ADS Google deployment with Private Endpoint.
#
# network_attachment is optional. Setting it here is the simplest option when the
# network attachment accepts connections from all projects (ACCEPT_AUTOMATIC).
# If the network attachment only accepts allowlisted projects, omit it here and
# use the f5ads_google_upstream_network_attachment resource instead. Never
# configure the attachment in both places.
resource "f5ads_deployment" "private_endpoint" {
  name     = "pe-deployment"
  capacity = 20
  nginx_config_id         = f5ads_configuration.example.id
  nginx_config_version_id = f5ads_configuration.example.latest_version_id

  google_cloud_properties = {
    region             = "us-east1"
    network_attachment = "projects/my-project/regions/us-east1/networkAttachments/my-network-attachment"
    frontend = {
      private_endpoint = {
        service_attachment_accept_list = [
          "my-gcp-project",
        ]
      }
    }
  }
}

# Example F5 ADS AWS deployment with Managed Public Endpoint.
resource "f5ads_deployment" "aws_managed_public_endpoint" {
  name                    = "aws-mpe-deployment"
  capacity                = 20
  waf_enabled             = true
  nginx_config_id         = "cfg_OeHBf40jQFqaRmOBhPP_bw"
  nginx_config_version_id = "cv_xFo0zPcjS2OnxH8IJ6ZJjg"

  aws_cloud_properties = {
    region          = "us-east-1"
    ipv4_cidr_block = "10.0.0.0/24"
    identity = {
      customer_role_arn = "arn:aws:iam::123456789012:role/F5-ADS-CloudWatch-Role"
    }
    frontend = {
      managed_public_endpoint = {
        acl = [
          {
            source_prefixes = ["0.0.0.0/0"]
            port_range      = "80"
            protocol        = "tcp"
          },
          {
            source_prefixes = ["0.0.0.0/0"]
            port_range      = "443"
            protocol        = "tcp"
          },
        ]
      }
    }
    monitoring = {
      logs = {
        cloudwatch_group = "/f5ads/deployment/logs"
      }
      metrics = {
        cloudwatch_group = "/f5ads/deployment/metrics"
      }
    }
  }
}

# Example F5 ADS AWS deployment with a Transit Gateway upstream connection.
resource "f5ads_deployment" "aws_transit_gateway" {
  name                    = "aws-tgw-deployment"
  capacity                = 20
  nginx_config_id         = f5ads_configuration.example.id
  nginx_config_version_id = f5ads_configuration.example.latest_version_id

  aws_cloud_properties = {
    region          = "us-east-1"
    ipv4_cidr_block = "10.0.0.0/24"
    frontend = {
      private_endpoint = {}
    }
    transit_gateway_vpc_attachment = {
      resource_share_arn = "arn:aws:ram:us-east-1:123456789012:resource-share/11111111-2222-3333-4444-555555555555"
      transit_gateway_id = "tgw-0123456789abcdef0"
    }
  }
}

resource "aws_ec2_transit_gateway_vpc_attachment_accepter" "f5ads" {
  transit_gateway_attachment_id = f5ads_deployment.aws_transit_gateway.aws_cloud_properties.transit_gateway_vpc_attachment.vpc_attachment_id
}
