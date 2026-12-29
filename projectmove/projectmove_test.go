package projectmove

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/fulldump/tailon/holaidentity"
)

func call(s Service, id *holaidentity.Identity, action, project string, body io.Reader) *httptest.ResponseRecorder {
	r := httptest.NewRequest("POST", Prefix+action+"?project="+project, body)
	r.Header.Set("Content-Type", ContentType)
	if id != nil {
		r = r.WithContext(holaidentity.WithIdentity(r.Context(), id))
	}
	w := httptest.NewRecorder()
	func() {
		defer func() {
			if v := recover(); v != nil && v != http.ErrAbortHandler {
				panic(v)
			}
		}()
		Handler(s)(w, r)
	}()
	return w
}

func glue(project string) *holaidentity.Identity {
	return &holaidentity.Identity{Kind: holaidentity.KindService, Subject: "service:glue", Roles: []string{Role}, ProjectId: project}
}

func service(from, to map[string]string) Service {
	return Service{Name: "x",
		Export: func(_ context.Context, _ string, w *Writer) error {
			for _, k := range []string{"a", "b", "empty"} {
				if v, ok := from[k]; ok {
					w.Count("file", 1)
					if err := w.Stream(k, int64(len(v)), strings.NewReader(v)); err != nil {
						return err
					}
				}
			}
			return nil
		},
		Import: func(_ context.Context, _ string, r *Reader) error {
			if len(to) > 0 {
				return ErrNotEmpty
			}
			for {
				name, _, err := r.Next()
				if err == io.EOF {
					return nil
				} else if err != nil {
					return err
				}
				b, err := io.ReadAll(r)
				if err != nil {
					return err
				}
				to[name] = string(b)
			}
		},
		Discard: func(context.Context, string) (map[string]int64, bool, error) { return map[string]int64{}, true, nil },
	}
}

func TestCopy(t *testing.T) {
	from := map[string]string{"a": strings.Repeat("hello", 5000), "b": "2", "empty": ""}
	out := call(service(from, nil), glue("p1"), "export", "p1", nil).Body.Bytes()
	to := map[string]string{}
	if w := call(service(nil, to), glue("p1"), "import", "p1", bytes.NewReader(out)); w.Code != 200 || len(to) != 3 || to["a"] != from["a"] {
		t.Fatal(w.Code, w.Body, len(to))
	}
	if w := call(service(nil, to), glue("p1"), "import", "p1", bytes.NewReader(out)); w.Code != 409 {
		t.Error("not empty:", w.Code)
	}
	a, err := Check(context.Background(), bytes.NewReader(out), "x", "p1")
	if err != nil || a.Counts["file"] != 3 {
		t.Fatal(a, err)
	}
	b, _ := Check(context.Background(), call(service(to, nil), glue("p1"), "export", "p1", nil).Body, "x", "p1")
	if a.Digest != b.Digest {
		t.Error("the same data has two digests")
	}

	// cut anywhere, or with one byte changed
	for n := 0; n < len(out)-1024; n += 977 {
		if w := call(service(nil, map[string]string{}), glue("p1"), "import", "p1", bytes.NewReader(out[:n])); w.Code != 500 {
			t.Fatalf("cut at %d: %d", n, w.Code)
		}
	}
	bad := bytes.Replace(out, []byte("hellohello"), []byte("hellohullo"), 1)
	if w := call(service(nil, map[string]string{}), glue("p1"), "import", "p1", bytes.NewReader(bad)); w.Code != 500 {
		t.Error("altered:", w.Code)
	}
	if _, err := Check(context.Background(), bytes.NewReader(out), "x", "p2"); err == nil {
		t.Error("of another project")
	}
	if _, err := Check(context.Background(), bytes.NewReader(out), "y", "p1"); err == nil {
		t.Error("of another service")
	}
}

func TestExportFails(t *testing.T) {
	s := service(nil, nil)
	s.Export = func(_ context.Context, _ string, w *Writer) error {
		w.Record("a", 1)
		return errors.New("disk")
	}
	if _, err := Check(context.Background(), call(s, glue("p1"), "export", "p1", nil).Body, "x", "p1"); err == nil {
		t.Error("a failed export looks whole")
	}
	s.Export = func(_ context.Context, _ string, w *Writer) error {
		return w.Stream("a", 9, strings.NewReader("short"))
	}
	if _, err := Check(context.Background(), call(s, glue("p1"), "export", "p1", nil).Body, "x", "p1"); err == nil {
		t.Error("a short entry looks whole")
	}
}

func TestAuthorization(t *testing.T) {
	s := service(map[string]string{"a": "1"}, map[string]string{})
	legacy, user, purge := glue("p1"), glue("p1"), glue("p1")
	legacy.Legacy, user.Kind, purge.Roles = true, holaidentity.KindUser, []string{"project-purge", "owner"}
	for name, c := range map[string]struct {
		id      *holaidentity.Identity
		project string
		want    int
	}{
		"anonymous": {nil, "p1", 401}, "legacy": {legacy, "p1", 403}, "user": {user, "p1", 403}, "other role": {purge, "p1", 403},
		"other project": {glue("p2"), "p1", 403}, "none": {glue(""), "", 400}, "path": {glue("../x"), "../x", 400},
		"system": {glue("platform-x"), "platform-x", 403}, "ok": {glue("p1"), "p1", 200},
	} {
		for _, action := range []string{"export", "discard"} {
			if w := call(s, c.id, action, c.project, nil); w.Code != c.want {
				t.Errorf("%s %s: %d, want %d", name, action, w.Code, c.want)
			}
		}
	}
	if w := call(s, glue("p1"), "other", "p1", nil); w.Code != 404 {
		t.Error(w.Code)
	}
}
