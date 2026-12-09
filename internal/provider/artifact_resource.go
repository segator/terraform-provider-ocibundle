package provider

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/mapdefault"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/segator/terraform-provider-ocibundle/internal/bundle"
	"github.com/segator/terraform-provider-ocibundle/internal/registry"
)

var (
	_          resource.Resource                   = (*artifactResource)(nil)
	_          resource.ResourceWithConfigure      = (*artifactResource)(nil)
	_          resource.ResourceWithValidateConfig = (*artifactResource)(nil)
	_          resource.ResourceWithModifyPlan     = (*artifactResource)(nil)
	_          resource.ResourceWithImportState    = (*artifactResource)(nil)
	contentTag                                     = regexp.MustCompile(`^sha256-[a-f0-9]{64}$`)
)

type artifactResource struct{ client *registry.Client }
type artifactModel struct {
	Repository     types.String `tfsdk:"repository"`
	Files          types.Map    `tfsdk:"files"`
	Annotations    types.Map    `tfsdk:"annotations"`
	RetainOnDelete types.Bool   `tfsdk:"retain_on_delete"`
	ID             types.String `tfsdk:"id"`
	ContentHash    types.String `tfsdk:"content_hash"`
	Tag            types.String `tfsdk:"tag"`
	Digest         types.String `tfsdk:"digest"`
	RepositoryURL  types.String `tfsdk:"repository_url"`
	Reference      types.String `tfsdk:"reference"`
}

func NewArtifactResource() resource.Resource { return &artifactResource{} }
func (r *artifactResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_artifact"
}
func (r *artifactResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Publish rendered text files as a content-addressed OCI bundle. Successful apply confirms publication to the origin registry, not cluster reconciliation.",
		Attributes: map[string]schema.Attribute{
			"repository":       schema.StringAttribute{Required: true, Description: "Relative repository path inside the configured registry, for example team/gitops/cluster-a."},
			"files":            schema.MapAttribute{Required: true, ElementType: types.StringType, Description: "Relative POSIX paths mapped to rendered UTF-8 content. Stored in state. Limited to 10,000 files and 32 MiB of content."},
			"annotations":      schema.MapAttribute{Optional: true, Computed: true, ElementType: types.StringType, Default: mapdefault.StaticValue(types.MapValueMust(types.StringType, map[string]attr.Value{})), Description: "OCI manifest annotations, included in the content hash. Maximum 64 KiB. Format, revision and creation annotations are reserved."},
			"retain_on_delete": schema.BoolAttribute{Optional: true, Computed: true, Default: booldefault.StaticBool(true), Description: "Retain the current artifact on destroy (default true). False deletes its manifest by digest, potentially removing aliases. Updates always retain previous artifacts."},
			"id":               schema.StringAttribute{Computed: true, Description: "Full registry/repository:content-tag reference, without oci://."},
			"content_hash":     schema.StringAttribute{Computed: true, Description: "SHA-256 of canonical JSON containing files and user annotations."},
			"tag":              schema.StringAttribute{Computed: true, Description: "Immutable desired content tag: sha256-<content_hash>."},
			"digest":           schema.StringAttribute{Computed: true, Description: "Published OCI manifest digest, including the sha256: prefix."},
			"repository_url":   schema.StringAttribute{Computed: true, Description: "OCI repository URL suitable for Flux OCIRepository.spec.url."},
			"reference":        schema.StringAttribute{Computed: true, Description: "Digest-pinned OCI URL."},
		},
	}
}
func (r *artifactResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	clients, ok := req.ProviderData.(*providerClients)
	if !ok {
		resp.Diagnostics.AddError("Unexpected provider configuration", "Expected an OCI registry client.")
		return
	}
	r.client = clients.registry
}

