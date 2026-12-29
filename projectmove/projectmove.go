// Package projectmove is the services' side of moving a project to another
// server (glue2 docs/project-move.md): the format of the copy, who may ask
// for it and how it is checked. glue2 has the original; every service has the
// same copy, like holaidentity (only the import path changes).
//
// A copy is a tar whose last entry is a manifest. Its digest covers the name
// and contents of every entry, so a copy that was cut or altered is refused,
// and two servers with the same data give the same digest.
package projectmove

import (
	"archive/tar"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"io"
	"log"
	"net/http"
	"regexp"
	"strings"

	"github.com/fulldump/tailon/holaidentity"
)

const (
	Prefix = "/v1/admin/projects/move/"
	// Role is only signed by Glue, for these calls.
	Role = "project-move"
	// Version of the format.
	Version = 1

	ContentType  = "application/x-tar"
	manifestName = "hola-manifest.json"
	maxManifest  = 1 << 20
	// MaxRecord bounds what Record and Next(...).JSON keep in memory.
	MaxRecord = 64 << 20
)

// ErrNotEmpty: the service already has something of the project.
var ErrNotEmpty = errors.New("the service already has data of the project")

// Manifest ends a copy.
type Manifest struct {
	Version int              `json:"version"`
	Service string           `json:"service"`
	Project string           `json:"project"`
	Entries int64            `json:"entries"`
	Bytes   int64            `json:"bytes"`
	Counts  map[string]int64 `json:"counts"`
	Digest  string           `json:"digest"`
}

type digest struct{ h hash.Hash }

func newDigest() digest { return digest{sha256.New()} }

func (d digest) add(name string, size int64, sum []byte) {
	n := [16]byte{}
	binary.BigEndian.PutUint64(n[:8], uint64(len(name)))
	binary.BigEndian.PutUint64(n[8:], uint64(size))
	d.h.Write(n[:])
	io.WriteString(d.h, name)
	d.h.Write(sum)
}

// Writer writes a copy. Entries must always be in the same order, with
// nothing that changes by itself (when it was copied, ids of containers...).
type Writer struct {
	ctx context.Context
	tw  *tar.Writer
	m   Manifest
	d   digest
}

func newWriter(ctx context.Context, w io.Writer, service, project string) *Writer {
	return &Writer{ctx: ctx, tw: tar.NewWriter(w), d: newDigest(),
		m: Manifest{Version: Version, Service: service, Project: project, Counts: map[string]int64{}}}
}

// Count adds to what the manifest says the copy has (e.g. "file").
func (w *Writer) Count(kind string, n int64) { w.m.Counts[kind] += n }

// Record adds v as JSON.
func (w *Writer) Record(name string, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return w.Stream(name, int64(len(b)), bytes.NewReader(b))
}

// Stream adds exactly size bytes of r.
func (w *Writer) Stream(name string, size int64, r io.Reader) error {
	if err := w.ctx.Err(); err != nil {
		return err
	}
	if name == "" || name == manifestName || size < 0 {
		return fmt.Errorf("invalid entry %q", name)
	}
	if err := w.tw.WriteHeader(&tar.Header{Name: name, Size: size, Mode: 0o600, Typeflag: tar.TypeReg, Format: tar.FormatPAX}); err != nil {
		return err
	}
	sum := sha256.New()
	n, err := io.Copy(io.MultiWriter(w.tw, sum), io.LimitReader(r, size))
	if err != nil {
		return err
	}
	if n != size {
		return fmt.Errorf("entry %q: %d bytes, expected %d: it changed while it was copied", name, n, size)
	}
	w.d.add(name, size, sum.Sum(nil))
	w.m.Entries++
	w.m.Bytes += size
	return nil
}

func (w *Writer) finish() error {
	w.m.Digest = hex.EncodeToString(w.d.h.Sum(nil))
	b, err := json.Marshal(w.m)
	if err != nil {
		return err
	}
	if err := w.tw.WriteHeader(&tar.Header{Name: manifestName, Size: int64(len(b)), Mode: 0o600, Typeflag: tar.TypeReg}); err != nil {
		return err
	}
	if _, err := w.tw.Write(b); err != nil {
		return err
	}
	return w.tw.Close()
}

