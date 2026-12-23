// Code copied from github.com/fulldump/glue2/holaidentity@312f920 by holaidentity/sync.sh. DO NOT EDIT.

package holaidentity

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func newPair(t *testing.T) (*Signer, *Verifier) {
	t.Helper()
	priv, pub, err := GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	s, err := NewSigner(priv, "glue")
	if err != nil {
		t.Fatal(err)
	}
	if s.PublicKey() != pub {
		t.Fatalf("public key mismatch %q != %q", s.PublicKey(), pub)
	}
	v, err := NewVerifier(pub)
	if err != nil {
		t.Fatal(err)
	}
	return s, v
}

func TestSignVerifyRoundTrip(t *testing.T) {
	s, v := newPair(t)
	token, err := s.Sign(Identity{
		Kind: KindUser, Subject: "user-1", User: &User{Id: "user-1", Nick: "ana"},
		ProjectId: "project-1", Roles: []string{RoleOwner}, RequestId: "req-1",
	}, 0)
	if err != nil {
		t.Fatal(err)
	}
	id, err := v.Verify(token)
	if err != nil {
		t.Fatal(err)
	}
	if id.Subject != "user-1" || id.ProjectId != "project-1" || !id.IsOwner() || id.UserId() != "user-1" || id.Issuer != "glue" {
		t.Fatalf("unexpected identity %+v", id)
	}
}

func TestVerifyRejectsTamperingForeignKeysAndExpiry(t *testing.T) {
	s, v := newPair(t)
	token, _ := s.Sign(Identity{Kind: KindUser, Subject: "user-1", ProjectId: "project-1"}, time.Minute)

	// tampered payload (switch project)
	parts := strings.Split(token, ".")
	forged, _ := s.Sign(Identity{Kind: KindUser, Subject: "user-1", ProjectId: "project-2"}, time.Minute)
	tampered := parts[0] + "." + strings.Split(forged, ".")[1] + "." + parts[2]
	if _, err := v.Verify(tampered); err != ErrSignature {
		t.Fatalf("tampered: expected ErrSignature, got %v", err)
	}

	// signed by another key
	other, _ := newPair(t)
	foreign, _ := other.Sign(Identity{Kind: KindUser, Subject: "user-1"}, time.Minute)
	if _, err := v.Verify(foreign); err != ErrUnknownKey {
		t.Fatalf("foreign: expected ErrUnknownKey, got %v", err)
	}

	// expired
	s.now = func() time.Time { return time.Now().Add(-10 * time.Minute) }
	old, _ := s.Sign(Identity{Kind: KindUser, Subject: "user-1"}, time.Minute)
	if _, err := v.Verify(old); err != ErrExpired {
		t.Fatalf("expired: expected ErrExpired, got %v", err)
	}

	for _, bad := range []string{"", "hola1.", "hola1.x.y", "jwt.x.y", "hola1.%%%.abc"} {
		if _, err := v.Verify(bad); err == nil {
			t.Fatalf("expected error for %q", bad)
		}
	}
}

func TestMiddleware(t *testing.T) {
	s, v := newPair(t)
	handler := v.Middleware(RequireProject(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id, _ := FromContext(r.Context())
		w.Write([]byte(id.ProjectId))
	})))

	call := func(mod func(r *http.Request)) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		r := httptest.NewRequest("GET", "/", nil)
		mod(r)
		handler.ServeHTTP(w, r)
		return w
	}

	if w := call(func(r *http.Request) {}); w.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous: expected 401, got %d", w.Code)
	}
	if w := call(func(r *http.Request) { r.Header.Set(Header, "hola1.garbage.sig") }); w.Code != http.StatusUnauthorized {
		t.Fatalf("invalid: expected 401, got %d", w.Code)
	}
	noProject, _ := s.Sign(Identity{Kind: KindUser, Subject: "u"}, 0)
	if w := call(func(r *http.Request) { r.Header.Set(Header, noProject) }); w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), "project_required") {
		t.Fatalf("no project: expected 403 project_required, got %d %s", w.Code, w.Body.String())
	}
	ok, _ := s.Sign(Identity{Kind: KindAPIKey, Subject: "apikey:k", ProjectId: "project-9", Roles: []string{RoleOwner}}, 0)
	if w := call(func(r *http.Request) { r.Header.Set(Header, ok) }); w.Code != 200 || w.Body.String() != "project-9" {
		t.Fatalf("valid: got %d %q", w.Code, w.Body.String())
	}

	// Legacy header is ignored unless explicitly allowed
	legacy := func(r *http.Request) {
		r.Header.Set(LegacyAuthHeader, `{"user":{"id":"user-1"}}`)
		r.Header.Set(LegacyTenantHeader, "project-legacy")
	}
	if w := call(legacy); w.Code != http.StatusUnauthorized {
		t.Fatalf("legacy disabled: expected 401, got %d", w.Code)
	}
	v.AllowLegacy = true
	if w := call(legacy); w.Code != 200 || w.Body.String() != "project-legacy" {
		t.Fatalf("legacy enabled: got %d %q", w.Code, w.Body.String())
	}
}

