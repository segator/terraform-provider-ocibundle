// Package registry implements explicit, bounded OCI registry access.
package registry

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/google/go-containerregistry/pkg/authn"
	"github.com/google/go-containerregistry/pkg/name"
	v1 "github.com/google/go-containerregistry/pkg/v1"
	"github.com/google/go-containerregistry/pkg/v1/remote"
	"github.com/google/go-containerregistry/pkg/v1/remote/transport"
)

var repositoryPath = regexp.MustCompile(`^[a-z0-9]+(?:(?:[._]|__|-+)[a-z0-9]+)*(?:/[a-z0-9]+(?:(?:[._]|__|-+)[a-z0-9]+)*)*$`)

type Client struct {
	Registry  string
	Timeout   time.Duration
	auth      authn.Authenticator
	transport http.RoundTripper
	plainHTTP bool
}

func New(host, username, password, ca string, plainHTTP bool, timeout time.Duration) (*Client, error) {
	parsed, err := url.Parse("https://" + host)
	if err != nil || host == "" || parsed.Host != host || parsed.User != nil || parsed.Path != "" || parsed.RawQuery != "" || parsed.Fragment != "" || strings.ContainsAny(host, " \t\r\n") {
		return nil, errors.New("registry must be a hostname with optional port, without scheme, path or credentials")
	}
	if timeout <= 0 {
		return nil, errors.New("timeout must be a positive Go duration")
	}
	if (username == "") != (password == "") {
		return nil, errors.New("provide both username and password, or neither for anonymous access")
	}
	if strings.ContainsAny(username, ":\r\n") {
		return nil, errors.New("username cannot contain a colon or line break")
	}
	opts := []name.Option{name.StrictValidation}
	if plainHTTP {
		opts = append(opts, name.Insecure)
	}
	reg, err := name.NewRegistry(host, opts...)
	if err != nil {
		return nil, errors.New("invalid registry hostname")
	}
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.TLSClientConfig = &tls.Config{MinVersion: tls.VersionTLS12}
	if ca != "" {
		pool, err := x509.SystemCertPool()
		if err != nil {
			return nil, errors.New("cannot load system certificate authorities")
		}
		if !pool.AppendCertsFromPEM([]byte(ca)) {
			return nil, errors.New("ca_certificate must contain a PEM certificate")
		}
		tr.TLSClientConfig.RootCAs = pool
	}
	auth := authn.Anonymous
	if username != "" {
		auth = &authn.Basic{Username: username, Password: password}
	}
	return &Client{Registry: reg.RegistryStr(), Timeout: timeout, auth: auth, transport: schemeTransport{base: tr, plainHTTP: plainHTTP}, plainHTTP: plainHTTP}, nil
}

func (c *Client) options(ctx context.Context) []remote.Option {
	return []remote.Option{remote.WithContext(ctx), remote.WithAuth(c.auth), remote.WithTransport(c.transport), remote.WithUserAgent("terraform-provider-ocibundle")}
}

func (c *Client) Reference(repository, tag string) (name.Tag, error) {
	if len(repository) > 255 || !repositoryPath.MatchString(repository) {
		return name.Tag{}, errors.New("repository must be a relative OCI repository path without registry, tag or digest")
	}
	opts := []name.Option{name.StrictValidation}
	if c.plainHTTP {
		opts = append(opts, name.Insecure)
	}
	ref, err := name.NewTag(c.Registry+"/"+repository+":"+tag, opts...)
	if err != nil || ref.Context().RepositoryStr() != repository {
		return name.Tag{}, errors.New("invalid OCI repository or tag")
	}
	return ref, nil
}

func (c *Client) ParseID(id string) (name.Tag, error) {
	id = strings.TrimPrefix(id, "oci://")
	if !strings.HasPrefix(id, c.Registry+"/") {
		return name.Tag{}, errors.New("artifact ID must belong to the configured registry")
	}
	rest := strings.TrimPrefix(id, c.Registry+"/")
	idx := strings.LastIndex(rest, ":")
	if idx < 0 {
		return name.Tag{}, errors.New("artifact ID must include a content tag")
	}
	return c.Reference(rest[:idx], rest[idx+1:])
}