// Reader reads a copy.
type Reader struct {
	ctx      context.Context
	tr       *tar.Reader
	service  string
	project  string
	d        digest
	sum      hash.Hash
	name     string
	size     int64
	left     int64
	entries  int64
	bytes    int64
	manifest *Manifest
	err      error
}

func newReader(ctx context.Context, r io.Reader, service, project string) *Reader {
	return &Reader{ctx: ctx, tr: tar.NewReader(r), service: service, project: project, d: newDigest()}
}

// Next goes to the next entry (what was not read of the last one is skipped)
// and returns io.EOF after the last, once the whole copy was checked: make
// nothing visible before. Names come from the network: never use one as a
// path without checking it.
func (r *Reader) Next() (name string, size int64, err error) {
	if r.err != nil {
		return "", 0, r.err
	}
	name, size, err = r.next()
	r.err = err
	return name, size, err
}

func (r *Reader) next() (string, int64, error) {
	if err := r.ctx.Err(); err != nil {
		return "", 0, err
	}
	if r.sum != nil {
		if _, err := io.Copy(io.Discard, r); err != nil {
			return "", 0, err
		}
		r.d.add(r.name, r.size, r.sum.Sum(nil))
		r.entries++
		r.bytes += r.size
		r.sum = nil
	}
	h, err := r.tr.Next()
	if err == io.EOF {
		return "", 0, errors.New("the copy is cut: it has no manifest")
	}
	if err != nil {
		return "", 0, err
	}
	if h.Typeflag != tar.TypeReg {
		return "", 0, fmt.Errorf("entry %q is not a plain one", h.Name)
	}
	if h.Name != manifestName {
		r.name, r.size, r.left, r.sum = h.Name, h.Size, h.Size, sha256.New()
		return h.Name, h.Size, nil
	}
	m := &Manifest{}
	if err := json.NewDecoder(io.LimitReader(r.tr, maxManifest)).Decode(m); err != nil {
		return "", 0, fmt.Errorf("manifest: %w", err)
	}
	switch {
	case m.Version != Version:
		return "", 0, fmt.Errorf("version %d of the copy is not known", m.Version)
	case m.Service != r.service || m.Project != r.project:
		return "", 0, errors.New("the copy is of another service or project")
	case m.Entries != r.entries || m.Bytes != r.bytes || m.Digest != hex.EncodeToString(r.d.h.Sum(nil)):
		return "", 0, errors.New("the copy is damaged: its digest does not match")
	}
	if _, err := r.tr.Next(); err != io.EOF {
		return "", 0, errors.New("the copy has something after its manifest")
	}
	r.manifest = m
	return "", 0, io.EOF
}

// Read reads the current entry.
func (r *Reader) Read(p []byte) (int, error) {
	if r.sum == nil {
		return 0, io.EOF
	}
	n, err := r.tr.Read(p)
	r.sum.Write(p[:n])
	r.left -= int64(n)
	if err == io.EOF && r.left != 0 {
		err = io.ErrUnexpectedEOF
	}
	return n, err
}

// JSON decodes the current entry into v.
func (r *Reader) JSON(v any) error {
	if r.size > MaxRecord {
		return fmt.Errorf("entry %q is too big", r.name)
	}
	b, err := io.ReadAll(r)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(b, v); err != nil {
		return fmt.Errorf("entry %q: %w", r.name, err)
	}
	return nil
}

// Service is what a service does with the data of one project.
type Service struct {
	Name string // as in GET /v1/admin/resources
	// Export writes all the service has of project; nothing if it has none.
	Export func(ctx context.Context, project string, w *Writer) error
	// Import stores a copy, durably, with the same ids. ErrNotEmpty if there
	// is something of the project already. It must read until io.EOF, and if
	// it fails leave nothing that Discard does not delete.
	Import func(ctx context.Context, project string, r *Reader) error
	// Discard deletes everything of project here: it is the copy that does
	// not count (a failed import, or the old one). done: nothing is left.
	Discard func(ctx context.Context, project string) (deleted map[string]int64, done bool, err error)
}

