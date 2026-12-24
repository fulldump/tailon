package api

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/fulldump/tailon/holaidentity"
	"github.com/fulldump/tailon/queue"
)

const purgeServiceName = "queues"

// failingQueues fails the deletions while fail is set.
type failingQueues struct {
	*queue.MemoryService
	fail bool
}

func (f *failingQueues) DeleteQueue(name string) error {
	if f.fail {
		return errors.New("storage failure")
	}
	return f.MemoryService.DeleteQueue(name)
}

// smallQueue: a real one reserves room for 10 million messages, several GB
// each with the race detector.
func smallQueue() *queue.MemoryQueue {
	return &queue.MemoryQueue{Queue: make(chan queue.JSON, 2000), Created: time.Now()}
}

func newPurgeQueues(t *testing.T, names ...string) *failingQueues {
	t.Helper()
	qs := &failingQueues{MemoryService: queue.NewMemoryService()}
	for _, name := range names {
		q := smallQueue()
		qs.Queues[name] = q
		q.Write(queue.JSON(`{"n":1}`))
	}
	return qs
}

func TestProjectPurge(t *testing.T) {
	kept := []string{"legacy", "project-a-2/jobs", "project-a/nested/jobs", "project-b/jobs"}
	qs := newPurgeQueues(t, append([]string{"project-a/jobs", "project-a/emails"}, kept...)...)
	g := newPurgeGlue(t, func(v *holaidentity.Verifier) http.Handler {
		return v.Middleware(WithAdminResources(Build("test", "", qs), qs))
	})

	g.refusals("project-a")
	g.purge("project", true, map[string]int64{"queue": 0, "message": 0, "client": 0})
	qs.fail = true
	glue := purgeIdentity("project-a")
	g.refused("storage failure", g.send(&glue, "POST", `{"project":"project-a"}`), http.StatusInternalServerError, "internal_error")
	if names, _ := qs.ListQueues(); len(names) != 6 {
		t.Fatalf("queues deleted: %v", names)
	}
	qs.fail = false
	g.purge("project-a", true, map[string]int64{"queue": 2, "message": 2, "client": 0})
	g.purge("project-a", true, map[string]int64{"queue": 0, "message": 0, "client": 0})

	names, _ := qs.ListQueues()
	sort.Strings(names)
	if !reflect.DeepEqual(names, kept) {
		t.Errorf("queues left: %v, want %v", names, kept)
	}
	for _, name := range kept {
		q, _ := qs.GetQueue(name)
		if pending, _, _ := q.(*queue.MemoryQueue).Stats(); pending != 1 {
			t.Errorf("%s: %d messages, want 1", name, pending)
		}
	}
}

// The clients connected to the queues of the project are disconnected (the
// ones of other projects are not), and until they go it is not done.
func TestProjectPurge_Clients(t *testing.T) {
	qs := newPurgeQueues(t)
	full := &queue.MemoryQueue{Queue: make(chan queue.JSON)} // a write waits for a reader
	qs.Queues["project-a/full"] = full
	qs.Queues["project-a/empty"] = smallQueue()
	qs.Queues["project-a-2/empty"] = smallQueue()
	g := newPurgeGlue(t, func(v *holaidentity.Verifier) http.Handler {
		return v.Middleware(WithAdminResources(Build("test", "", qs), qs))
	})
	server := httptest.NewServer(g.handler)
	defer server.Close()

	connect := func(project, method, path string, body io.Reader) chan int {
		id := userIdentity(project)
		id.Audience = purgeAudience
		token, _ := g.signer.Sign(id, 0)
		req, _ := http.NewRequest(method, server.URL+"/v1/queues/"+path, body)
		req.Header.Set(holaidentity.Header, token)
		status := make(chan int, 1)
		go func() {
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				status <- -1
				return
			}
			io.Copy(io.Discard, resp.Body)
			resp.Body.Close()
			status <- resp.StatusCode
		}()
		return status
	}
	waitClients := func(project string, want int) {
		t.Helper()
		for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(5 * time.Millisecond) {
			readers, writers := queueConnections(project)
			n := 0
			for _, m := range []map[string]int{readers, writers} {
				for _, c := range m {
					n += c
				}
			}
			if n == want {
				return
			}
			if time.Now().After(deadline) {
				t.Fatalf("%s: %d clients, want %d", project, n, want)
			}
		}
	}

	body, send := io.Pipe() // a writer that keeps the connection open
	defer send.Close()
	gone := map[string]chan int{
		"reader":         connect("project-a", "GET", "empty:read", nil),
		"idle writer":    connect("project-a", "POST", "empty:write", body),
		"blocked writer": connect("project-a", "POST", "full:write", strings.NewReader(`{"n":1}`)),
	}
	other := connect("project-a-2", "GET", "empty:read", nil)
	waitClients("project-a", 3)
	waitClients("project-a-2", 1)

	// one that does not go
	stuck := &Client{Id: "stuck", ProjectId: "project-a", stop: func() {}}
	activeClientsMutex.Lock()
	activeClients[stuck.Id] = stuck
	activeClientsMutex.Unlock()
	defer func(d time.Duration) { purgeClientsWait = d }(purgeClientsWait)
	purgeClientsWait = 500 * time.Millisecond
	g.purge("project-a", false, map[string]int64{"queue": 2, "message": 0, "client": 4})
	activeClientsMutex.Lock()
	delete(activeClients, stuck.Id)
	activeClientsMutex.Unlock()

	for what, status := range gone {
		select {
		case <-status:
		case <-time.After(5 * time.Second):
			t.Errorf("%s still connected", what)
		}
	}
	g.purge("project-a", true, map[string]int64{"queue": 0, "message": 0, "client": 0})

	waitClients("project-a-2", 1)
	q, _ := qs.GetQueue("project-a-2/empty")
	for i := 0; i < 1000; i++ {
		q.Write(queue.JSON(`{}`))
	}
	if status := <-other; status != http.StatusOK {
		t.Errorf("reader of another project: %d", status)
	}
}

