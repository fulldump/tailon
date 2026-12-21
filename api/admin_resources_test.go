package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/fulldump/tailon/holaidentity"
	"github.com/fulldump/tailon/queue"
)

func platformAdminOf(userId string) holaidentity.Identity {
	return holaidentity.Identity{
		Kind:    holaidentity.KindUser,
		Subject: userId,
		User:    &holaidentity.User{Id: userId},
		Roles:   []string{holaidentity.RolePlatformAdmin},
	}
}

func num(v any) string { return fmt.Sprint(v) }

func TestAdminResources(t *testing.T) {
	h := newIdentityHarness(t)
	a := userIdentity("project-a")
	b := userIdentity("project-b")
	admin := platformAdminOf("root")

	h.expect(h.do(&a, "POST", "/v1/queues", `{"name":"jobs"}`), http.StatusCreated, "A creates jobs")
	h.expect(h.do(&a, "POST", "/v1/queues", `{"name":"emails"}`), http.StatusCreated, "A creates emails")
	h.expect(h.do(&a, "POST", "/v1/queues/jobs:write", `{"card":"TOP-SECRET-MESSAGE"}`+"\n"+`{"n":2}`+"\n"+`{"n":3}`), http.StatusNoContent, "A writes")
	read := httptest.NewRequest("GET", "/v1/queues/jobs:read", nil)
	read.Header.Set(holaidentity.Header, h.glue.token(a))
	read.Header.Set("Limit", "2")
	readRec := httptest.NewRecorder()
	h.glue.ServeHTTP(readRec, read)
	h.expect(readRec, http.StatusOK, "A reads two")
	h.expect(h.do(&b, "POST", "/v1/queues", `{"name":"other-project-queue"}`), http.StatusCreated, "B creates")

	path := "/v1/admin/resources?project=project-a"

	t.Run("admin", func(t *testing.T) {
		rec := h.do(&admin, "GET", path, "")
		h.expect(rec, http.StatusOK, "admin lists")
		if cc := rec.Header().Get("Cache-Control"); cc != "no-store" {
			t.Errorf("Cache-Control: %q", cc)
		}
		if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
			t.Errorf("Content-Type: %q", ct)
		}
		if rec.Header().Get("X-Content-Type-Options") != "nosniff" {
			t.Errorf("no nosniff")
		}
		body := rec.Body.String()
		for _, leak := range []string{"TOP-SECRET-MESSAGE", "other-project-queue", "project-a/", "user-project-a"} {
			if strings.Contains(body, leak) {
				t.Errorf("body leaks %q: %s", leak, body)
			}
		}
		m := map[string]any{}
		if err := json.Unmarshal(rec.Body.Bytes(), &m); err != nil {
			t.Fatal(err)
		}
		if m["service"] != "queues" || m["project"] != "project-a" || m["truncated"] != false || m["generated_at"] == "" {
			t.Fatalf("envelope: %s", body)
		}
		if totals := m["totals"].(map[string]any); num(totals["queue"]) != "2" {
			t.Errorf("totals: %v", totals)
		}
		resources := m["resources"].([]any)
		if len(resources) != 2 {
			t.Fatalf("resources: %s", body)
		}
		emails := resources[0].(map[string]any)
		jobs := resources[1].(map[string]any)
		if emails["name"] != "emails" || jobs["kind"] != "queue" || jobs["id"] != "jobs" || jobs["name"] != "jobs" || jobs["status"] != "active" || jobs["created"] == nil {
			t.Errorf("resources: %v", resources)
		}
		d := jobs["details"].(map[string]any)
		if num(d["pending"]) != "1" || num(d["written"]) != "3" || num(d["read"]) != "2" || num(d["connections"]) != "0" {
			t.Errorf("jobs details: %v", d)
		}
		for k, v := range d {
			switch v.(type) {
			case string, float64, bool:
			default:
				t.Errorf("detail %s is not a scalar: %v", k, v)
			}
		}
	})

	t.Run("unknown project is empty", func(t *testing.T) {
		for _, p := range []string{"nope", "project-a/jobs", "project"} {
			rec := h.do(&admin, "GET", "/v1/admin/resources?project="+p, "")
			h.expect(rec, http.StatusOK, p)
			if strings.Contains(rec.Body.String(), `"kind"`) {
				t.Errorf("%s: %s", p, rec.Body.String())
			}
		}
	})

	t.Run("project required", func(t *testing.T) {
		rec := h.do(&admin, "GET", "/v1/admin/resources", "")
		h.expect(rec, http.StatusBadRequest, "no project")
		if c := errorCode(t, rec); c != "invalid_request" {
			t.Errorf("code %q", c)
		}
	})

	t.Run("other methods", func(t *testing.T) {
		for _, method := range []string{"POST", "DELETE", "PUT", "PATCH"} {
			rec := h.do(&admin, method, path, "")
			h.expect(rec, http.StatusMethodNotAllowed, method)
			if c := errorCode(t, rec); c != "method_not_allowed" {
				t.Errorf("%s code %q", method, c)
			}
		}
	})

	t.Run("anonymous", func(t *testing.T) {
		rec := h.do(nil, "GET", path, "")
		h.expect(rec, http.StatusUnauthorized, "anonymous")
		if c := errorCode(t, rec); c != "unauthenticated" {
			t.Errorf("code %q", c)
		}
	})

	t.Run("not admins", func(t *testing.T) {
		withRole := func(id holaidentity.Identity) holaidentity.Identity {
			id.Roles = append(id.Roles, holaidentity.RolePlatformAdmin)
			return id
		}
		mallory := userIdentity("")
		for name, id := range map[string]holaidentity.Identity{
			"owner of the project":   a,
			"non-admin user":         mallory,
			"tenant api key":         apiKeyIdentity("k1", "project-a"),
			"api key with the role":  withRole(apiKeyIdentity("k2", "project-a")),
			"workload with the role": withRole(holaidentity.Identity{Kind: holaidentity.KindWorkload, Subject: "workload:lambda:1", Workload: &holaidentity.Workload{Type: "lambda", ResourceId: "1"}, ProjectId: "project-a"}),
			"service with the role":  withRole(holaidentity.Identity{Kind: holaidentity.KindService, Subject: "service:lambdas"}),
			"other subject":          {Kind: holaidentity.KindUser, Subject: "root", User: &holaidentity.User{Id: "mallory"}, Roles: []string{holaidentity.RolePlatformAdmin}},
		} {
			id := id
			t.Run(name, func(t *testing.T) {
				rec := h.do(&id, "GET", path, "")
				h.expect(rec, http.StatusForbidden, name)
				if c := errorCode(t, rec); c != "admin_required" {
					t.Errorf("code %q", c)
				}
			})
		}
	})

	t.Run("forged token", func(t *testing.T) {
		private, _, err := holaidentity.GenerateKey()
		if err != nil {
			t.Fatal(err)
		}
		forger, _ := holaidentity.NewSigner(private, "glue")
		token, _ := forger.Sign(admin, 0)
		req := httptest.NewRequest("GET", path, nil)
		req.Header.Set(holaidentity.Header, token)
		rec := httptest.NewRecorder()
		h.glue.ServeHTTP(rec, req)
		h.expect(rec, http.StatusUnauthorized, "forged")
		if c := errorCode(t, rec); c != "invalid_identity" {
			t.Errorf("code %q", c)
		}
	})

	t.Run("tenant routes unchanged", func(t *testing.T) {
		// the admin identity has no project: the tenant API still refuses it
		h.expect(h.do(&admin, "GET", "/v1/queues", ""), http.StatusForbidden, "admin on tenant API")
		h.expect(h.do(&a, "GET", "/v1/queues", ""), http.StatusOK, "tenant API")
	})
}

