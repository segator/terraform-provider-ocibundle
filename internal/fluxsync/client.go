// Package fluxsync manages a single Flux OCI source and root through fixed REST
// paths. Constructing a client does not perform discovery or access kubeconfig.
package fluxsync

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net"
	"net/url"
	"reflect"
	"strings"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/rest"
	clientcmdapi "k8s.io/client-go/tools/clientcmd/api"
)

const OwnerAnnotation = "ocibundle.terraform.io/owner"
const RequestAnnotation = "reconcile.fluxcd.io/requestedAt"

type Connection struct {
	Host        string `json:"host"`
	CA          string `json:"cluster_ca_certificate"`
	Token       string `json:"token"`
	Certificate string `json:"client_certificate"`
	Key         string `json:"client_key"`
	Exec        *Exec  `json:"exec,omitempty"`
}
type Exec struct {
	APIVersion string            `json:"api_version"`
	Command    string            `json:"command"`
	Args       []string          `json:"args"`
	Env        map[string]string `json:"env"`
}
type SubstituteReference struct {
	Kind, Name string
	Optional   bool
}

type HealthCheck struct{ APIVersion, Kind, Name, Namespace string }

type Config struct {
	InheritSubstitutionsFrom                                          string
	SubstituteFrom                                                    []SubstituteReference
	HealthChecks                                                      []HealthCheck
	Namespace, Name, RootName, RepositoryURL, Tag, Digest, PullSecret string
	SourceInterval, RootInterval, Path, DeletionPolicy, RootTimeout   string
	Insecure, Prune                                                   bool
	Dependencies                                                      []string
	Substitutions, Annotations                                        map[string]string
}
type Pair struct{ Source, Root *unstructured.Unstructured }
type Client struct{ Source, Root dynamic.ResourceInterface }

