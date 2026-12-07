// Package bundle builds and reads the versioned ocibundle artifact format.
package bundle

import (
	"archive/tar"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	v1 "github.com/google/go-containerregistry/pkg/v1"
	"github.com/google/go-containerregistry/pkg/v1/empty"
	"github.com/google/go-containerregistry/pkg/v1/mutate"
	"github.com/google/go-containerregistry/pkg/v1/tarball"
	"github.com/google/go-containerregistry/pkg/v1/types"
)

const (
	MaxContentBytes                    = 32 << 20
	MaxFiles                           = 10000
	MaxAnnotationBytes                 = 64 << 10
	FormatAnnotation                   = "io.ocibundle.format"
	Format                             = "v1"
	RevisionAnnotation                 = "org.opencontainers.image.revision"
	CreatedAnnotation                  = "org.opencontainers.image.created"
	ContentMediaType   types.MediaType = "application/vnd.cncf.flux.content.v1.tar+gzip"
	ConfigMediaType    types.MediaType = "application/vnd.cncf.flux.config.v1+json"
)

type Input struct {
	Files       map[string]string `json:"files"`
	Annotations map[string]string `json:"annotations"`
}

type Bundle struct {
	Input
	Hash  string
	Tag   string
	Image v1.Image
}

func ValidPath(p string) bool {
	if p == "" || p == "." || len(p) > 4096 || !utf8.ValidString(p) || path.IsAbs(p) || path.Clean(p) != p || strings.ContainsAny(p, "\\\x00\r\n:") {
		return false
	}
	for _, r := range p {
		if unicode.IsControl(r) {
			return false
		}
	}
	for _, component := range strings.Split(p, "/") {
		if component == ".." {
			return false
		}
	}
	return true
}

func Validate(input Input) error {
	if len(input.Files) == 0 || len(input.Files) > MaxFiles {
		return fmt.Errorf("provide between 1 and %d text files", MaxFiles)
	}
	total := 0
	for p, content := range input.Files {
		if !ValidPath(p) {
			return errors.New("file paths must be canonical relative POSIX paths without traversal, backslashes, colons or control characters")
		}
		if !utf8.ValidString(content) {
			return errors.New("file content must be valid UTF-8")
		}
		for parent := path.Dir(p); parent != "."; parent = path.Dir(parent) {
			if _, exists := input.Files[parent]; exists {
				return errors.New("a file path cannot also be a parent directory")
			}
		}
		total += len(content)
		if total > MaxContentBytes {
			return errors.New("inline file content exceeds the 32 MiB limit")
		}
	}
	total = 0
	for key, value := range input.Annotations {
		if key == "" || !utf8.ValidString(key) || !utf8.ValidString(value) || strings.ContainsAny(key, "\x00\r\n") {
			return errors.New("annotations require nonempty valid UTF-8 keys and UTF-8 values")
		}
		if strings.HasPrefix(key, "io.ocibundle.") || key == RevisionAnnotation || key == CreatedAnnotation {
			return errors.New("format, revision and creation annotations are reserved")
		}
		total += len(key) + len(value)
		if total > MaxAnnotationBytes {
			return errors.New("annotations exceed the 64 KiB limit")
		}
	}
	return nil
}

// Identity uses sorted JSON object keys and includes metadata in the immutable tag.
func Identity(input Input) (string, error) {
	if err := Validate(input); err != nil {
		return "", err
	}
	if input.Annotations == nil {
		input.Annotations = map[string]string{}
	}
	raw, err := json.Marshal(input)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:]), nil
}

