package provider

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"time"

	deployments "github.com/F5Networks/terraform-provider-f5ads/internal/provider/clients/deployments/2026-07-31"
	objects "github.com/F5Networks/terraform-provider-f5ads/internal/provider/objects"
	"github.com/cenkalti/backoff/v5"
	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// Ensure deploymentResource satisfies the expected interface.

var (
	_ resource.Resource                   = &deploymentResource{}
	_ resource.ResourceWithConfigure      = &deploymentResource{}
	_ resource.ResourceWithImportState    = &deploymentResource{}
	_ resource.ResourceWithValidateConfig = &deploymentResource{}
)

// NewDeploymentResource is a helper function to simplify the provider implementation.
func NewDeploymentResource() resource.Resource {
	return &deploymentResource{}
}

// deploymentResource is the resource implementation.
type deploymentResource struct {
	client *deployments.ClientWithResponses
}

type deploymentResourceModel struct {
	Id                             types.String                `tfsdk:"id"`
	Name                           types.String                `tfsdk:"name"`
	Description                    types.String                `tfsdk:"description"`
	Cloud                          types.String                `tfsdk:"cloud"`
	NginxVersion                   types.String                `tfsdk:"nginx_version"`
	GoogleCloudProperties          *GoogleCloudPropertiesModel `tfsdk:"google_cloud_properties"`
	AwsCloudProperties             *AwsCloudPropertiesModel    `tfsdk:"aws_cloud_properties"`
	Capacity                       types.Int64                 `tfsdk:"capacity"`
	NginxConfigID                  types.String                `tfsdk:"nginx_config_id"`
	NginxConfigVersionID           types.String                `tfsdk:"nginx_config_version_id"`
	OrganizationID                 types.String                `tfsdk:"organization_id"`
	WafEnabled                     types.Bool                  `tfsdk:"waf_enabled"`
	WafVersion                     types.String                `tfsdk:"waf_version"`
	PrivateLinkServiceEndpointName types.String                `tfsdk:"private_link_service_endpoint_name"`
}

func wafVersionValue(status deployments.DeploymentStatus) types.String {
	if status.WafVersion == nil || *status.WafVersion == "" {
		return types.StringNull()
	}
	return types.StringValue(*status.WafVersion)
}

type GoogleCloudPropertiesModel struct {
	Region            types.String         `tfsdk:"region"`
	ProjectId         types.String         `tfsdk:"project_id"`
	NetworkAttachment types.String         `tfsdk:"network_attachment"`
	LogProjectId      types.String         `tfsdk:"log_project_id"`
	MetricProjectId   types.String         `tfsdk:"metric_project_id"`
	Identity          *GoogleIdentityModel `tfsdk:"identity"`
	Frontend          GoogleFrontendModel  `tfsdk:"frontend"`
}

type GoogleIdentityModel struct {
	WorkloadIdentityPoolProviderName types.String `tfsdk:"workload_identity_pool_provider_name"`
	NginxaasServiceAccountUniqueId   types.String `tfsdk:"f5ads_service_account_unique_id"`
}

type GoogleFrontendModel struct {
	ManagedPublicEndpoint *ManagedPublicEndpointModel `tfsdk:"managed_public_endpoint"`
	PrivateEndpoint       *PrivateEndpointModel       `tfsdk:"private_endpoint"`
}

type ManagedPublicEndpointModel struct {
	ServiceEndpoint types.String `tfsdk:"service_endpoint"`
	Acl             types.List   `tfsdk:"acl"`
}

type ManagedPublicEndpointACLModel struct {
	SourcePrefixes types.List   `tfsdk:"source_prefixes"`
	PortRange      types.String `tfsdk:"port_range"`
	Protocol       types.String `tfsdk:"protocol"`
}

var aclRuleType = types.ObjectType{AttrTypes: map[string]attr.Type{
	"source_prefixes": types.ListType{ElemType: types.StringType},
	"port_range":      types.StringType,
	"protocol":        types.StringType,
}}

type PrivateEndpointModel struct {
	ServiceAttachment           types.String `tfsdk:"service_attachment"`
	ServiceAttachmentAcceptList types.List   `tfsdk:"service_attachment_accept_list"`
}

type AwsCloudPropertiesModel struct {
	VpcID         types.String        `tfsdk:"vpc_id"`
	AccountID     types.String        `tfsdk:"account_id"`
	Region        types.String        `tfsdk:"region"`
	Ipv4CidrBlock types.String        `tfsdk:"ipv4_cidr_block"`
	Identity      *AwsIdentityModel   `tfsdk:"identity"`
	Frontend      AwsFrontendModel    `tfsdk:"frontend"`
	Monitoring    *AwsMonitoringModel `tfsdk:"monitoring"`

	TransitGatewayVpcAttachment *AwsTransitGatewayVpcAttachmentModel `tfsdk:"transit_gateway_vpc_attachment"`
}

// AwsTransitGatewayVpcAttachmentModel configures the deployment's single Transit Gateway upstream connection.
type AwsTransitGatewayVpcAttachmentModel struct {
	ResourceShareArn types.String `tfsdk:"resource_share_arn"`
	TransitGatewayID types.String `tfsdk:"transit_gateway_id"`
	VpcAttachmentID  types.String `tfsdk:"vpc_attachment_id"`
}

// transitGatewayVpcAttachmentToAPI converts the plan block to the API shape.
func transitGatewayVpcAttachmentToAPI(m *AwsTransitGatewayVpcAttachmentModel) *deployments.AWSTransitGatewayVpcAttachment {
	if m == nil {
		return &deployments.AWSTransitGatewayVpcAttachment{}
	}
	return &deployments.AWSTransitGatewayVpcAttachment{
		ResourceShareArn: m.ResourceShareArn.ValueString(),
		TransitGatewayId: m.TransitGatewayID.ValueString(),
	}
}

// transitGatewayVpcAttachmentFromAPI maps the API response to the model.
func transitGatewayVpcAttachmentFromAPI(a *deployments.AWSTransitGatewayVpcAttachment) *AwsTransitGatewayVpcAttachmentModel {
	if a == nil || a.TransitGatewayId == "" {
		return nil
	}
	vpcAttachmentID := types.StringNull()
	if a.VpcAttachmentId != nil && *a.VpcAttachmentId != "" {
		vpcAttachmentID = types.StringValue(*a.VpcAttachmentId)
	}
	return &AwsTransitGatewayVpcAttachmentModel{
		ResourceShareArn: types.StringValue(a.ResourceShareArn),
		TransitGatewayID: types.StringValue(a.TransitGatewayId),
		VpcAttachmentID:  vpcAttachmentID,
	}
}

// transitGatewayVpcAttachmentIDValue returns the VPC attachment ID reported by F5 ADS, or null if none exists yet.
func transitGatewayVpcAttachmentIDValue(dep *deployments.Deployment) types.String {
	if dep.CloudProperties.Aws == nil {
		return types.StringNull()
	}
	if tgw := transitGatewayVpcAttachmentFromAPI(dep.CloudProperties.Aws.TransitGatewayVpcAttachment); tgw != nil {
		return tgw.VpcAttachmentID
	}
	return types.StringNull()
}

// vpcAttachmentIDPlanModifier keeps the prior vpc_attachment_id while transit_gateway_id is unchanged.
// F5 ADS keeps the attachment when only resource_share_arn changes, and creates a new one when
// transit_gateway_id changes, so only then is the value unknown.
type vpcAttachmentIDPlanModifier struct{}

func (m vpcAttachmentIDPlanModifier) Description(_ context.Context) string {
	return "Uses the prior state value unless transit_gateway_id changes, in which case the value is unknown."
}

func (m vpcAttachmentIDPlanModifier) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (m vpcAttachmentIDPlanModifier) PlanModifyString(ctx context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if req.StateValue.IsNull() || !req.PlanValue.IsUnknown() {
		return
	}
	gatewayPath := req.Path.ParentPath().AtName("transit_gateway_id")
	var plannedGateway, priorGateway types.String
	resp.Diagnostics.Append(req.Plan.GetAttribute(ctx, gatewayPath, &plannedGateway)...)
	resp.Diagnostics.Append(req.State.GetAttribute(ctx, gatewayPath, &priorGateway)...)
	if resp.Diagnostics.HasError() || !plannedGateway.Equal(priorGateway) {
		return
	}
	resp.PlanValue = req.StateValue
}

// AwsMonitoringModel configures exporting deployment telemetry to AWS CloudWatch.
type AwsMonitoringModel struct {
	Logs    *AwsMonitoringExportModel `tfsdk:"logs"`
	Metrics *AwsMonitoringExportModel `tfsdk:"metrics"`
}

// AwsMonitoringExportModel configures a single telemetry export (logs or metrics).
type AwsMonitoringExportModel struct {
	CloudwatchGroup types.String `tfsdk:"cloudwatch_group"`
}

type AwsIdentityModel struct {
	CustomerRoleArn types.String `tfsdk:"customer_role_arn"`
}

type AwsFrontendModel struct {
	ManagedPublicEndpoint *ManagedPublicEndpointModel `tfsdk:"managed_public_endpoint"`
	PrivateEndpoint       *AwsPrivateEndpointModel    `tfsdk:"private_endpoint"`
}

type AwsPrivateEndpointModel struct {
	PrivateLinkServiceEndpointName types.String `tfsdk:"private_link_service_endpoint_name"`
}

func googleNetworkAttachmentValue(networkAttachment *string) types.String {
	if networkAttachment == nil || *networkAttachment == "" {
		return types.StringNull()
	}
	return types.StringValue(*networkAttachment)
}