const purgeAudience = "purge-test.hola.cloud"

// purgeGlue plays Glue calling the purge of a service, whose verifier
// enforces audiences and, the worst case, accepts legacy identities.
type purgeGlue struct {
	t       *testing.T
	signer  *holaidentity.Signer
	handler http.Handler
}

func newPurgeGlue(t *testing.T, service func(*holaidentity.Verifier) http.Handler) *purgeGlue {
	t.Helper()
	private, public, err := holaidentity.GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	signer, err := holaidentity.NewSigner(private, "glue")
	if err != nil {
		t.Fatal(err)
	}
	verifier, err := holaidentity.NewVerifier(public)
	if err != nil {
		t.Fatal(err)
	}
	verifier.Audiences = []string{purgeAudience}
	verifier.AllowLegacy = true
	return &purgeGlue{t: t, signer: signer, handler: service(verifier)}
}

func purgeIdentity(project string) holaidentity.Identity {
	return holaidentity.Identity{
		Kind:      holaidentity.KindService,
		Subject:   "service:glue",
		ProjectId: project,
		Roles:     []string{roleProjectPurge},
		Audience:  purgeAudience,
	}
}

func (g *purgeGlue) send(id *holaidentity.Identity, method, body string, headers ...string) *httptest.ResponseRecorder {
	g.t.Helper()
	req := httptest.NewRequest(method, projectPurgePath, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if id != nil {
		token, err := g.signer.Sign(*id, 0)
		if err != nil {
			g.t.Fatal(err)
		}
		req.Header.Set(holaidentity.Header, token)
	}
	for i := 0; i+1 < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	rec := httptest.NewRecorder()
	g.handler.ServeHTTP(rec, req)
	return rec
}

// purge expects a 200 with exactly these counters.
func (g *purgeGlue) purge(project string, done bool, deleted map[string]int64) {
	g.t.Helper()
	id := purgeIdentity(project)
	rec := g.send(&id, "POST", `{"project":"`+project+`"}`)
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "application/json" || rec.Header().Get("Cache-Control") != "no-store" {
		g.t.Fatalf("purge %s: %d %v %s", project, rec.Code, rec.Header(), rec.Body.String())
	}
	var got projectPurgeResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		g.t.Fatal(err)
	}
	want := projectPurgeResponse{Service: purgeServiceName, Project: project, Done: done, Deleted: deleted}
	if !reflect.DeepEqual(got, want) {
		g.t.Fatalf("purge %s: got %+v, want %+v", project, got, want)
	}
}

func (g *purgeGlue) refused(what string, rec *httptest.ResponseRecorder, status int, code string) {
	g.t.Helper()
	var body struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	json.Unmarshal(rec.Body.Bytes(), &body)
	if rec.Code != status || body.Error.Code != code {
		g.t.Errorf("%s: got %d %s, want %d %s", what, rec.Code, rec.Body.String(), status, code)
	}
}