func Build(input Input) (*Bundle, error) {
	hash, err := Identity(input)
	if err != nil {
		return nil, err
	}
	var archive bytes.Buffer
	tw := tar.NewWriter(&archive)
	paths := make([]string, 0, len(input.Files))
	for p := range input.Files {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	for _, p := range paths {
		content := input.Files[p]
		header := &tar.Header{Name: p, Mode: 0644, Size: int64(len(content)), Typeflag: tar.TypeReg, ModTime: time.Unix(0, 0).UTC(), Format: tar.FormatPAX}
		if err := tw.WriteHeader(header); err != nil {
			return nil, errors.New("cannot encode bundle file header")
		}
		if _, err := io.WriteString(tw, content); err != nil {
			return nil, err
		}
	}
	if err := tw.Close(); err != nil {
		return nil, err
	}
	layer, err := tarball.LayerFromReader(bytes.NewReader(archive.Bytes()), tarball.WithMediaType(ContentMediaType), tarball.WithCompressionLevel(6), tarball.WithCompressedCaching)
	if err != nil {
		return nil, err
	}
	img, err := mutate.AppendLayers(mutate.ConfigMediaType(mutate.MediaType(empty.Image, types.OCIManifestSchema1), ConfigMediaType), layer)
	if err != nil {
		return nil, err
	}
	annotations := make(map[string]string, len(input.Annotations)+3)
	for k, v := range input.Annotations {
		annotations[k] = v
	}
	annotations[FormatAnnotation] = Format
	annotations[RevisionAnnotation] = "sha256:" + hash
	annotations[CreatedAnnotation] = "1970-01-01T00:00:00Z"
	img = mutate.Annotations(img, annotations).(v1.Image)
	return &Bundle{Input: input, Hash: hash, Tag: "sha256-" + hash, Image: img}, nil
}

// ReadInput never extracts files to disk and bounds both archive and file data.
func ReadInput(img v1.Image) (Input, error) {
	manifest, err := img.Manifest()
	if err != nil {
		return Input{}, errors.New("cannot read artifact manifest")
	}
	if manifest.MediaType != types.OCIManifestSchema1 || manifest.Config.MediaType != ConfigMediaType || manifest.Annotations[FormatAnnotation] != Format || len(manifest.Layers) != 1 || manifest.Layers[0].MediaType != ContentMediaType {
		return Input{}, errors.New("import requires an ocibundle v1 artifact with one Flux content layer")
	}
	input := Input{Files: map[string]string{}, Annotations: map[string]string{}}
	for k, v := range manifest.Annotations {
		if k != FormatAnnotation && k != RevisionAnnotation && k != CreatedAnnotation {
			input.Annotations[k] = v
		}
	}
	layers, err := img.Layers()
	if err != nil {
		return Input{}, errors.New("cannot read artifact layer")
	}
	rc, err := layers[0].Uncompressed()
	if err != nil {
		return Input{}, errors.New("cannot decompress artifact layer")
	}
	defer rc.Close()
	const maxArchive = MaxContentBytes + MaxFiles*8192
	limited := &io.LimitedReader{R: rc, N: maxArchive + 1}
	tr := tar.NewReader(limited)
	total := int64(0)
	for {
		header, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return Input{}, errors.New("invalid or oversized tar archive")
		}
		if !ValidPath(header.Name) || (header.Typeflag != tar.TypeReg && header.Typeflag != tar.TypeRegA) {
			return Input{}, errors.New("artifact contains an unsafe path or nonregular file")
		}
		if _, exists := input.Files[header.Name]; exists {
			return Input{}, errors.New("artifact contains duplicate file paths")
		}
		total += header.Size
		if header.Size < 0 || total > MaxContentBytes || len(input.Files) >= MaxFiles {
			return Input{}, errors.New("artifact exceeds import limits")
		}
		content, err := io.ReadAll(io.LimitReader(tr, header.Size+1))
		if err != nil || int64(len(content)) != header.Size {
			return Input{}, errors.New("incomplete artifact file")
		}
		input.Files[header.Name] = string(content)
	}
	if limited.N <= 0 {
		return Input{}, errors.New("artifact exceeds archive limit")
	}
	if err := Validate(input); err != nil {
		return Input{}, err
	}
	hash, err := Identity(input)
	if err != nil {
		return Input{}, err
	}
	if manifest.Annotations[RevisionAnnotation] != "sha256:"+hash {
		return Input{}, errors.New("artifact revision does not match its content")
	}
	return input, nil
}
