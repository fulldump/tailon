package api

import (
	"bufio"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/fulldump/tailon/holaidentity"
	"github.com/fulldump/tailon/queue"
)

// reserve reads with Ack what is in the queue and returns its lines.
func (s *readServer) reserve(t *testing.T, headers ...string) []reservedMessage {
	t.Helper()
	status, body, _ := s.readAll(t, append([]string{"Wait", "0s", "Ack", "1m"}, headers...)...)
	if status != http.StatusOK {
		t.Fatalf("%d %s", status, body)
	}
	return decodeReserved(t, body)
}

func decodeReserved(t *testing.T, body string) []reservedMessage {
	t.Helper()
	messages := []reservedMessage{}
	for _, line := range strings.Split(strings.TrimSuffix(body, "\n"), "\n") {
		if line == "" {
			continue
		}
		message := reservedMessage{}
		if err := json.Unmarshal([]byte(line), &message); err != nil {
			t.Fatalf("%q: %v", line, err)
		}
		messages = append(messages, message)
	}
	return messages
}

func receipts(messages ...reservedMessage) string {
	list := []string{}
	for _, m := range messages {
		list = append(list, m.Receipt)
	}
	body, _ := json.Marshal(map[string]any{"receipts": list})
	return string(body)
}

func (s *readServer) settle(t *testing.T, id holaidentity.Identity, path, body, want string) {
	t.Helper()
	rec := s.do(&id, "POST", "/v1/queues/"+path, body)
	if got := strings.TrimSpace(rec.Body.String()); rec.Code != http.StatusOK || got != want {
		t.Fatalf("%s: %d %s, want %s", path, rec.Code, got, want)
	}
}

func TestAckAndNack(t *testing.T) {
	s := newReadServer(t)
	s.write(t, "{\n \"text\": \"<a> & b\"\n} 2 3")
	got := s.reserve(t)
	if len(got) != 3 || got[0].Deliveries != 1 {
		t.Fatalf("%+v", got)
	}
	if string(got[0].Message) != `{"text":"<a> & b"}` { // one line, the same JSON
		t.Fatalf("%s", got[0].Message)
	}
	if rec := s.do(&s.a, "GET", "/v1/queues/jobs", ""); !strings.Contains(rec.Body.String(), `"len":0,"name":"jobs","reads":3,"reserved":3,"writes":3`) {
		t.Fatal(rec.Body)
	}
	s.settle(t, s.a, "jobs:ack", receipts(got[0], got[0]), `{"acked":1,"unknown":["`+got[0].Receipt+`"]}`)
	s.settle(t, s.a, "jobs:nack", receipts(got[1]), `{"nacked":1,"unknown":[]}`)
	s.write(t, "4")
	again := s.reserve(t)
	if len(again) != 2 || string(again[0].Message) != "2" || again[0].Deliveries != 2 || string(again[1].Message) != "4" {
		t.Fatalf("%+v", again)
	}
	s.settle(t, s.a, "jobs:nack", receipts(again[0]), `{"nacked":1,"unknown":[]}`)
	// without Ack the format is the one of always
	if _, body, _ := s.readAll(t, "Wait", "0s"); body != "2\n" {
		t.Fatalf("%q", body)
	}
}

func TestReceiptsAreOfTheirQueueAndProject(t *testing.T) {
	s := newReadServer(t)
	b := userIdentity("project-b")
	s.expect(s.do(&s.a, "POST", "/v1/queues", `{"name":"other"}`), http.StatusCreated, "create")
	s.write(t, "1")
	body := receipts(s.reserve(t)...)

	for _, action := range []string{"ack", "nack"} {
		rec := s.do(&b, "POST", "/v1/queues/jobs:"+action, body)
		s.expect(rec, http.StatusNotFound, "another project without the queue")
		if code := errorCode(t, rec); code != "queue_not_found" {
			t.Fatalf("code %q", code)
		}
		s.expect(s.do(nil, "POST", "/v1/queues/jobs:"+action, body), http.StatusUnauthorized, "anonymous")
		member := s.a
		member.Roles = nil
		s.expect(s.do(&member, "POST", "/v1/queues/jobs:"+action, body), http.StatusForbidden, "not an owner")
		if rec := s.do(&s.a, "POST", "/v1/queues/other:"+action, body); !strings.Contains(rec.Body.String(), `ed":0`) {
			t.Fatalf("another queue: %s", rec.Body)
		}
		for _, bad := range []string{``, `[]`, `{}`, `{"receipts":[]}`, `{"receipts":"x"}`, `nope`,
			`{"receipts":["` + strings.Repeat("x", maxReceiptsBody) + `"]}`} {
			rec := s.do(&s.a, "POST", "/v1/queues/jobs:"+action, bad)
			s.expect(rec, http.StatusBadRequest, "body")
			if code := errorCode(t, rec); code != "invalid_body" {
				t.Fatalf("code %q", code)
			}
		}
	}
	s.expect(s.do(&b, "POST", "/v1/queues", `{"name":"jobs"}`), http.StatusCreated, "create")
	if rec := s.do(&b, "POST", "/v1/queues/jobs:ack", body); !strings.Contains(rec.Body.String(), `"acked":0`) {
		t.Fatalf("another project: %s", rec.Body)
	}
	if rec := s.do(&s.a, "POST", "/v1/queues/jobs:ack", body); !strings.Contains(rec.Body.String(), `"acked":1`) {
		t.Fatalf("its own: %s", rec.Body)
	}
}