func TestKeySetFetch(t *testing.T) {
	s, _ := newPair(t)
	srv := httptest.NewServer(KeySetHandler(s.PublicKey()))
	defer srv.Close()

	v, _ := NewVerifier()
	if err := v.FetchKeys(srv.URL, nil); err != nil {
		t.Fatal(err)
	}
	token, _ := s.Sign(Identity{Kind: KindService, Subject: "service:lambdas"}, 0)
	if _, err := v.Verify(token); err != nil {
		t.Fatal(err)
	}
}

func TestExportedErrors(t *testing.T) {
	var err error = ErrProjectRequired
	wrapped := fmt.Errorf("handler: %w", err)
	e, ok := AsError(wrapped)
	if !ok || e.Code != "project_required" || e.Status != 403 {
		t.Fatalf("unexpected %+v %v", e, ok)
	}
	if Forbidden("").Code != "forbidden" || NotFound("x").Status != 404 || ErrUnauthenticated.Status != 401 {
		t.Fatal("unexpected standard errors")
	}
	if _, ok := AsError(fmt.Errorf("plain")); ok {
		t.Fatal("plain errors are not Error")
	}
}

func TestDocsBase(t *testing.T) {
	t.Cleanup(func() { SetDocsBase("") })
	cases := []struct {
		env  map[string]string
		want string
	}{
		{map[string]string{}, "https://hola.cloud"},
		{map[string]string{"HOLA_DOMAIN": "fulldump.net"}, "https://fulldump.net"},
		{map[string]string{"HOLA_IDENTITY_AUDIENCE": "inceptiondb.fulldump.net"}, "https://fulldump.net"},
		{map[string]string{"HOLA_IDENTITY_AUDIENCE": "127.0.0.1,instantlogs.fulldump.net"}, "https://fulldump.net"},
		{map[string]string{"HOLA_IDENTITY_AUDIENCE": "lambda.localhost", "HOLA_PLATFORM_SCHEME": "http", "HOLA_PLATFORM_PORT": "19000"}, "http://localhost:19000"},
		{map[string]string{"HOLA_DOMAIN": "hola.cloud", "HOLA_PLATFORM_PORT": "443"}, "https://hola.cloud"},
		{map[string]string{"HOLA_DOCS_URL": "http://docs.example/", "HOLA_DOMAIN": "fulldump.net"}, "http://docs.example"},
	}
	for _, c := range cases {
		for _, k := range []string{"HOLA_DOCS_URL", "HOLA_DOMAIN", "HOLA_IDENTITY_AUDIENCE", "HOLA_PLATFORM_SCHEME", "HOLA_PLATFORM_PORT"} {
			t.Setenv(k, c.env[k])
		}
		if got := DocsBase(); got != c.want {
			t.Errorf("%v: DocsBase() = %q, want %q", c.env, got, c.want)
		}
	}

	SetDocsBase("https://example.net/")
	if got := DocsURL(DocsIdentity); got != "https://example.net/docs/platform/identity/" {
		t.Errorf("DocsURL = %q", got)
	}
	if got := DocsURL("https://other/x"); got != "https://other/x" {
		t.Errorf("absolute DocsURL changed: %q", got)
	}

	w := httptest.NewRecorder()
	e := ErrUnauthenticated
	e.RequestId = "req-12345678"
	WriteError(w, e)
	body := w.Body.String()
	if w.Code != 401 || !strings.Contains(body, `"docs_url":"https://example.net/docs/platform/identity/"`) ||
		!strings.Contains(body, `"request_id":"req-12345678"`) {
		t.Fatalf("WriteError = %d %s", w.Code, body)
	}
	if ErrUnauthenticated.DocsURL != DocsIdentity {
		t.Fatal("WriteError mutated the standard error")
	}
}

