package api

import (
	"net/http"
	"testing"

	"github.com/fulldump/tailon/holaidentity"
	"github.com/fulldump/tailon/queue"
)

// fakeGlue plays the gateway in tests: it turns known project API keys
// (Api-Key/Api-Secret, as clients send them to Glue) into signed
// X-Hola-Identity tokens, and forwards everything else untouched.
type fakeGlue struct {
	t        *testing.T
	signer   *holaidentity.Signer
	verifier *holaidentity.Verifier
	keys     map[string]holaidentity.Identity // Api-Key -> identity
	next     http.Handler
}

func newFakeGlue(t *testing.T, qs queue.Service) *fakeGlue {
	t.Helper()
	priv, pub, err := holaidentity.GenerateKey()
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}
	signer, err := holaidentity.NewSigner(priv, "glue")
	if err != nil {
		t.Fatalf("new signer: %v", err)
	}
	verifier, err := holaidentity.NewVerifier(pub)
	if err != nil {
		t.Fatalf("new verifier: %v", err)
	}
	g := &fakeGlue{
		t:        t,
		signer:   signer,
		verifier: verifier,
		keys:     map[string]holaidentity.Identity{},
	}
	g.next = verifier.Middleware(WithAdminResources(Build("test version", "", qs), qs))
	return g
}

// addAPIKey registers a project API key.
func (g *fakeGlue) addAPIKey(key, project string) {
	g.keys[key] = apiKeyIdentity(key, project)
}

func (g *fakeGlue) token(id holaidentity.Identity) string {
	g.t.Helper()
	token, err := g.signer.Sign(id, 0)
	if err != nil {
		g.t.Fatalf("sign: %v", err)
	}
	return token
}

func (g *fakeGlue) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if id, ok := g.keys[r.Header.Get("Api-Key")]; ok {
		r.Header.Del("Api-Key")
		r.Header.Del("Api-Secret")
		r.Header.Set(holaidentity.Header, g.token(id))
	}
	g.next.ServeHTTP(w, r)
}

func apiKeyIdentity(key, project string) holaidentity.Identity {
	return holaidentity.Identity{
		Kind:      holaidentity.KindAPIKey,
		Subject:   "apikey:" + key,
		APIKey:    &holaidentity.APIKey{Id: key, OwnerId: "user-" + project},
		ProjectId: project,
		Roles:     []string{holaidentity.RoleOwner},
	}
}

func userIdentity(project string) holaidentity.Identity {
	id := holaidentity.Identity{
		Kind:      holaidentity.KindUser,
		Subject:   "user-" + project,
		User:      &holaidentity.User{Id: "user-" + project, Nick: "nick-" + project},
		ProjectId: project,
	}
	if project != "" {
		id.Roles = []string{holaidentity.RoleOwner}
	}
	return id
}