func awsPrivateLinkServiceEndpointName(dep *deployments.Deployment) types.String {
	if dep.CloudProperties.Aws != nil && dep.CloudProperties.Aws.Frontend.PrivateEndpoint != nil {
		return types.StringPointerValue(dep.CloudProperties.Aws.Frontend.PrivateEndpoint.PrivateLinkServiceEndpointName)
	}
	return types.StringNull()
}

// knownOr returns planned when it is known. Terraform requires the applied value to match a known
// planned value, so values reported by the deployment are only used for unknown plans and are
// otherwise picked up by the next refresh.
func knownOr(planned, reported types.String) types.String {
	if planned.IsUnknown() {
		return reported
	}
	return planned
}

// wafVersionPlanModifier plans waf_version as null when WAF is disabled and keeps the prior
// value while WAF stays enabled, so unrelated updates do not show it as unknown.
type wafVersionPlanModifier struct{}

func (wafVersionPlanModifier) Description(_ context.Context) string {
	return "plans null when WAF is disabled and uses the prior state value while WAF stays enabled"
}

func (m wafVersionPlanModifier) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (wafVersionPlanModifier) PlanModifyString(ctx context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if req.State.Raw.IsNull() || req.Plan.Raw.IsNull() || !req.PlanValue.IsUnknown() {
		return
	}
	var planWaf, stateWaf types.Bool
	resp.Diagnostics.Append(req.Plan.GetAttribute(ctx, path.Root("waf_enabled"), &planWaf)...)
	resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root("waf_enabled"), &stateWaf)...)
	if resp.Diagnostics.HasError() || planWaf.IsUnknown() {
		return
	}
	switch {
	case !planWaf.ValueBool():
		resp.PlanValue = types.StringNull()
	case stateWaf.ValueBool() && !req.StateValue.IsNull():
		resp.PlanValue = req.StateValue
	}
}

// awsPrivateLinkServiceEndpointNamePlanModifier plans private_link_service_endpoint_name as null
// when no AWS private endpoint is configured and otherwise keeps a non-null prior value.
type awsPrivateLinkServiceEndpointNamePlanModifier struct{}

func (awsPrivateLinkServiceEndpointNamePlanModifier) Description(_ context.Context) string {
	return "plans null without an AWS private endpoint and otherwise uses the non-null prior state value"
}

func (m awsPrivateLinkServiceEndpointNamePlanModifier) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (awsPrivateLinkServiceEndpointNamePlanModifier) PlanModifyString(ctx context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if req.Plan.Raw.IsNull() || !req.PlanValue.IsUnknown() {
		return
	}
	var awsProps types.Object
	resp.Diagnostics.Append(req.Plan.GetAttribute(ctx, path.Root("aws_cloud_properties"), &awsProps)...)
	if resp.Diagnostics.HasError() || awsProps.IsUnknown() {
		return
	}
	if awsProps.IsNull() {
		resp.PlanValue = types.StringNull()
		return
	}
	var privateEndpoint types.Object
	resp.Diagnostics.Append(req.Plan.GetAttribute(ctx,
		path.Root("aws_cloud_properties").AtName("frontend").AtName("private_endpoint"), &privateEndpoint)...)
	if resp.Diagnostics.HasError() || privateEndpoint.IsUnknown() {
		return
	}
	if privateEndpoint.IsNull() {
		resp.PlanValue = types.StringNull()
		return
	}
	if !req.StateValue.IsNull() {
		resp.PlanValue = req.StateValue
	}
}

// Metadata returns the name of the resource.
func (r *deploymentResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_deployment"
}

