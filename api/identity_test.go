package api

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/fulldump/tailon/holaidentity"
	"github.com/fulldump/tailon/queue"
)

type identityHarness struct {
	t    *testing.T
	glue *fakeGlue
}

func newIdentityHarness(t *testing.T) *identityHarness {
	return &identityHarness{t: t, glue: newFakeGlue(t, queue.NewMemoryService())}
}

// do sends a request as id (nil: anonymous).
func (h *identityHarness) do(id *holaidentity.Identity, method, path, body string) *httptest.ResponseRecorder {
	h.t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if id != nil {
		req.Header.Set(holaidentity.Header, h.glue.token(*id))
	}
	rec := httptest.NewRecorder()
	h.glue.ServeHTTP(rec, req)
	return rec
}

func (h *identityHarness) expect(rec *httptest.ResponseRecorder, status int, what string) {
	h.t.Helper()
	if rec.Code != status {
		h.t.Fatalf("%s: expected %d, got %d (body: %s)", what, status, rec.Code, rec.Body.String())
	}
}

func errorCode(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()
	var body struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("failed to decode error body %q: %v", rec.Body.String(), err)
	}
	return body.Error.Code
}

func queueNames(t *testing.T, rec *httptest.ResponseRecorder) []string {
	t.Helper()
	names := []string{}
	if err := json.Unmarshal(rec.Body.Bytes(), &names); err != nil {
		t.Fatalf("failed to decode queue list %q: %v", rec.Body.String(), err)
	}
	return names
}

func TestProjectsCannotAccessOtherProjectsQueues(t *testing.T) {
	h := newIdentityHarness(t)
	a := userIdentity("project-a")
	b := userIdentity("project-b")

	h.expect(h.do(&a, "POST", "/v1/queues", `{"name":"jobs"}`), http.StatusCreated, "A creates jobs")
	h.expect(h.do(&a, "POST", "/v1/queues/jobs:write", `{"n":1}`+"\n"+`{"n":2}`), http.StatusNoContent, "A writes")

	if names := queueNames(t, h.do(&b, "GET", "/v1/queues", "")); len(names) != 0 {
		t.Fatalf("expected B to see no queues, got %v", names)
	}
	h.expect(h.do(&b, "GET", "/v1/queues/jobs", ""), http.StatusNotFound, "B retrieves A's queue")
	h.expect(h.do(&b, "POST", "/v1/queues/jobs:write", `{"n":3}`), http.StatusNotFound, "B writes to A's queue")
	h.expect(h.do(&b, "GET", "/v1/queues/jobs:read", ""), http.StatusNotFound, "B reads A's queue")

	// same name in another project: no collision
	h.expect(h.do(&b, "POST", "/v1/queues", `{"name":"jobs"}`), http.StatusCreated, "B creates jobs")
	h.expect(h.do(&b, "POST", "/v1/queues/jobs:write", `{"n":"b"}`), http.StatusNoContent, "B writes own queue")

	var info map[string]any
	rec := h.do(&a, "GET", "/v1/queues/jobs", "")
	h.expect(rec, http.StatusOK, "A retrieves jobs")
	json.Unmarshal(rec.Body.Bytes(), &info)
	if info["name"] != "jobs" || info["len"] != float64(2) {
		t.Fatalf("expected A's queue untouched with 2 messages, got %v", info)
	}

	req := httptest.NewRequest("GET", "/v1/queues/jobs:read", nil)
	req.Header.Set(holaidentity.Header, h.glue.token(b))
	req.Header.Set("Limit", "1")
	rec = httptest.NewRecorder()
	h.glue.ServeHTTP(rec, req)
	h.expect(rec, http.StatusOK, "B reads own queue")
	if got := strings.TrimSpace(rec.Body.String()); got != `{"n":"b"}` {
		t.Fatalf("expected B to read its own message, got %q", got)
	}

	// names can not escape the namespace
	h.expect(h.do(&a, "POST", "/v1/queues", `{"name":"x/y"}`), http.StatusBadRequest, "A creates invalid name")
}

