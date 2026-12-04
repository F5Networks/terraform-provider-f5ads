package provider

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	deployments "github.com/F5Networks/terraform-provider-f5ads/internal/provider/clients/deployments/2026-07-31"
	"github.com/F5Networks/terraform-provider-f5ads/internal/provider/objects"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ resource.Resource                = &awsPrivateEndpointConnectionResource{}
	_ resource.ResourceWithConfigure   = &awsPrivateEndpointConnectionResource{}
	_ resource.ResourceWithImportState = &awsPrivateEndpointConnectionResource{}
)

func NewAWSPrivateEndpointConnectionResource() resource.Resource {
	return &awsPrivateEndpointConnectionResource{}
}

type awsPrivateEndpointConnectionResource struct {
	client *deployments.ClientWithResponses
}

type awsPrivateEndpointConnectionModel struct {
	ID           types.String `tfsdk:"id"`
	DeploymentID types.String `tfsdk:"deployment_id"`
	EndpointID   types.String `tfsdk:"endpoint_id"`
}

func (r *awsPrivateEndpointConnectionResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_aws_private_endpoint_connection"
}

func (r *awsPrivateEndpointConnectionResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages an AWS private endpoint connection for an F5 ADS deployment.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "Unique identifier for the Private Endpoint Connection, assigned by F5 ADS",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"deployment_id": schema.StringAttribute{
				Required:    true,
				Description: "ID of the F5 ADS AWS deployment with a private endpoint frontend. Changing this value replaces the resource.",
				Validators: []validator.String{
					stringvalidator.LengthAtLeast(1),
				},
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
			},
			"endpoint_id": schema.StringAttribute{
				Required:    true,
				Description: "AWS VPC endpoint ID or 12-digit AWS account ID to allow. Changing this value replaces the resource.",
				Validators: []validator.String{
					stringvalidator.LengthAtLeast(1),
				},
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
			},
		},
	}
}

func (r *awsPrivateEndpointConnectionResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	clients, ok := req.ProviderData.(*apiClients)
	if !ok {
		resp.Diagnostics.AddError("Unexpected Resource Configure Type",
			fmt.Sprintf("Expected *apiClients, got: %T. Please report this issue to the provider.", req.ProviderData))
		return
	}
	r.client = clients.deployments
}

func (r *awsPrivateEndpointConnectionResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan awsPrivateEndpointConnectionModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id, err := objects.Parse(plan.DeploymentID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid deployment ID", err.Error())
		return
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Minute)
	defer cancel()
	if err := r.changeAllowlist(ctx, *id, plan.EndpointID.ValueString(), true); err != nil {
		resp.Diagnostics.AddError("Error allowing AWS private endpoint connection", err.Error())
		return
	}
	dep, err := getConnectionDeployment(ctx, r.client, *id)
	if err != nil {
		resp.Diagnostics.AddError("Error reading AWS private endpoint connection", err.Error())
		return
	}
	if !plan.setFromDeployment(dep.JSON200) {
		resp.Diagnostics.AddError("Error creating AWS private endpoint connection",
			fmt.Sprintf("Endpoint %s is missing from the deployment allowlist.", plan.EndpointID.ValueString()))
		return
	}
	// Saved before waiting so a timed-out wait still leaves the allowlist entry tracked.
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
	// Account ID entries never report a connection status.
	if resp.Diagnostics.HasError() || !strings.HasPrefix(plan.EndpointID.ValueString(), "vpce-") {
		return
	}
	if err := waitForDeploymentConnectionStatus(ctx, r.client, *id, plan.EndpointID.ValueString(),
		func(dep *deployments.Deployment) *deployments.NetworkConnectionStatusList {
			return dep.Status.FrontendConnections
		}); err != nil {
		resp.Diagnostics.AddError("Error waiting for AWS private endpoint connection status", err.Error())
	}
}

func (r *awsPrivateEndpointConnectionResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state awsPrivateEndpointConnectionModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id, err := objects.Parse(state.DeploymentID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid deployment ID", err.Error())
		return
	}
	dep, err := getConnectionDeployment(ctx, r.client, *id)
	if errors.Is(err, errDeploymentNotFound) {
		// The connection cannot outlive its deployment, so treat it as deleted outside Terraform.
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Error reading AWS private endpoint connection", err.Error())
		return
	}
	// The allowlist entry may have been removed outside Terraform; dropping it from state plans a re-create.
	if !state.setFromDeployment(dep.JSON200) {
		resp.State.RemoveResource(ctx)
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *awsPrivateEndpointConnectionResource) Update(_ context.Context, _ resource.UpdateRequest, resp *resource.UpdateResponse) {
	resp.Diagnostics.AddError(
		"Private endpoint connections cannot be updated",
		"F5 ADS private endpoint connections are immutable and every change should force a new resource to be created. "+
			"Please report this issue to the provider developers.",
	)
}

func (r *awsPrivateEndpointConnectionResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state awsPrivateEndpointConnectionModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id, err := objects.Parse(state.DeploymentID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid deployment ID", err.Error())
		return
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Minute)
	defer cancel()
	if err := r.changeAllowlist(ctx, *id, state.EndpointID.ValueString(), false); err != nil {
		resp.Diagnostics.AddError("Error removing AWS private endpoint connection", err.Error())
		return
	}
	if err := r.waitForConnection(ctx, *id, state.EndpointID.ValueString(), false); err != nil {
		resp.Diagnostics.AddError("Error waiting for AWS private endpoint disconnection", err.Error())
	}
}

func (r *awsPrivateEndpointConnectionResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	// Import IDs include the deployment because all connection operations are scoped to a deployment.
	deploymentID, endpointID, ok := strings.Cut(req.ID, "/")
	if !ok || deploymentID == "" || endpointID == "" {
		resp.Diagnostics.AddError("Invalid import ID", "Expected nonempty deployment_id/endpoint_id.")
		return
	}
	if _, err := objects.Parse(deploymentID); err != nil {
		resp.Diagnostics.AddError("Invalid deployment ID", err.Error())
		return
	}
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("deployment_id"), deploymentID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("endpoint_id"), endpointID)...)
}

// setFromDeployment maps the live deployment onto the model and reports whether the endpoint is still allowed.
func (m *awsPrivateEndpointConnectionModel) setFromDeployment(dep *deployments.Deployment) bool {
	allowlist := awsPrivateEndpointAllowlist(dep)
	idx := slices.Index(allowlist, m.EndpointID.ValueString())
	if idx < 0 {
		return false
	}
	m.DeploymentID = types.StringValue(dep.Id.String())
	m.EndpointID = types.StringValue(allowlist[idx])
	m.ID = types.StringValue(m.DeploymentID.ValueString() + "/" + m.EndpointID.ValueString())
	return true
}

func awsPrivateEndpointAllowlist(dep *deployments.Deployment) []string {
	if dep.CloudProperties.Aws == nil || dep.CloudProperties.Aws.Frontend.PrivateEndpoint == nil ||
		dep.CloudProperties.Aws.Frontend.PrivateEndpoint.PrivateLinkConnectionAllowList == nil {
		return nil
	}
	return *dep.CloudProperties.Aws.Frontend.PrivateEndpoint.PrivateLinkConnectionAllowList
}

func (r *awsPrivateEndpointConnectionResource) changeAllowlist(ctx context.Context, id objects.ID, endpointID string, add bool) error {
	return changeDeploymentConnectionAllowlist(ctx, r.client, id, add, func(dep *deployments.Deployment) (*deployments.DeploymentUpdateRequest, error) {
		if dep.CloudProperties.Aws == nil || dep.CloudProperties.Aws.Frontend.PrivateEndpoint == nil {
			if !add {
				return nil, nil
			}
			return nil, errors.New("deployment must have an AWS private endpoint frontend")
		}
		current := awsPrivateEndpointAllowlist(dep)
		if slices.Contains(current, endpointID) == add {
			return nil, nil
		}
		updated := mergeConnectionAllowlist(current, endpointID, add)
		return &deployments.DeploymentUpdateRequest{
			CloudProperties: &deployments.UpdateDeploymentCloudProperties{
				Aws: &deployments.UpdateAWSDeploymentProperties{
					Frontend: &deployments.UpdateAWSFrontendInfo{
						PrivateEndpoint: &deployments.AWSPrivateEndpoint{PrivateLinkConnectionAllowList: &updated},
					},
				},
			},
		}, nil
	})
}

func (r *awsPrivateEndpointConnectionResource) waitForConnection(ctx context.Context, id objects.ID, endpointID string, updated bool) error {
	return waitForDeploymentConnection(ctx, r.client, id, endpointID, updated, awsPrivateEndpointAllowlist,
		func(dep *deployments.Deployment) *deployments.NetworkConnectionStatusList {
			if !strings.HasPrefix(endpointID, "vpce-") {
				return nil
			}
			return dep.Status.FrontendConnections
		}, "frontend")
}
