package provider

import (
	"context"
	"errors"
	"fmt"
	"net/http"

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
	_ resource.Resource                = &googleUpstreamNetworkAttachmentResource{}
	_ resource.ResourceWithConfigure   = &googleUpstreamNetworkAttachmentResource{}
	_ resource.ResourceWithImportState = &googleUpstreamNetworkAttachmentResource{}
)

func NewGoogleUpstreamNetworkAttachmentResource() resource.Resource {
	return &googleUpstreamNetworkAttachmentResource{}
}

type googleUpstreamNetworkAttachmentResource struct {
	client *deployments.ClientWithResponses
}

type googleUpstreamNetworkAttachmentModel struct {
	ID                types.String `tfsdk:"id"`
	DeploymentID      types.String `tfsdk:"deployment_id"`
	NetworkAttachment types.String `tfsdk:"network_attachment"`
}

func (r *googleUpstreamNetworkAttachmentResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_google_upstream_network_attachment"
}

func (r *googleUpstreamNetworkAttachmentResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Attaches a Google Cloud network attachment to an F5 ADS Google deployment for upstream connectivity. ",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "Identifier of the upstream network attachment.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"deployment_id": schema.StringAttribute{
				Required:    true,
				Description: "ID of the F5 ADS Google deployment to attach the network attachment to. Changing this value replaces the resource.",
				Validators: []validator.String{
					stringvalidator.LengthAtLeast(1),
				},
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
			},
			"network_attachment": schema.StringAttribute{
				Required:    true,
				Description: "Fully-qualified resource name of the F5 ADS Google Cloud network attachment. Changing this value replaces the resource.",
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

func (r *googleUpstreamNetworkAttachmentResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

func (r *googleUpstreamNetworkAttachmentResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan googleUpstreamNetworkAttachmentModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id, err := objects.Parse(plan.DeploymentID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid deployment ID", err.Error())
		return
	}
	changed, err := r.setNetworkAttachment(ctx, *id, plan.NetworkAttachment.ValueString(), true)
	if err != nil {
		resp.Diagnostics.AddError("Error attaching Google upstream network attachment", err.Error())
		return
	}
	// Persist state as soon as the attachment is applied so a failed wait does not orphan it.
	plan.ID = types.StringValue(plan.DeploymentID.ValueString())
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
	if resp.Diagnostics.HasError() || !changed {
		return
	}
	if _, err := waitUntilDeploymentReady(ctx, r.client, id); err != nil {
		resp.Diagnostics.AddError("Error waiting for deployment to become ready after attaching network attachment", err.Error())
	}
}

func (r *googleUpstreamNetworkAttachmentResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state googleUpstreamNetworkAttachmentModel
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
	if err != nil {
		resp.Diagnostics.AddError("Error reading Google upstream network attachment", err.Error())
		return
	}
	current := ""
	if dep != nil {
		current = googleNetworkAttachment(dep.JSON200)
	}
	if current == "" {
		resp.State.RemoveResource(ctx)
		return
	}
	state.ID = types.StringValue(state.DeploymentID.ValueString())
	state.NetworkAttachment = types.StringValue(current)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *googleUpstreamNetworkAttachmentResource) Update(_ context.Context, _ resource.UpdateRequest, resp *resource.UpdateResponse) {
	resp.Diagnostics.AddError(
		"Google upstream network attachments cannot be updated",
		"F5 ADS Google upstream network attachments are immutable and every change should force a new resource to be created. "+
			"Please report this issue to the provider developers.",
	)
}

func (r *googleUpstreamNetworkAttachmentResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state googleUpstreamNetworkAttachmentModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id, err := objects.Parse(state.DeploymentID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid deployment ID", err.Error())
		return
	}
	changed, err := r.setNetworkAttachment(ctx, *id, state.NetworkAttachment.ValueString(), false)
	if err != nil {
		resp.Diagnostics.AddError("Error detaching Google upstream network attachment", err.Error())
		return
	}
	if !changed {
		return
	}
	if _, err := waitUntilDeploymentReady(ctx, r.client, id); err != nil {
		resp.Diagnostics.AddError("Error waiting for deployment to become ready after detaching network attachment", err.Error())
	}
}

func (r *googleUpstreamNetworkAttachmentResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if _, err := objects.Parse(req.ID); err != nil {
		resp.Diagnostics.AddError("Invalid import ID", "Expected a deployment ID: "+err.Error())
		return
	}
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("deployment_id"), req.ID)...)
}

func googleNetworkAttachment(dep *deployments.Deployment) string {
	if dep == nil || dep.CloudProperties.Google == nil || dep.CloudProperties.Google.NetworkAttachment == nil {
		return ""
	}
	return *dep.CloudProperties.Google.NetworkAttachment
}

// setNetworkAttachment attaches or detaches the network attachment and reports whether the deployment was updated.
// Detaching is a no-op when the deployment no longer uses the given attachment so that another owner is not disturbed.
func (r *googleUpstreamNetworkAttachmentResource) setNetworkAttachment(ctx context.Context, id objects.ID, attachment string, attach bool) (bool, error) {
	result, err := updateDeploymentWithETag(ctx, r.client, id, func(dep *deployments.Deployment) (*deployments.DeploymentUpdateRequest, error) {
		if dep.CloudProperties.Google == nil {
			if !attach {
				return nil, nil
			}
			return nil, errors.New("deployment must be a Google deployment")
		}
		current := googleNetworkAttachment(dep)
		if attach {
			// Also fail when current equals attachment: it is then owned elsewhere (typically inline on
			// f5ads_deployment), and destroying either owner later would detach it from the other.
			if current != "" {
				return nil, fmt.Errorf("deployment already uses network attachment %q; remove network_attachment from the "+
					"f5ads_deployment resource, or import this resource with the deployment ID if it should manage the attachment", current)
			}
		} else if current != attachment {
			return nil, nil
		}
		value := ""
		if attach {
			value = attachment
		}
		return &deployments.DeploymentUpdateRequest{
			CloudProperties: &deployments.UpdateDeploymentCloudProperties{
				Google: &deployments.UpdateGoogleDeploymentProperties{
					NetworkAttachment: &value,
				},
			},
		}, nil
	}, !attach)
	if err != nil {
		return false, err
	}
	if result == nil || (result.StatusCode() == http.StatusNotFound && !attach) {
		return false, nil
	}
	if result.StatusCode() != http.StatusAccepted {
		return false, errors.New(formatAPIError(result.StatusCode(), result.Body))
	}
	return true, nil
}
