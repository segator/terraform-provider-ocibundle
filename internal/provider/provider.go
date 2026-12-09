// Package provider exposes the OCI bundle Terraform provider.
package provider

import (
	"context"
	"os"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/provider/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/segator/terraform-provider-ocibundle/internal/registry"
)

type OCIProvider struct{ version string }

type providerClients struct {
	registry   *registry.Client
	kubernetes types.Object
}
type providerModel struct {
	Kubernetes    types.Object `tfsdk:"kubernetes"`
	Registry      types.String `tfsdk:"registry"`
	Username      types.String `tfsdk:"username"`
	Password      types.String `tfsdk:"password"`
	PlainHTTP     types.Bool   `tfsdk:"plain_http"`
	CACertificate types.String `tfsdk:"ca_certificate"`
	Timeout       types.String `tfsdk:"timeout"`
}

func New(version string) func() provider.Provider {
	return func() provider.Provider { return &OCIProvider{version: version} }
}
func (p *OCIProvider) Metadata(_ context.Context, _ provider.MetadataRequest, resp *provider.MetadataResponse) {
	resp.TypeName = "ocibundle"
	resp.Version = p.version
}
func (p *OCIProvider) Schema(_ context.Context, _ provider.SchemaRequest, resp *provider.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Publish deterministic Flux-compatible OCI bundles using native registry access.",
		Attributes: map[string]schema.Attribute{
			"registry": schema.StringAttribute{Optional: true, Description: "Registry hostname with optional port. Required when publishing an artifact."},
			"kubernetes": schema.SingleNestedAttribute{Optional: true, Description: "Explicit connection for Flux synchronization. May resolve during initial apply.", Attributes: map[string]schema.Attribute{
				"host":                   schema.StringAttribute{Required: true, Description: "Kubernetes HTTPS API endpoint."},
				"cluster_ca_certificate": schema.StringAttribute{Optional: true, Description: "Trusted cluster CA in PEM format."},
				"token":                  schema.StringAttribute{Optional: true, Sensitive: true, Description: "Bearer token."},
				"client_certificate":     schema.StringAttribute{Optional: true, Description: "Client certificate in PEM format."},
				"client_key":             schema.StringAttribute{Optional: true, Sensitive: true, Description: "Client private key in PEM format."},
				"exec": schema.SingleNestedAttribute{Optional: true, Description: "Explicit client-go credential plugin.", Attributes: map[string]schema.Attribute{
					"api_version": schema.StringAttribute{Required: true},
					"command":     schema.StringAttribute{Required: true},
					"args":        schema.ListAttribute{Optional: true, ElementType: types.StringType},
					"env":         schema.MapAttribute{Optional: true, Sensitive: true, ElementType: types.StringType},
				}},
			}},
			"username":       schema.StringAttribute{Optional: true, Description: "Registry username. Defaults to OCIBUNDLE_USERNAME when omitted."},
			"password":       schema.StringAttribute{Optional: true, Sensitive: true, Description: "Registry password or token. Defaults to OCIBUNDLE_PASSWORD when omitted."},
			"plain_http":     schema.BoolAttribute{Optional: true, Description: "Allow plain HTTP. Default false. Only use for a trusted local registry."},
			"ca_certificate": schema.StringAttribute{Optional: true, Description: "Additional trusted CA certificates in PEM format. System trust is always retained."},
			"timeout":        schema.StringAttribute{Optional: true, Description: "Maximum duration of each registry operation, for example 2m. Default 2m."},
		},
	}
}
func (p *OCIProvider) Configure(ctx context.Context, req provider.ConfigureRequest, resp *provider.ConfigureResponse) {
	var data providerModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}
	clients := &providerClients{kubernetes: data.Kubernetes}
	resp.ResourceData = clients
	validateKubernetes(ctx, data.Kubernetes, &resp.Diagnostics)
	if resp.Diagnostics.HasError() || data.Registry.IsNull() {
		return
	}
	if data.Registry.IsUnknown() || data.Username.IsUnknown() || data.Password.IsUnknown() || data.PlainHTTP.IsUnknown() || data.CACertificate.IsUnknown() || data.Timeout.IsUnknown() {
		return
	}
	username, password := data.Username.ValueString(), data.Password.ValueString()
	if data.Username.IsNull() {
		username = os.Getenv("OCIBUNDLE_USERNAME")
	}
	if data.Password.IsNull() {
		password = os.Getenv("OCIBUNDLE_PASSWORD")
	}
	timeout := 2 * time.Minute
	if !data.Timeout.IsNull() {
		var err error
		timeout, err = time.ParseDuration(data.Timeout.ValueString())
		if err != nil || timeout <= 0 {
			resp.Diagnostics.AddError("Invalid timeout", "timeout must be a positive Go duration, such as 30s or 2m.")
			return
		}
	}
	client, err := registry.New(data.Registry.ValueString(), username, password, data.CACertificate.ValueString(), data.PlainHTTP.ValueBool(), timeout)
	if err != nil {
		resp.Diagnostics.AddError("Invalid registry configuration", err.Error())
		return
	}
	clients.registry = client
}
func (p *OCIProvider) Resources(_ context.Context) []func() resource.Resource {
	return []func() resource.Resource{NewArtifactResource, NewFluxSyncResource}
}
func (p *OCIProvider) DataSources(_ context.Context) []func() datasource.DataSource { return nil }
