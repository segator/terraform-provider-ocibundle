// Command fluxacceptance exercises real Terraform/OpenTofu, Kubernetes and Flux.
// Bootstrap subprocesses belong only to this disposable test fixture.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"k8s.io/client-go/tools/clientcmd"
)

type suite struct {
	dir, cli, kubeconfig, cluster, container, registry, binary string
	env                                                        []string
	config                                                     map[string]any
}

func main() {
	cli := flag.String("cli", "tofu", "Terraform/OpenTofu CLI")
	provider := flag.String("provider", "bin/terraform-provider-ocibundle", "Compiled provider")
	bootstrap := flag.String("bootstrap", "", "Fixture bootstrap cluster name")
	connection := flag.String("connection", "", "Return explicit kubeconfig as external-data result")
	dir := flag.String("dir", "", "Fixture directory")
	registry := flag.String("registry", "", "Registry container name")
	flag.Parse()
	var err error
	switch {
	case *connection != "":
		err = connectionData(*connection)
	case *bootstrap != "":
		err = bootstrapCluster(*dir, *bootstrap, *registry)
	default:
		err = run(*cli, *provider)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
func command(env []string, dir, name string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = dir
	if env != nil {
		cmd.Env = env
	}
	out, err := cmd.CombinedOutput()
	if err != nil {
		return string(out), fmt.Errorf("%s %v: %w\n%s", name, args, err, tail(string(out)))
	}
	return string(out), nil
}
func tail(s string) string {
	if len(s) > 10000 {
		return s[len(s)-10000:]
	}
	return s
}
func connectionData(path string) error {
	cfg, err := clientcmd.LoadFromFile(path)
	if err != nil {
		return err
	}
	ctx := cfg.Contexts[cfg.CurrentContext]
	cluster := cfg.Clusters[ctx.Cluster]
	user := cfg.AuthInfos[ctx.AuthInfo]
	return json.NewEncoder(os.Stdout).Encode(map[string]string{"host": cluster.Server, "ca": string(cluster.CertificateAuthorityData), "certificate": string(user.ClientCertificateData), "key": string(user.ClientKeyData)})
}
func bootstrapCluster(dir, name, registry string) error {
	kubeconfig := filepath.Join(dir, "kubeconfig")
	if _, err := command(nil, dir, "kind", "create", "cluster", "--name", name, "--image", "kindest/node:v1.35.0", "--kubeconfig", kubeconfig, "--wait", "90s"); err != nil {
		return err
	}
	if _, err := command(nil, dir, "flux", "install", "--kubeconfig", kubeconfig, "--components=source-controller,kustomize-controller", "--version=v2.8.7", "--timeout=5m"); err != nil {
		return err
	}
	if _, err := command(nil, dir, "kubectl", "--kubeconfig", kubeconfig, "-n", "flux-system", "create", "configmap", "fixture-vars", "--from-literal=registry_host=registry.example.invalid", "--from-literal=value=overridden"); err != nil {
		return err
	}
	platform := filepath.Join(dir, "platform.yaml")
	if err := os.WriteFile(platform, []byte(`apiVersion: kustomize.toolkit.fluxcd.io/v1
kind: Kustomization
metadata:
  name: platform-root
  namespace: flux-system
spec:
  interval: 1m
  prune: false
  sourceRef:
    kind: OCIRepository
    name: absent
  postBuild:
    substitute:
      platform_namespace: platform-initial
      value: platform-overridden
`), 0600); err != nil {
		return err
	}
	_, err := command(nil, dir, "kubectl", "--kubeconfig", kubeconfig, "create", "-f", platform)
	return err
}
func quote(s string) string { return "'" + strings.ReplaceAll(s, "'", "'\"'\"'") + "'" }
func run(cli, binary string) error {
	dir, err := os.MkdirTemp("", "ocibundle-flux-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	s := &suite{dir: dir, cli: cli, cluster: fmt.Sprintf("ocibundle-%d", time.Now().UnixNano()), kubeconfig: filepath.Join(dir, "kubeconfig")}
	s.container = s.cluster + "-registry"
	defer func() {
		_, _ = command(nil, dir, "kind", "delete", "cluster", "--name", s.cluster)
		_, _ = command(nil, dir, "docker", "rm", "-f", s.container)
	}()
	binary, err = filepath.Abs(binary)
	if err != nil {
		return err
	}
	s.binary, err = os.Executable()
	if err != nil {
		return err
	}
	mirror := filepath.Join(dir, "mirror", "registry.terraform.io", "segator", "ocibundle", "0.0.1", runtime.GOOS+"_"+runtime.GOARCH)
	if err = os.MkdirAll(mirror, 0700); err != nil {
		return err
	}
	data, err := os.ReadFile(binary)
	if err != nil {
		return err
	}
	if err = os.WriteFile(filepath.Join(mirror, "terraform-provider-ocibundle_v0.0.1"), data, 0700); err != nil {
		return err
	}
	rc := filepath.Join(dir, "terraform.rc")
	if err = os.WriteFile(rc, []byte(fmt.Sprintf("provider_installation {\n filesystem_mirror { path = %q\n include = [\"registry.terraform.io/segator/ocibundle\"] }\n direct { exclude = [\"registry.terraform.io/segator/ocibundle\"] }\n}\n", filepath.Join(dir, "mirror"))), 0600); err != nil {
		return err
	}
	for _, entry := range os.Environ() {
		key := strings.SplitN(entry, "=", 2)[0]
		if strings.HasPrefix(key, "TF_") || strings.HasPrefix(key, "TOFU_") || strings.HasPrefix(key, "OCIBUNDLE_") || key == "KUBECONFIG" || key == "CHECKPOINT_DISABLE" {
			continue
		}
		s.env = append(s.env, entry)
	}
	s.env = append(s.env, "TF_CLI_CONFIG_FILE="+rc, "TF_IN_AUTOMATION=1", "CHECKPOINT_DISABLE=1", "KUBECONFIG=/missing/ambient-kubeconfig")
	// Attach before publishing: Docker may reassign ephemeral host ports when a
	// running container is attached to an additional network (e.g. OrbStack).
	if _, err = command(nil, dir, "docker", "network", "inspect", "kind"); err != nil {
		if _, err = command(nil, dir, "docker", "network", "create", "kind"); err != nil {
			return err
		}
	}
	if _, err = command(nil, dir, "docker", "run", "-d", "--rm", "--network", "kind", "--name", s.container, "-p", "127.0.0.1::5000", "registry:3.0.0"); err != nil {
		return err
	}
	port, err := command(nil, dir, "docker", "port", s.container, "5000/tcp")
	if err != nil {
		return err
	}
	s.registry = strings.TrimSpace(port)
	bootstrapCommand := quote(s.binary) + " -bootstrap " + quote(s.cluster) + " -dir " + quote(dir) + " -registry " + quote(s.container)
	connection := map[string]any{"host": "${data.external.connection.result.host}", "cluster_ca_certificate": "${data.external.connection.result.ca}", "client_certificate": "${data.external.connection.result.certificate}", "client_key": "${data.external.connection.result.key}"}
	s.config = map[string]any{
		"terraform": map[string]any{"required_providers": map[string]any{"ocibundle": map[string]any{"source": "registry.terraform.io/segator/ocibundle", "version": "0.0.1"}, "external": map[string]any{"source": "registry.terraform.io/hashicorp/external", "version": "2.3.5"}}},
		"provider":  map[string]any{"ocibundle": []any{map[string]any{"registry": s.registry, "plain_http": true}, map[string]any{"alias": "sync", "kubernetes": connection}}},
		"resource": map[string]any{
			"terraform_data":     map[string]any{"cluster": map[string]any{"input": s.cluster, "provisioner": []any{map[string]any{"local-exec": map[string]any{"command": bootstrapCommand}}}}},
			"ocibundle_artifact": map[string]any{"example": map[string]any{"repository": "test/bundle", "files": map[string]string{"kustomization.yaml": "resources:\n- app.yaml\n", "app.yaml": "apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: flux-fixture\n  namespace: default\ndata:\n  version: one\n  substitution: $${value}\n  registry: $${registry_host}\n  platform: $${platform_namespace}\n"}}},
			"ocibundle_flux_sync": map[string]any{"example": map[string]any{
				"provider": "ocibundle.sync",
				"name":     "fixture", "repository_url": "oci://" + s.container + ":5000/test/bundle", "tag": "${ocibundle_artifact.example.tag}", "digest": "${ocibundle_artifact.example.digest}", "insecure_registry": true, "timeout": "3m",
				"root": map[string]any{"name": "fixture-root", "path": "./", "timeout": "5s", "inherit_substitutions_from": "platform-root", "substitutions": map[string]string{"value": "injected"}, "substitute_from": []any{map[string]any{"kind": "ConfigMap", "name": "fixture-vars"}, map[string]any{"kind": "Secret", "name": "optional-fixture-vars", "optional": true}}},
			}},
		},
		"data":   map[string]any{"external": map[string]any{"connection": map[string]any{"program": []string{s.binary, "-connection", s.kubeconfig}, "depends_on": []string{"terraform_data.cluster"}}}},
		"output": map[string]any{"sync": map[string]any{"value": "${ocibundle_flux_sync.example}", "sensitive": true}},
	}
	if err = s.save(); err != nil {
		return err
	}
	if _, err = s.tf(0, "init", "-backend=false", "-input=false", "-no-color"); err != nil {
		return err
	}
	if _, err = s.tf(2, "plan", "-out=first.tfplan", "-detailed-exitcode", "-input=false", "-no-color"); err != nil {
		return err
	}
	if _, err = os.Stat(s.kubeconfig); !os.IsNotExist(err) {
		return fmt.Errorf("initial plan unexpectedly created/accessed cluster configuration")
	}
	fmt.Println("PASS saved initial plan with unknown connection and no Kubernetes cluster")
	if _, err = s.tf(0, "apply", "-input=false", "-no-color", "first.tfplan"); err != nil {
		return err
	}
	if _, err = s.tf(0, "plan", "-detailed-exitcode", "-input=false", "-no-color"); err != nil {
		return err
	}
	first, err := s.state()
	if err != nil {
		return err
	}
	if first["reconciled"] != true || first["namespace"] != "flux-system" || first["kubernetes"] != nil {
		return fmt.Errorf("initial apply not reconciled")
	}
	if err = s.expectConfigMap("one"); err != nil {
		return err
	}
	fmt.Println("PASS single apply bootstraps the provider-scoped connection, defaults to flux-system and resolves ConfigMap substitutions; no-op plan")
	inherited, err := s.kubectl("-n", "default", "get", "configmap/flux-fixture", "-o", "jsonpath={.data.platform}")
	if err != nil || inherited != "platform-initial" {
		return fmt.Errorf("initial platform inline variable was not inherited: %v", err)
	}
	if _, err = s.kubectl("-n", "flux-system", "patch", "kustomization/platform-root", "--type=merge", "-p", `{"spec":{"postBuild":{"substitute":{"platform_namespace":"platform-updated"}}}}`); err != nil {
		return err
	}
	if _, err = s.tf(2, "plan", "-detailed-exitcode", "-input=false", "-no-color"); err != nil {
		return err
	}
	if _, err = s.tf(0, "apply", "-auto-approve", "-input=false", "-no-color"); err != nil {
		return err
	}
	inherited, err = s.kubectl("-n", "default", "get", "configmap/flux-fixture", "-o", "jsonpath={.data.platform}")
	if err != nil || inherited != "platform-updated" {
		return fmt.Errorf("platform variable changes were not applied: %v", err)
	}
	if _, err = s.tf(0, "plan", "-detailed-exitcode", "-input=false", "-no-color"); err != nil {
		return err
	}
	fmt.Println("PASS inline variables inherited from a separate unready Kustomization and updated after source drift")
	oldHost := connection["host"]
	connection["host"] = "https://127.0.0.1:1"
	if err = s.save(); err != nil {
		return err
	}
	wrongCluster, err := s.tf(1, "plan", "-input=false", "-no-color")
	if err != nil {
		return err
	}
	if !strings.Contains(wrongCluster, "Kubernetes endpoint changed") {
		return fmt.Errorf("provider endpoint change was not refused before Kubernetes access")
	}
	connection["host"] = oldHost
	if err = s.save(); err != nil {
		return err
	}
	fmt.Println("PASS recorded endpoint prevents refresh against a different provider cluster")
	// The infrastructure owner must not wait on a product installed by a later owner.
	bundleFiles := s.config["resource"].(map[string]any)["ocibundle_artifact"].(map[string]any)["example"].(map[string]any)["files"].(map[string]string)
	bundleFiles["kustomization.yaml"] += "- product.yaml\n"
	bundleFiles["product.yaml"] = "apiVersion: kustomize.toolkit.fluxcd.io/v1\nkind: Kustomization\nmetadata:\n  name: later-product\n  namespace: flux-system\nspec:\n  interval: 1m\n  path: ./\n  prune: false\n  sourceRef:\n    kind: OCIRepository\n    name: not-installed-yet\n"
	rootConfig := s.sync()["root"].(map[string]any)
	checks := []map[string]string{{"api_version": "v1", "kind": "ConfigMap", "name": "flux-fixture", "namespace": "default"}}
	rootConfig["health_checks"] = checks
	rootConfig["timeout"] = "5s"
	if err = s.save(); err != nil {
		return err
	}
	if _, err = s.tf(0, "apply", "-auto-approve", "-input=false", "-no-color"); err != nil {
		return err
	}
	if _, err = s.tf(0, "plan", "-detailed-exitcode", "-input=false", "-no-color"); err != nil {
		return err
	}
	rootConfig["health_checks"] = []map[string]string{}
	s.sync()["timeout"] = "12s"
	if err = s.save(); err != nil {
		return err
	}
	if _, err = s.tf(1, "apply", "-auto-approve", "-input=false", "-no-color"); err != nil {
		return err
	}
	rootConfig["health_checks"] = []map[string]string{{"api_version": "v1", "kind": "ConfigMap", "name": "not-installed-yet", "namespace": "default"}}
	if err = s.save(); err != nil {
		return err
	}
	if _, err = s.tf(1, "apply", "-auto-approve", "-input=false", "-no-color"); err != nil {
		return err
	}
	rootConfig["health_checks"] = checks
	s.sync()["timeout"] = "3m"
	if err = s.save(); err != nil {
		return err
	}
	if _, err = s.tf(0, "apply", "-auto-approve", "-input=false", "-no-color"); err != nil {
		return err
	}
	fmt.Println("PASS infrastructure-only checks exclude an unready product; all-resource or unhealthy selected checks fail")
	if err = s.failedCreateRecovery(); err != nil {
		return err
	}

	if _, err = s.kubectl("-n", "flux-system", "patch", "kustomization", "fixture-root", "--type=merge", "-p", `{"spec":{"path":"./manual-change"}}`); err != nil {
		return err
	}
	plan, err := s.tf(2, "plan", "-detailed-exitcode", "-input=false", "-no-color")
	if err != nil {
		return err
	}
	if !strings.Contains(plan, "manual-change") {
		return fmt.Errorf("root field drift absent from plan")
	}
	if _, err = s.tf(0, "apply", "-auto-approve", "-input=false", "-no-color"); err != nil {
		return err
	}
	if _, err = s.kubectl("-n", "flux-system", "patch", "ocirepository", "fixture", "--type=merge", "-p", `{"spec":{"url":"oci://example.invalid/manual-change"}}`); err != nil {
		return err
	}
	plan, err = s.tf(2, "plan", "-detailed-exitcode", "-input=false", "-no-color")
	if err != nil {
		return err
	}
	if !strings.Contains(plan, "example.invalid/manual-change") {
		return fmt.Errorf("source field drift absent from plan")
	}
	if _, err = s.tf(0, "apply", "-auto-approve", "-input=false", "-no-color"); err != nil {
		return err
	}
	if _, err = s.kubectl("-n", "flux-system", "patch", "ocirepository", "fixture", "--type=merge", "-p", `{"spec":{"ref":{"digest":"sha256:`+strings.Repeat("0", 64)+`"}}}`); err != nil {
		return err
	}
	if _, err = s.kubectl("-n", "flux-system", "annotate", "kustomization/fixture-root", "example.org/unmanaged=preserved"); err != nil {
		return err
	}
	if _, err = s.tf(2, "plan", "-detailed-exitcode", "-input=false", "-no-color"); err != nil {
		return err
	}
	if _, err = s.tf(0, "apply", "-auto-approve", "-input=false", "-no-color"); err != nil {
		return err
	}
	unmanaged, err := s.kubectl("-n", "flux-system", "get", "kustomization/fixture-root", "-o", `jsonpath={.metadata.annotations.example\.org/unmanaged}`)
	if err != nil || unmanaged != "preserved" {
		return fmt.Errorf("unmanaged annotation was not preserved: %v", err)
	}
	if err = s.sameUIDs(first); err != nil {
		return err
	}
	fmt.Println("PASS manual source/root edits and conflicting digest selector repaired without replacing UIDs; unrelated annotation preserved")
	files := s.config["resource"].(map[string]any)["ocibundle_artifact"].(map[string]any)["example"].(map[string]any)["files"].(map[string]string)
	files["app.yaml"] = strings.ReplaceAll(files["app.yaml"], "version: one", "version: two")
	if err = s.save(); err != nil {
		return err
	}
	if _, err = s.tf(0, "apply", "-auto-approve", "-input=false", "-no-color"); err != nil {
		return err
	}
	if err = s.expectConfigMap("two"); err != nil {
		return err
	}
	next, err := s.state()
	if err != nil {
		return err
	}
	if first["revision"] == next["revision"] {
		return fmt.Errorf("revision did not change")
	}
	fmt.Println("PASS changed artifact waits for new revision and updates rendered content")
	for _, kind := range []string{"kustomization", "ocirepository"} {
		name := "fixture"
		if kind == "kustomization" {
			name = "fixture-root"
		}
		before, err := s.state()
		if err != nil {
			return err
		}
		if _, err = s.kubectl("-n", "flux-system", "delete", kind, name, "--wait=true", "--timeout=60s"); err != nil {
			return err
		}
		if _, err = s.tf(2, "plan", "-detailed-exitcode", "-input=false", "-no-color"); err != nil {
			return err
		}
		if _, err = s.tf(0, "apply", "-auto-approve", "-input=false", "-no-color"); err != nil {
			return err
		}
		after, err := s.state()
		if err != nil {
			return err
		}
		survivor := "root_uid"
		if kind == "kustomization" {
			survivor = "source_uid"
		}
		if before[survivor] != after[survivor] {
			return fmt.Errorf("missing-object repair replaced surviving %s", survivor)
		}
	}
	fmt.Println("PASS deletion of either object repaired without replacing the survivor")
	sync := s.sync()
	sync["digest"] = "sha256:" + strings.Repeat("0", 64)
	sync["timeout"] = "12s"
	if err = s.save(); err != nil {
		return err
	}
	if _, err = s.tf(1, "apply", "-auto-approve", "-input=false", "-no-color"); err != nil {
		return err
	}
	sync["digest"] = "${ocibundle_artifact.example.digest}"
	sync["timeout"] = "3m"
	if err = s.save(); err != nil {
		return err
	}
	if _, err = s.tf(0, "apply", "-auto-approve", "-input=false", "-no-color"); err != nil {
		return err
	}
	sync["root"].(map[string]any)["path"] = "./missing"
	sync["timeout"] = "12s"
	if err = s.save(); err != nil {
		return err
	}
	before, err := s.state()
	if err != nil {
		return err
	}
	if _, err = s.tf(1, "apply", "-auto-approve", "-input=false", "-no-color"); err != nil {
		return err
	}
	failed, err := s.state()
	if err != nil {
		return err
	}
	if failed["source_uid"] == "" || failed["root_uid"] == "" {
		return fmt.Errorf("partial operation lost object identities")
	}
	sync["root"].(map[string]any)["path"] = "./"
	sync["timeout"] = "3m"
	if err = s.save(); err != nil {
		return err
	}
	if _, err = s.tf(0, "apply", "-auto-approve", "-input=false", "-no-color"); err != nil {
		return err
	}
	if err = s.sameUIDs(before); err != nil {
		return err
	}
	fmt.Println("PASS stale/wrong revision cannot return success; readiness timeout retains identities and corrected apply recovers")
	if _, err = s.tf(0, "state", "rm", "ocibundle_flux_sync.example"); err != nil {
		return err
	}
	for _, object := range []string{"ocirepository/fixture", "kustomization/fixture-root"} {
		if _, err = s.kubectl("-n", "flux-system", "annotate", object, "ocibundle.terraform.io/owner-"); err != nil {
			return err
		}
	}
	if _, err = s.tf(1, "apply", "-auto-approve", "-input=false", "-no-color"); err != nil {
		return err
	}
	sync["adopt_existing"] = true
	if err = s.save(); err != nil {
		return err
	}
	if _, err = s.tf(0, "apply", "-auto-approve", "-input=false", "-no-color"); err != nil {
		return err
	}
	if err = s.sameUIDs(before); err != nil {
		return err
	}
	fmt.Println("PASS unowned objects refused by default and explicitly adopted with unchanged UIDs")
	if _, err = command(nil, dir, "docker", "pause", s.cluster+"-control-plane"); err != nil {
		return err
	}
	_, planErr := s.tf(1, "plan", "-input=false", "-no-color")
	_, unpauseErr := command(nil, dir, "docker", "unpause", s.cluster+"-control-plane")
	if planErr != nil {
		return planErr
	}
	if unpauseErr != nil {
		return unpauseErr
	}
	if _, err = s.tf(0, "plan", "-detailed-exitcode", "-input=false", "-no-color"); err != nil {
		return err
	}
	fmt.Println("PASS inaccessible existing API fails plan; restored API returns an empty plan")
	if _, err = s.tf(0, "plan", "-destroy", "-out=destroy.tfplan", "-input=false", "-no-color"); err != nil {
		return err
	}
	raw, err := s.kubectl("-n", "flux-system", "get", "kustomization/fixture-root", "-o", "json")
	if err != nil {
		return err
	}
	var replacement map[string]any
	if err = json.Unmarshal([]byte(raw), &replacement); err != nil {
		return err
	}
	delete(replacement, "status")
	metadata := replacement["metadata"].(map[string]any)
	for _, key := range []string{"uid", "resourceVersion", "generation", "creationTimestamp", "managedFields"} {
		delete(metadata, key)
	}
	payload, err := json.Marshal(replacement)
	if err != nil {
		return err
	}
	replacementPath := filepath.Join(s.dir, "replacement.json")
	if err = os.WriteFile(replacementPath, payload, 0600); err != nil {
		return err
	}
	if _, err = s.kubectl("-n", "flux-system", "delete", "kustomization/fixture-root", "--wait=true", "--timeout=60s"); err != nil {
		return err
	}
	if _, err = s.kubectl("create", "-f", replacementPath); err != nil {
		return err
	}
	failure, err := s.tf(1, "apply", "-input=false", "-no-color", "destroy.tfplan")
	if err != nil {
		return err
	}
	if !strings.Contains(failure, "UID changed") {
		return fmt.Errorf("saved destroy did not enforce UID precondition")
	}
	if _, err = s.kubectl("-n", "flux-system", "get", "kustomization/fixture-root"); err != nil {
		return err
	}
	if _, err = s.tf(0, "apply", "-auto-approve", "-input=false", "-no-color"); err != nil {
		return err
	}
	fmt.Println("PASS saved destroy refuses a concurrently replaced root; fresh refresh adopts the new identity")
	if _, err = s.tf(0, "destroy", "-auto-approve", "-input=false", "-no-color"); err != nil {
		return err
	}
	if err = s.expectConfigMap("two"); err != nil {
		return err
	}
	out, err := s.kubectl("-n", "flux-system", "get", "ocirepository/fixture", "kustomization/fixture-root", "--ignore-not-found", "-o", "name")
	if err != nil {
		return err
	}
	if strings.TrimSpace(out) != "" {
		return fmt.Errorf("destroy left source/root objects")
	}
	fmt.Println("PASS destroy removes pair and Orphan preserves child ConfigMap")
	fmt.Println("PASS all Flux integration scenarios with", cli)
	return nil
}
func (s *suite) sync() map[string]any {
	return s.config["resource"].(map[string]any)["ocibundle_flux_sync"].(map[string]any)["example"].(map[string]any)
}
func (s *suite) save() error {
	data, err := json.MarshalIndent(s.config, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(s.dir, "main.tf.json"), data, 0600)
}
func (s *suite) tf(expected int, args ...string) (string, error) {
	out, err := command(s.env, s.dir, s.cli, args...)
	code := 0
	if err != nil {
		code = 1
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			code = exit.ExitCode()
		}
	}
	if code != expected {
		return out, fmt.Errorf("%s %v returned %d (expected %d): %v\n%s", s.cli, args, code, expected, err, tail(out))
	}
	return out, nil
}
func (s *suite) kubectl(args ...string) (string, error) {
	return command(nil, s.dir, "kubectl", append([]string{"--kubeconfig", s.kubeconfig}, args...)...)
}
func (s *suite) state() (map[string]any, error) {
	out, err := s.tf(0, "output", "-json", "sync")
	if err != nil {
		return nil, err
	}
	var state map[string]any
	err = json.Unmarshal([]byte(out), &state)
	return state, err
}
func (s *suite) sameUIDs(previous map[string]any) error {
	current, err := s.state()
	if err != nil {
		return err
	}
	if current["source_uid"] != previous["source_uid"] || current["root_uid"] != previous["root_uid"] {
		return fmt.Errorf("object UIDs changed unexpectedly")
	}
	return nil
}
func (s *suite) expectConfigMap(version string) error {
	out, err := s.kubectl("-n", "default", "get", "configmap", "flux-fixture", "-o", "json")
	if err != nil {
		return err
	}
	var object struct {
		Data map[string]string `json:"data"`
	}
	if err = json.Unmarshal([]byte(out), &object); err != nil {
		return err
	}
	if object.Data["version"] != version || object.Data["substitution"] != "injected" || object.Data["registry"] != "registry.example.invalid" {
		return fmt.Errorf("unexpected rendered ConfigMap content")
	}
	return nil
}

// Terraform taints a failed Create. The default Orphan policy must preserve
// deployed children when the automatic retry replaces the source/root pair.
func (s *suite) failedCreateRecovery() error {
	resources := s.config["resource"].(map[string]any)
	resources["ocibundle_artifact"].(map[string]any)["partial"] = map[string]any{
		"repository": "test/partial", "files": map[string]string{
			"kustomization.yaml": "resources:\n- app.yaml\n",
			"app.yaml":           "apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: partial-fixture\n  namespace: default\n",
		},
	}
	root := map[string]any{"name": "partial-root", "path": "./", "timeout": "30s", "health_checks": []map[string]string{{"api_version": "v1", "kind": "ConfigMap", "name": "not-installed-yet", "namespace": "default"}}}
	partial := map[string]any{
		"provider": "ocibundle.sync", "name": "partial", "root": root,
		"repository_url": "oci://" + s.container + ":5000/test/partial",
		"tag":            "${ocibundle_artifact.partial.tag}", "digest": "${ocibundle_artifact.partial.digest}",
		"insecure_registry": true, "timeout": "30s",
	}
	resources["ocibundle_flux_sync"].(map[string]any)["partial"] = partial
	if err := s.save(); err != nil {
		return err
	}
	failure, err := s.tf(1, "apply", "-auto-approve", "-input=false", "-no-color")
	if err != nil {
		return err
	}
	if !strings.Contains(failure, "Kustomization did not reconcile") {
		return fmt.Errorf("initial create did not reach the root readiness failure")
	}
	childUID, err := s.kubectl("-n", "default", "get", "configmap/partial-fixture", "-o", "jsonpath={.metadata.uid}")
	if err != nil {
		return err
	}
	rootUID, err := s.kubectl("-n", "flux-system", "get", "kustomization/partial-root", "-o", "jsonpath={.metadata.uid}")
	if err != nil {
		return err
	}
	root["health_checks"] = []map[string]string{}
	partial["timeout"] = "3m"
	if err := s.save(); err != nil {
		return err
	}
	plan, err := s.tf(2, "plan", "-detailed-exitcode", "-input=false", "-no-color")
	if err != nil {
		return err
	}
	if !strings.Contains(plan, "tainted") {
		return fmt.Errorf("failed Create was not recorded for replacement")
	}
	if _, err := s.tf(0, "apply", "-auto-approve", "-input=false", "-no-color"); err != nil {
		return err
	}
	newChildUID, err := s.kubectl("-n", "default", "get", "configmap/partial-fixture", "-o", "jsonpath={.metadata.uid}")
	if err != nil {
		return err
	}
	newRootUID, err := s.kubectl("-n", "flux-system", "get", "kustomization/partial-root", "-o", "jsonpath={.metadata.uid}")
	if err != nil {
		return err
	}
	if childUID == "" || childUID != newChildUID || rootUID == newRootUID {
		return fmt.Errorf("tainted pair replacement did not preserve the child's UID")
	}
	fmt.Println("PASS failed initial Create is tainted; retry replaces the pair while Orphan preserves the child UID")
	return nil
}