func New(connection Connection, namespace string) (*Client, error) {
	u, err := url.Parse(connection.Host)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || (u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.Fragment != "" {
		return nil, fmt.Errorf("Kubernetes host must be an explicit HTTPS endpoint without credentials, path or query")
	}
	config := &rest.Config{Host: connection.Host, BearerToken: connection.Token, Timeout: 15 * time.Second, UserAgent: "terraform-provider-ocibundle", TLSClientConfig: rest.TLSClientConfig{CAData: []byte(connection.CA), CertData: []byte(connection.Certificate), KeyData: []byte(connection.Key)}}
	if connection.Exec != nil {
		config.ExecProvider = &clientcmdapi.ExecConfig{APIVersion: connection.Exec.APIVersion, Command: connection.Exec.Command, Args: connection.Exec.Args, InteractiveMode: clientcmdapi.NeverExecInteractiveMode}
		for key, value := range connection.Exec.Env {
			config.ExecProvider.Env = append(config.ExecProvider.Env, clientcmdapi.ExecEnvVar{Name: key, Value: value})
		}
	}
	client, err := dynamic.NewForConfig(config)
	if err != nil {
		return nil, fmt.Errorf("invalid Kubernetes TLS/authentication configuration: %w", err)
	}
	return &Client{
		Source: client.Resource(schema.GroupVersionResource{Group: "source.toolkit.fluxcd.io", Version: "v1", Resource: "ocirepositories"}).Namespace(namespace),
		Root:   client.Resource(schema.GroupVersionResource{Group: "kustomize.toolkit.fluxcd.io", Version: "v1", Resource: "kustomizations"}).Namespace(namespace),
	}, nil
}

func Hash(v any) string {
	b, _ := json.Marshal(v)
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}
func (c Config) Revision() string { return c.Tag + "@" + c.Digest }
func (c Config) Desired(owner string) Pair {
	sourceSpec := map[string]any{"url": c.RepositoryURL, "ref": map[string]any{"tag": c.Tag}, "interval": c.SourceInterval, "timeout": "2m", "suspend": false, "insecure": c.Insecure}
	if c.PullSecret != "" {
		sourceSpec["secretRef"] = map[string]any{"name": c.PullSecret}
	}
	deps := make([]any, 0, len(c.Dependencies))
	for _, name := range c.Dependencies {
		deps = append(deps, map[string]any{"name": name, "namespace": c.Namespace})
	}
	rootSpec := map[string]any{"sourceRef": map[string]any{"kind": "OCIRepository", "name": c.Name, "namespace": c.Namespace}, "path": c.Path, "interval": c.RootInterval, "retryInterval": "1m", "timeout": c.RootTimeout, "prune": c.Prune, "deletionPolicy": c.DeletionPolicy, "wait": true, "force": false, "suspend": false, "dependsOn": deps}
	checks := make([]any, 0, len(c.HealthChecks))
	for _, check := range c.HealthChecks {
		entry := map[string]any{"apiVersion": check.APIVersion, "kind": check.Kind, "name": check.Name}
		if check.Namespace != "" {
			entry["namespace"] = check.Namespace
		}
		checks = append(checks, entry)
	}
	rootSpec["healthChecks"] = checks
	rootSpec["wait"] = len(checks) == 0
	if len(c.Substitutions) > 0 || len(c.SubstituteFrom) > 0 {
		postBuild := map[string]any{}
		if len(c.Substitutions) > 0 {
			postBuild["substitute"] = stringMap(c.Substitutions)
		}
		if len(c.SubstituteFrom) > 0 {
			refs := make([]any, 0, len(c.SubstituteFrom))
			for _, ref := range c.SubstituteFrom {
				refs = append(refs, map[string]any{"kind": ref.Kind, "name": ref.Name, "optional": ref.Optional})
			}
			postBuild["substituteFrom"] = refs
		}
		rootSpec["postBuild"] = postBuild
	}
	request := Hash(struct {
		Source, Root any
		Digest       string
	}{sourceSpec, rootSpec, c.Digest})
	sourceAnnotations := map[string]any{OwnerAnnotation: owner, RequestAnnotation: request}
	rootAnnotations := stringMap(c.Annotations)
	rootAnnotations[OwnerAnnotation] = owner
	rootAnnotations[RequestAnnotation] = request
	return Pair{object("source.toolkit.fluxcd.io/v1", "OCIRepository", c.Namespace, c.Name, sourceAnnotations, sourceSpec), object("kustomize.toolkit.fluxcd.io/v1", "Kustomization", c.Namespace, c.RootName, rootAnnotations, rootSpec)}
}
func stringMap(in map[string]string) map[string]any {
	out := map[string]any{}
	for k, v := range in {
		out[k] = v
	}
	return out
}
func object(api, kind, namespace, name string, annotations, spec map[string]any) *unstructured.Unstructured {
	return &unstructured.Unstructured{Object: map[string]any{"apiVersion": api, "kind": kind, "metadata": map[string]any{"namespace": namespace, "name": name, "annotations": annotations}, "spec": spec}}
}
func Get(ctx context.Context, api dynamic.ResourceInterface, name string) (*unstructured.Unstructured, error) {
	obj, err := api.Get(ctx, name, metav1.GetOptions{})
	if apierrors.IsNotFound(err) {
		var status apierrors.APIStatus
		if errors.As(err, &status) && status.Status().Details != nil && status.Status().Details.Name == name {
			return nil, nil
		}
		// An unavailable CRD endpoint or proxy 404 is not object absence.
	}
	return obj, err
}
func (c *Client) Read(ctx context.Context, config Config) (Pair, error) {
	source, err := Get(ctx, c.Source, config.Name)
	if err != nil {
		return Pair{}, fmt.Errorf("read OCIRepository: %w", err)
	}
	root, err := Get(ctx, c.Root, config.RootName)
	if err != nil {
		return Pair{}, fmt.Errorf("read Kustomization: %w", err)
	}
	return Pair{source, root}, nil
}

// InheritSubstitutions copies only the source Kustomization's inline variables.
// The source need not reconcile its own artifact before its configuration is read.
func (c *Client) InheritSubstitutions(ctx context.Context, config *Config, wait bool) error {
	name := config.InheritSubstitutionsFrom
	if name == "" {
		return nil
	}
	if name == config.RootName {
		return fmt.Errorf("a Kustomization cannot inherit substitutions from itself")
	}
	read := func() (bool, string, error) {
		obj, err := Get(ctx, c.Root, name)
		if err != nil {
			return false, "", err
		}
		message := fmt.Sprintf("Kustomization %s/%s must provide spec.postBuild.substitute", config.Namespace, name)
		if obj == nil || obj.GetDeletionTimestamp() != nil {
			return false, message, nil
		}
		values, _, err := unstructured.NestedStringMap(obj.Object, "spec", "postBuild", "substitute")
		if err != nil {
			return false, "", err
		}
		if len(values) == 0 {
			return false, message, nil
		}
		maps.Copy(values, config.Substitutions)
		config.Substitutions = values
		return true, "", nil
	}
	if wait {
		return Poll(ctx, read)
	}
	ready, message, err := read()
	if err != nil {
		return err
	}
	if !ready {
		return errors.New(message)
	}
	return nil
}

func owns(obj *unstructured.Unstructured, owner, uid string, adopt bool) bool {
	return obj == nil || adopt || obj.GetAnnotations()[OwnerAnnotation] == owner || (uid != "" && string(obj.GetUID()) == uid)
}
func Apply(ctx context.Context, api dynamic.ResourceInterface, desired *unstructured.Unstructured, owner, uid string, adopt bool) (*unstructured.Unstructured, error) {
	var result *unstructured.Unstructured
	err := Poll(ctx, func() (bool, string, error) {
		current, err := Get(ctx, api, desired.GetName())
		if err != nil {
			return false, "waiting for Kubernetes API", err
		}
		if !owns(current, owner, uid, adopt) {
			return false, "", fmt.Errorf("%s %s already exists outside this resource; release its previous owner and explicitly set adopt_existing=true", desired.GetKind(), desired.GetName())
		}
		// SSA rejects explicit nulls in these non-nullable CRD fields. Remove
		// incompatible source selectors with an optimistic merge patch first.
		if current != nil && desired.GetKind() == "OCIRepository" {
			cleanup := map[string]any{}
			selectors := map[string]any{}
			for _, key := range []string{"digest", "semver", "semverFilter"} {
				if _, exists, _ := unstructured.NestedFieldNoCopy(current.Object, "spec", "ref", key); exists {
					selectors[key] = nil
				}
			}
			if len(selectors) > 0 {
				cleanup["ref"] = selectors
			}
			_, wantsSecret, _ := unstructured.NestedFieldNoCopy(desired.Object, "spec", "secretRef")
			_, hasSecret, _ := unstructured.NestedFieldNoCopy(current.Object, "spec", "secretRef")
			if !wantsSecret && hasSecret {
				cleanup["secretRef"] = nil
			}
			if len(cleanup) > 0 {
				patch, _ := json.Marshal(map[string]any{"metadata": map[string]any{"uid": string(current.GetUID()), "resourceVersion": current.GetResourceVersion()}, "spec": cleanup})
				if _, err := api.Patch(ctx, desired.GetName(), types.MergePatchType, patch, metav1.PatchOptions{FieldManager: "ocibundle"}); err != nil {
					return false, "removing incompatible source selectors", err
				}
			}
		}
		body, err := json.Marshal(desired.Object)
		if err != nil {
			return false, "", err
		}
		force := true
		result, err = api.Patch(ctx, desired.GetName(), types.ApplyPatchType, body, metav1.PatchOptions{FieldManager: "ocibundle", Force: &force})
		return err == nil, "waiting for API, namespace and Flux CRDs", err
	})
	return result, err
}
func (c *Client) Preflight(ctx context.Context, config Config, owner, sourceUID, rootUID string, adopt bool) error {
	return Poll(ctx, func() (bool, string, error) {
		pair, err := c.Read(ctx, config)
		if err != nil {
			return false, "waiting for Kubernetes API", err
		}
		if !owns(pair.Source, owner, sourceUID, adopt) || !owns(pair.Root, owner, rootUID, adopt) {
			return false, "", fmt.Errorf("source/root already exists outside this resource; release its previous owner and explicitly set adopt_existing=true")
		}
		return true, "", nil
	})
}

// requestedAt is a reconciliation hint, not a completion token: Flux can retain
// lastHandledReconcileAt from an earlier request during overlapping reconciles.
// Convergence is the desired spec, exact artifact revision and current generation.
func Ready(obj *unstructured.Unstructured, revision, revisionField string) bool {
	if obj == nil || obj.GetDeletionTimestamp() != nil {
		return false
	}
	generation, _, _ := unstructured.NestedInt64(obj.Object, "status", "observedGeneration")
	if generation != obj.GetGeneration() {
		return false
	}
	got, _, _ := unstructured.NestedString(obj.Object, strings.Split("status."+revisionField, ".")...)
	if got != revision {
		return false
	}
	conditions, _, _ := unstructured.NestedSlice(obj.Object, "status", "conditions")
	ready := false
	for _, v := range conditions {
		condition, ok := v.(map[string]any)
		if !ok {
			continue
		}
		if condition["status"] != "True" {
			continue
		}
		switch condition["type"] {
		case "Ready":
			if observed, ok := condition["observedGeneration"].(int64); ok && observed != obj.GetGeneration() {
				return false
			}
			ready = true
		case "Reconciling", "Stalled":
			return false
		}
	}
	return ready
}
func Condition(obj *unstructured.Unstructured) string {
	if obj == nil {
		return "object not present"
	}
	conditions, _, _ := unstructured.NestedSlice(obj.Object, "status", "conditions")
	for _, v := range conditions {
		c, ok := v.(map[string]any)
		if ok && (c["type"] == "Ready" || c["type"] == "Stalled") {
			return fmt.Sprintf("%s=%s (%s)", c["type"], c["status"], c["reason"])
		}
	}
	return "no current Ready condition"
}
func Wait(ctx context.Context, api dynamic.ResourceInterface, desired *unstructured.Unstructured, revision, revisionField string) (*unstructured.Unstructured, error) {
	var current *unstructured.Unstructured
	err := Poll(ctx, func() (bool, string, error) {
		var err error
		current, err = Get(ctx, api, desired.GetName())
		if err != nil {
			return false, "waiting for API", err
		}
		return Matches(current, desired) && Ready(current, revision, revisionField), desired.GetKind() + " " + desired.GetName() + ": " + Condition(current), nil
	})
	return current, err
}

// Matches compares only desired managed fields, allowing controller defaults and
// unrelated annotations. Extra selectors that change source selection are drift.
func Matches(actual, desired *unstructured.Unstructured) bool {
	if actual == nil {
		return false
	}
	if !subset(actual.Object["spec"], desired.Object["spec"]) {
		return false
	}
	for k, v := range desired.GetAnnotations() {
		if actual.GetAnnotations()[k] != v {
			return false
		}
	}
	if desired.GetKind() == "OCIRepository" {
		for _, field := range []string{"digest", "semver", "semverFilter"} {
			v, _, _ := unstructured.NestedString(actual.Object, "spec", "ref", field)
			if v != "" {
				return false
			}
		}
	}
	return true
}
func subset(actual, desired any) bool {
	if d, ok := desired.(map[string]any); ok {
		a, ok := actual.(map[string]any)
		if !ok {
			return false
		}
		for k, v := range d {
			if !subset(a[k], v) {
				return false
			}
		}
		return true
	}
	if actual == nil {
		switch d := desired.(type) {
		case []any:
			return len(d) == 0
		case map[string]any:
			return len(d) == 0
		}
	}
	return reflect.DeepEqual(actual, desired)
}
func Delete(ctx context.Context, api dynamic.ResourceInterface, name, uid string) error {
	if uid == "" {
		return nil
	}
	current, err := Get(ctx, api, name)
	if err != nil {
		return err
	}
	if current == nil {
		return nil
	}
	if string(current.GetUID()) != uid {
		return fmt.Errorf("refusing to delete %s: its UID changed", name)
	}
	expected := types.UID(uid)
	err = api.Delete(ctx, name, metav1.DeleteOptions{Preconditions: &metav1.Preconditions{UID: &expected}})
	if err != nil && !apierrors.IsNotFound(err) {
		return err
	}
	return Poll(ctx, func() (bool, string, error) {
		obj, err := Get(ctx, api, name)
		if err != nil {
			return false, "waiting for deletion", err
		}
		if obj != nil && string(obj.GetUID()) != uid {
			return false, "", fmt.Errorf("refusing to follow replacement of %s during deletion", name)
		}
		return obj == nil, "waiting for deletion of " + name, nil
	})
}
func Poll(ctx context.Context, check func() (bool, string, error)) error {
	last := "waiting for reconciliation"
	for {
		done, message, err := check()
		if err != nil && !retryable(err) {
			return err
		}
		if done && err == nil {
			return nil
		}
		if message != "" {
			last = message
		}
		if err != nil {
			last = err.Error()
		}
		timer := time.NewTimer(2 * time.Second)
		select {
		case <-ctx.Done():
			timer.Stop()
			return fmt.Errorf("%s: %w", last, ctx.Err())
		case <-timer.C:
		}
	}
}
func retryable(err error) bool {
	if apierrors.IsNotFound(err) || apierrors.IsTimeout(err) || apierrors.IsServerTimeout(err) || apierrors.IsServiceUnavailable(err) || apierrors.IsTooManyRequests(err) || apierrors.IsConflict(err) {
		return true
	}
	var networkError net.Error
	return errors.As(err, &networkError)
}