func TestAdminResourcesConnections(t *testing.T) {
	h := newIdentityHarness(t)
	a := userIdentity("project-a")
	admin := platformAdminOf("root")
	h.expect(h.do(&a, "POST", "/v1/queues", `{"name":"jobs"}`), http.StatusCreated, "A creates")

	server := httptest.NewServer(h.glue)
	defer server.Close()
	done := make(chan struct{})
	go func() {
		defer close(done)
		req, _ := http.NewRequest("GET", server.URL+"/v1/queues/jobs:read", nil)
		req.Header.Set(holaidentity.Header, h.glue.token(a))
		req.Header.Set("Limit", "1")
		if resp, err := http.DefaultClient.Do(req); err == nil {
			resp.Body.Close()
		}
	}()

	details := func() map[string]any {
		rec := h.do(&admin, "GET", "/v1/admin/resources?project=project-a", "")
		h.expect(rec, http.StatusOK, "admin")
		var m struct {
			Resources []struct {
				Details map[string]any `json:"details"`
			} `json:"resources"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &m); err != nil || len(m.Resources) != 1 {
			t.Fatalf("resources: %s", rec.Body.String())
		}
		return m.Resources[0].Details
	}
	deadline := time.Now().Add(2 * time.Second)
	for num(details()["readers"]) != "1" {
		if time.Now().After(deadline) {
			t.Fatalf("reader never counted: %v", details())
		}
		time.Sleep(5 * time.Millisecond)
	}
	if d := details(); num(d["connections"]) != "1" || num(d["writers"]) != "0" {
		t.Errorf("details: %v", d)
	}
	h.expect(h.do(&a, "POST", "/v1/queues/jobs:write", `{"bye":true}`), http.StatusNoContent, "A writes")
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("reader did not finish")
	}
}

func TestAdminResourcesTruncated(t *testing.T) {
	qs := queue.NewMemoryService()
	for i := 0; i < adminResourcesLimit+5; i++ {
		if _, err := qs.CreateQueue(queue.NamespaceKey("project-a", fmt.Sprintf("q%04d", i))); err != nil {
			t.Fatal(err)
		}
	}
	rec := httptest.NewRecorder()
	adminResourcesHandler(qs).ServeHTTP(rec, httptest.NewRequest("GET", "/v1/admin/resources?project=project-a", nil))
	var m struct {
		Resources []any          `json:"resources"`
		Totals    map[string]int `json:"totals"`
		Truncated bool           `json:"truncated"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &m); err != nil {
		t.Fatal(err)
	}
	if len(m.Resources) != adminResourcesLimit || !m.Truncated || m.Totals["queue"] != adminResourcesLimit+5 {
		t.Errorf("got %d resources, truncated %v, totals %v", len(m.Resources), m.Truncated, m.Totals)
	}
}

func TestAdminResources_AudienceAndLegacy(t *testing.T) {
	private, public, err := holaidentity.GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	signer, _ := holaidentity.NewSigner(private, "glue")
	verifier, err := holaidentity.NewVerifier(public)
	if err != nil {
		t.Fatal(err)
	}
	verifier.Audiences = []string{"queues.hola.cloud"}
	verifier.AllowLegacy = true
	qs := queue.NewMemoryService()
	handler := verifier.Middleware(WithAdminResources(Build("test", "", qs), qs))
	path := "/v1/admin/resources?project=project-a"

	send := func(header, value string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("GET", path, nil)
		req.Header.Set(header, value)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}
	sign := func(aud string) string {
		id := platformAdminOf("root")
		id.Audience = aud
		token, err := signer.Sign(id, 0)
		if err != nil {
			t.Fatal(err)
		}
		return token
	}

	if rec := send(holaidentity.Header, sign("queues.hola.cloud")); rec.Code != http.StatusOK {
		t.Errorf("own audience: %d %s", rec.Code, rec.Body.String())
	}
	// a platform admin token issued for a customer host (replayed by its backend)
	rec := send(holaidentity.Header, sign("shop.holacloud.app"))
	if rec.Code != http.StatusUnauthorized || errorCode(t, rec) != "invalid_identity" {
		t.Errorf("other audience: %d %s", rec.Code, rec.Body.String())
	}
	// the unsigned legacy header never makes an admin
	rec = send(holaidentity.LegacyAuthHeader, `{"user":{"id":"root"},"roles":["platform-admin"]}`)
	if rec.Code != http.StatusForbidden || errorCode(t, rec) != "admin_required" {
		t.Errorf("legacy: %d %s", rec.Code, rec.Body.String())
	}
}