// Schema defines the resource schema.
func (r *deploymentResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages an F5 ADS deployment. Deployments are created asynchronously; " +
			"the provider polls until the deployment reaches a ready state before completing.",
		Attributes: map[string]schema.Attribute{
			"private_link_service_endpoint_name": schema.StringAttribute{
				Computed:    true,
				Description: "AWS PrivateLink service endpoint name for a private frontend. Use as the service_name of an AWS VPC endpoint.",
				PlanModifiers: []planmodifier.String{
					awsPrivateLinkServiceEndpointNamePlanModifier{},
				},
			},
			"name": schema.StringAttribute{
				Required:    true,
				Description: "Unique name for the deployment. Changing this value forces a new resource to be created.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
			},
			"description": schema.StringAttribute{
				Optional:    true,
				Description: "Description of the deployment. Remove this field to clear the description.",
				Validators: []validator.String{
					stringvalidator.LengthAtLeast(1),
				},
			},
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "Unique identifier for the deployment, assigned by F5 ADS.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"cloud": schema.StringAttribute{
				Computed:    true,
				Description: "Cloud provider hosting the deployment (e.g. \"google\").",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"nginx_version": schema.StringAttribute{
				Computed:    true,
				Description: "NGINX version for the deployment.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"organization_id": schema.StringAttribute{
				Computed:    true,
				Description: "Identifier of the organization that owns the deployment.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"capacity": schema.Int64Attribute{
				Required:    true,
				Description: "Reserved capacity for the deployment, expressed in NCUs (NGINX Capacity Units).",
			},
			"waf_enabled": schema.BoolAttribute{
				Optional:    true,
				Description: "Enables or disables F5 WAF for NGINX. Remove this field to disable WAF.",
			},
			"waf_version": schema.StringAttribute{
				Computed: true,
				Description: "Version of F5 WAF for NGINX running on the deployment. " +
					"Only populated when WAF is enabled and the version has been reported by the deployment.",
				PlanModifiers: []planmodifier.String{
					wafVersionPlanModifier{},
				},
			},
			"nginx_config_id": schema.StringAttribute{
				Required:    true,
				Description: "Identifier of the NGINX configuration to apply to the deployment.",
			},
			"nginx_config_version_id": schema.StringAttribute{
				Required:    true,
				Description: "Identifier of the specific NGINX configuration version to apply to the deployment.",
			},
			"google_cloud_properties": schema.SingleNestedAttribute{
				Optional:    true,
				Description: "Google Cloud-specific properties for the deployment. Required when deploying to Google Cloud.",
				Attributes: map[string]schema.Attribute{
					"region": schema.StringAttribute{
						Required:    true,
						Description: "Google Cloud region where the deployment is hosted (e.g. \"us-east1\"). Changing this value forces a new resource to be created.",
						PlanModifiers: []planmodifier.String{
							stringplanmodifier.RequiresReplace(),
						},
					},
					"project_id": schema.StringAttribute{
						Computed: true,
						Description: "Google Cloud project ID where the deployment resides. Add this project to the producer accept list " +
							"of your network attachment to allow the deployment to connect to it.",
						PlanModifiers: []planmodifier.String{
							stringplanmodifier.UseNonNullStateForUnknown(),
						},
					},
					"network_attachment": schema.StringAttribute{
						Optional: true,
						Description: "Fully-qualified resource name of the Google Cloud network attachment used by the deployment for upstream connectivity. " +
							"Not populated on import.",
						Validators: []validator.String{
							stringvalidator.LengthAtLeast(1),
						},
					},
					"log_project_id": schema.StringAttribute{
						Optional:    true,
						Description: "Google Cloud project ID where F5 ADS logs will be exported. Remove this field to disable log exporting.",
						Validators: []validator.String{
							stringvalidator.LengthAtLeast(1),
						},
					},
					"metric_project_id": schema.StringAttribute{
						Optional:    true,
						Description: "Google Cloud project ID where F5 ADS metrics will be exported. Remove this field to disable metric exporting.",
						Validators: []validator.String{
							stringvalidator.LengthAtLeast(1),
						},
					},
					"identity": schema.SingleNestedAttribute{
						Optional:    true,
						Description: "Identity configuration for the deployment.",
						Attributes: map[string]schema.Attribute{
							"workload_identity_pool_provider_name": schema.StringAttribute{
								Optional:    true,
								Description: "Fully-qualified resource name of the Google Cloud Workload Identity Pool provider to associate with the deployment. Remove this field to disable workload identity.",
								Validators: []validator.String{
									stringvalidator.LengthAtLeast(1),
								},
							},
							"f5ads_service_account_unique_id": schema.StringAttribute{
								Computed:    true,
								Description: "Unique numeric ID of the Google Cloud service account created by F5 ADS for this deployment. Use this value in GCP IAM bindings.",
								PlanModifiers: []planmodifier.String{
									stringplanmodifier.UseNonNullStateForUnknown(),
								},
							},
						},
					},
					"frontend": schema.SingleNestedAttribute{
						Required:    true,
						Description: "Frontend networking configuration for the deployment.",
						Attributes: map[string]schema.Attribute{
							"managed_public_endpoint": schema.SingleNestedAttribute{
								Optional:    true,
								Description: "Configuration for a managed public endpoint that exposes the deployment to the internet.",
								Attributes: map[string]schema.Attribute{
									"service_endpoint": schema.StringAttribute{
										Computed:    true,
										Description: "Public DNS hostname assigned to the managed endpoint by F5 ADS.",
										PlanModifiers: []planmodifier.String{
											stringplanmodifier.UseNonNullStateForUnknown(),
										},
									},
									"acl": schema.ListNestedAttribute{
										Required:    true,
										Description: "Access control rules that restrict inbound traffic to the managed public endpoint.",
										NestedObject: schema.NestedAttributeObject{
											Attributes: map[string]schema.Attribute{
												"source_prefixes": schema.ListAttribute{
													ElementType: types.StringType,
													Required:    true,
													Description: "List of source CIDR prefixes allowed by this ACL rule.",
												},
												"port_range": schema.StringAttribute{
													Required:    true,
													Description: "Port or port range this ACL rule applies to (e.g. \"80\" or \"8080-8090\").",
												},
												"protocol": schema.StringAttribute{
													Required:    true,
													Description: "Network protocol this ACL rule applies to (e.g. \"tcp\" or \"udp\").",
												},
											},
										},
									},
								},
							},
							"private_endpoint": schema.SingleNestedAttribute{
								Optional:    true,
								Description: "Configuration for a private endpoint that exposes the deployment through Google Private Service Connect.",
								Attributes: map[string]schema.Attribute{
									"service_attachment": schema.StringAttribute{
										Computed:    true,
										Description: "Google service attachment created by F5 ADS for the private endpoint.",
										PlanModifiers: []planmodifier.String{
											stringplanmodifier.UseNonNullStateForUnknown(),
										},
									},
									"service_attachment_accept_list": schema.ListAttribute{
										ElementType: types.StringType,
										Optional:    true,
										Description: "List of Google project IDs or network URLs allowed to connect to the service attachment. Remove this field to accept all connections.",
										Validators: []validator.List{
											listvalidator.SizeAtLeast(1),
										},
									},
								},
							},
						},
					},
				},
			},
			"aws_cloud_properties": schema.SingleNestedAttribute{
				Optional:    true,
				Description: "AWS-specific properties for the deployment. Required when deploying to AWS.",
				Attributes: map[string]schema.Attribute{
					"vpc_id": schema.StringAttribute{
						Computed:    true,
						Description: "AWS VPC ID of the deployment.",
						PlanModifiers: []planmodifier.String{
							stringplanmodifier.UseNonNullStateForUnknown(),
						},
					},
					"account_id": schema.StringAttribute{
						Computed:    true,
						Description: "AWS account ID hosting the deployment.",
						PlanModifiers: []planmodifier.String{
							stringplanmodifier.UseNonNullStateForUnknown(),
						},
					},
					"region": schema.StringAttribute{
						Required:    true,
						Description: "AWS region where the deployment is hosted (e.g. \"us-east-1\"). Changing this value forces a new resource to be created.",
						PlanModifiers: []planmodifier.String{
							stringplanmodifier.RequiresReplace(),
						},
					},
					"ipv4_cidr_block": schema.StringAttribute{
						Required:    true,
						Description: "IPv4 CIDR block for the AWS VPC used by the deployment. Changing this value forces a new resource to be created.",
						PlanModifiers: []planmodifier.String{
							stringplanmodifier.RequiresReplace(),
						},
					},
					"identity": schema.SingleNestedAttribute{
						Optional:    true,
						Description: "Identity configuration for the deployment. Remove this block to disable IAM role association.",
						Attributes: map[string]schema.Attribute{
							"customer_role_arn": schema.StringAttribute{
								Required:    true,
								Description: "ARN of the IAM role created in your AWS account for F5 ADS to assume, granting access to services such as CloudWatch and AWS Secrets Manager.",
								Validators: []validator.String{
									stringvalidator.LengthAtLeast(1),
								},
							},
						},
					},
					"frontend": schema.SingleNestedAttribute{
						Required:    true,
						Description: "Frontend networking configuration for the deployment.",
						Attributes: map[string]schema.Attribute{
							"managed_public_endpoint": schema.SingleNestedAttribute{
								Optional:    true,
								Description: "Configuration for a managed public endpoint that exposes the deployment to the internet.",
								Attributes: map[string]schema.Attribute{
									"service_endpoint": schema.StringAttribute{
										Computed:    true,
										Description: "Public DNS hostname assigned to the managed endpoint by F5 ADS.",
										PlanModifiers: []planmodifier.String{
											stringplanmodifier.UseNonNullStateForUnknown(),
										},
									},
									"acl": schema.ListNestedAttribute{
										Required:    true,
										Description: "Access control rules that restrict inbound traffic to the managed public endpoint.",
										NestedObject: schema.NestedAttributeObject{
											Attributes: map[string]schema.Attribute{
												"source_prefixes": schema.ListAttribute{
													ElementType: types.StringType,
													Required:    true,
													Description: "List of source CIDR prefixes allowed by this ACL rule.",
												},
												"port_range": schema.StringAttribute{
													Required:    true,
													Description: "Port or port range this ACL rule applies to (e.g. \"80\" or \"8080-8090\").",
												},
												"protocol": schema.StringAttribute{
													Required:    true,
													Description: "Network protocol this ACL rule applies to (e.g. \"tcp\" or \"udp\").",
												},
											},
										},
									},
								},
							},
							"private_endpoint": schema.SingleNestedAttribute{
								Optional:    true,
								Description: "Configuration for AWS PrivateLink ingress. Specify an empty object to enable it.",
								Attributes: map[string]schema.Attribute{
									"private_link_service_endpoint_name": schema.StringAttribute{
										Computed:    true,
										Description: "AWS PrivateLink service endpoint name assigned by F5 ADS.",
										PlanModifiers: []planmodifier.String{
											stringplanmodifier.UseNonNullStateForUnknown(),
										},
									},
								},
							},
						},
					},
					"monitoring": schema.SingleNestedAttribute{
						Optional: true,
						Description: "Configuration for exporting deployment telemetry into AWS CloudWatch. " +
							"Requires an identity customer_role_arn with permission to write to the CloudWatch groups. " +
							"Remove this block, or leave it empty, to disable telemetry export.",
						Attributes: map[string]schema.Attribute{
							"logs": schema.SingleNestedAttribute{
								Optional:    true,
								Description: "Exports deployment logs to AWS CloudWatch. Remove this block to disable logs export.",
								Attributes: map[string]schema.Attribute{
									"cloudwatch_group": schema.StringAttribute{
										Required:    true,
										Description: "Name of the AWS CloudWatch group to export deployment logs into.",
										Validators: []validator.String{
											stringvalidator.LengthAtLeast(1),
										},
									},
								},
							},
							"metrics": schema.SingleNestedAttribute{
								Optional:    true,
								Description: "Exports deployment metrics to AWS CloudWatch. Remove this block to disable metrics export.",
								Attributes: map[string]schema.Attribute{
									"cloudwatch_group": schema.StringAttribute{
										Required:    true,
										Description: "Name of the AWS CloudWatch group to export deployment metrics into.",
										Validators: []validator.String{
											stringvalidator.LengthAtLeast(1),
										},
									},
								},
							},
						},
					},
					"transit_gateway_vpc_attachment": schema.SingleNestedAttribute{
						Optional: true,
						Description: "Connects the deployment to an AWS Transit Gateway as an upstream network. " +
							"Remove this block to remove the Transit Gateway connection.",
						Attributes: map[string]schema.Attribute{
							"resource_share_arn": schema.StringAttribute{
								Required:    true,
								Description: "ARN of the AWS RAM resource share that shares the Transit Gateway with the F5 ADS account.",
								Validators: []validator.String{
									stringvalidator.LengthAtLeast(1),
								},
							},
							"transit_gateway_id": schema.StringAttribute{
								Required:    true,
								Description: "ID of the AWS Transit Gateway to attach the deployment VPC to. Changing this value replaces the VPC attachment.",
								Validators: []validator.String{
									stringvalidator.LengthAtLeast(1),
								},
							},
							"vpc_attachment_id": schema.StringAttribute{
								Computed:    true,
								Description: "ID of the Transit Gateway VPC attachment created by F5 ADS.",
								PlanModifiers: []planmodifier.String{
									vpcAttachmentIDPlanModifier{},
								},
							},
						},
					},
				},
			},
		},
	}
}

