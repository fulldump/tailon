package api

import (
	"bufio"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/fulldump/tailon/holaidentity"
	"github.com/fulldump/tailon/queue"
)

// readServer is a real HTTP server with a queue "jobs".
type readServer struct {
	*identityHarness
	a      holaidentity.Identity
	server *httptest.Server
}

func newReadServer(t *testing.T) *readServer {
	h := newIdentityHarness(t)
	s := &readServer{identityHarness: h, a: userIdentity("project-a"), server: httptest.NewServer(h.glue)}
	t.Cleanup(s.server.Close)
	h.expect(h.do(&s.a, "POST", "/v1/queues", `{"name":"jobs"}`), http.StatusCreated, "create")
	return s
}

func (s *readServer) write(t *testing.T, messages string) {
	t.Helper()
	s.expect(s.do(&s.a, "POST", "/v1/queues/jobs:write", messages), http.StatusNoContent, "write")
}

func (s *readServer) read(ctx context.Context, body io.Reader, headers ...string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", s.server.URL+"/v1/queues/jobs:read", body)
	if err != nil {
		return nil, err
	}
	req.Header.Set(holaidentity.Header, s.glue.token(s.a))
	for i := 0; i < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	return s.server.Client().Do(req)
}

func (s *readServer) readAll(t *testing.T, headers ...string) (status int, body string, took time.Duration) {
	t.Helper()
	started := time.Now()
	res, err := s.read(context.Background(), nil, headers...)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	data, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	return res.StatusCode, string(data), time.Since(started)
}

// readers waits until the server has n active readers of the queue.
func (s *readServer) readers(t *testing.T, n int) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(time.Millisecond) {
		got := 0
		activeClientsMutex.RLock()
		for _, c := range activeClients {
			if c.ProjectId == "project-a" && c.mode == "reader" {
				got++
			}
		}
		activeClientsMutex.RUnlock()
		if got == n {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("%d readers, want %d", got, n)
		}
	}
}

// The client of a blocked read disconnects: the next message is for another.
func TestAbandonedReadTakesNothing(t *testing.T) {
	for name, body := range map[string]string{"plain": "", "with a body": "{}"} {
		t.Run(name, func(t *testing.T) {
			s := newReadServer(t)
			ctx, cancel := context.WithCancel(context.Background())
			gone := make(chan error, 1)
			go func() {
				res, err := s.read(ctx, strings.NewReader(body))
				if err == nil {
					res.Body.Close()
				}
				gone <- err
			}()
			s.readers(t, 1)
			time.Sleep(20 * time.Millisecond) // it blocks on the queue
			cancel()
			if err := <-gone; !errors.Is(err, context.Canceled) {
				t.Fatal(err)
			}
			s.readers(t, 0)
			s.write(t, `{"n":1}`)
			if status, got, _ := s.readAll(t, "Limit", "1", "Wait", "5s"); status != 200 || got != "{\"n\":1}\n" {
				t.Fatalf("%d %q", status, got)
			}
		})
	}
}

// goneWriter is a connection that fails, or whose client leaves, at a point
// that a real one only reaches by chance.
type goneWriter struct {
	*httptest.ResponseRecorder
	err error
}

func (w *goneWriter) FlushError() error { return w.err }

func TestUndeliveredMessageGoesBackToTheFront(t *testing.T) {
	s := newReadServer(t)
	s.write(t, `{"n":1} {"n":2} {"n":3}`)
	req := httptest.NewRequest("GET", "/v1/queues/jobs:read", nil)
	req.Header.Set(holaidentity.Header, s.glue.token(s.a))
	s.glue.ServeHTTP(&goneWriter{httptest.NewRecorder(), errors.New("broken pipe")}, req)
	if _, got, _ := s.readAll(t, "Wait", "0s"); got != "{\"n\":1}\n{\"n\":2}\n{\"n\":3}\n" {
		t.Fatalf("%q", got)
	}
}

// leavingQueue has the client leave when the read has just taken a message.
type leavingQueue struct {
	*queue.MemoryQueue
	leave func()
}

func (q *leavingQueue) Take(ctx context.Context, reader string, ack time.Duration) (queue.Message, error) {
	message, err := q.MemoryQueue.Take(ctx, reader, ack)
	q.leave()
	return message, err
}

