package provider

import (
	"context"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/listdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/mapdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	"github.com/segator/terraform-provider-ocibundle/internal/fluxsync"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/util/validation"
)

type fluxSyncResource struct{ kubernetes types.Object }
type fluxSyncModel struct {
	Kubernetes     types.Object `tfsdk:"kubernetes"`
	ClusterHost    types.String `tfsdk:"cluster_host"`
	Namespace      types.String `tfsdk:"namespace"`
	Name           types.String `tfsdk:"name"`
	RepositoryURL  types.String `tfsdk:"repository_url"`
	Tag            types.String `tfsdk:"tag"`
	Digest         types.String `tfsdk:"digest"`
	PullSecret     types.String `tfsdk:"pull_secret_name"`
	SourceInterval types.String `tfsdk:"source_interval"`
	RootInterval   types.String `tfsdk:"root_interval"`
	Insecure       types.Bool   `tfsdk:"insecure_registry"`
	Root           types.Object `tfsdk:"root"`
	AdoptExisting  types.Bool   `tfsdk:"adopt_existing"`
	Timeout        types.String `tfsdk:"timeout"`
	ID             types.String `tfsdk:"id"`
	SourceUID      types.String `tfsdk:"source_uid"`
	RootUID        types.String `tfsdk:"root_uid"`
	Reconciled     types.Bool   `tfsdk:"reconciled"`
	Revision       types.String `tfsdk:"revision"`
}
type kubeModel struct {
	Host        types.String `tfsdk:"host"`
	CA          types.String `tfsdk:"cluster_ca_certificate"`
	Token       types.String `tfsdk:"token"`
	Certificate types.String `tfsdk:"client_certificate"`
	Key         types.String `tfsdk:"client_key"`
	Exec        types.Object `tfsdk:"exec"`
}
type execModel struct {
	APIVersion types.String `tfsdk:"api_version"`
	Command    types.String `tfsdk:"command"`
	Args       types.List   `tfsdk:"args"`
	Env        types.Map    `tfsdk:"env"`
}
type healthCheckModel struct {
	APIVersion types.String `tfsdk:"api_version"`
	Kind       types.String `tfsdk:"kind"`
	Name       types.String `tfsdk:"name"`
	Namespace  types.String `tfsdk:"namespace"`
}

var healthCheckType = types.ObjectType{AttrTypes: map[string]attr.Type{"api_version": types.StringType, "kind": types.StringType, "name": types.StringType, "namespace": types.StringType}}

type substituteReferenceModel struct {
	Kind     types.String `tfsdk:"kind"`
	Name     types.String `tfsdk:"name"`
	Optional types.Bool   `tfsdk:"optional"`
}

var substituteReferenceType = types.ObjectType{AttrTypes: map[string]attr.Type{"kind": types.StringType, "name": types.StringType, "optional": types.BoolType}}

type rootModel struct {
	InheritSubstitutionsFrom types.String `tfsdk:"inherit_substitutions_from"`
	SubstituteFrom           types.List   `tfsdk:"substitute_from"`
	Timeout                  types.String `tfsdk:"timeout"`
	HealthChecks             types.List   `tfsdk:"health_checks"`
	Name                     types.String `tfsdk:"name"`
	Path                     types.String `tfsdk:"path"`
	Dependencies             types.List   `tfsdk:"dependencies"`
	Substitutions            types.Map    `tfsdk:"substitutions"`
	Annotations              types.Map    `tfsdk:"annotations"`
	Prune                    types.Bool   `tfsdk:"prune"`
	DeletionPolicy           types.String `tfsdk:"deletion_policy"`
}

var (
	_             resource.Resource                   = (*fluxSyncResource)(nil)
	_             resource.ResourceWithModifyPlan     = (*fluxSyncResource)(nil)
	_             resource.ResourceWithValidateConfig = (*fluxSyncResource)(nil)
	digestPattern                                     = regexp.MustCompile(`^sha256:[a-f0-9]{64}$`)
	tagPattern                                        = regexp.MustCompile(`^[a-zA-Z0-9_][a-zA-Z0-9_.-]{0,127}$`)
)