// Create creates the resource and sets in the terraform configuration.
func (r *deploymentResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	// Retrieve values from plan
	var plan deploymentResourceModel
	diags := req.Plan.Get(ctx, &plan)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Generate API request body from plan
	var depReq deployments.CreateDeploymentJSONRequestBody
	depReq.Name = plan.Name.ValueString()
	depReq.Description = plan.Description.ValueStringPointer()
	depReq.Scale.Capacity = int(plan.Capacity.ValueInt64())
	depReq.WafEnabled = plan.WafEnabled.ValueBoolPointer()
	nginxConfigId, err := objects.Parse(plan.NginxConfigID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError(
			"Unable to parse NGINX Config Object ID",
			err.Error(),
		)
		return
	}
	depReq.NginxConfigId = *nginxConfigId
	nginxConfigVersionId, err := objects.Parse(plan.NginxConfigVersionID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError(
			"Unable to parse NGINX Config Version Object ID",
			err.Error(),
		)
		return
	}
	depReq.NginxConfigVersionId = *nginxConfigVersionId

	if plan.GoogleCloudProperties != nil {
		depGoogleCloudProperties := &deployments.CreateGoogleDeploymentProperties{
			Region:            plan.GoogleCloudProperties.Region.ValueString(),
			NetworkAttachment: plan.GoogleCloudProperties.NetworkAttachment.ValueStringPointer(),
			LogProjectId:      plan.GoogleCloudProperties.LogProjectId.ValueStringPointer(),
			MetricProjectId:   plan.GoogleCloudProperties.MetricProjectId.ValueStringPointer(),
		}

		if plan.GoogleCloudProperties.Identity != nil {
			depGoogleCloudProperties.Identity = &deployments.CreateGoogleIdentity{
				WorkloadIdentityPoolProviderName: plan.GoogleCloudProperties.Identity.WorkloadIdentityPoolProviderName.ValueStringPointer(),
			}
		}

		var depFrontendManagedPublicEndpoint *deployments.CreateManagedPublicEndpoint
		var depFrontendPrivateEndpoint *deployments.UpdateGooglePrivateEndpoint
		if plan.GoogleCloudProperties.Frontend.ManagedPublicEndpoint != nil {
			depFrontendManagedPublicEndpoint = &deployments.CreateManagedPublicEndpoint{}
			acl, err := aclToAPI(ctx, plan.GoogleCloudProperties.Frontend.ManagedPublicEndpoint.Acl)
			if err != nil {
				resp.Diagnostics.AddError("Unable to encode deployment ACL", err.Error())
				return
			}
			depFrontendManagedPublicEndpoint.Acl = acl
			depGoogleCloudProperties.Frontend.ManagedPublicEndpoint = depFrontendManagedPublicEndpoint
		}
		if plan.GoogleCloudProperties.Frontend.PrivateEndpoint != nil {
			depFrontendPrivateEndpoint = &deployments.UpdateGooglePrivateEndpoint{}
			acceptListPlan := plan.GoogleCloudProperties.Frontend.PrivateEndpoint.ServiceAttachmentAcceptList
			acceptListValues, err := stringListToAPI(ctx, acceptListPlan)
			if err != nil {
				resp.Diagnostics.AddError("Unable to encode service attachment accept list", err.Error())
				return
			}
			if len(acceptListValues) > 0 {
				depFrontendPrivateEndpoint.ServiceAttachmentAcceptList = &acceptListValues
			}
			depGoogleCloudProperties.Frontend.PrivateEndpoint = depFrontendPrivateEndpoint
		}

		depReq.CloudProperties = deployments.CreateDeploymentCloudProperties{
			Google: depGoogleCloudProperties,
		}
	}

	if plan.AwsCloudProperties != nil {
		depAwsCloudProperties := &deployments.CreateAWSDeploymentProperties{
			Region:        plan.AwsCloudProperties.Region.ValueString(),
			Ipv4CidrBlock: plan.AwsCloudProperties.Ipv4CidrBlock.ValueString(),
		}

		monitoring := &deployments.AWSMonitoring{
			Logs:    &deployments.AWSMonitoringLogs{Enabled: new(bool)},
			Metrics: &deployments.AWSMonitoringMetrics{Enabled: new(bool)},
		}
		if mon := plan.AwsCloudProperties.Monitoring; mon != nil {
			if mon.Logs != nil {
				*monitoring.Logs.Enabled = true
				monitoring.Logs.CloudwatchGroup = mon.Logs.CloudwatchGroup.ValueStringPointer()
			}
			if mon.Metrics != nil {
				*monitoring.Metrics.Enabled = true
				monitoring.Metrics.CloudwatchGroup = mon.Metrics.CloudwatchGroup.ValueStringPointer()
			}
		}
		depAwsCloudProperties.Monitoring = monitoring

		if plan.AwsCloudProperties.TransitGatewayVpcAttachment != nil {
			depAwsCloudProperties.TransitGatewayVpcAttachment = transitGatewayVpcAttachmentToAPI(plan.AwsCloudProperties.TransitGatewayVpcAttachment)
		}

		if plan.AwsCloudProperties.Identity != nil {
			depAwsCloudProperties.Identity = &deployments.CreateAWSIdentity{
				CustomerRoleArn: plan.AwsCloudProperties.Identity.CustomerRoleArn.ValueString(),
			}
		}

		var depFrontendManagedPublicEndpoint *deployments.CreateManagedPublicEndpoint
		if plan.AwsCloudProperties.Frontend.ManagedPublicEndpoint != nil {
			depFrontendManagedPublicEndpoint = &deployments.CreateManagedPublicEndpoint{}
			acl, err := aclToAPI(ctx, plan.AwsCloudProperties.Frontend.ManagedPublicEndpoint.Acl)
			if err != nil {
				resp.Diagnostics.AddError("Unable to encode deployment ACL", err.Error())
				return
			}
			depFrontendManagedPublicEndpoint.Acl = acl
			depAwsCloudProperties.Frontend.ManagedPublicEndpoint = depFrontendManagedPublicEndpoint
		}
		if plan.AwsCloudProperties.Frontend.PrivateEndpoint != nil {
			// Connection resources own the allowlist; keep the frontend enabled without managing it here.
			depAwsCloudProperties.Frontend.PrivateEndpoint = &deployments.AWSPrivateEndpoint{}
		}

		depReq.CloudProperties = deployments.CreateDeploymentCloudProperties{
			Aws: depAwsCloudProperties,
		}
	}

	dep, err := r.client.CreateDeploymentWithResponse(ctx, depReq)
	if err != nil {
		resp.Diagnostics.AddError(
			"Unable to create deployment",
			err.Error(),
		)
		return
	}

	if dep.StatusCode() != http.StatusAccepted {
		resp.Diagnostics.AddError(
			"Error creating deployment",
			formatAPIError(dep.StatusCode(), dep.Body),
		)
		return
	}

	if dep.JSON202 == nil {
		resp.Diagnostics.AddError(
			"Server returned empty deployment",
			"Received empty deployment object from server.",
		)
		return
	}

	ready, err := waitUntilDeploymentReady(ctx, r.client, &dep.JSON202.Id)
	if err != nil {
		resp.Diagnostics.AddError(
			"Error polling deployment creation",
			"could not poll deployment creation, unexpected error: "+err.Error(),
		)
		return
	}

	deploymentResponse := ready.JSON200
	// map response body to model
	plan.Id = types.StringValue(deploymentResponse.Id.String())
	plan.Cloud = types.StringValue(string(deploymentResponse.Cloud))
	plan.NginxVersion = types.StringValue(deploymentResponse.Status.NginxTargetVersion)
	plan.WafVersion = knownOr(plan.WafVersion, wafVersionValue(deploymentResponse.Status))
	plan.OrganizationID = types.StringValue(deploymentResponse.OrganizationId.String())
	plan.PrivateLinkServiceEndpointName = knownOr(plan.PrivateLinkServiceEndpointName, awsPrivateLinkServiceEndpointName(deploymentResponse))
	if plan.GoogleCloudProperties != nil {
		plan.GoogleCloudProperties.ProjectId = types.StringValue(deploymentResponse.CloudProperties.Google.ProjectId)
		if plan.GoogleCloudProperties.Frontend.ManagedPublicEndpoint != nil {
			plan.GoogleCloudProperties.Frontend.ManagedPublicEndpoint.ServiceEndpoint = types.StringValue(
				*deploymentResponse.CloudProperties.Google.Frontend.ManagedPublicEndpoint.ServiceEndpoint)
		}
		if plan.GoogleCloudProperties.Frontend.PrivateEndpoint != nil {
			if deploymentResponse.CloudProperties.Google.Frontend.PrivateEndpoint != nil {
				if deploymentResponse.CloudProperties.Google.Frontend.PrivateEndpoint.ServiceAttachment != nil {
					plan.GoogleCloudProperties.Frontend.PrivateEndpoint.ServiceAttachment = types.StringValue(
						*deploymentResponse.CloudProperties.Google.Frontend.PrivateEndpoint.ServiceAttachment)
				}
			}
		}
		if plan.GoogleCloudProperties.Identity != nil {
			plan.GoogleCloudProperties.Identity.NginxaasServiceAccountUniqueId = types.StringNull()
			if deploymentResponse.CloudProperties.Google.Identity != nil &&
				deploymentResponse.CloudProperties.Google.Identity.NginxaasServiceAccountUniqueId != nil {
				plan.GoogleCloudProperties.Identity.NginxaasServiceAccountUniqueId = types.StringValue(
					*deploymentResponse.CloudProperties.Google.Identity.NginxaasServiceAccountUniqueId)
			}
		}
	}

	if plan.AwsCloudProperties != nil {
		plan.AwsCloudProperties.VpcID = types.StringValue(deploymentResponse.CloudProperties.Aws.VpcId)
		plan.AwsCloudProperties.AccountID = types.StringValue(deploymentResponse.CloudProperties.Aws.AccountId)
		if plan.AwsCloudProperties.TransitGatewayVpcAttachment != nil {
			plan.AwsCloudProperties.TransitGatewayVpcAttachment.VpcAttachmentID = transitGatewayVpcAttachmentIDValue(deploymentResponse)
		}
		if plan.AwsCloudProperties.Frontend.PrivateEndpoint != nil {
			plan.AwsCloudProperties.Frontend.PrivateEndpoint.PrivateLinkServiceEndpointName = plan.PrivateLinkServiceEndpointName
		}
		if plan.AwsCloudProperties.Frontend.ManagedPublicEndpoint != nil {
			plan.AwsCloudProperties.Frontend.ManagedPublicEndpoint.ServiceEndpoint = types.StringValue(
				*deploymentResponse.CloudProperties.Aws.Frontend.ManagedPublicEndpoint.ServiceEndpoint)
		}
	}

	// Set state to fully populated data
	diags = resp.State.Set(ctx, plan)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
}