func IsMissing(err error, ref name.Reference) bool {
	var response *transport.Error
	if !errors.As(err, &response) || response.StatusCode != http.StatusNotFound || len(response.Errors) == 0 {
		return false
	}
	for _, d := range response.Errors {
		switch string(d.Code) {
		case "MANIFEST_UNKNOWN", "NAME_UNKNOWN":
		case "NOT_FOUND":
			// Harbor reports a missing repository or artifact before the first push.
			// Match the exact requested name so an unrelated 404 remains an error.
			exact := strings.TrimPrefix(ref.Name(), ref.Context().RegistryStr()+"/")
			repository := ref.Context().RepositoryStr()
			if d.Message != "artifact "+exact+" not found" && d.Message != "repository "+repository+" not found" {
				return false
			}
		default:
			return false
		}
	}
	return true
}

// Error deliberately excludes HTTP bodies, URLs, credentials and rendered content.
func Error(err error) error {
	if errors.Is(err, context.DeadlineExceeded) {
		return errors.New("registry operation timed out")
	}
	if errors.Is(err, context.Canceled) {
		return errors.New("registry operation canceled")
	}
	var response *transport.Error
	if errors.As(err, &response) {
		return fmt.Errorf("registry request failed with HTTP %d; verify permissions and repository availability", response.StatusCode)
	}
	return errors.New("registry request failed; verify connectivity, TLS trust and credentials")
}

func (c *Client) Inspect(ctx context.Context, ref name.Tag) (*remote.Descriptor, error) {
	desc, err := remote.Get(ref, c.options(ctx)...)
	if err != nil {
		if IsMissing(err, ref) {
			return nil, nil
		}
		return nil, Error(err)
	}
	return desc, nil
}

func (c *Client) Publish(ctx context.Context, ref name.Tag, img v1.Image) (string, error) {
	expected, err := img.Digest()
	if err != nil {
		return "", errors.New("cannot compute artifact digest")
	}
	existing, err := c.Inspect(ctx, ref)
	if err != nil {
		return "", err
	}
	if existing != nil {
		if existing.Digest != expected {
			return "", errors.New("content tag already points to a different manifest; refusing to overwrite it")
		}
		return expected.String(), nil
	}
	if err := remote.Write(ref, img, c.options(ctx)...); err != nil {
		return "", Error(err)
	}
	published, err := c.Inspect(ctx, ref)
	if err != nil {
		return "", err
	}
	if published == nil || published.Digest != expected {
		return "", errors.New("registry did not return the expected published manifest")
	}
	return expected.String(), nil
}

func (c *Client) Delete(ctx context.Context, ref name.Tag, digest string) error {
	existing, err := c.Inspect(ctx, ref)
	if err != nil {
		return err
	}
	if existing == nil {
		return nil
	}
	if existing.Digest.String() != digest {
		return errors.New("content tag changed; refusing to delete a different artifact")
	}
	target := ref.Context().Digest(digest)
	if err := remote.Delete(target, c.options(ctx)...); err != nil {
		if IsMissing(err, target) {
			return nil
		}
		return Error(err)
	}
	remaining, err := c.Inspect(ctx, ref)
	if err != nil {
		return err
	}
	if remaining != nil {
		return errors.New("registry still exposes the artifact after deletion")
	}
	return nil
}

// The upstream name parser defaults loopback registries to HTTP. Explicitly
// enforce our HTTPS default, including registry authentication requests.
type schemeTransport struct {
	base      http.RoundTripper
	plainHTTP bool
}

func (t schemeTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if !t.plainHTTP && req.URL.Scheme == "http" {
		req = req.Clone(req.Context())
		u := *req.URL
		u.Scheme = "https"
		req.URL = &u
	}
	return t.base.RoundTrip(req)
}