// refusals tries everything that must not purge project.
func (g *purgeGlue) refusals(project string) {
	g.t.Helper()
	body := `{"project":"` + project + `"}`
	glue := purgeIdentity(project)
	with := func(change func(id *holaidentity.Identity)) *holaidentity.Identity {
		id := purgeIdentity(project)
		change(&id)
		return &id
	}
	allRoles := []string{holaidentity.RoleOwner, holaidentity.RolePlatformAdmin, roleProjectPurge}

	for what, id := range map[string]*holaidentity.Identity{
		"platform admin": with(func(id *holaidentity.Identity) {
			id.Kind, id.Subject, id.User = holaidentity.KindUser, "root", &holaidentity.User{Id: "root"}
			id.Roles = []string{holaidentity.RolePlatformAdmin}
		}),
		"user with every role": with(func(id *holaidentity.Identity) {
			id.Kind, id.Subject, id.User = holaidentity.KindUser, "service:glue", &holaidentity.User{Id: "service:glue"}
			id.Roles = allRoles
		}),
		"tenant api key": with(func(id *holaidentity.Identity) {
			id.Kind, id.Subject, id.APIKey = holaidentity.KindAPIKey, "apikey:k", &holaidentity.APIKey{Id: "k"}
			id.Roles = allRoles
		}),
		"workload": with(func(id *holaidentity.Identity) {
			id.Kind, id.Subject = holaidentity.KindWorkload, "workload:lambda:l"
			id.Roles = allRoles
		}),
		"another service":           with(func(id *holaidentity.Identity) { id.Subject = "service:lambdas"; id.Roles = allRoles }),
		"glue without the role":     with(func(id *holaidentity.Identity) { id.Roles = nil }),
		"glue with other roles":     with(func(id *holaidentity.Identity) { id.Roles = allRoles[:2] }),
		"token of another project":  with(func(id *holaidentity.Identity) { id.ProjectId = project + "-2" }),
		"token without any project": with(func(id *holaidentity.Identity) { id.ProjectId = "" }),
	} {
		g.refused(what, g.send(id, "POST", body), http.StatusForbidden, "forbidden")
	}
	g.refused("legacy", g.send(nil, "POST", body,
		holaidentity.LegacyAuthHeader, `{"user":{"id":"service:glue"},"kind":"service","roles":["project-purge"]}`,
		holaidentity.LegacyTenantHeader, project), http.StatusForbidden, "forbidden")
	g.refused("another audience", g.send(with(func(id *holaidentity.Identity) { id.Audience = "shop.example.com" }), "POST", body),
		http.StatusUnauthorized, "invalid_identity")
	g.refused("no audience", g.send(with(func(id *holaidentity.Identity) { id.Audience = "" }), "POST", body),
		http.StatusUnauthorized, "invalid_identity")
	g.refused("anonymous", g.send(nil, "POST", body), http.StatusUnauthorized, "unauthenticated")

	for _, p := range []string{"platform-services", "Platform-x"} {
		id := purgeIdentity(p)
		g.refused(p, g.send(&id, "POST", `{"project":"`+p+`"}`), http.StatusForbidden, "system_project")
	}
	for _, method := range []string{"GET", "PUT", "PATCH", "DELETE"} {
		g.refused(method, g.send(&glue, method, body), http.StatusMethodNotAllowed, "method_not_allowed")
	}
	g.refused("text/plain", g.send(&glue, "POST", body, "Content-Type", "text/plain"), http.StatusUnsupportedMediaType, "json_required")
	for _, bad := range []string{``, `null`, `{}`, `nope`, `[]`, `{"project":""}`, `{"project":1}`, `{"project":" ` + project + `"}`,
		`{"project":"` + project + `","all":true}`, body + body, body + `x`} {
		g.refused("body "+bad, g.send(&glue, "POST", bad), http.StatusBadRequest, "invalid_body")
	}
	for _, p := range []string{"", "..", "../" + project, project + "/", project + "/x", project + "*", ".", "/"} {
		id := purgeIdentity(p)
		quoted, _ := json.Marshal(p)
		g.refused("project "+p, g.send(&id, "POST", `{"project":`+string(quoted)+`}`), http.StatusBadRequest, "invalid_body")
	}
}