// Read refreshes the Terraform state with latest data.
func (r *deploymentResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	// Get the current state.
	var state deploymentResourceModel
	diags := req.State.Get(ctx, &state)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	// get deployment by id
	id := state.Id.ValueString()
	deploymentObjectID, err := objects.Parse(id)
	if err != nil {
		resp.Diagnostics.AddError(
			"Unable to parse deployment Object ID",
			err.Error(),
		)
		return
	}

	deployment, err := r.client.GetDeploymentWithResponse(ctx, *deploymentObjectID)
	if err != nil {
		resp.Diagnostics.AddError(
			"Unable to read Deployment",
			err.Error(),
		)
		return
	}

	if deployment.StatusCode() != http.StatusOK {
		resp.Diagnostics.AddError(
			"Unable to read deployment",
			formatAPIError(deployment.StatusCode(), deployment.Body),
		)
		return
	}

	if deployment.JSON200 == nil {
		resp.Diagnostics.AddError(
			"Server returned empty deployment",
			"Received empty deployment object from server.",
		)
		return
	}

	// map response body to model
	deploymentResponse := deployment.JSON200
	state.Id = types.StringValue(deploymentResponse.Id.String())
	state.Name = types.StringValue(deploymentResponse.Name)
	state.Description = types.StringNull()
	if deploymentResponse.Description != "" {
		state.Description = types.StringValue(deploymentResponse.Description)
	}
	state.Cloud = types.StringValue(string(deploymentResponse.Cloud))
	state.NginxVersion = types.StringValue(deploymentResponse.Status.NginxTargetVersion)
	state.Capacity = types.Int64Value(int64(deploymentResponse.Scale.Capacity))
	state.NginxConfigID = types.StringValue(deploymentResponse.NginxConfigId.String())
	state.NginxConfigVersionID = types.StringValue(deploymentResponse.NginxConfigVersionId.String())
	state.OrganizationID = types.StringValue(deploymentResponse.OrganizationId.String())
	wafEnabled := types.BoolNull()
	if !state.WafEnabled.IsNull() && deploymentResponse.WafEnabled != nil {
		wafEnabled = types.BoolValue(*deploymentResponse.WafEnabled)
	}
	state.WafEnabled = wafEnabled
	state.WafVersion = wafVersionValue(deploymentResponse.Status)
	if deploymentResponse.CloudProperties.Google != nil {
		var googleCloudProperties GoogleCloudPropertiesModel
		googleCloudProperties.Region = types.StringValue(deploymentResponse.CloudProperties.Google.Region)
		googleCloudProperties.ProjectId = types.StringValue(deploymentResponse.CloudProperties.Google.ProjectId)
		googleCloudProperties.NetworkAttachment = types.StringNull()
		// The attachment may be owned by an f5ads_google_upstream_network_attachment resource, so it is only
		// tracked when previously managed here. It is not recorded on import, otherwise a configuration
		// without network_attachment would plan to detach an attachment owned by that resource.
		if state.GoogleCloudProperties != nil && !state.GoogleCloudProperties.NetworkAttachment.IsNull() {
			googleCloudProperties.NetworkAttachment = googleNetworkAttachmentValue(deploymentResponse.CloudProperties.Google.NetworkAttachment)
		}
		googleCloudProperties.LogProjectId = types.StringNull()
		if deploymentResponse.CloudProperties.Google.LogProjectId != nil {
			googleCloudProperties.LogProjectId = types.StringValue(*deploymentResponse.CloudProperties.Google.LogProjectId)
		}
		googleCloudProperties.MetricProjectId = types.StringNull()
		if deploymentResponse.CloudProperties.Google.MetricProjectId != nil {
			googleCloudProperties.MetricProjectId = types.StringValue(*deploymentResponse.CloudProperties.Google.MetricProjectId)
		}
		var identity *GoogleIdentityModel
		if state.GoogleCloudProperties != nil &&
			state.GoogleCloudProperties.Identity != nil &&
			deploymentResponse.CloudProperties.Google.Identity != nil {
			identity = &GoogleIdentityModel{
				NginxaasServiceAccountUniqueId:   types.StringNull(),
				WorkloadIdentityPoolProviderName: types.StringNull(),
			}
			if v := deploymentResponse.CloudProperties.Google.Identity.NginxaasServiceAccountUniqueId; v != nil {
				identity.NginxaasServiceAccountUniqueId = types.StringValue(*v)
			}
			if v := deploymentResponse.CloudProperties.Google.Identity.WorkloadIdentityPoolProviderName; v != nil {
				identity.WorkloadIdentityPoolProviderName = types.StringValue(*v)
			}
		}
		googleCloudProperties.Identity = identity

		var frontend GoogleFrontendModel
		if deploymentResponse.CloudProperties.Google.Frontend.ManagedPublicEndpoint != nil {
			var managedPublicEndpoint ManagedPublicEndpointModel
			managedPublicEndpoint.ServiceEndpoint = types.StringValue(
				*deploymentResponse.CloudProperties.Google.Frontend.ManagedPublicEndpoint.ServiceEndpoint)
			acl, err := aclFromAPI(ctx, deploymentResponse.CloudProperties.Google.Frontend.ManagedPublicEndpoint.Acl)
			if err != nil {
				resp.Diagnostics.AddError("Unable to decode deployment ACL", err.Error())
				return
			}
			managedPublicEndpoint.Acl = acl
			frontend.ManagedPublicEndpoint = &managedPublicEndpoint
		}
		if deploymentResponse.CloudProperties.Google.Frontend.PrivateEndpoint != nil {
			var privateEndpoint PrivateEndpointModel
			privateEndpoint.ServiceAttachmentAcceptList = types.ListNull(types.StringType)
			if deploymentResponse.CloudProperties.Google.Frontend.PrivateEndpoint.ServiceAttachment != nil {
				privateEndpoint.ServiceAttachment = types.StringValue(
					*deploymentResponse.CloudProperties.Google.Frontend.PrivateEndpoint.ServiceAttachment)
			}
			if acceptListResp := deploymentResponse.CloudProperties.Google.Frontend.PrivateEndpoint.ServiceAttachmentAcceptList; acceptListResp != nil && len(*acceptListResp) > 0 {
				privateEndpoint.ServiceAttachmentAcceptList = stringListFromAPI(*acceptListResp)
			}
			frontend.PrivateEndpoint = &privateEndpoint
		}
		googleCloudProperties.Frontend = frontend
		state.GoogleCloudProperties = &googleCloudProperties
	}

	if deploymentResponse.CloudProperties.Aws != nil {
		var priorMonitoring *AwsMonitoringModel
		if state.AwsCloudProperties != nil {
			priorMonitoring = state.AwsCloudProperties.Monitoring
		}
		var awsCloudProperties AwsCloudPropertiesModel
		awsCloudProperties.VpcID = types.StringValue(deploymentResponse.CloudProperties.Aws.VpcId)
		awsCloudProperties.AccountID = types.StringValue(deploymentResponse.CloudProperties.Aws.AccountId)
		awsCloudProperties.Region = types.StringValue(deploymentResponse.CloudProperties.Aws.Region)
		awsCloudProperties.Ipv4CidrBlock = types.StringValue(deploymentResponse.CloudProperties.Aws.Ipv4CidrBlock)

		var identity *AwsIdentityModel
		if deploymentResponse.CloudProperties.Aws.Identity != nil &&
			deploymentResponse.CloudProperties.Aws.Identity.CustomerRoleArn != nil {
			identity = &AwsIdentityModel{
				CustomerRoleArn: types.StringValue(*deploymentResponse.CloudProperties.Aws.Identity.CustomerRoleArn),
			}
		}
		awsCloudProperties.Identity = identity

		var frontend AwsFrontendModel
		if deploymentResponse.CloudProperties.Aws.Frontend.ManagedPublicEndpoint != nil {
			var managedPublicEndpoint ManagedPublicEndpointModel
			managedPublicEndpoint.ServiceEndpoint = types.StringValue(
				*deploymentResponse.CloudProperties.Aws.Frontend.ManagedPublicEndpoint.ServiceEndpoint)
			acl, err := aclFromAPI(ctx, deploymentResponse.CloudProperties.Aws.Frontend.ManagedPublicEndpoint.Acl)
			if err != nil {
				resp.Diagnostics.AddError("Unable to decode deployment ACL", err.Error())
				return
			}
			managedPublicEndpoint.Acl = acl
			frontend.ManagedPublicEndpoint = &managedPublicEndpoint
		}

		awsCloudProperties.Frontend = frontend
		if deploymentResponse.CloudProperties.Aws.Frontend.PrivateEndpoint != nil {
			awsCloudProperties.Frontend.PrivateEndpoint = &AwsPrivateEndpointModel{
				PrivateLinkServiceEndpointName: awsPrivateLinkServiceEndpointName(deploymentResponse),
			}
		}

		var monitoring AwsMonitoringModel
		if apiMon := deploymentResponse.CloudProperties.Aws.Monitoring; apiMon != nil {
			if apiMon.Logs != nil && apiMon.Logs.Enabled != nil && *apiMon.Logs.Enabled {
				monitoring.Logs = &AwsMonitoringExportModel{CloudwatchGroup: types.StringPointerValue(apiMon.Logs.CloudwatchGroup)}
			}
			if apiMon.Metrics != nil && apiMon.Metrics.Enabled != nil && *apiMon.Metrics.Enabled {
				monitoring.Metrics = &AwsMonitoringExportModel{CloudwatchGroup: types.StringPointerValue(apiMon.Metrics.CloudwatchGroup)}
			}
		}
		if priorMonitoring != nil || monitoring.Logs != nil || monitoring.Metrics != nil {
			awsCloudProperties.Monitoring = &monitoring
		}
		awsCloudProperties.TransitGatewayVpcAttachment = transitGatewayVpcAttachmentFromAPI(deploymentResponse.CloudProperties.Aws.TransitGatewayVpcAttachment)
		state.AwsCloudProperties = &awsCloudProperties
	}

	state.PrivateLinkServiceEndpointName = awsPrivateLinkServiceEndpointName(deploymentResponse)
	// Set refreshed state.
	diags = resp.State.Set(ctx, state)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
}

