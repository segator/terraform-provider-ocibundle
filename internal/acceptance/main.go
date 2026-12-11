// Command acceptance exercises the compiled provider through real Terraform CLIs.
// Docker runs a disposable Distribution registry; no user registry is touched.
package main

import (
	"context"
	"encoding/json"
	"encoding/pem"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"time"

	"github.com/google/go-containerregistry/pkg/name"
	"github.com/google/go-containerregistry/pkg/v1/empty"
	"github.com/google/go-containerregistry/pkg/v1/remote"
)

const username = "robot$integration"
const password = "synthetic-local-password"

type suite struct {
	root, dir, cli, backend, host, ca, flux string
	env                                     []string
	config                                  map[string]any
	writes                                  atomic.Int64
	fault                                   atomic.Int32
	firstManifestLookup                     atomic.Bool
}

func main() {
	cli := flag.String("cli", "tofu", "Terraform or OpenTofu executable")
	binary := flag.String("provider", "bin/terraform-provider-ocibundle", "Compiled provider binary")
	flux := flag.String("flux", "", "Optional Flux CLI to verify artifact consumption")
	image := flag.String("registry-image", "registry:3.0.0", "Disposable Distribution registry image")
	flag.Parse()
	if err := run(*cli, *binary, *image, *flux); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
func run(cli, binary, image, flux string) error {
	root, err := os.MkdirTemp("", "ocibundle-acceptance-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(root)
	binary, err = filepath.Abs(binary)
	if err != nil {
		return err
	}
	data, err := os.ReadFile(binary)
	if err != nil {
		return err
	}
	mirror := filepath.Join(root, "mirror")
	for _, host := range []string{"registry.terraform.io", "registry.opentofu.org"} {
		dir := filepath.Join(mirror, host, "segator", "ocibundle", "0.0.1", runtime.GOOS+"_"+runtime.GOARCH)
		if err := os.MkdirAll(dir, 0700); err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(dir, "terraform-provider-ocibundle_v0.0.1"), data, 0700); err != nil {
			return err
		}
	}
	config := fmt.Sprintf("provider_installation {\n filesystem_mirror { path = %q }\n}\n", filepath.ToSlash(mirror))
	rc := filepath.Join(root, "terraform.rc")
	if err := os.WriteFile(rc, []byte(config), 0600); err != nil {
		return err
	}
	container, err := command("docker", "run", "--rm", "--detach", "--publish", "127.0.0.1::5000", "--env", "REGISTRY_STORAGE_DELETE_ENABLED=true", image)
	if err != nil {
		return err
	}
	container = strings.TrimSpace(container)
	parts := strings.Split(container, "\n")
	container = parts[len(parts)-1]
	defer func() { _, _ = command("docker", "rm", "--force", container) }()
	port, err := command("docker", "port", container, "5000/tcp")
	if err != nil {
		return err
	}
	backend := "http://" + strings.TrimSpace(port)
	ready := false
	for deadline := time.Now().Add(20 * time.Second); time.Now().Before(deadline); {
		client := &http.Client{Timeout: time.Second}
		response, err := client.Get(backend + "/v2/")
		if err == nil {
			response.Body.Close()
			if response.StatusCode == 200 {
				ready = true
				break
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
	if !ready {
		return fmt.Errorf("local registry did not become ready")
	}
	s := &suite{root: root, dir: filepath.Join(root, "main"), cli: cli, flux: flux, backend: strings.TrimPrefix(backend, "http://")}
	s.env = cleanEnvironment(os.Environ())
	s.env = append(s.env, "TF_CLI_CONFIG_FILE="+rc, "TF_IN_AUTOMATION=1", "CHECKPOINT_DISABLE=1", "OCIBUNDLE_USERNAME="+username, "OCIBUNDLE_PASSWORD="+password)
	target, _ := url.Parse(backend)
	proxy := httputil.NewSingleHostReverseProxy(target)
	s.firstManifestLookup.Store(true)
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u, p, ok := r.BasicAuth()
		if !ok || u != username || p != password {
			w.Header().Set("WWW-Authenticate", `Basic realm="local integration registry"`)
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = io.WriteString(w, `{"errors":[{"code":"UNAUTHORIZED","message":"authentication required"}]}`)
			return
		}
		if s.fault.Load() == 404 && strings.Contains(r.URL.Path, "/manifests/") {
			http.Error(w, "proxy route missing", http.StatusNotFound)
			return
		}
		repository, _, isManifest := strings.Cut(strings.TrimPrefix(r.URL.Path, "/v2/"), "/manifests/")
		if r.Method == http.MethodGet && isManifest && s.firstManifestLookup.Swap(false) {
			// Harbor reports a missing repository before an initial push.
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusNotFound)
			_, _ = fmt.Fprintf(w, `{"errors":[{"code":"NOT_FOUND","message":%q}]}`, "repository "+repository+" not found")
			return
		}
		if r.Method == "PUT" || r.Method == "POST" || r.Method == "PATCH" || r.Method == "DELETE" {
			s.writes.Add(1)
		}
		proxy.ServeHTTP(w, r)
	})
	server := httptest.NewTLSServer(handler)
	defer server.Close()
	s.host = strings.TrimPrefix(server.URL, "https://")
	s.ca = string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw}))
	if err := s.workspace(); err != nil {
		return err
	}
	if err := s.runScenarios(); err != nil {
		return err
	}
	// HTTPS remains mandatory on loopback unless plain_http is explicitly enabled.
	httpServer := httptest.NewServer(handler)
	defer httpServer.Close()
	s.dir = filepath.Join(root, "http")
	s.host = strings.TrimPrefix(httpServer.URL, "http://")
	s.ca = ""
	if err := s.workspace(); err != nil {
		return err
	}
	if _, err := s.tf(1, "apply", "-auto-approve"); err != nil {
		return err
	}
	s.config["provider"].(map[string]any)["ocibundle"].(map[string]any)["plain_http"] = true
	if err := s.save(); err != nil {
		return err
	}
	if _, err := s.tf(0, "apply", "-auto-approve"); err != nil {
		return err
	}
	fmt.Println("PASS explicit HTTP opt-in; verified TLS with a custom CA")
	fmt.Println("PASS all integration scenarios with", cli)
	return nil
}
func cleanEnvironment(input []string) []string {
	result := []string{}
	for _, entry := range input {
		key := strings.SplitN(entry, "=", 2)[0]
		if strings.HasPrefix(key, "TF_") || strings.HasPrefix(key, "TOFU_") || strings.HasPrefix(key, "OCIBUNDLE_") || key == "CHECKPOINT_DISABLE" {
			continue
		}
		result = append(result, entry)
	}
	return result
}
func (s *suite) workspace() error {
	if err := os.MkdirAll(s.dir, 0700); err != nil {
		return err
	}
	s.config = map[string]any{
		"terraform": map[string]any{"required_providers": map[string]any{"ocibundle": map[string]any{"source": "segator/ocibundle", "version": "0.0.1"}}},
		"provider":  map[string]any{"ocibundle": map[string]any{"registry": s.host, "ca_certificate": s.ca, "timeout": "10s"}},
		"resource": map[string]any{"ocibundle_artifact": map[string]any{"example": map[string]any{
			"repository":  "integration/gitops/cluster-a",
			"files":       map[string]string{"kustomization.yaml": "resources:\n  - app.yaml\n", "app.yaml": "apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: example\ndata:\n  version: one\n"},
			"annotations": map[string]string{"org.opencontainers.image.title": "Integration fixture"},
		}}},
		"output": map[string]any{"artifact": map[string]any{"value": "${ocibundle_artifact.example}"}},
	}
	if err := s.save(); err != nil {
		return err
	}
	_, err := s.tf(0, "init", "-backend=false")
	return err
}
func (s *suite) artifact() map[string]any {
	return s.config["resource"].(map[string]any)["ocibundle_artifact"].(map[string]any)["example"].(map[string]any)
}
func (s *suite) save() error {
	data, err := json.MarshalIndent(s.config, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(s.dir, "main.tf.json"), data, 0600)
}
func (s *suite) tf(expected int, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	command := exec.CommandContext(ctx, s.cli, args...)
	command.Dir = s.dir
	command.Env = s.env
	output, err := command.CombinedOutput()
	code := 0
	if err != nil {
		if exit, ok := err.(*exec.ExitError); ok {
			code = exit.ExitCode()
		} else {
			return "", err
		}
	}
	if code != expected {
		text := string(output)
		if len(text) > 12000 {
			text = text[len(text)-12000:]
		}
		return "", fmt.Errorf("%s %v returned %d (expected %d):\n%s", s.cli, args, code, expected, text)
	}
	return string(output), nil
}
func (s *suite) state() (map[string]any, error) {
	out, err := s.tf(0, "output", "-json")
	if err != nil {
		return nil, err
	}
	var data map[string]struct {
		Value map[string]any `json:"value"`
	}
	if err := json.Unmarshal([]byte(out), &data); err != nil {
		return nil, err
	}
	return data["artifact"].Value, nil
}
func (s *suite) ref(state map[string]any) name.Tag {
	ref, err := name.NewTag(s.backend+"/"+state["repository"].(string)+":"+state["tag"].(string), name.Insecure)
	if err != nil {
		panic(err)
	}
	return ref
}
func (s *suite) assertNoop() error {
	before := s.writes.Load()
	if _, err := s.tf(0, "plan", "-detailed-exitcode"); err != nil {
		return err
	}
	if s.writes.Load() != before {
		return fmt.Errorf("no-op plan wrote to the registry")
	}
	return nil
}
func (s *suite) runScenarios() error {
	if _, err := s.tf(2, "plan", "-detailed-exitcode", "-out=initial.tfplan"); err != nil {
		return err
	}
	if s.writes.Load() != 0 {
		return fmt.Errorf("initial plan wrote to the registry")
	}
	if _, err := s.tf(0, "apply", "-auto-approve", "initial.tfplan"); err != nil {
		return err
	}
	first, err := s.state()
	if err != nil {
		return err
	}
	if err := s.assertNoop(); err != nil {
		return err
	}
	fmt.Println("PASS create, content-derived identity, literal dollar-sign username and no-op plan")
	if s.flux != "" {
		dir := filepath.Join(s.root, "flux-pull")
		if err := os.MkdirAll(dir, 0700); err != nil {
			return err
		}
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		cmd := exec.CommandContext(ctx, s.flux, "pull", "artifact", "oci://"+s.ref(first).Name(), "--insecure-registry", "--output", dir)
		cmd.Env = append(cleanEnvironment(os.Environ()), "DOCKER_CONFIG="+filepath.Join(s.root, "empty-docker"), "KUBECONFIG="+filepath.Join(s.root, "missing-kubeconfig"))
		out, err := cmd.CombinedOutput()
		cancel()
		if err != nil {
			return fmt.Errorf("Flux could not consume the artifact: %w\n%s", err, out)
		}
		for path, expected := range s.artifact()["files"].(map[string]string) {
			actual, err := os.ReadFile(filepath.Join(dir, path))
			if err != nil || string(actual) != expected {
				return fmt.Errorf("Flux extraction mismatch for %s", path)
			}
		}
		fmt.Println("PASS real Flux artifact pull with no kubeconfig or Docker credentials")
	}

	files := s.artifact()["files"].(map[string]string)
	files["app.yaml"] = strings.Replace(files["app.yaml"], "one", "two", 1)
	if err := s.save(); err != nil {
		return err
	}
	output, err := s.tf(2, "plan", "-detailed-exitcode", "-out=update.tfplan")
	if err != nil {
		return err
	}
	if !strings.Contains(output, "version: one") || !strings.Contains(output, "version: two") {
		return fmt.Errorf("plan omitted changed file content")
	}
	if strings.Contains(output, "resources:\\n  - app.yaml") {
		return fmt.Errorf("plan expanded unchanged file content")
	}
	if _, err := s.tf(0, "apply", "-auto-approve", "update.tfplan"); err != nil {
		return err
	}
	second, err := s.state()
	if err != nil {
		return err
	}
	if first["tag"] == second["tag"] {
		return fmt.Errorf("file change did not change tag")
	}
	if _, err := remote.Get(s.ref(first)); err != nil {
		return fmt.Errorf("update removed historical artifact: %w", err)
	}
	annotations := s.artifact()["annotations"].(map[string]string)
	annotations["org.opencontainers.image.title"] = "Updated fixture"
	if err := s.save(); err != nil {
		return err
	}
	if _, err := s.tf(0, "apply", "-auto-approve"); err != nil {
		return err
	}
	current, err := s.state()
	if err != nil {
		return err
	}
	if current["tag"] == second["tag"] {
		return fmt.Errorf("annotation change did not change tag")
	}
	if err := s.assertNoop(); err != nil {
		return err
	}
	fmt.Println("PASS changed-file plan diff, metadata identity and retained history")

	if _, err := s.tf(0, "state", "rm", "ocibundle_artifact.example"); err != nil {
		return err
	}
	before := s.writes.Load()
	if _, err := s.tf(0, "import", "ocibundle_artifact.example", current["id"].(string)); err != nil {
		return err
	}
	if s.writes.Load() != before {
		return fmt.Errorf("import wrote to registry")
	}
	imported, err := s.state()
	if err != nil {
		return err
	}
	if imported["digest"] != current["digest"] {
		return fmt.Errorf("import changed digest")
	}
	if err := s.assertNoop(); err != nil {
		return err
	}
	fmt.Println("PASS bounded import and identical subsequent plan")

	if err := remote.Delete(s.ref(current).Context().Digest(current["digest"].(string))); err != nil {
		return err
	}
	if _, err := s.tf(2, "plan", "-detailed-exitcode", "-out=recover.tfplan"); err != nil {
		return err
	}
	if _, err := s.tf(0, "apply", "-auto-approve", "recover.tfplan"); err != nil {
		return err
	}
	recovered, err := s.state()
	if err != nil {
		return err
	}
	if recovered["digest"] != current["digest"] {
		return fmt.Errorf("recovery changed artifact digest")
	}
	fmt.Println("PASS remote deletion detected during plan and recovered on apply")

	original, err := remote.Image(s.ref(current))
	if err != nil {
		return err
	}
	if err := remote.Write(s.ref(current), empty.Image); err != nil {
		return err
	}
	before = s.writes.Load()
	if _, err := s.tf(1, "plan"); err != nil {
		return err
	}
	if s.writes.Load() != before {
		return fmt.Errorf("collision check overwrote a remote manifest")
	}
	if err := remote.Write(s.ref(current), original); err != nil {
		return err
	}
	previousEnv := s.env
	s.env = append(cleanCredential(s.env), "OCIBUNDLE_PASSWORD=wrong-synthetic-password")
	if _, err := s.tf(1, "plan"); err != nil {
		return err
	}
	s.env = previousEnv
	s.fault.Store(404)
	if _, err := s.tf(1, "plan"); err != nil {
		return err
	}
	s.fault.Store(0)
	if err := s.assertNoop(); err != nil {
		return err
	}
	fmt.Println("PASS collision, authentication failure and generic proxy 404 fail closed")
	provider := s.config["provider"].(map[string]any)["ocibundle"].(map[string]any)
	provider["ca_certificate"] = ""
	if err := s.save(); err != nil {
		return err
	}
	if _, err := s.tf(1, "plan"); err != nil {
		return err
	}
	provider["ca_certificate"] = s.ca
	if err := s.save(); err != nil {
		return err
	}
	fmt.Println("PASS untrusted TLS certificate rejected")

	before = s.writes.Load()
	if _, err := s.tf(0, "destroy", "-auto-approve"); err != nil {
		return err
	}
	if _, err := remote.Get(s.ref(current)); err != nil {
		return fmt.Errorf("default destroy removed artifact: %w", err)
	}
	if _, err := s.tf(0, "apply", "-auto-approve"); err != nil {
		return err
	}
	if s.writes.Load() != before {
		return fmt.Errorf("identical artifact adoption wrote to registry")
	}
	s.artifact()["retain_on_delete"] = false
	if err := s.save(); err != nil {
		return err
	}
	if _, err := s.tf(0, "apply", "-auto-approve"); err != nil {
		return err
	}
	if s.writes.Load() != before {
		return fmt.Errorf("retention-only update pushed an artifact")
	}
	if _, err := s.tf(0, "destroy", "-auto-approve"); err != nil {
		return err
	}
	if _, err := remote.Get(s.ref(current)); err == nil {
		return fmt.Errorf("explicit destroy left current artifact")
	}
	if _, err := remote.Get(s.ref(first)); err != nil {
		return fmt.Errorf("destroy removed historical artifact: %w", err)
	}
	fmt.Println("PASS default retention, existing-artifact adoption and explicit digest deletion")

	s.config["resource"].(map[string]any)["terraform_data"] = map[string]any{"computed": map[string]any{"input": "resolved content"}}
	s.artifact()["files"] = map[string]string{"computed.txt": "${terraform_data.computed.output}", "large.txt": strings.Repeat("large inline content\n", 20000)}
	if err := s.save(); err != nil {
		return err
	}
	if _, err := s.tf(2, "plan", "-detailed-exitcode", "-out=computed.tfplan"); err != nil {
		return err
	}
	if _, err := s.tf(0, "apply", "-auto-approve", "computed.tfplan"); err != nil {
		return err
	}
	if err := s.assertNoop(); err != nil {
		return err
	}
	fmt.Println("PASS unknown-at-plan input and content larger than typical shell environment limits")

	s.artifact()["files"] = map[string]string{"../escape.yaml": "bad"}
	if err := s.save(); err != nil {
		return err
	}
	if _, err := s.tf(1, "plan"); err != nil {
		return err
	}
	s.artifact()["files"] = map[string]string{"folder": "bad", "folder/file": "bad"}
	if err := s.save(); err != nil {
		return err
	}
	if _, err := s.tf(1, "plan"); err != nil {
		return err
	}
	fmt.Println("PASS traversal and overlapping file/directory paths rejected")
	s.artifact()["files"] = map[string]string{"safe.yaml": "safe"}
	s.artifact()["repository"] = "team/../other"
	if err := s.save(); err != nil {
		return err
	}
	if _, err := s.tf(1, "plan"); err != nil {
		return err
	}
	fmt.Println("PASS repository path traversal rejected")

	return nil
}
func cleanCredential(env []string) []string {
	result := []string{}
	for _, v := range env {
		if !strings.HasPrefix(v, "OCIBUNDLE_PASSWORD=") {
			result = append(result, v)
		}
	}
	return result
}
func command(name string, args ...string) (string, error) {
	out, err := exec.Command(name, args...).CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("%s %v: %w\n%s", name, args, err, out)
	}
	return string(out), nil
}