func NewFluxSyncResource() resource.Resource { return &fluxSyncResource{} }
func (r *fluxSyncResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	clients, ok := req.ProviderData.(*providerClients)
	if !ok {
		resp.Diagnostics.AddError("Unexpected provider configuration", "Expected ocibundle provider settings.")
		return
	}
	r.kubernetes = clients.kubernetes
}

func (r *fluxSyncResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_flux_sync"
}
func emptyMap(description string) schema.MapAttribute {
	return schema.MapAttribute{Optional: true, Computed: true, ElementType: types.StringType, Default: mapdefault.StaticValue(types.MapValueMust(types.StringType, map[string]attr.Value{})), Description: description}
}
func defaultString(value, description string) schema.StringAttribute {
	return schema.StringAttribute{Optional: true, Computed: true, Default: stringdefault.StaticString(value), Description: description}
}
func requiredName(description string) schema.StringAttribute {
	return schema.StringAttribute{Required: true, Description: description, PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()}}
}
func (r *fluxSyncResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{Description: "Manage a Flux OCIRepository and root Kustomization together. Initial plan never contacts Kubernetes; create/update wait for the exact artifact revision and current-generation Ready. Existing-resource refresh requires API connectivity.", Attributes: map[string]schema.Attribute{
		"kubernetes": schema.SingleNestedAttribute{Optional: true, DeprecationMessage: "Configure Kubernetes on the ocibundle provider instead.", Description: "Legacy connection from version 0.1.1. Authentication values are stored in state when this resource argument is used.", Attributes: map[string]schema.Attribute{
			"host":                   schema.StringAttribute{Required: true, Description: "Kubernetes HTTPS API endpoint."},
			"cluster_ca_certificate": schema.StringAttribute{Optional: true, Description: "Trusted cluster CA in PEM format. System trust is used when omitted."},
			"token":                  schema.StringAttribute{Optional: true, Sensitive: true, Description: "Explicit bearer token. Mutually exclusive with certificate or exec authentication."},
			"client_certificate":     schema.StringAttribute{Optional: true, Description: "Client certificate PEM, paired with client_key."},
			"client_key":             schema.StringAttribute{Optional: true, Sensitive: true, Description: "Client private key PEM, stored in state."},
			"exec": schema.SingleNestedAttribute{Optional: true, Description: "Explicit client-go credential plugin. Runs without a shell; interactive input is disabled.", Attributes: map[string]schema.Attribute{
				"api_version": schema.StringAttribute{Required: true, Description: "client.authentication.k8s.io/v1 or v1beta1."},
				"command":     schema.StringAttribute{Required: true, Description: "Credential plugin executable, for example aws."},
				"args":        schema.ListAttribute{Optional: true, ElementType: types.StringType, Description: "Literal executable arguments."},
				"env":         schema.MapAttribute{Optional: true, Sensitive: true, ElementType: types.StringType, Description: "Explicit credential plugin environment overrides. Stored in state."},
			}},
		}},
		"namespace":         schema.StringAttribute{Optional: true, Computed: true, Default: stringdefault.StaticString("flux-system"), PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()}, Description: "Existing namespace containing the pair."},
		"name":              requiredName("OCIRepository name."),
		"repository_url":    schema.StringAttribute{Required: true, Description: "Cluster-visible OCI repository URL, without tag or digest. Publication is independent."},
		"tag":               schema.StringAttribute{Required: true, Description: "Exact artifact tag to reconcile."},
		"digest":            schema.StringAttribute{Required: true, Description: "Expected sha256 manifest digest. Earlier or different content cannot satisfy readiness."},
		"pull_secret_name":  defaultString("", "Existing registry pull secret; empty for anonymous access."),
		"source_interval":   defaultString("1m", "Flux source reconciliation interval."),
		"root_interval":     defaultString("10m", "Flux root reconciliation interval."),
		"insecure_registry": schema.BoolAttribute{Optional: true, Computed: true, Default: booldefault.StaticBool(false), Description: "Allow Flux to pull over HTTP. Intended for trusted test registries."},
		"adopt_existing":    schema.BoolAttribute{Optional: true, Computed: true, Default: booldefault.StaticBool(false), Description: "Explicitly adopt pre-existing source/root objects after releasing their previous owner. Existing provider-owned objects never need this flag."},
		"timeout":           defaultString("20m", "Total create/update/delete deadline, including API/CRD availability and reconciliation."),
		"root": schema.SingleNestedAttribute{Required: true, Description: "Root configuration. Health checks always wait; Ready is not proof of every descendant's functional health.", Attributes: map[string]schema.Attribute{
			"name":         requiredName("Root Kustomization name."),
			"path":         schema.StringAttribute{Required: true, Description: "Kustomize directory inside the artifact."},
			"dependencies": schema.ListAttribute{Optional: true, Computed: true, ElementType: types.StringType, Default: listdefault.StaticValue(types.ListValueMust(types.StringType, []attr.Value{})), Description: "Kustomization dependencies in the same namespace."},
			"timeout":      defaultString("15m", "Flux timeout for one root reconciliation; the resource timeout bounds the entire Terraform operation."),
			"health_checks": schema.ListNestedAttribute{Optional: true, Computed: true,
				Default:     listdefault.StaticValue(types.ListValueMust(healthCheckType, []attr.Value{})),
				Description: "Explicit health boundary. Empty checks all root resources; a nonempty list uses Flux healthChecks with wait=false, while still requiring root Ready for the expected revision.",
				NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
					"api_version": schema.StringAttribute{Required: true},
					"kind":        schema.StringAttribute{Required: true},
					"name":        schema.StringAttribute{Required: true},
					"namespace":   defaultString("", "Namespace of the checked object; empty uses Flux's default scope."),
				}},
			},
			"inherit_substitutions_from": defaultString("", "Same-namespace Kustomization whose inline Flux substitutions are merged during apply and refresh. Explicit substitutions take precedence."),
			"substitute_from": schema.ListNestedAttribute{Optional: true, Computed: true,
				Default:     listdefault.StaticValue(types.ListValueMust(substituteReferenceType, []attr.Value{})),
				Description: "Ordered Flux substitution references to ConfigMaps or Secrets in the root namespace. Terraform stores references only.",
				NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
					"kind":     schema.StringAttribute{Required: true},
					"name":     schema.StringAttribute{Required: true},
					"optional": schema.BoolAttribute{Optional: true, Computed: true, Default: booldefault.StaticBool(false)},
				}},
			},
			"substitutions":   emptyMap("Flux postBuild substitution values. Stored in state and in the root object."),
			"annotations":     emptyMap("Additional root annotations. Ownership and reconciliation annotations are reserved."),
			"prune":           schema.BoolAttribute{Optional: true, Computed: true, Default: booldefault.StaticBool(true), Description: "Prune objects removed from the root inventory."},
			"deletion_policy": defaultString("Orphan", "Flux deletionPolicy: Orphan, MirrorPrune, Delete or WaitForTermination. Default Orphan preserves children when the root is destroyed."),
		}},
		"id":           schema.StringAttribute{Computed: true, Description: "Namespace/source/root identity within the explicitly configured cluster."},
		"cluster_host": schema.StringAttribute{Computed: true, Description: "Recorded Kubernetes API endpoint used to guard against cross-cluster refresh or writes."},
		"source_uid":   schema.StringAttribute{Computed: true, Description: "Tracked OCIRepository UID."},
		"root_uid":     schema.StringAttribute{Computed: true, Description: "Tracked Kustomization UID."},
		"reconciled":   schema.BoolAttribute{Computed: true, Description: "True only when managed fields and exact revision readiness match. Drift or missing objects plan repair."},
		"revision":     schema.StringAttribute{Computed: true, Description: "Expected synchronized tag@digest revision after successful apply."},
	}}
}
func knownValue(v attr.Value) bool {
	if v.IsUnknown() {
		return false
	}
	if v.IsNull() {
		return true
	}
	switch x := v.(type) {
	case types.Object:
		for _, e := range x.Attributes() {
			if !knownValue(e) {
				return false
			}
		}
	case types.List:
		for _, e := range x.Elements() {
			if !knownValue(e) {
				return false
			}
		}
	case types.Map:
		for _, e := range x.Elements() {
			if !knownValue(e) {
				return false
			}
		}
	}
	return true
}
func (r *fluxSyncResource) unpack(ctx context.Context, m fluxSyncModel, d *diag.Diagnostics) (fluxsync.Connection, fluxsync.Config) {
	var kube kubeModel
	value := r.kubernetes
	if value.IsNull() {
		value = m.Kubernetes
	}
	if value.IsNull() || !knownValue(value) {
		d.AddError("Kubernetes configuration unavailable", "Configure the ocibundle provider with an explicit Kubernetes connection. The endpoint and authentication must be known before refreshing or applying Flux synchronization.")
		return fluxsync.Connection{}, fluxsync.Config{}
	}
	d.Append(value.As(ctx, &kube, basetypes.ObjectAsOptions{})...)
	previousHost := m.ClusterHost.ValueString()
	if previousHost == "" && !m.Kubernetes.IsNull() && knownValue(m.Kubernetes) {
		previousHost = m.Kubernetes.Attributes()["host"].(types.String).ValueString()
	}
	if previousHost != "" && strings.TrimSuffix(previousHost, "/") != strings.TrimSuffix(kube.Host.ValueString(), "/") {
		d.AddError("Kubernetes endpoint changed", "Use the original provider configuration to manage or destroy this resource before targeting another cluster.")
		return fluxsync.Connection{}, fluxsync.Config{}
	}
	var root rootModel
	d.Append(m.Root.As(ctx, &root, basetypes.ObjectAsOptions{})...)
	connection := fluxsync.Connection{Host: kube.Host.ValueString(), CA: kube.CA.ValueString(), Token: kube.Token.ValueString(), Certificate: kube.Certificate.ValueString(), Key: kube.Key.ValueString()}
	if !kube.Exec.IsNull() {
		var exec execModel
		d.Append(kube.Exec.As(ctx, &exec, basetypes.ObjectAsOptions{})...)
		connection.Exec = &fluxsync.Exec{APIVersion: exec.APIVersion.ValueString(), Command: exec.Command.ValueString(), Env: map[string]string{}}
		if !exec.Args.IsNull() {
			d.Append(exec.Args.ElementsAs(ctx, &connection.Exec.Args, false)...)
		}
		if !exec.Env.IsNull() {
			d.Append(exec.Env.ElementsAs(ctx, &connection.Exec.Env, false)...)
		}
	}
	config := fluxsync.Config{InheritSubstitutionsFrom: root.InheritSubstitutionsFrom.ValueString(), Namespace: m.Namespace.ValueString(), Name: m.Name.ValueString(), RootName: root.Name.ValueString(), RepositoryURL: m.RepositoryURL.ValueString(), Tag: m.Tag.ValueString(), Digest: m.Digest.ValueString(), PullSecret: m.PullSecret.ValueString(), SourceInterval: m.SourceInterval.ValueString(), RootInterval: m.RootInterval.ValueString(), Insecure: m.Insecure.ValueBool(), Path: root.Path.ValueString(), Prune: root.Prune.ValueBool(), DeletionPolicy: root.DeletionPolicy.ValueString(), RootTimeout: root.Timeout.ValueString(), Dependencies: []string{}, Substitutions: map[string]string{}, Annotations: map[string]string{}}
	if !root.Dependencies.IsNull() {
		d.Append(root.Dependencies.ElementsAs(ctx, &config.Dependencies, false)...)
	}
	if !root.Substitutions.IsNull() {
		d.Append(root.Substitutions.ElementsAs(ctx, &config.Substitutions, false)...)
	}
	if !root.Annotations.IsNull() {
		d.Append(root.Annotations.ElementsAs(ctx, &config.Annotations, false)...)
	}
	if !root.HealthChecks.IsNull() {
		var checks []healthCheckModel
		d.Append(root.HealthChecks.ElementsAs(ctx, &checks, false)...)
		for _, check := range checks {
			config.HealthChecks = append(config.HealthChecks, fluxsync.HealthCheck{APIVersion: check.APIVersion.ValueString(), Kind: check.Kind.ValueString(), Name: check.Name.ValueString(), Namespace: check.Namespace.ValueString()})
		}
	}
	if !root.SubstituteFrom.IsNull() {
		var refs []substituteReferenceModel
		d.Append(root.SubstituteFrom.ElementsAs(ctx, &refs, false)...)
		for _, ref := range refs {
			config.SubstituteFrom = append(config.SubstituteFrom, fluxsync.SubstituteReference{Kind: ref.Kind.ValueString(), Name: ref.Name.ValueString(), Optional: ref.Optional.ValueBool()})
		}
	}
	return connection, config
}
func (r *fluxSyncResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var m fluxSyncModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	for name, value := range map[string]types.String{"name": m.Name, "namespace": m.Namespace, "pull_secret_name": m.PullSecret} {
		if !value.IsNull() && !value.IsUnknown() && value.ValueString() != "" && len(validation.IsDNS1123Subdomain(value.ValueString())) != 0 {
			resp.Diagnostics.AddError("Invalid name", name+" must be a DNS subdomain name")
		}
	}
	for name, value := range map[string]types.String{"timeout": m.Timeout, "source_interval": m.SourceInterval, "root_interval": m.RootInterval} {
		if !value.IsNull() && !value.IsUnknown() {
			d, err := time.ParseDuration(value.ValueString())
			if err != nil || d <= 0 {
				resp.Diagnostics.AddError("Invalid duration", name+" must be a positive Go duration")
			}
		}
	}
	if !m.Digest.IsUnknown() && !m.Digest.IsNull() && !digestPattern.MatchString(m.Digest.ValueString()) {
		resp.Diagnostics.AddError("Invalid digest", "digest must be sha256: followed by 64 lowercase hexadecimal characters")
	}
	if !m.Tag.IsUnknown() && !m.Tag.IsNull() && !tagPattern.MatchString(m.Tag.ValueString()) {
		resp.Diagnostics.AddError("Invalid tag", "tag must be a valid OCI tag")
	}
	if !m.RepositoryURL.IsUnknown() && !m.RepositoryURL.IsNull() {
		u, err := url.Parse(m.RepositoryURL.ValueString())
		if err != nil || u.Scheme != "oci" || u.Host == "" || u.User != nil || u.Path == "" || strings.ContainsAny(u.Path, "@:") || u.RawQuery != "" || u.Fragment != "" {
			resp.Diagnostics.AddError("Invalid repository URL", "Use an oci://host/repository URL without tag, digest or credentials")
		}
	}
	validateKubernetes(ctx, m.Kubernetes, &resp.Diagnostics)
	if knownValue(m.Root) && !m.Root.IsNull() {
		var v rootModel
		resp.Diagnostics.Append(m.Root.As(ctx, &v, basetypes.ObjectAsOptions{})...)
		if !v.Timeout.IsNull() {
			duration, err := time.ParseDuration(v.Timeout.ValueString())
			if err != nil || duration <= 0 {
				resp.Diagnostics.AddError("Invalid root timeout", "root.timeout must be a positive Go duration")
			}
		}
		if len(validation.IsDNS1123Subdomain(v.Name.ValueString())) != 0 {
			resp.Diagnostics.AddError("Invalid root name", "root.name must be a DNS subdomain name")
		}
		if !v.DeletionPolicy.IsNull() {
			switch v.DeletionPolicy.ValueString() {
			case "Orphan", "MirrorPrune", "Delete", "WaitForTermination":
			default:
				resp.Diagnostics.AddError("Invalid deletion policy", "Use Orphan, MirrorPrune, Delete or WaitForTermination")
			}
		}
		if source := v.InheritSubstitutionsFrom.ValueString(); source != "" {
			if source == v.Name.ValueString() || len(validation.IsDNS1123Subdomain(source)) != 0 {
				resp.Diagnostics.AddError("Invalid inherited substitution source", "Use the name of a different Kustomization in the root namespace.")
			}
		}
		if !v.SubstituteFrom.IsNull() {
			var refs []substituteReferenceModel
			resp.Diagnostics.Append(v.SubstituteFrom.ElementsAs(ctx, &refs, false)...)
			for _, ref := range refs {
				if ref.Kind.ValueString() != "ConfigMap" && ref.Kind.ValueString() != "Secret" {
					resp.Diagnostics.AddError("Invalid substitution reference kind", "root.substitute_from accepts ConfigMap or Secret.")
				}
				if len(validation.IsDNS1123Subdomain(ref.Name.ValueString())) != 0 {
					resp.Diagnostics.AddError("Invalid substitution reference name", "root.substitute_from name must be a DNS subdomain name.")
				}
			}
		}
		for key := range v.Annotations.Elements() {
			if key == fluxsync.OwnerAnnotation || key == fluxsync.RequestAnnotation {
				resp.Diagnostics.AddError("Reserved annotation", key+" is managed by this resource")
			}
		}
	}
}
func (r *fluxSyncResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if req.Plan.Raw.IsNull() {
		return
	}
	var m fluxSyncModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	m.Reconciled = types.BoolValue(true)
	if !m.Tag.IsUnknown() && !m.Digest.IsUnknown() {
		m.Revision = types.StringValue(m.Tag.ValueString() + "@" + m.Digest.ValueString())
	}
	if !req.State.Raw.IsNull() {
		var old fluxSyncModel
		resp.Diagnostics.Append(req.State.Get(ctx, &old)...)
		m.ID = old.ID
		if !old.ClusterHost.IsNull() {
			m.ClusterHost = old.ClusterHost
		}
		if old.SourceUID.ValueString() != "" {
			m.SourceUID = old.SourceUID
		} else {
			m.SourceUID = types.StringUnknown()
		}
		if old.RootUID.ValueString() != "" {
			m.RootUID = old.RootUID
		} else {
			m.RootUID = types.StringUnknown()
		}
	}
	resp.Diagnostics.Append(resp.Plan.Set(ctx, &m)...)
}
func (m fluxSyncModel) owner(connection fluxsync.Connection) string {
	return fluxsync.Hash([]string{connection.Host, m.Namespace.ValueString(), m.Name.ValueString(), m.Root.Attributes()["name"].(types.String).ValueString()})
}
func (r *fluxSyncResource) reconcile(ctx context.Context, m *fluxSyncModel, d *diag.Diagnostics) {
	connection, config := r.unpack(ctx, *m, d)
	if d.HasError() {
		return
	}
	client, err := fluxsync.New(connection, config.Namespace)
	if err != nil {
		d.AddError("Cannot configure Kubernetes client", err.Error())
		return
	}
	duration, _ := time.ParseDuration(m.Timeout.ValueString())
	opctx, cancel := context.WithTimeout(ctx, duration)
	defer cancel()
	if err = client.InheritSubstitutions(opctx, &config, true); err != nil {
		d.AddError("Cannot load inherited Flux substitutions", err.Error())
		return
	}
	owner := m.owner(connection)
	desired := config.Desired(owner)
	if err = client.Preflight(opctx, config, owner, m.SourceUID.ValueString(), m.RootUID.ValueString(), m.AdoptExisting.ValueBool()); err != nil {
		d.AddError("Cannot prepare Flux objects", err.Error())
		return
	}
	source, err := fluxsync.Apply(opctx, client.Source, desired.Source, owner, m.SourceUID.ValueString(), m.AdoptExisting.ValueBool())
	if err != nil {
		d.AddError("Cannot apply OCIRepository", err.Error())
		return
	}
	m.ClusterHost = types.StringValue(strings.TrimSuffix(connection.Host, "/"))
	m.ID = types.StringValue(config.Namespace + "/" + config.Name + "/" + config.RootName)
	m.SourceUID = types.StringValue(string(source.GetUID()))
	if m.RootUID.IsUnknown() || m.RootUID.IsNull() {
		m.RootUID = types.StringValue("")
	}
	m.Reconciled = types.BoolValue(false)
	m.Revision = types.StringValue(config.Revision())
	if _, err = fluxsync.Wait(opctx, client.Source, desired.Source, config.Revision(), "artifact.revision"); err != nil {
		d.AddError("OCIRepository did not reconcile", err.Error())
		return
	}
	root, err := fluxsync.Apply(opctx, client.Root, desired.Root, owner, m.RootUID.ValueString(), m.AdoptExisting.ValueBool())
	if err != nil {
		d.AddError("Cannot apply Kustomization", err.Error())
		return
	}
	m.RootUID = types.StringValue(string(root.GetUID()))
	if _, err = fluxsync.Wait(opctx, client.Root, desired.Root, config.Revision(), "lastAppliedRevision"); err != nil {
		d.AddError("Kustomization did not reconcile", err.Error())
		return
	}
	m.Reconciled = types.BoolValue(true)
}
func (r *fluxSyncResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var m fluxSyncModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	r.reconcile(ctx, &m, &resp.Diagnostics)
	if !m.ID.IsNull() && !m.ID.IsUnknown() {
		resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
	}
}
func (r *fluxSyncResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var m fluxSyncModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	r.reconcile(ctx, &m, &resp.Diagnostics)
	if !m.SourceUID.IsUnknown() && !m.RootUID.IsUnknown() {
		resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
	}
}
func field(obj *unstructured.Unstructured, parts ...string) string {
	value, _, _ := unstructured.NestedString(obj.Object, parts...)
	return value
}
func (r *fluxSyncResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var m fluxSyncModel
	resp.Diagnostics.Append(req.State.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	connection, config := r.unpack(ctx, m, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	client, err := fluxsync.New(connection, config.Namespace)
	if err != nil {
		resp.Diagnostics.AddError("Cannot configure Kubernetes client", err.Error())
		return
	}
	pair, err := client.Read(ctx, config)
	if err != nil {
		resp.Diagnostics.AddError("Cannot refresh Flux objects", err.Error())
		return
	}
	if pair.Source == nil && pair.Root == nil {
		resp.State.RemoveResource(ctx)
		return
	}
	managedSubstitutions := config.Substitutions
	if err = client.InheritSubstitutions(ctx, &config, false); err != nil {
		resp.Diagnostics.AddError("Cannot refresh inherited Flux substitutions", err.Error())
		return
	}
	m.ClusterHost = types.StringValue(strings.TrimSuffix(connection.Host, "/"))
	desired := config.Desired(m.owner(connection))
	m.Reconciled = types.BoolValue(fluxsync.Matches(pair.Source, desired.Source) && fluxsync.Matches(pair.Root, desired.Root) && fluxsync.Ready(pair.Source, config.Revision(), "artifact.revision") && fluxsync.Ready(pair.Root, config.Revision(), "lastAppliedRevision"))
	if pair.Source == nil {
		m.SourceUID = types.StringValue("")
	} else {
		m.SourceUID = types.StringValue(string(pair.Source.GetUID()))
		m.RepositoryURL = types.StringValue(field(pair.Source, "spec", "url"))
		m.Tag = types.StringValue(field(pair.Source, "spec", "ref", "tag"))
		m.PullSecret = types.StringValue(field(pair.Source, "spec", "secretRef", "name"))
		m.SourceInterval = types.StringValue(field(pair.Source, "spec", "interval"))
		insecure, _, _ := unstructured.NestedBool(pair.Source.Object, "spec", "insecure")
		m.Insecure = types.BoolValue(insecure)
	}
	if pair.Root == nil {
		m.RootUID = types.StringValue("")
	} else {
		m.RootUID = types.StringValue(string(pair.Root.GetUID()))
		m.RootInterval = types.StringValue(field(pair.Root, "spec", "interval"))
		attributes := m.Root.Attributes()
		attributes["timeout"] = types.StringValue(field(pair.Root, "spec", "timeout"))
		attributes["path"] = types.StringValue(field(pair.Root, "spec", "path"))
		prune, _, _ := unstructured.NestedBool(pair.Root.Object, "spec", "prune")
		attributes["prune"] = types.BoolValue(prune)
		attributes["deletion_policy"] = types.StringValue(field(pair.Root, "spec", "deletionPolicy"))
		deps := []string{}
		values, _, _ := unstructured.NestedSlice(pair.Root.Object, "spec", "dependsOn")
		for _, value := range values {
			if v, ok := value.(map[string]any); ok {
				if name, ok := v["name"].(string); ok {
					deps = append(deps, name)
				}
			}
		}
		var dd diag.Diagnostics
		attributes["dependencies"], dd = types.ListValueFrom(ctx, types.StringType, deps)
		resp.Diagnostics.Append(dd...)
		checks := []healthCheckModel{}
		checkValues, _, _ := unstructured.NestedSlice(pair.Root.Object, "spec", "healthChecks")
		for _, value := range checkValues {
			entry, ok := value.(map[string]any)
			if !ok {
				continue
			}
			text := func(key string) types.String { value, _ := entry[key].(string); return types.StringValue(value) }
			checks = append(checks, healthCheckModel{APIVersion: text("apiVersion"), Kind: text("kind"), Name: text("name"), Namespace: text("namespace")})
		}
		attributes["health_checks"], dd = types.ListValueFrom(ctx, healthCheckType, checks)
		resp.Diagnostics.Append(dd...)
		refs := []substituteReferenceModel{}
		refValues, _, _ := unstructured.NestedSlice(pair.Root.Object, "spec", "postBuild", "substituteFrom")
		for _, value := range refValues {
			if entry, ok := value.(map[string]any); ok {
				kind, _ := entry["kind"].(string)
				name, _ := entry["name"].(string)
				optional, _ := entry["optional"].(bool)
				refs = append(refs, substituteReferenceModel{Kind: types.StringValue(kind), Name: types.StringValue(name), Optional: types.BoolValue(optional)})
			}
		}
		attributes["substitute_from"], dd = types.ListValueFrom(ctx, substituteReferenceType, refs)
		resp.Diagnostics.Append(dd...)
		substitutions := map[string]string{}
		for k := range managedSubstitutions {
			v, found, _ := unstructured.NestedString(pair.Root.Object, "spec", "postBuild", "substitute", k)
			if found {
				substitutions[k] = v
			}
		}
		attributes["substitutions"], dd = types.MapValueFrom(ctx, types.StringType, substitutions)
		resp.Diagnostics.Append(dd...)
		annotations := map[string]string{}
		for k := range config.Annotations {
			if v, ok := pair.Root.GetAnnotations()[k]; ok {
				annotations[k] = v
			}
		}
		attributes["annotations"], dd = types.MapValueFrom(ctx, types.StringType, annotations)
		resp.Diagnostics.Append(dd...)
		m.Root, dd = types.ObjectValue(m.Root.AttributeTypes(ctx), attributes)
		resp.Diagnostics.Append(dd...)
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}
func (r *fluxSyncResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var m fluxSyncModel
	resp.Diagnostics.Append(req.State.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	connection, config := r.unpack(ctx, m, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	client, err := fluxsync.New(connection, config.Namespace)
	if err != nil {
		resp.Diagnostics.AddError("Cannot configure Kubernetes client", err.Error())
		return
	}
	duration, _ := time.ParseDuration(m.Timeout.ValueString())
	opctx, cancel := context.WithTimeout(ctx, duration)
	defer cancel()
	if err = fluxsync.Delete(opctx, client.Root, config.RootName, m.RootUID.ValueString()); err != nil {
		resp.Diagnostics.AddError("Cannot delete Kustomization", err.Error())
		return
	}
	if err = fluxsync.Delete(opctx, client.Source, config.Name, m.SourceUID.ValueString()); err != nil {
		resp.Diagnostics.AddError("Cannot delete OCIRepository", err.Error())
	}
}

func validateKubernetes(ctx context.Context, value types.Object, d *diag.Diagnostics) {
	if knownValue(value) && !value.IsNull() {
		var k kubeModel
		d.Append(value.As(ctx, &k, basetypes.ObjectAsOptions{})...)
		u, err := url.Parse(k.Host.ValueString())
		if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") {
			d.AddError("Invalid Kubernetes endpoint", "host must be an explicit HTTPS endpoint")
		}
		methods := 0
		if !k.Token.IsNull() {
			methods++
		}
		if !k.Certificate.IsNull() || !k.Key.IsNull() {
			methods++
			if k.Certificate.IsNull() != k.Key.IsNull() {
				d.AddError("Invalid client authentication", "client_certificate and client_key must be supplied together")
			}
		}
		if !k.Exec.IsNull() {
			methods++
			var e execModel
			d.Append(k.Exec.As(ctx, &e, basetypes.ObjectAsOptions{})...)
			if e.Command.ValueString() == "" || (e.APIVersion.ValueString() != "client.authentication.k8s.io/v1" && e.APIVersion.ValueString() != "client.authentication.k8s.io/v1beta1") {
				d.AddError("Invalid credential plugin", "exec requires a command and client.authentication.k8s.io/v1 or v1beta1")
			}
		}
		if methods > 1 {
			d.AddError("Ambiguous Kubernetes authentication", "Choose only one of token, client certificate/key, or exec")
		}
	}
}