// Update updates the terraform resource and sets it in the configuration on success.
func (r *deploymentResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	// Retrieve values from plan
	var plan deploymentResourceModel
	diags := req.Plan.Get(ctx, &plan)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	var state deploymentResourceModel
	diags = req.State.Get(ctx, &state)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Generate API request body from plan
	// get deployment by id
	id := plan.Id.ValueString()
	deploymentObjectID, err := objects.Parse(id)
	if err != nil {
		resp.Diagnostics.AddError(
			"Unable to parse deployment Object ID",
			err.Error(),
		)
		return
	}

	nginxConfigId, err := objects.Parse(plan.NginxConfigID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError(
			"Unable to parse NGINX Config Object ID",
			err.Error(),
		)
		return
	}

	nginxConfigVersionId, err := objects.Parse(plan.NginxConfigVersionID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError(
			"Unable to parse NGINX Config Version Object ID",
			err.Error(),
		)
		return
	}

	emptyStr := ""
	description := &emptyStr
	if !plan.Description.IsNull() {
		description = plan.Description.ValueStringPointer()
	}

	depUpdateReq := deployments.UpdateDeploymentJSONRequestBody{
		Description: description,
		Scale: &deployments.DeploymentScale{
			Capacity: int(plan.Capacity.ValueInt64()),
		},
		NginxConfigId:        nginxConfigId,
		NginxConfigVersionId: nginxConfigVersionId,
	}

	wafEnabled := false
	if !plan.WafEnabled.IsNull() {
		wafEnabled = plan.WafEnabled.ValueBool()
	}
	depUpdateReq.WafEnabled = &wafEnabled

	if plan.GoogleCloudProperties != nil {
		var depFrontendManagedPublicEndpoint *deployments.UpdateManagedPublicEndpoint
		if plan.GoogleCloudProperties.Frontend.ManagedPublicEndpoint != nil {
			depFrontendManagedPublicEndpoint = &deployments.UpdateManagedPublicEndpoint{}
			acl, err := aclToAPI(ctx, plan.GoogleCloudProperties.Frontend.ManagedPublicEndpoint.Acl)
			if err != nil {
				resp.Diagnostics.AddError("Unable to encode deployment ACL", err.Error())
				return
			}
			depFrontendManagedPublicEndpoint.Acl = &acl
		}
		var depFrontendPrivateEndpoint *deployments.UpdateGooglePrivateEndpoint
		if plan.GoogleCloudProperties.Frontend.PrivateEndpoint != nil {
			depFrontendPrivateEndpoint = &deployments.UpdateGooglePrivateEndpoint{}
			acceptListPlan := plan.GoogleCloudProperties.Frontend.PrivateEndpoint.ServiceAttachmentAcceptList
			acceptListValues, err := stringListToAPI(ctx, acceptListPlan)
			if err != nil {
				resp.Diagnostics.AddError("Unable to encode service attachment accept list", err.Error())
				return
			}
			depFrontendPrivateEndpoint.ServiceAttachmentAcceptList = &acceptListValues
		}

		emptyStr := ""
		logProjectId := &emptyStr
		if !plan.GoogleCloudProperties.LogProjectId.IsNull() {
			logProjectId = plan.GoogleCloudProperties.LogProjectId.ValueStringPointer()
		}
		metricProjectId := &emptyStr
		if !plan.GoogleCloudProperties.MetricProjectId.IsNull() {
			metricProjectId = plan.GoogleCloudProperties.MetricProjectId.ValueStringPointer()
		}
		identity := &deployments.UpdateGoogleIdentity{
			WorkloadIdentityPoolProviderName: &emptyStr,
		}
		if plan.GoogleCloudProperties.Identity != nil && !plan.GoogleCloudProperties.Identity.WorkloadIdentityPoolProviderName.IsNull() {
			identity.WorkloadIdentityPoolProviderName = plan.GoogleCloudProperties.Identity.WorkloadIdentityPoolProviderName.ValueStringPointer()
		}

		// Omit network_attachment unless it is managed here so that an
		// f5ads_google_upstream_network_attachment resource can own it instead.
		var networkAttachment *string
		if !plan.GoogleCloudProperties.NetworkAttachment.IsNull() {
			networkAttachment = plan.GoogleCloudProperties.NetworkAttachment.ValueStringPointer()
		} else if state.GoogleCloudProperties != nil && !state.GoogleCloudProperties.NetworkAttachment.IsNull() {
			networkAttachment = &emptyStr
		}

		depUpdateReq.CloudProperties = &deployments.UpdateDeploymentCloudProperties{
			Google: &deployments.UpdateGoogleDeploymentProperties{
				Frontend: &deployments.UpdateGoogleFrontendInfo{
					ManagedPublicEndpoint: depFrontendManagedPublicEndpoint,
					PrivateEndpoint:       depFrontendPrivateEndpoint,
				},
				LogProjectId:      logProjectId,
				MetricProjectId:   metricProjectId,
				NetworkAttachment: networkAttachment,
				Identity:          identity,
			},
		}
	}

	if plan.AwsCloudProperties != nil {
		var depFrontendManagedPublicEndpoint *deployments.UpdateManagedPublicEndpoint
		if plan.AwsCloudProperties.Frontend.ManagedPublicEndpoint != nil {
			depFrontendManagedPublicEndpoint = &deployments.UpdateManagedPublicEndpoint{}
			acl, err := aclToAPI(ctx, plan.AwsCloudProperties.Frontend.ManagedPublicEndpoint.Acl)
			if err != nil {
				resp.Diagnostics.AddError("Unable to encode deployment ACL", err.Error())
				return
			}
			depFrontendManagedPublicEndpoint.Acl = &acl
		}

		// Always send monitoring so that removing the block disables export.
		monitoring := &deployments.AWSMonitoring{
			Logs:    &deployments.AWSMonitoringLogs{Enabled: new(bool)},
			Metrics: &deployments.AWSMonitoringMetrics{Enabled: new(bool)},
		}
		if mon := plan.AwsCloudProperties.Monitoring; mon != nil {
			if mon.Logs != nil {
				*monitoring.Logs.Enabled = true
				monitoring.Logs.CloudwatchGroup = mon.Logs.CloudwatchGroup.ValueStringPointer()
			}
			if mon.Metrics != nil {
				*monitoring.Metrics.Enabled = true
				monitoring.Metrics.CloudwatchGroup = mon.Metrics.CloudwatchGroup.ValueStringPointer()
			}
		}

		emptyStr := ""
		customerRoleArn := &emptyStr
		if plan.AwsCloudProperties.Identity != nil {
			customerRoleArn = plan.AwsCloudProperties.Identity.CustomerRoleArn.ValueStringPointer()
		}

		var depFrontendPrivateEndpoint *deployments.AWSPrivateEndpoint
		if plan.AwsCloudProperties.Frontend.PrivateEndpoint != nil {
			// The allowlist is owned by f5ads_aws_private_endpoint_connection; it is filled from the live deployment at request time.
			depFrontendPrivateEndpoint = &deployments.AWSPrivateEndpoint{}
		}

		depUpdateReq.CloudProperties = &deployments.UpdateDeploymentCloudProperties{
			Aws: &deployments.UpdateAWSDeploymentProperties{
				Frontend: &deployments.UpdateAWSFrontendInfo{
					ManagedPublicEndpoint: depFrontendManagedPublicEndpoint,
					PrivateEndpoint:       depFrontendPrivateEndpoint,
				},
				Identity: &deployments.UpdateAWSIdentity{
					CustomerRoleArn: customerRoleArn,
				},
				Monitoring: monitoring,
				// Always sent so removing the block removes the Transit Gateway connection.
				TransitGatewayVpcAttachment: transitGatewayVpcAttachmentToAPI(plan.AwsCloudProperties.TransitGatewayVpcAttachment),
			},
		}
	}

	dep, err := updateDeploymentWithETag(ctx, r.client, *deploymentObjectID, func(current *deployments.Deployment) (*deployments.DeploymentUpdateRequest, error) {
		return preserveAWSPrivateEndpointAllowlist(omitUnchangedNetworkAttachment(depUpdateReq, current), current), nil
	}, false)
	if err != nil {
		resp.Diagnostics.AddError(
			"Error updating deployment",
			"could not update deployment: "+err.Error(),
		)
		return
	}

	if dep.StatusCode() != http.StatusAccepted {
		resp.Diagnostics.AddError(
			"Error updating deployment",
			formatAPIError(dep.StatusCode(), dep.Body),
		)
		return
	}

	if dep.JSON202 == nil {
		resp.Diagnostics.AddError(
			"Server returned empty deployment",
			"Received empty deployment object from server.",
		)
		return
	}

	ready, err := waitUntilDeploymentReady(ctx, r.client, deploymentObjectID)
	if err != nil {
		resp.Diagnostics.AddError(
			"Error polling deployment update",
			"could not poll deployment update, unexpected error: "+err.Error(),
		)
		return
	}

	deploymentResponse := ready.JSON200
	// map response body to model
	plan.Id = types.StringValue(deploymentResponse.Id.String())
	plan.Cloud = types.StringValue(string(deploymentResponse.Cloud))
	plan.NginxVersion = types.StringValue(deploymentResponse.Status.NginxTargetVersion)
	plan.WafVersion = knownOr(plan.WafVersion, wafVersionValue(deploymentResponse.Status))
	plan.OrganizationID = types.StringValue(deploymentResponse.OrganizationId.String())
	plan.PrivateLinkServiceEndpointName = knownOr(plan.PrivateLinkServiceEndpointName, awsPrivateLinkServiceEndpointName(deploymentResponse))
	if plan.GoogleCloudProperties != nil {
		plan.GoogleCloudProperties.ProjectId = types.StringValue(deploymentResponse.CloudProperties.Google.ProjectId)
		if plan.GoogleCloudProperties.Frontend.ManagedPublicEndpoint != nil {
			plan.GoogleCloudProperties.Frontend.ManagedPublicEndpoint.ServiceEndpoint = types.StringValue(
				*deploymentResponse.CloudProperties.Google.Frontend.ManagedPublicEndpoint.ServiceEndpoint)
		}
		if plan.GoogleCloudProperties.Frontend.PrivateEndpoint != nil {
			if deploymentResponse.CloudProperties.Google.Frontend.PrivateEndpoint != nil &&
				deploymentResponse.CloudProperties.Google.Frontend.PrivateEndpoint.ServiceAttachment != nil {
				plan.GoogleCloudProperties.Frontend.PrivateEndpoint.ServiceAttachment = types.StringValue(
					*deploymentResponse.CloudProperties.Google.Frontend.PrivateEndpoint.ServiceAttachment)
			}
		}
		if plan.GoogleCloudProperties.Identity != nil {
			plan.GoogleCloudProperties.Identity.NginxaasServiceAccountUniqueId = types.StringNull()
			if deploymentResponse.CloudProperties.Google.Identity != nil &&
				deploymentResponse.CloudProperties.Google.Identity.NginxaasServiceAccountUniqueId != nil {
				plan.GoogleCloudProperties.Identity.NginxaasServiceAccountUniqueId = types.StringValue(
					*deploymentResponse.CloudProperties.Google.Identity.NginxaasServiceAccountUniqueId)
			}
		}
	}

	if plan.AwsCloudProperties != nil {
		plan.AwsCloudProperties.VpcID = types.StringValue(deploymentResponse.CloudProperties.Aws.VpcId)
		plan.AwsCloudProperties.AccountID = types.StringValue(deploymentResponse.CloudProperties.Aws.AccountId)
		if plan.AwsCloudProperties.TransitGatewayVpcAttachment != nil {
			plan.AwsCloudProperties.TransitGatewayVpcAttachment.VpcAttachmentID = transitGatewayVpcAttachmentIDValue(deploymentResponse)
		}
		if plan.AwsCloudProperties.Frontend.PrivateEndpoint != nil {
			plan.AwsCloudProperties.Frontend.PrivateEndpoint.PrivateLinkServiceEndpointName = plan.PrivateLinkServiceEndpointName
		}
		if plan.AwsCloudProperties.Frontend.ManagedPublicEndpoint != nil {
			plan.AwsCloudProperties.Frontend.ManagedPublicEndpoint.ServiceEndpoint = types.StringValue(
				*deploymentResponse.CloudProperties.Aws.Frontend.ManagedPublicEndpoint.ServiceEndpoint)
		}
	}

	plan.Capacity = types.Int64Value(int64(deploymentResponse.Scale.Capacity))
	plan.NginxConfigID = types.StringValue(deploymentResponse.NginxConfigId.String())
	plan.NginxConfigVersionID = types.StringValue(deploymentResponse.NginxConfigVersionId.String())

	// Set state
	diags = resp.State.Set(ctx, plan)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
}