var validProject = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$`)

// Handler serves POST Prefix+{export,import,discard}?project=<id>. Mount it
// only behind a verifier that enforces audiences, next to the purge.
func Handler(s Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		fail := func(status int, code, message string) {
			holaidentity.WriteError(w, holaidentity.Error{Status: status, Code: code, Message: message})
		}
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", "POST")
			fail(http.StatusMethodNotAllowed, "method_not_allowed", "method "+r.Method+" is not allowed on this endpoint")
			return
		}
		id, ok := holaidentity.FromContext(r.Context())
		if !ok {
			holaidentity.WriteError(w, holaidentity.ErrUnauthenticated)
			return
		}
		if id.Legacy || id.Kind != holaidentity.KindService || id.Subject != "service:glue" || !id.HasRole(Role) {
			fail(http.StatusForbidden, "forbidden", "this endpoint is reserved to Glue")
			return
		}
		project := r.URL.Query().Get("project")
		if !validProject.MatchString(project) {
			fail(http.StatusBadRequest, "invalid_project", "?project=<project id> is required")
			return
		}
		if strings.HasPrefix(strings.ToLower(project), "platform-") {
			fail(http.StatusForbidden, "system_project", "platform projects can not be moved")
			return
		}
		if id.ProjectId != project {
			fail(http.StatusForbidden, "forbidden", "the token was signed for another project")
			return
		}
		answer := func(v any) {
			w.Header().Set("Content-Type", "application/json")
			json.NewEncoder(w).Encode(v)
		}
		action := r.URL.Path[strings.LastIndexByte(r.URL.Path, '/')+1:]
		switch action {
		case "export":
			w.Header().Set("Content-Type", ContentType)
			cw := newWriter(r.Context(), w, s.Name, project)
			err := s.Export(r.Context(), project, cw)
			if err == nil {
				err = cw.finish()
			}
			if err != nil {
				log.Printf("project move: export project=%s FAILED: %v", project, err)
				panic(http.ErrAbortHandler) // the headers are gone: cut the connection
			}
			log.Printf("project move: export project=%s counts=%v bytes=%d", project, cw.m.Counts, cw.m.Bytes)
		case "import":
			if r.Header.Get("Content-Type") != ContentType {
				fail(http.StatusUnsupportedMediaType, "tar_required", "the body must be "+ContentType)
				return
			}
			cr := newReader(r.Context(), r.Body, s.Name, project)
			err := s.Import(r.Context(), project, cr)
			if err == nil && cr.manifest == nil {
				err = errors.New("the copy was not read to its end")
			}
			if errors.Is(err, ErrNotEmpty) {
				fail(http.StatusConflict, "not_empty", ErrNotEmpty.Error())
				return
			}
			if err != nil {
				log.Printf("project move: import project=%s FAILED: %v", project, err)
				fail(http.StatusInternalServerError, "import_failed", "the copy could not be stored: discard it and repeat")
				return
			}
			log.Printf("project move: import project=%s counts=%v bytes=%d", project, cr.manifest.Counts, cr.manifest.Bytes)
			answer(cr.manifest)
		case "discard":
			deleted, done, err := s.Discard(r.Context(), project)
			log.Printf("project move: discard project=%s done=%v deleted=%v error=%v", project, done, deleted, err)
			if err != nil {
				fail(http.StatusInternalServerError, "discard_failed", "the data could not be deleted completely, repeat the call")
				return
			}
			answer(map[string]any{"service": s.Name, "project": project, "done": done, "deleted": deleted})
		default:
			fail(http.StatusNotFound, "not_found", "export, import or discard")
		}
	}
}

// Check reads a whole copy, keeping nothing, and returns its manifest.
func Check(ctx context.Context, r io.Reader, service, project string) (*Manifest, error) {
	cr := newReader(ctx, r, service, project)
	for {
		if _, _, err := cr.Next(); err == io.EOF {
			return cr.manifest, nil
		} else if err != nil {
			return nil, err
		}
	}
}