func TestProjectAPIKeyWorks(t *testing.T) {
	h := newIdentityHarness(t)
	h.glue.addAPIKey("key-a", "project-a")

	send := func(method, path, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Api-Key", "key-a")
		req.Header.Set("Api-Secret", "secret")
		req.Header.Set("Limit", "1")
		rec := httptest.NewRecorder()
		h.glue.ServeHTTP(rec, req)
		return rec
	}

	h.expect(send("POST", "/v1/queues", `{"name":"jobs"}`), http.StatusCreated, "api key creates")
	h.expect(send("POST", "/v1/queues/jobs:write", `{"n":1}`), http.StatusNoContent, "api key writes")
	h.expect(send("GET", "/v1/queues/jobs:read", ""), http.StatusOK, "api key reads")

	// the queue belongs to the project, so its members see it
	a := userIdentity("project-a")
	if names := queueNames(t, h.do(&a, "GET", "/v1/queues", "")); len(names) != 1 || names[0] != "jobs" {
		t.Fatalf("expected project member to see jobs, got %v", names)
	}
}

func TestAnonymousRequestsAreRejected(t *testing.T) {
	h := newIdentityHarness(t)
	for _, tc := range []struct{ method, path string }{
		{"GET", "/v1/queues"},
		{"POST", "/v1/queues"},
		{"GET", "/v1/queues/jobs"},
		{"DELETE", "/v1/queues/jobs"},
		{"GET", "/v1/queues/jobs:read"},
		{"POST", "/v1/queues/jobs:write"},
		{"GET", "/v1/clients"},
		{"GET", "/me"},
	} {
		rec := h.do(nil, tc.method, tc.path, "")
		h.expect(rec, http.StatusUnauthorized, "anonymous "+tc.method+" "+tc.path)
		if code := errorCode(t, rec); code != "unauthenticated" {
			t.Fatalf("anonymous %s %s: expected unauthenticated, got %q", tc.method, tc.path, code)
		}
	}
	h.expect(h.do(nil, "GET", "/release", ""), http.StatusOK, "release stays public")
}

func TestInvalidIdentityIsRejected(t *testing.T) {
	h := newIdentityHarness(t)
	other := newFakeGlue(t, queue.NewMemoryService()) // untrusted key
	req := httptest.NewRequest("GET", "/v1/queues", nil)
	req.Header.Set(holaidentity.Header, other.token(userIdentity("project-a")))
	rec := httptest.NewRecorder()
	h.glue.ServeHTTP(rec, req)
	h.expect(rec, http.StatusUnauthorized, "forged identity")
	if code := errorCode(t, rec); code != "invalid_identity" {
		t.Fatalf("expected invalid_identity, got %q", code)
	}
}

func TestIdentityWithoutProjectIsRejected(t *testing.T) {
	h := newIdentityHarness(t)
	noProject := userIdentity("")
	for _, tc := range []struct{ method, path, body string }{
		{"GET", "/v1/queues", ""},
		{"POST", "/v1/queues", `{"name":"jobs"}`},
		{"GET", "/v1/queues/jobs", ""},
		{"POST", "/v1/queues/jobs:write", `{}`},
		{"GET", "/v1/clients", ""},
	} {
		rec := h.do(&noProject, tc.method, tc.path, tc.body)
		h.expect(rec, http.StatusForbidden, "no project "+tc.method+" "+tc.path)
		if code := errorCode(t, rec); code != "project_required" {
			t.Fatalf("%s %s: expected project_required, got %q", tc.method, tc.path, code)
		}
	}

	// /me does not need a project
	rec := h.do(&noProject, "GET", "/me", "")
	h.expect(rec, http.StatusOK, "me without project")
	var me Me
	json.Unmarshal(rec.Body.Bytes(), &me)
	if me.Kind != holaidentity.KindUser || me.User == nil || me.User.Id != "user-" {
		t.Fatalf("unexpected /me %+v", me)
	}
}