// Delete deletes the resource and removes it from the terraform configuration.
func (r *deploymentResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	// Retrieve state.
	var state deploymentResourceModel
	diags := req.State.Get(ctx, &state)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	// get deployment by id
	id := state.Id.ValueString()
	deploymentObjectID, err := objects.Parse(id)
	if err != nil {
		resp.Diagnostics.AddError(
			"Unable to parse deployment Object ID",
			err.Error(),
		)
		return
	}

	dep, err := r.client.DeleteDeploymentWithResponse(ctx, *deploymentObjectID)
	if err != nil {
		resp.Diagnostics.AddError(
			"Error deleting deployment",
			"could not delete deployment, unexpected error: "+err.Error(),
		)
		return
	}
	if dep.StatusCode() != http.StatusAccepted {
		resp.Diagnostics.AddError(
			"Error deleting deployment",
			formatAPIError(dep.StatusCode(), dep.Body),
		)
		return
	}

	err = waitUntilDeploymentDeleted(ctx, r.client, deploymentObjectID)
	if err != nil {
		resp.Diagnostics.AddError(
			"Error polling deployment deletion",
			"could not poll deployment deletion, unexpected error: "+err.Error(),
		)
		return
	}
}

func (r *deploymentResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	// Retrieve import ID and save to id attribute
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

func (r *deploymentResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	// Add a nil check to ensure the provider has been configured.
	if req.ProviderData == nil {
		return
	}

	clients, ok := req.ProviderData.(*apiClients)
	if !ok {
		resp.Diagnostics.AddError(
			"Unexpected Data Source Configure Type",
			fmt.Sprintf("Expected *apiClients, got: %T. Please report this issue to the provider.", req.ProviderData),
		)
		return
	}

	r.client = clients.deployments
}

func aclToAPI(ctx context.Context, value types.List) ([]deployments.ManagedPublicEndpointACLRule, error) {
	var rules []ManagedPublicEndpointACLModel
	if err := collectionElementsAs(ctx, value, &rules); err != nil {
		return nil, err
	}
	acl := make([]deployments.ManagedPublicEndpointACLRule, 0, len(rules))
	for _, rule := range rules {
		prefixes, err := stringListToAPI(ctx, rule.SourcePrefixes)
		if err != nil {
			return nil, fmt.Errorf("source_prefixes: %w", err)
		}
		protocol := deployments.ManagedPublicEndpointACLRuleProtocol(rule.Protocol.ValueString())
		acl = append(acl, deployments.ManagedPublicEndpointACLRule{
			SourcePrefixes: prefixes,
			PortRange:      rule.PortRange.ValueStringPointer(),
			Protocol:       &protocol,
		})
	}
	return acl, nil
}

func aclFromAPI(ctx context.Context, rules []deployments.ManagedPublicEndpointACLRule) (types.List, error) {
	acl := make([]ManagedPublicEndpointACLModel, 0, len(rules))
	for _, rule := range rules {
		model := ManagedPublicEndpointACLModel{
			SourcePrefixes: stringListFromAPI(rule.SourcePrefixes),
			PortRange:      types.StringPointerValue(rule.PortRange),
			Protocol:       types.StringNull(),
		}
		if rule.Protocol != nil {
			model.Protocol = types.StringValue(string(*rule.Protocol))
		}
		acl = append(acl, model)
	}
	value, diags := types.ListValueFrom(ctx, aclRuleType, acl)
	return value, diagnosticsError(diags)
}

func (r *deploymentResource) ValidateConfig(
	ctx context.Context,
	req resource.ValidateConfigRequest,
	resp *resource.ValidateConfigResponse,
) {
	// Config values may be unknown during validation (from variables or conditional expressions),
	// so read only the attributes needed as types.Object instead of decoding into struct pointers
	var google, aws types.Object
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("google_cloud_properties"), &google)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("aws_cloud_properties"), &aws)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if google.IsUnknown() || aws.IsUnknown() {
		return
	}

	if google.IsNull() && aws.IsNull() {
		resp.Diagnostics.AddError(
			"Invalid Configuration",
			"Either google_cloud_properties or aws_cloud_properties must be specified.",
		)
		return
	}

	if !google.IsNull() && !aws.IsNull() {
		resp.Diagnostics.AddError(
			"Invalid Configuration",
			"Only one of google_cloud_properties or aws_cloud_properties can be specified.",
		)
		return
	}

	if !google.IsNull() {
		var mpe, pe types.Object
		frontend := path.Root("google_cloud_properties").AtName("frontend")
		resp.Diagnostics.Append(req.Config.GetAttribute(ctx, frontend.AtName("managed_public_endpoint"), &mpe)...)
		resp.Diagnostics.Append(req.Config.GetAttribute(ctx, frontend.AtName("private_endpoint"), &pe)...)
		if resp.Diagnostics.HasError() {
			return
		}
		if mpe.IsUnknown() || pe.IsUnknown() {
			return
		}
		if mpe.IsNull() && pe.IsNull() {
			resp.Diagnostics.AddError(
				"Invalid Configuration",
				"Either managed_public_endpoint or private_endpoint must be specified within the frontend block of google_cloud_properties.",
			)
			return
		}
		if !mpe.IsNull() && !pe.IsNull() {
			resp.Diagnostics.AddError(
				"Invalid Configuration",
				"Only one of managed_public_endpoint or private_endpoint can be specified within the frontend block of google_cloud_properties.",
			)
			return
		}
	}
	if !aws.IsNull() {
		var mpe, pe types.Object
		frontend := path.Root("aws_cloud_properties").AtName("frontend")
		resp.Diagnostics.Append(req.Config.GetAttribute(ctx, frontend.AtName("managed_public_endpoint"), &mpe)...)
		resp.Diagnostics.Append(req.Config.GetAttribute(ctx, frontend.AtName("private_endpoint"), &pe)...)
		if resp.Diagnostics.HasError() {
			return
		}
		if mpe.IsUnknown() || pe.IsUnknown() {
			return
		}
		if mpe.IsNull() == pe.IsNull() {
			resp.Diagnostics.AddError(
				"Invalid Configuration",
				"Exactly one of managed_public_endpoint or private_endpoint must be specified within the frontend block of aws_cloud_properties.",
			)
			return
		}

		// Telemetry export uses the customer IAM role, so it fails without identity.
		var identity, logs, metrics types.Object
		monitoring := path.Root("aws_cloud_properties").AtName("monitoring")
		resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("aws_cloud_properties").AtName("identity"), &identity)...)
		resp.Diagnostics.Append(req.Config.GetAttribute(ctx, monitoring.AtName("logs"), &logs)...)
		resp.Diagnostics.Append(req.Config.GetAttribute(ctx, monitoring.AtName("metrics"), &metrics)...)
		if resp.Diagnostics.HasError() {
			return
		}
		if identity.IsNull() {
			if !logs.IsNull() && !logs.IsUnknown() {
				resp.Diagnostics.AddAttributeError(
					monitoring.AtName("logs"),
					"Invalid Configuration",
					"monitoring.logs requires identity.customer_role_arn to be set within aws_cloud_properties.",
				)
			}
			if !metrics.IsNull() && !metrics.IsUnknown() {
				resp.Diagnostics.AddAttributeError(
					monitoring.AtName("metrics"),
					"Invalid Configuration",
					"monitoring.metrics requires identity.customer_role_arn to be set within aws_cloud_properties.",
				)
			}
		}
	}
}

