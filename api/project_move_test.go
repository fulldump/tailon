package api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/fulldump/tailon/holaidentity"
	"github.com/fulldump/tailon/projectmove"
	"github.com/fulldump/tailon/queue"
)

// moveServer is a service with its own storage.
type moveServer struct {
	t    *testing.T
	dir  string // empty: in memory
	qs   *queue.MemoryService
	glue *purgeGlue
	http *httptest.Server
}

func newMoveServer(t *testing.T, dir string) *moveServer {
	s := &moveServer{t: t, dir: dir}
	s.start()
	t.Cleanup(s.stop)
	return s
}

func (s *moveServer) start() {
	s.t.Helper()
	s.qs = queue.NewMemoryService()
	if s.dir != "" {
		var err error
		if s.qs, err = queue.NewDiskService(s.dir, false); err != nil {
			s.t.Fatal(err)
		}
	}
	s.glue = newPurgeGlue(s.t, func(v *holaidentity.Verifier) http.Handler {
		return v.Middleware(WithAdminResources(Build("test", "", s.qs), s.qs))
	})
	s.http = httptest.NewServer(s.glue.handler)
}

func (s *moveServer) stop() {
	s.http.CloseClientConnections()
	s.http.Close()
	s.qs.Close()
}

func (s *moveServer) restart() {
	if s.dir != "" {
		s.stop()
		s.start()
	}
}

func (s *moveServer) call(id holaidentity.Identity, method, path string, body io.Reader, headers ...string) (int, []byte, error) {
	s.t.Helper()
	id.Audience = purgeAudience
	token, err := s.glue.signer.Sign(id, 0)
	if err != nil {
		s.t.Fatal(err)
	}
	req, _ := http.NewRequest(method, s.http.URL+path, body)
	req.Header.Set(holaidentity.Header, token)
	for i := 0; i < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	return resp.StatusCode, b, err
}

func (s *moveServer) move(action, project string, body io.Reader) (int, []byte, error) {
	s.t.Helper()
	id := purgeIdentity(project)
	id.Roles = []string{projectmove.Role}
	return s.call(id, "POST", projectmove.Prefix+action+"?project="+project, body, "Content-Type", projectmove.ContentType)
}

func (s *moveServer) export(project string) ([]byte, *projectmove.Manifest) {
	s.t.Helper()
	status, b, err := s.move("export", project, nil)
	if err != nil || status != 200 {
		s.t.Fatal("export:", status, err)
	}
	m, err := projectmove.Check(context.Background(), bytes.NewReader(b), "queues", project)
	if err != nil {
		s.t.Fatal(err)
	}
	return b, m
}

func (s *moveServer) want(action, project string, body []byte, status int, contains string) {
	s.t.Helper()
	got, b, err := s.move(action, project, bytes.NewReader(body))
	if err != nil || got != status || !strings.Contains(string(b), contains) {
		s.t.Fatalf("%s: %d %s %v, want %d %s", action, got, b, err, status, contains)
	}
}

func (s *moveServer) tenant(project, method, path, body string, headers ...string) string {
	s.t.Helper()
	status, b, err := s.call(userIdentity(project), method, "/v1/queues"+path, strings.NewReader(body), headers...)
	if err != nil || status >= 300 {
		s.t.Fatalf("%s %s: %d %s %v", method, path, status, b, err)
	}
	return string(b)
}

func forEachStorage(t *testing.T, f func(t *testing.T, a, b *moveServer)) {
	t.Run("memory", func(t *testing.T) { f(t, newMoveServer(t, ""), newMoveServer(t, "")) })
	t.Run("disk", func(t *testing.T) { f(t, newMoveServer(t, t.TempDir()), newMoveServer(t, t.TempDir())) })
}

func (s *moveServer) fill(project string, messages int) {
	s.t.Helper()
	for _, name := range []string{"jobs", "empty", "ñ \x00.."} {
		s.tenant(project, "POST", "", fmt.Sprintf(`{"name":%s}`, jsonString(name)))
	}
	lines := &strings.Builder{}
	for i := 0; i < messages; i++ {
		fmt.Fprintf(lines, `{"n":%d,"html":"<&>"}`+"\n", i)
	}
	s.tenant(project, "POST", "/jobs:write", lines.String())
}