func TestMessageTakenWhileTheClientLeaves(t *testing.T) {
	qs := queue.NewMemoryService()
	ctx, cancel := context.WithCancel(context.Background())
	memory := queue.NewMemoryQueue()
	qs.Queues[queue.NamespaceKey("project-a", "jobs")] = &leavingQueue{memory, cancel}
	memory.Write(queue.JSON(`{"n":1}`))
	glue := newFakeGlue(t, qs)
	req := httptest.NewRequest("GET", "/v1/queues/jobs:read", nil).WithContext(ctx)
	req.Header.Set(holaidentity.Header, glue.token(userIdentity("project-a")))
	w := httptest.NewRecorder()
	glue.ServeHTTP(w, req)
	if pending, _, reads := memory.Stats(); pending != 1 || reads != 0 || w.Body.Len() != 0 {
		t.Fatalf("pending %d, reads %d, sent %q", pending, reads, w.Body)
	}
}

func TestReadWait(t *testing.T) {
	s := newReadServer(t)

	// nothing arrives: 200, empty
	status, got, took := s.readAll(t, "Wait", "150ms")
	if status != 200 || got != "" || took < 150*time.Millisecond || took > 3*time.Second {
		t.Fatalf("empty: %d %q %s", status, got, took)
	}
	// it is the total time, not the time between messages
	stop := make(chan struct{})
	writing := make(chan struct{})
	go func() {
		defer close(writing)
		for {
			select {
			case <-stop:
				return
			case <-time.After(50 * time.Millisecond):
				s.do(&s.a, "POST", "/v1/queues/jobs:write", `{"n":1}`)
			}
		}
	}()
	status, got, took = s.readAll(t, "Wait", "300ms")
	close(stop)
	<-writing
	if status != 200 || !strings.HasPrefix(got, "{\"n\":1}\n{\"n\":1}\n") || took < 300*time.Millisecond || took > 3*time.Second {
		t.Fatalf("total time: %d %q %s", status, got, took)
	}
	s.readAll(t, "Wait", "0s") // what the writer left

	// what is there, without waiting
	s.write(t, `1 2 3`)
	if status, got, _ = s.readAll(t, "Wait", "0s", "Limit", "2"); status != 200 || got != "1\n2\n" {
		t.Fatalf("0s with limit: %d %q", status, got)
	}
	if status, got, _ = s.readAll(t, "Wait", "0"); status != 200 || got != "3\n" {
		t.Fatalf("0s: %d %q", status, got)
	}
	if status, got, took = s.readAll(t, "Wait", "0s"); status != 200 || got != "" || took > 3*time.Second {
		t.Fatalf("0s, empty: %d %q %s", status, got, took)
	}
	// Limit ends it before
	s.write(t, `4`)
	if _, got, took = s.readAll(t, "Wait", "30s", "Limit", "1"); got != "4\n" || took > 5*time.Second {
		t.Fatalf("limit: %q %s", got, took)
	}
}

// A message is sent when it arrives, not when the time is over.
func TestReadWaitStreams(t *testing.T) {
	s := newReadServer(t)
	s.write(t, `1`)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	res, err := s.read(ctx, nil, "Wait", "1m")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	line, err := bufio.NewReader(res.Body).ReadString('\n')
	if err != nil || line != "1\n" {
		t.Fatalf("%q %v", line, err)
	}
}

func TestReadWaitValidation(t *testing.T) {
	s := newReadServer(t)
	s.write(t, `1`)
	for _, value := range []string{"20", "soon", "-1s", "1d", "20 s"} {
		status, body, _ := s.readAll(t, "Wait", value)
		if status != 400 || !strings.Contains(body, `"code":"invalid_wait"`) || !strings.Contains(body, `"hint"`) {
			t.Errorf("%q: %d %s", value, status, body)
		}
	}
	if _, got, _ := s.readAll(t, "Wait", "0s"); got != "1\n" {
		t.Fatalf("an invalid read took the message: %q", got)
	}
	for value, want := range map[string]time.Duration{"20s": 20 * time.Second, "5m": maxReadWait, "100h": maxReadWait, " 1s ": time.Second} {
		r := httptest.NewRequest("GET", "/", nil)
		r.Header.Set("Wait", value)
		if wait, set, invalid := readWait(r); wait != want || !set || invalid != nil {
			t.Errorf("%q: %s %v %v", value, wait, set, invalid)
		}
	}
}