// omitUnchangedNetworkAttachment drops network_attachment from the request when the deployment already uses
// that value, for example on the first apply after importing a deployment with an inline attachment.
func omitUnchangedNetworkAttachment(req deployments.DeploymentUpdateRequest, current *deployments.Deployment) deployments.DeploymentUpdateRequest {
	if req.CloudProperties == nil || req.CloudProperties.Google == nil || req.CloudProperties.Google.NetworkAttachment == nil ||
		*req.CloudProperties.Google.NetworkAttachment != googleNetworkAttachment(current) {
		return req
	}
	google := *req.CloudProperties.Google
	google.NetworkAttachment = nil
	cloudProperties := *req.CloudProperties
	cloudProperties.Google = &google
	req.CloudProperties = &cloudProperties
	return req
}

// preserveAWSPrivateEndpointAllowlist echoes the live allowlist because the API clears it when a private_endpoint
// update omits it, which would drop entries managed by f5ads_aws_private_endpoint_connection.
// Paired with the ETag it also cannot race their changes.
func preserveAWSPrivateEndpointAllowlist(req deployments.DeploymentUpdateRequest, current *deployments.Deployment) *deployments.DeploymentUpdateRequest {
	if req.CloudProperties == nil || req.CloudProperties.Aws == nil || req.CloudProperties.Aws.Frontend == nil ||
		req.CloudProperties.Aws.Frontend.PrivateEndpoint == nil {
		return &req
	}
	allowlist := awsPrivateEndpointAllowlist(current)
	if allowlist == nil {
		return &req
	}
	preserved := slices.Clone(allowlist)
	aws := *req.CloudProperties.Aws
	frontend := *aws.Frontend
	privateEndpoint := *frontend.PrivateEndpoint
	privateEndpoint.PrivateLinkConnectionAllowList = &preserved
	frontend.PrivateEndpoint = &privateEndpoint
	aws.Frontend = &frontend
	cloudProperties := *req.CloudProperties
	cloudProperties.Aws = &aws
	req.CloudProperties = &cloudProperties
	return &req
}

func updateDeploymentWithETag(
	ctx context.Context,
	client *deployments.ClientWithResponses,
	id objects.ID,
	buildRequest func(*deployments.Deployment) (*deployments.DeploymentUpdateRequest, error),
	notFoundIsSuccess bool,
) (*deployments.UpdateDeploymentResponse, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Minute)
	defer cancel()

	return backoff.Retry(ctx, func() (*deployments.UpdateDeploymentResponse, error) {
		current, err := client.GetDeploymentWithResponse(ctx, id)
		if err != nil {
			return nil, backoff.Permanent(fmt.Errorf("unable to GET deployment while retrieving its ETag: %w", err))
		}
		if current.StatusCode() == http.StatusNotFound && notFoundIsSuccess {
			return nil, nil
		}
		if current.StatusCode() != http.StatusOK {
			err := fmt.Errorf("GET deployment failed while retrieving its ETag: %s", formatAPIError(current.StatusCode(), current.Body))
			if current.StatusCode() == http.StatusTooManyRequests || current.StatusCode() >= http.StatusInternalServerError {
				return nil, err
			}
			return nil, backoff.Permanent(err)
		}
		if current.JSON200 == nil {
			return nil, backoff.Permanent(errors.New("server returned empty deployment"))
		}

		body, err := buildRequest(current.JSON200)
		if err != nil {
			return nil, backoff.Permanent(err)
		}
		if body == nil {
			return nil, nil
		}

		etag := current.HTTPResponse.Header.Get("ETag")
		if etag == "" {
			return nil, backoff.Permanent(errors.New("deployment GET response is missing ETag; refusing an unsafe deployment update"))
		}

		updated, err := client.UpdateDeploymentWithResponse(ctx, id, &deployments.UpdateDeploymentParams{IfMatch: &etag}, *body)
		if err != nil {
			return nil, backoff.Permanent(fmt.Errorf("unable to patch deployment: %w", err))
		}
		if updated.StatusCode() == http.StatusPreconditionFailed {
			// Re-read and rebuild the request after a conflict so parallel connection changes are merged.
			return nil, errors.New("deployment changed concurrently; retrying deployment update")
		}
		return updated, nil
	}, backoff.WithMaxElapsedTime(15*time.Minute))
}

// deploymentFailure returns an error with the state details reported by F5 ADS.
func deploymentFailure(status deployments.DeploymentStatus) error {
	phase, state := "provisioning", status.ProvisioningState
	if state.State != deployments.DeploymentStateStateFailed {
		phase, state = "configuration", status.ConfigState
	}
	if state.State != deployments.DeploymentStateStateFailed {
		return nil
	}
	message := "deployment " + phase + " failed"
	if state.Details != nil && *state.Details != "" {
		message += ": " + *state.Details
	}
	return errors.New(message)
}

func waitUntilDeploymentReady(
	ctx context.Context,
	c *deployments.ClientWithResponses,
	deploymentObjectID *objects.ID,
) (*deployments.GetDeploymentResponse, error) {
	operation := func() (*deployments.GetDeploymentResponse, error) {
		resp, err := c.GetDeploymentWithResponse(ctx, *deploymentObjectID)
		if err != nil {
			return nil, backoff.Permanent(errors.New("unable to get deployment: " + err.Error()))
		}

		if resp.StatusCode() == http.StatusUnauthorized ||
			resp.StatusCode() == http.StatusForbidden ||
			resp.StatusCode() == http.StatusNotFound {
			return nil, backoff.Permanent(errors.New(formatAPIError(resp.StatusCode(), resp.Body)))
		}

		if resp.StatusCode() >= http.StatusInternalServerError {
			return nil, errors.New(formatAPIError(resp.StatusCode(), resp.Body))
		}

		if resp.StatusCode() == http.StatusTooManyRequests {
			return nil, errors.New(formatAPIError(resp.StatusCode(), resp.Body))
		}

		if resp.StatusCode() != http.StatusOK {
			return nil, backoff.Permanent(errors.New(formatAPIError(resp.StatusCode(), resp.Body)))
		}

		if resp.StatusCode() == http.StatusOK && resp.JSON200 == nil {
			return nil, backoff.Permanent(errors.New("server returned empty deployment"))
		}

		if resp.StatusCode() == http.StatusOK && resp.JSON200 != nil {
			deployment := resp.JSON200
			if err := deploymentFailure(deployment.Status); err != nil {
				return nil, backoff.Permanent(err)
			}
			if deployment.Status.ProvisioningState.State == deployments.DeploymentStateStateSuspended {
				return nil, backoff.Permanent(errors.New("deployment suspended"))
			}
			if deployment.Status.ProvisioningState.State == deployments.DeploymentStateStateDeleting {
				return nil, backoff.Permanent(errors.New("deployment deleting"))
			}
			if deployment.Status.ProvisioningState.State != deployments.DeploymentStateStateReady ||
				deployment.Status.ConfigState.State != deployments.DeploymentStateStateReady {
				return nil, errors.New("deployment is not in a ready state")
			}
		}

		return resp, nil
	}

	result, err := backoff.Retry(ctx, operation, backoff.WithMaxElapsedTime(900*time.Second))
	if err != nil {
		return nil, err
	}
	return result, nil
}

func waitUntilDeploymentDeleted(
	ctx context.Context,
	c *deployments.ClientWithResponses,
	deploymentObjectID *objects.ID,
) (err error) {
	operation := func() (_ *deployments.Deployment, _ error) {
		resp, err := c.GetDeploymentWithResponse(ctx, *deploymentObjectID)
		if err != nil {
			return nil, backoff.Permanent(errors.New("unable to get deployment: " + err.Error()))
		}

		if resp.StatusCode() == http.StatusUnauthorized ||
			resp.StatusCode() == http.StatusForbidden {
			return nil, backoff.Permanent(errors.New(formatAPIError(resp.StatusCode(), resp.Body)))
		}

		if resp.StatusCode() >= http.StatusInternalServerError {
			return nil, errors.New(formatAPIError(resp.StatusCode(), resp.Body))
		}

		if resp.StatusCode() == http.StatusTooManyRequests {
			return nil, errors.New(formatAPIError(resp.StatusCode(), resp.Body))
		}

		if resp.StatusCode() != http.StatusNotFound {
			return nil, errors.New("deployment still exists")
		}

		return nil, nil
	}

	_, err = backoff.Retry(ctx, operation, backoff.WithMaxElapsedTime(900*time.Second))
	if err != nil {
		return err
	}
	return nil
}
