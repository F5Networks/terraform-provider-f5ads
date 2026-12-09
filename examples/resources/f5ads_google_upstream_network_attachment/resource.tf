# Security-minded workflow: only allowlisted producer projects may connect to
# the network attachment.
#
# 1. Create the deployment WITHOUT google_cloud_properties.network_attachment.
# 2. Read the deployment's project from google_cloud_properties.project_id.
# 3. Add that project to the network attachment's producer accept list.
# 4. Attach the network attachment to the deployment with this resource.
#
# Do not also set google_cloud_properties.network_attachment on the
# f5ads_deployment resource; configuring the attachment in both places causes
# the two resources to overwrite each other.
#
# To switch from an inline network_attachment, remove it from f5ads_deployment and
# add this resource; the deployment is detached first, then re-attached. Create the
# inline google_compute_network_attachment with lifecycle { create_before_destroy = true }
# so that it is deleted only after the deployment has detached from it.
resource "f5ads_deployment" "example" {
  name                    = "secure-upstream"
  capacity                = 10
  nginx_config_id         = f5ads_configuration.example.id
  nginx_config_version_id = f5ads_configuration.example.latest_version_id

  google_cloud_properties = {
    region = "us-east1"
    frontend = {
      private_endpoint = {}
    }
  }
}

# Define google_compute_subnetwork.upstream in your configuration.
resource "google_compute_network_attachment" "upstream" {
  name                  = "f5ads-upstream"
  region                = "us-east1"
  subnetworks           = [google_compute_subnetwork.upstream.id]
  connection_preference = "ACCEPT_MANUAL"
  producer_accept_lists = [f5ads_deployment.example.google_cloud_properties.project_id]
}

resource "f5ads_google_upstream_network_attachment" "example" {
  deployment_id      = f5ads_deployment.example.id
  network_attachment = google_compute_network_attachment.upstream.id
}
