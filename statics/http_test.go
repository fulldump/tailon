package statics

import (
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func get(t *testing.T, h http.Handler, path string, header map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest("GET", path, nil)
	for k, v := range header {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

// The embedded statics must never answer 304 to a copy from an older
// deploy (the inverted If-Modified-Since interceptor of other services, see
// _iastate/18-statics-cache.md). embed.FS has no dates, so http.FileServer
// sends no Last-Modified and always answers with the file.
func TestEmbeddedStaticsAreNotStale(t *testing.T) {
	h := ServeStatics("")
	future := time.Now().Add(24 * time.Hour).UTC().Format(http.TimeFormat)
	for _, p := range []string{"/", "/app.js", "/app.css", "/lib/vue.global.prod.js"} {
		rec := get(t, h, p, map[string]string{"If-Modified-Since": future})
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s with If-Modified-Since: expected 200, got %d", p, rec.Code)
		}
		if lm := rec.Header().Get("Last-Modified"); lm != "" {
			t.Fatalf("GET %s: unexpected Last-Modified %q", p, lm)
		}
	}
}

func TestEmbeddedUI(t *testing.T) {
	h := ServeStatics("")
	rec := get(t, h, "/", nil)
	if !strings.Contains(rec.Body.String(), `<hola-shell service="queues"`) {
		t.Fatalf("index does not use the hola-ui shell")
	}
	for p, ct := range map[string]string{"/app.js": "javascript", "/app.css": "text/css"} {
		if got := get(t, h, p, nil).Header().Get("Content-Type"); !strings.Contains(got, ct) {
			t.Fatalf("GET %s: Content-Type %q, expected %s", p, got, ct)
		}
	}
	// unknown paths fall back to the index
	if rec := get(t, h, "/queues/x", nil); !strings.Contains(rec.Body.String(), "<hola-shell") {
		t.Fatalf("expected the index as fallback, got %d", rec.Code)
	}
}

// No CDNs or external fonts: everything the page needs is served here, or
// is the hola-ui kit (console.<domain>/ui/v1/).
func TestEmbeddedUIHasNoExternalLoads(t *testing.T) {
	err := fs.WalkDir(www, "www", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || strings.HasPrefix(p, "www/lib/") || !strings.HasSuffix(p, ".html") && !strings.HasSuffix(p, ".js") && !strings.HasSuffix(p, ".css") {
			return err
		}
		b, err := www.ReadFile(p)
		if err != nil {
			return err
		}
		for _, bad := range []string{"unpkg.com", "googleapis.com", "gstatic.com", "cdn.", "jsdelivr"} {
			if strings.Contains(string(b), bad) {
				t.Errorf("%s loads %s", p, bad)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// Statics directory (-statics, dev mode): the file's own mtime, so an edited
// file is served again.
func TestDirectoryStaticsFollowFileChanges(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "app.js")
	if err := os.WriteFile(file, []byte("v1"), 0o644); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-time.Hour).Truncate(time.Second)
	if err := os.Chtimes(file, old, old); err != nil {
		t.Fatal(err)
	}
	h := ServeStatics(dir)

	rec := get(t, h, "/app.js", nil)
	lm := rec.Header().Get("Last-Modified")
	if rec.Code != http.StatusOK || lm == "" {
		t.Fatalf("expected 200 with Last-Modified, got %d %q", rec.Code, lm)
	}
	if rec := get(t, h, "/app.js", map[string]string{"If-Modified-Since": lm}); rec.Code != http.StatusNotModified {
		t.Fatalf("up to date copy: expected 304, got %d", rec.Code)
	}

	if err := os.WriteFile(file, []byte("v2"), 0o644); err != nil {
		t.Fatal(err)
	}
	rec = get(t, h, "/app.js", map[string]string{"If-Modified-Since": lm})
	if rec.Code != http.StatusOK || rec.Body.String() != "v2" {
		t.Fatalf("edited file: expected 200 v2, got %d %q", rec.Code, rec.Body.String())
	}
}