func TestAckExpires(t *testing.T) {
	s := newReadServer(t)
	s.write(t, "1 2")
	first := s.reserve(t, "Ack", "1s", "Limit", "1")
	_, body, took := s.readAll(t, "Wait", "10s", "Limit", "2", "Ack", "1m")
	got := decodeReserved(t, body)
	if len(got) != 2 || string(got[0].Message) != "2" || string(got[1].Message) != "1" || got[1].Deliveries != 2 || took > 5*time.Second {
		t.Fatalf("%s %s", body, took)
	}
	s.settle(t, s.a, "jobs:ack", receipts(first...), `{"acked":0,"unknown":["`+first[0].Receipt+`"]}`)
}

// The client leaves in the middle of a read with Ack: what it had goes back.
func TestAckReaderLeaves(t *testing.T) {
	s := newReadServer(t)
	s.write(t, "1 2")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	res, err := s.read(ctx, nil, "Ack", "1h")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	lines := bufio.NewReader(res.Body)
	lines.ReadString('\n')
	lines.ReadString('\n')
	cancel()
	_, body, _ := s.readAll(t, "Wait", "10s", "Limit", "2", "Ack", "1m")
	got := decodeReserved(t, body)
	if len(got) != 2 || string(got[0].Message) != "1" || string(got[1].Message) != "2" || got[0].Deliveries != 2 {
		t.Fatalf("%s", body)
	}

	// a read that ended is not a reader that left
	s.readers(t, 0)
	if again := s.reserve(t); len(again) != 0 {
		t.Fatalf("%+v", again)
	}
}

func TestAckValidation(t *testing.T) {
	s := newReadServer(t)
	s.write(t, "1")
	for _, value := range []string{"", "30", "soon", "-1s", "0s", "999ms", "12h1s", "1d"} {
		status, body, _ := s.readAll(t, "Ack", value, "Wait", "0s")
		if status != 400 || !strings.Contains(body, `"code":"invalid_ack"`) || !strings.Contains(body, `"hint"`) {
			t.Errorf("%q: %d %s", value, status, body)
		}
	}
	if got := s.reserve(t, "Ack", " 12h "); len(got) != 1 {
		t.Fatalf("an invalid read took the message: %+v", got)
	}
}

// The purge deletes the files of the project, and only those.
func TestProjectPurge_Files(t *testing.T) {
	dir := t.TempDir()
	qs, err := queue.NewDiskService(dir, false)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"project-a/jobs", "project-a/emails", "project-b/jobs"} {
		q, err := qs.CreateQueue(name)
		if err != nil {
			t.Fatal(err)
		}
		q.Write(queue.JSON(`1`))
		q.Write(queue.JSON(`2`))
		q.Commit()
		q.TryTake("reader", time.Hour) // reserved ones count
	}
	g := newPurgeGlue(t, func(v *holaidentity.Verifier) http.Handler {
		return v.Middleware(WithAdminResources(Build("test", "", qs), qs))
	})
	g.purge("project-a", true, map[string]int64{"queue": 2, "message": 4, "client": 0})
	files, _ := os.ReadDir(dir)
	if len(files) != 2 { // project-b/jobs and the lock
		t.Fatalf("files: %v", files)
	}
	qs.Close()
	qs, err = queue.NewDiskService(dir, false)
	if err != nil {
		t.Fatal(err)
	}
	defer qs.Close()
	if names, _ := qs.ListQueues(); len(names) != 1 || names[0] != "project-b/jobs" {
		t.Fatalf("queues: %v", names)
	}
}

// What a request has confirmed is there after a crash.
func TestConfirmedRequestsAreSaved(t *testing.T) {
	dir := t.TempDir()
	qs, err := queue.NewDiskService(dir, false)
	if err != nil {
		t.Fatal(err)
	}
	defer qs.Close()
	h := &identityHarness{t: t, glue: newFakeGlue(t, qs)}
	s := &readServer{identityHarness: h, a: userIdentity("project-a"), server: httptest.NewServer(h.glue)}
	defer s.server.Close()
	h.expect(h.do(&s.a, "POST", "/v1/queues", `{"name":"jobs"}`), http.StatusCreated, "create")

	crashed := func() string {
		copied := t.TempDir()
		files, _ := os.ReadDir(dir)
		for _, file := range files {
			data, _ := os.ReadFile(dir + "/" + file.Name())
			os.WriteFile(copied+"/"+file.Name(), data, 0600)
		}
		qs, err := queue.NewDiskService(copied, false)
		if err != nil {
			t.Fatal(err)
		}
		defer qs.Close()
		q, err := qs.GetQueue("project-a/jobs")
		if err != nil {
			t.Fatal(err)
		}
		left := ""
		for {
			message, ok := q.TryTake("", 0)
			if !ok {
				return left
			}
			left += string(message.Data)
		}
	}
	expect := func(want string) {
		t.Helper()
		if got := crashed(); got != want {
			t.Fatalf("left %q, want %q", got, want)
		}
	}
	s.write(t, "1 2 3 4")
	expect("1234")
	s.readAll(t, "Limit", "1")
	expect("234")
	got := s.reserve(t, "Limit", "2")
	expect("234")
	s.do(&s.a, "POST", "/v1/queues/jobs:ack", receipts(got[1]))
	expect("24")
	h.do(&s.a, "POST", "/v1/queues/jobs:write", `5 nope`) // what was before the error
	expect("245")
}