func TestAudienceIsEnforced(t *testing.T) {
	priv, pub, err := GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	signer, _ := NewSigner(priv, "glue")
	verifier, _ := NewVerifier(pub)
	verifier.Audiences = []string{"inceptiondb.hola.cloud", "*.lambdas.hola.cloud"}

	for aud, ok := range map[string]bool{
		"inceptiondb.hola.cloud":  true,
		"INCEPTIONDB.hola.cloud":  true,
		"fn.lambdas.hola.cloud":   true,
		"lambdas.hola.cloud":      false,
		"evil-lambdas.hola.cloud": false,
		"shop.customer.example":   false,
		"":                        false,
	} {
		token, err := signer.Sign(Identity{Kind: KindUser, Subject: "u", Audience: aud}, 0)
		if err != nil {
			t.Fatal(err)
		}
		_, err = verifier.Verify(token)
		if (err == nil) != ok {
			t.Fatalf("audience %q: err=%v, want ok=%v", aud, err, ok)
		}
		if !ok && !errors.Is(err, ErrAudience) {
			t.Fatalf("audience %q: expected ErrAudience, got %v", aud, err)
		}
	}

	t.Setenv("HOLA_IDENTITY_KEYS", pub)
	t.Setenv("HOLA_IDENTITY_AUDIENCE", "files.hola.cloud, files.localhost")
	v, err := NewVerifierFromEnv()
	if err != nil || len(v.Audiences) != 2 || v.Audiences[1] != "files.localhost" {
		t.Fatalf("env audiences: %v %v", err, v)
	}
}

func TestRequirePlatformAdmin(t *testing.T) {
	s, v := newPair(t)
	other, _ := newPair(t)
	handler := v.Middleware(RequirePlatformAdmin(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("admin"))
	})))
	call := func(mod func(r *http.Request)) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		r := httptest.NewRequest("GET", "/v1/admin/resources?project=p", nil)
		mod(r)
		handler.ServeHTTP(w, r)
		return w
	}
	withToken := func(signer *Signer, id Identity) func(r *http.Request) {
		token, err := signer.Sign(id, 0)
		if err != nil {
			t.Fatal(err)
		}
		return func(r *http.Request) { r.Header.Set(Header, token) }
	}
	admin := Identity{Kind: KindUser, Subject: "user-admin", User: &User{Id: "user-admin"}, Roles: []string{RolePlatformAdmin}}

	if w := call(withToken(s, admin)); w.Code != 200 || w.Body.String() != "admin" {
		t.Fatalf("admin: got %d %s", w.Code, w.Body.String())
	}
	if w := call(func(r *http.Request) {}); w.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous: expected 401, got %d", w.Code)
	}
	// Signed by another key (a forged token): invalid identity
	if w := call(withToken(other, admin)); w.Code != http.StatusUnauthorized {
		t.Fatalf("forged: expected 401, got %d", w.Code)
	}
	forbidden := map[string]Identity{
		"user without role":  {Kind: KindUser, Subject: "user-1", User: &User{Id: "user-1"}, Roles: []string{RoleOwner}},
		"api key with role":  {Kind: KindAPIKey, Subject: "apikey:k", APIKey: &APIKey{Id: "k"}, ProjectId: "p", Roles: []string{RoleOwner, RolePlatformAdmin}},
		"workload with role": {Kind: KindWorkload, Subject: "workload:lambda:1", Workload: &Workload{Type: "lambda", ResourceId: "1"}, Roles: []string{RolePlatformAdmin}},
		"service with role":  {Kind: KindService, Subject: "service:lambdas", Roles: []string{RolePlatformAdmin}},
		"user without user":  {Kind: KindUser, Subject: "user-admin", Roles: []string{RolePlatformAdmin}},
		"subject mismatch":   {Kind: KindUser, Subject: "apikey:k", User: &User{Id: "user-admin"}, Roles: []string{RolePlatformAdmin}},
	}
	for name, id := range forbidden {
		if w := call(withToken(s, id)); w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), "admin_required") {
			t.Fatalf("%s: expected 403 admin_required, got %d %s", name, w.Code, w.Body.String())
		}
	}

	// Legacy (unsigned) identities are never admins, even when allowed
	v.AllowLegacy = true
	legacy := func(r *http.Request) {
		r.Header.Set(LegacyAuthHeader, `{"user":{"id":"user-admin"},"roles":["platform-admin"]}`)
	}
	if w := call(legacy); w.Code != http.StatusForbidden {
		t.Fatalf("legacy: expected 403, got %d", w.Code)
	}
	legacyAdmin := &Identity{Kind: KindUser, Subject: "user-admin", User: &User{Id: "user-admin"}, Roles: []string{RolePlatformAdmin}, Legacy: true}
	if legacyAdmin.IsPlatformAdmin() {
		t.Fatal("a legacy identity must never be a platform admin")
	}
	var nilId *Identity
	if nilId.IsPlatformAdmin() {
		t.Fatal("nil identity")
	}

	// A token for another host is rejected before the role is looked at
	v.Audiences = []string{"lambda.hola.cloud"}
	tenantHost := admin
	tenantHost.Audience = "customer.holacloud.app"
	if w := call(withToken(s, tenantHost)); w.Code != http.StatusUnauthorized {
		t.Fatalf("other audience: expected 401, got %d", w.Code)
	}
	ownHost := admin
	ownHost.Audience = "lambda.hola.cloud"
	if w := call(withToken(s, ownHost)); w.Code != 200 {
		t.Fatalf("own audience: expected 200, got %d", w.Code)
	}
}