func knownMap(value types.Map) bool {
	if value.IsUnknown() {
		return false
	}
	for _, v := range value.Elements() {
		if v.IsUnknown() {
			return false
		}
	}
	return true
}
func (m artifactModel) input(ctx context.Context, diagnostics *diag.Diagnostics) (bundle.Input, bool) {
	if !knownMap(m.Files) || !knownMap(m.Annotations) {
		return bundle.Input{}, false
	}
	input := bundle.Input{Files: map[string]string{}, Annotations: map[string]string{}}
	diagnostics.Append(m.Files.ElementsAs(ctx, &input.Files, false)...)
	if !m.Annotations.IsNull() {
		diagnostics.Append(m.Annotations.ElementsAs(ctx, &input.Annotations, false)...)
	}
	return input, !diagnostics.HasError()
}
func (r *artifactResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var data artifactModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if !data.Repository.IsNull() && !data.Repository.IsUnknown() {
		// Syntactic validation is independent of credentials and registry availability.
		dummy := registry.Client{Registry: "registry.example.com"}
		if _, err := dummy.Reference(data.Repository.ValueString(), "validate"); err != nil {
			resp.Diagnostics.AddAttributeError(path.Root("repository"), "Invalid repository", err.Error())
		}
	}
	if input, known := data.input(ctx, &resp.Diagnostics); known {
		if err := bundle.Validate(input); err != nil {
			resp.Diagnostics.AddError("Invalid bundle", err.Error())
		}
	}
}
func (r *artifactResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if req.Plan.Raw.IsNull() {
		return
	}
	var planned artifactModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &planned)...)
	if resp.Diagnostics.HasError() {
		return
	}
	input, known := planned.input(ctx, &resp.Diagnostics)
	if !known {
		return
	}
	hash, err := bundle.Identity(input)
	if err != nil {
		resp.Diagnostics.AddError("Invalid bundle", err.Error())
		return
	}
	planned.ContentHash = types.StringValue(hash)
	planned.Tag = types.StringValue("sha256-" + hash)
	if r.client != nil && !planned.Repository.IsUnknown() && !planned.Repository.IsNull() {
		ref, err := r.client.Reference(planned.Repository.ValueString(), planned.Tag.ValueString())
		if err != nil {
			resp.Diagnostics.AddError("Invalid repository", err.Error())
			return
		}
		planned.ID = types.StringValue(ref.Name())
		planned.RepositoryURL = types.StringValue("oci://" + ref.Context().Name())
	}
	if !req.State.Raw.IsNull() {
		var previous artifactModel
		resp.Diagnostics.Append(req.State.Get(ctx, &previous)...)
		if resp.Diagnostics.HasError() {
			return
		}
		if previous.Files.Equal(planned.Files) && previous.Annotations.Equal(planned.Annotations) && previous.Repository.Equal(planned.Repository) && previous.ID.Equal(planned.ID) {
			planned.Digest = previous.Digest
			planned.Reference = previous.Reference
		}
	}
	resp.Diagnostics.Append(resp.Plan.Set(ctx, &planned)...)
}
func (r *artifactResource) requireClient(diagnostics *diag.Diagnostics) bool {
	if r.client != nil {
		return true
	}
	diagnostics.AddError("Registry configuration unavailable", "Registry and credential inputs must be known before this operation.")
	return false
}
func (r *artifactResource) publish(ctx context.Context, data *artifactModel, diagnostics *diag.Diagnostics) {
	if !r.requireClient(diagnostics) {
		return
	}
	input, known := data.input(ctx, diagnostics)
	if !known {
		if !diagnostics.HasError() {
			diagnostics.AddError("Unknown bundle", "All file contents and annotations must be known at apply time.")
		}
		return
	}
	built, err := bundle.Build(input)
	if err != nil {
		diagnostics.AddError("Cannot build bundle", err.Error())
		return
	}
	ref, err := r.client.Reference(data.Repository.ValueString(), built.Tag)
	if err != nil {
		diagnostics.AddError("Invalid repository", err.Error())
		return
	}
	opctx, cancel := context.WithTimeout(ctx, r.client.Timeout)
	defer cancel()
	digest, err := r.client.Publish(opctx, ref, built.Image)
	if err != nil {
		diagnostics.AddError("Cannot publish artifact", err.Error())
		return
	}
	data.setIdentity(ref.Name(), ref.Context().Name(), built.Hash, digest)
}
func (m *artifactModel) setIdentity(id, repository, hash, digest string) {
	m.ID = types.StringValue(id)
	m.ContentHash = types.StringValue(hash)
	m.Tag = types.StringValue("sha256-" + hash)
	m.Digest = types.StringValue(digest)
	m.RepositoryURL = types.StringValue("oci://" + repository)
	m.Reference = types.StringValue("oci://" + repository + "@" + digest)
}
func (r *artifactResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var data artifactModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}
	r.publish(ctx, &data, &resp.Diagnostics)
	if !resp.Diagnostics.HasError() {
		resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
	}
}
func (r *artifactResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var data artifactModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}
	r.publish(ctx, &data, &resp.Diagnostics)
	if !resp.Diagnostics.HasError() {
		resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
	}
}
func (r *artifactResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var data artifactModel
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() || !r.requireClient(&resp.Diagnostics) {
		return
	}
	ref, err := r.client.ParseID(data.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid artifact state", err.Error())
		return
	}
	opctx, cancel := context.WithTimeout(ctx, r.client.Timeout)
	defer cancel()
	desc, err := r.client.Inspect(opctx, ref)
	if err != nil {
		resp.Diagnostics.AddError("Cannot refresh artifact", err.Error())
		return
	}
	if desc == nil {
		resp.State.RemoveResource(ctx)
		return
	}
	var input bundle.Input
	if data.Files.IsNull() {
		img, err := desc.Image()
		if err != nil {
			resp.Diagnostics.AddError("Cannot import artifact", "The manifest is not a supported OCI image.")
			return
		}
		input, err = bundle.ReadInput(img)
		if err != nil {
			resp.Diagnostics.AddError("Cannot import artifact", err.Error())
			return
		}
		var diagnostics diag.Diagnostics
		data.Files, diagnostics = types.MapValueFrom(ctx, types.StringType, input.Files)
		resp.Diagnostics.Append(diagnostics...)
		data.Annotations, diagnostics = types.MapValueFrom(ctx, types.StringType, input.Annotations)
		resp.Diagnostics.Append(diagnostics...)
		data.Repository = types.StringValue(ref.Context().RepositoryStr())
		data.RetainOnDelete = types.BoolValue(true)
	} else {
		var known bool
		input, known = data.input(ctx, &resp.Diagnostics)
		if !known {
			if !resp.Diagnostics.HasError() {
				resp.Diagnostics.AddError("Invalid artifact state", "Tracked bundle inputs must be known.")
			}
			return
		}
	}
	if resp.Diagnostics.HasError() {
		return
	}
	built, err := bundle.Build(input)
	if err != nil {
		resp.Diagnostics.AddError("Cannot verify artifact", err.Error())
		return
	}
	expected, err := built.Image.Digest()
	if err != nil {
		resp.Diagnostics.AddError("Cannot verify artifact", "Cannot compute the expected manifest digest.")
		return
	}
	if built.Tag != ref.TagStr() || expected != desc.Digest {
		resp.Diagnostics.AddError("Artifact identity mismatch", "The tracked content tag points to a different manifest. Refusing to overwrite unexpected registry content.")
		return
	}
	data.setIdentity(ref.Name(), ref.Context().Name(), built.Hash, desc.Digest.String())
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}
func (r *artifactResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var data artifactModel
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() || data.RetainOnDelete.IsNull() || data.RetainOnDelete.ValueBool() {
		return
	}
	if !r.requireClient(&resp.Diagnostics) {
		return
	}
	ref, err := r.client.ParseID(data.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid artifact state", err.Error())
		return
	}
	opctx, cancel := context.WithTimeout(ctx, r.client.Timeout)
	defer cancel()
	if err := r.client.Delete(opctx, ref, data.Digest.ValueString()); err != nil {
		resp.Diagnostics.AddError("Cannot delete artifact", err.Error())
	}
}
func (r *artifactResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if !r.requireClient(&resp.Diagnostics) {
		return
	}
	ref, err := r.client.ParseID(req.ID)
	if err != nil || !contentTag.MatchString(ref.TagStr()) {
		resp.Diagnostics.AddError("Invalid import ID", fmt.Sprintf("Use %s/<repository>:sha256-<64 lowercase hex characters> for an artifact created by this provider.", r.client.Registry))
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), strings.TrimPrefix(req.ID, "oci://"))...)
}
