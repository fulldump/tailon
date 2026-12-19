// Code copied from github.com/fulldump/glue2/holaidentity@5e27855 by holaidentity/sync.sh. DO NOT EDIT.

package holaidentity

import (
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