func jsonString(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

func TestProjectMove(t *testing.T) {
	forEachStorage(t, func(t *testing.T, a, b *moveServer) {
		const total = 5000
		a.fill("project-a", total)
		a.fill("project-a-2", 3)
		b.fill("project-b", 3)
		// two consumed, one delivered and given back, two reserved
		a.tenant("project-a", "GET", "/jobs:read", "", "Limit", "2")
		back := decodeReserved(t, a.tenant("project-a", "GET", "/jobs:read", "", "Limit", "3", "Ack", "1m"))
		a.tenant("project-a", "POST", "/jobs:nack", receipts(back[1]))

		copied, ma := a.export("project-a")
		if ma.Counts["queue"] != 3 || ma.Counts["message"] != total-2 {
			t.Fatal(ma.Counts)
		}
		others, _ := b.export("project-b")

		// cut, nothing is visible, not even after a restart; and again
		b.want("discard", "project-a", nil, 200, `"done":true`)
		for _, n := range []int{0, 700, len(copied) / 2, len(copied) - 2000} {
			b.want("import", "project-a", copied[:n], 500, "import_failed")
		}
		if got := b.tenant("project-a", "GET", "", ""); strings.TrimSpace(got) != "[]" {
			t.Fatal("visible:", got)
		}
		if b.dir != "" {
			if files, _ := filepath.Glob(filepath.Join(b.dir, "*.queue*")); len(files) != 3 {
				t.Fatal("files left:", files)
			}
		}
		b.want("discard", "project-a", nil, 200, `"done":true`)
		b.want("import", "project-a", copied, 200, ma.Digest)
		b.want("import", "project-a", copied, 409, "not_empty")

		for _, when := range []string{"imported", "restarted"} {
			if _, mb := b.export("project-a"); mb.Digest != ma.Digest {
				t.Fatalf("%s: another digest: %v %v", when, mb, ma)
			}
			if got, _ := b.export("project-b"); !bytes.Equal(got, others) {
				t.Fatalf("%s: another project changed", when)
			}
			b.restart()
		}
		if _, m := a.export("project-a"); m.Digest != ma.Digest {
			t.Fatal("the source changed")
		}

		// a reservation is over, and counts as a delivery
		if status, body, _ := b.call(userIdentity("project-a"), "POST", "/v1/queues/jobs:ack", strings.NewReader(receipts(back[0]))); status != 200 || !strings.Contains(string(body), `"acked":0`) {
			t.Fatal("old receipt:", status, string(body))
		}
		b.tenant("project-a", "POST", "/jobs:write", `{"n":5000,"html":"<&>"}`)
		got := decodeReserved(t, b.tenant("project-a", "GET", "/jobs:read", "", "Limit", fmt.Sprint(total), "Wait", "0s", "Ack", "1m"))
		if len(got) != total-1 {
			t.Fatal(len(got), "messages")
		}
		for i, m := range got {
			deliveries := 1
			if i < 3 {
				deliveries = 2
			}
			if string(m.Message) != fmt.Sprintf(`{"n":%d,"html":"<&>"}`, i+2) || m.Deliveries != deliveries {
				t.Fatalf("message %d: %+v", i, m)
			}
		}
		if got := b.tenant("project-a", "GET", "/jobs", ""); !strings.Contains(got, `"writes":5001`) || !strings.Contains(got, `"reads":5001`) {
			t.Fatal(got)
		}
		b.tenant("project-a", "POST", "/jobs:ack", receipts(got[0]))

		// and back
		copied, mb := b.export("project-a")
		a.want("discard", "project-a", nil, 200, `"queue":3`)
		a.want("discard", "project-a", nil, 200, `"queue":0`)
		a.want("import", "project-a", copied, 200, mb.Digest)
		a.restart()
		if _, m := a.export("project-a"); m.Digest != mb.Digest || m.Counts["message"] != total-2 {
			t.Fatal("back:", m, mb)
		}
		if got := a.tenant("project-a-2", "GET", "/jobs", ""); !strings.Contains(got, `"len":3`) {
			t.Fatal("another project:", got)
		}
	})
}

func TestProjectMove_Empty(t *testing.T) {
	forEachStorage(t, func(t *testing.T, a, b *moveServer) {
		copied, m := a.export("project-a")
		if m.Entries != 0 {
			t.Fatal(m)
		}
		b.want("import", "project-a", copied, 200, m.Digest)
		b.want("import", "project-a", copied, 200, m.Digest)
	})
}

// A client that waits for a message does not stop the export, nor takes
// anything between two of them.
func TestProjectMove_Clients(t *testing.T) {
	forEachStorage(t, func(t *testing.T, a, _ *moveServer) {
		a.fill("project-a", 0)
		gone := make(chan bool)
		go func() {
			a.call(userIdentity("project-a"), "GET", "/v1/queues/jobs:read", nil)
			gone <- true
		}()
		for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(time.Millisecond) {
			if readers, _ := queueConnections("project-a"); readers["jobs"] == 1 {
				break
			}
			if time.Now().After(deadline) {
				t.Fatal("not connected")
			}
		}
		_, before := a.export("project-a")
		<-gone
		if _, after := a.export("project-a"); after.Digest != before.Digest {
			t.Fatal("it changed")
		}

		stuck := &Client{Id: "stuck", ProjectId: "project-a", stop: func() {}}
		activeClientsMutex.Lock()
		activeClients[stuck.Id] = stuck
		activeClientsMutex.Unlock()
		defer func(d time.Duration) { purgeClientsWait = d }(purgeClientsWait)
		purgeClientsWait = 50 * time.Millisecond
		if _, b, err := a.move("export", "project-a", nil); err == nil {
			if _, err := projectmove.Check(context.Background(), bytes.NewReader(b), "queues", "project-a"); err == nil {
				t.Error("a copy with clients looks whole")
			}
		}
		activeClientsMutex.Lock()
		delete(activeClients, stuck.Id)
		activeClientsMutex.Unlock()
	})
}

// What a copy says is checked, although its digest is right.
func TestProjectMove_InvalidCopies(t *testing.T) {
	from := queue.NewMemoryQueue()
	from.Write(queue.JSON(`1`))
	from.Write(queue.JSON(`2`))
	c := from.Copy()
	good := movedQueue{Project: "project-a", Name: "jobs", Created: c.Created, Writes: 2, NextId: 2, Messages: 2}
	messages, _ := io.ReadAll(c.NewReader())
	half := len(messages) / 2
	for name, change := range map[string]func(q *movedQueue, m *[]byte){
		"":                   func(*movedQueue, *[]byte) {},
		"another project":    func(q *movedQueue, _ *[]byte) { q.Project = "project-b" },
		"no name":            func(q *movedQueue, _ *[]byte) { q.Name = "" },
		"name of another":    func(q *movedQueue, _ *[]byte) { q.Name = "x/jobs" },
		"ids to be repeated": func(q *movedQueue, _ *[]byte) { q.NextId = 1 },
		"fewer messages":     func(q *movedQueue, _ *[]byte) { q.Messages = 3 },
		"counters":           func(q *movedQueue, _ *[]byte) { q.Reads = -1 },
		"message cut":        func(_ *movedQueue, m *[]byte) { *m = (*m)[:len(*m)-1] },
		"messages out of order": func(_ *movedQueue, m *[]byte) {
			*m = append(append([]byte{}, messages[half:]...), messages[:half]...)
		},
		"message damaged": func(_ *movedQueue, m *[]byte) {
			*m = append([]byte{}, messages...)
			(*m)[len(*m)-1] = '3'
		},
	} {
		b := newMoveServer(t, t.TempDir())
		q, m := good, messages
		change(&q, &m)
		copied := httptest.NewRecorder()
		id := purgeIdentity("project-a")
		id.Roles = []string{projectmove.Role}
		req := httptest.NewRequest("POST", projectmove.Prefix+"export?project=project-a", nil)
		projectmove.Handler(projectmove.Service{Name: "queues", Export: func(_ context.Context, _ string, w *projectmove.Writer) error {
			w.Record(movedEntry(0), q)
			return w.Stream(movedEntry(0)+"/messages", int64(len(m)), bytes.NewReader(m))
		}})(copied, req.WithContext(holaidentity.WithIdentity(req.Context(), &id)))
		want := http.StatusInternalServerError
		if name == "" {
			want = http.StatusOK
		}
		if got, body, _ := b.move("import", "project-a", copied.Body); got != want {
			t.Errorf("%q: %d %s", name, got, body)
		}
		if files, _ := os.ReadDir(b.dir); name != "" && len(files) > 1 { // the lock
			t.Errorf("%q: files left: %v", name, files)
		}
	}
}

func TestProjectMove_OnlyGlue(t *testing.T) {
	s := newMoveServer(t, "")
	s.fill("project-a", 1)
	for _, action := range []string{"export", "import", "discard"} {
		for what, id := range map[string]holaidentity.Identity{"owner": userIdentity("project-a"), "purge": purgeIdentity("project-a")} {
			if status, b, _ := s.call(id, "POST", projectmove.Prefix+action+"?project=project-a", nil); status != 403 {
				t.Errorf("%s %s: %d %s", what, action, status, b)
			}
		}
	}
	if _, m := s.export("project-a"); m.Counts["message"] != 1 {
		t.Error(m)
	}
}