func TestNonOwnersCanOnlyInspect(t *testing.T) {
	h := newIdentityHarness(t)
	owner := userIdentity("project-a")
	member := userIdentity("project-a")
	member.Roles = nil

	h.expect(h.do(&owner, "POST", "/v1/queues", `{"name":"jobs"}`), http.StatusCreated, "owner creates")
	h.expect(h.do(&member, "GET", "/v1/queues", ""), http.StatusOK, "member lists")
	h.expect(h.do(&member, "GET", "/v1/queues/jobs", ""), http.StatusOK, "member retrieves")
	for _, tc := range []struct{ method, path, body string }{
		{"POST", "/v1/queues", `{"name":"other"}`},
		{"POST", "/v1/queues/jobs:write", `{}`},
		{"GET", "/v1/queues/jobs:read", ""},
		{"DELETE", "/v1/queues/jobs", ""},
	} {
		rec := h.do(&member, tc.method, tc.path, tc.body)
		h.expect(rec, http.StatusForbidden, "member "+tc.method+" "+tc.path)
		if code := errorCode(t, rec); code != "forbidden" {
			t.Fatalf("expected forbidden, got %q", code)
		}
	}
}

func TestClientsAreListedPerProject(t *testing.T) {
	h := newIdentityHarness(t)
	a := userIdentity("project-a")
	b := userIdentity("project-b")
	h.expect(h.do(&a, "POST", "/v1/queues", `{"name":"jobs"}`), http.StatusCreated, "A creates")

	server := httptest.NewServer(h.glue)
	defer server.Close()

	// a reader blocks on the empty queue and shows up as an active client
	done := make(chan string)
	go func() {
		req, _ := http.NewRequest("GET", server.URL+"/v1/queues/jobs:read", nil)
		req.Header.Set(holaidentity.Header, h.glue.token(a))
		req.Header.Set("Limit", "1")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			done <- err.Error()
			return
		}
		defer resp.Body.Close()
		body, _ := io.ReadAll(resp.Body)
		done <- string(body)
	}()

	clients := func(id holaidentity.Identity) map[string]Client {
		rec := h.do(&id, "GET", "/v1/clients", "")
		h.expect(rec, http.StatusOK, "list clients")
		out := map[string]Client{}
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatalf("decode clients: %v", err)
		}
		return out
	}

	deadline := time.Now().Add(2 * time.Second)
	for len(clients(a)) == 0 {
		if time.Now().After(deadline) {
			t.Fatalf("reader never registered as client")
		}
		time.Sleep(5 * time.Millisecond)
	}
	for _, c := range clients(a) {
		if c.Queue != "jobs" {
			t.Fatalf("expected client of queue jobs, got %+v", c)
		}
	}
	if got := clients(b); len(got) != 0 {
		t.Fatalf("expected B to see no clients, got %v", got)
	}

	// unblock the reader
	h.expect(h.do(&a, "POST", "/v1/queues/jobs:write", `{"bye":true}`), http.StatusNoContent, "A writes")
	select {
	case body := <-done:
		if strings.TrimSpace(body) != `{"bye":true}` {
			t.Fatalf("unexpected read body %q", body)
		}
	case <-time.After(2 * time.Second):
		t.Fatalf("reader did not finish")
	}
}

func TestLegacyGlueHeaderInMigrationMode(t *testing.T) {
	h := newIdentityHarness(t)
	h.glue.verifier.AllowLegacy = true

	send := func(method, path, body, project string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set(holaidentity.LegacyAuthHeader, `{"user":{"id":"user-1"}}`)
		if project != "" {
			req.Header.Set(holaidentity.LegacyTenantHeader, project)
		}
		rec := httptest.NewRecorder()
		h.glue.ServeHTTP(rec, req)
		return rec
	}

	h.expect(send("POST", "/v1/queues", `{"name":"jobs"}`, "project-a"), http.StatusCreated, "legacy create")
	h.expect(send("GET", "/v1/queues/jobs", "", "project-b"), http.StatusNotFound, "legacy other project")
	h.expect(send("GET", "/v1/queues", "", ""), http.StatusForbidden, "legacy without project")
	h.expect(send("GET", "/me", "", ""), http.StatusOK, "legacy me")
}
