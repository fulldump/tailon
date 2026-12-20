package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/fulldump/tailon/holaidentity"
)

// Regression: DELETE /v1/queues/<name> answered 200 "delete queue" and kept
// the queue (the web console's delete did nothing).
func TestDeleteQueue(t *testing.T) {
	h := newIdentityHarness(t)
	a := userIdentity("project-a")
	b := userIdentity("project-b")

	h.expect(h.do(&a, "POST", "/v1/queues", `{"name":"jobs"}`), http.StatusCreated, "A creates jobs")
	h.expect(h.do(&b, "POST", "/v1/queues", `{"name":"jobs"}`), http.StatusCreated, "B creates jobs")
	h.expect(h.do(&a, "POST", "/v1/queues/jobs:write", `{"n":1}`), http.StatusNoContent, "A writes")

	h.expect(h.do(&a, "DELETE", "/v1/queues/jobs", ""), http.StatusNoContent, "A deletes jobs")
	rec := h.do(&a, "GET", "/v1/queues/jobs", "")
	h.expect(rec, http.StatusNotFound, "deleted queue")
	if names := queueNames(t, h.do(&a, "GET", "/v1/queues", "")); len(names) != 0 {
		t.Fatalf("expected no queues for A, got %v", names)
	}

	rec = h.do(&a, "DELETE", "/v1/queues/jobs", "")
	h.expect(rec, http.StatusNotFound, "delete again")
	if code := errorCode(t, rec); code != "queue_not_found" {
		t.Fatalf("expected queue_not_found, got %q", code)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
		t.Fatalf("expected JSON error, got Content-Type %q", ct)
	}

	// B's queue with the same name is untouched
	h.expect(h.do(&b, "GET", "/v1/queues/jobs", ""), http.StatusOK, "B still has jobs")

	// the name can be used again, and the new queue starts empty
	h.expect(h.do(&a, "POST", "/v1/queues", `{"name":"jobs"}`), http.StatusCreated, "A creates jobs again")
	rec = h.do(&a, "GET", "/v1/queues/jobs", "")
	h.expect(rec, http.StatusOK, "new jobs")
	if !strings.Contains(rec.Body.String(), `"len":0`) {
		t.Fatalf("expected an empty queue, got %s", rec.Body.String())
	}
}

// Regression: a reader that went away kept waiting on the empty queue and
// took (and lost) the next message. The web console aborts reads (timeout,
// "stop live"), so every abort ate a message.
func TestReadStopsWhenTheClientLeaves(t *testing.T) {
	h := newIdentityHarness(t)
	a := userIdentity("project-a")
	h.expect(h.do(&a, "POST", "/v1/queues", `{"name":"jobs"}`), http.StatusCreated, "A creates jobs")

	ctx, cancel := context.WithCancel(context.Background())
	req := httptest.NewRequest("GET", "/v1/queues/jobs:read", nil).WithContext(ctx)
	req.Header.Set(holaidentity.Header, h.glue.token(a))
	done := make(chan struct{})
	go func() {
		h.glue.ServeHTTP(httptest.NewRecorder(), req)
		close(done)
	}()

	time.Sleep(50 * time.Millisecond) // the reader waits on the empty queue
	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatalf("the read did not stop after the client left")
	}

	h.expect(h.do(&a, "POST", "/v1/queues/jobs:write", `{"n":1}`), http.StatusNoContent, "A writes")

	req = httptest.NewRequest("GET", "/v1/queues/jobs:read", nil)
	req.Header.Set(holaidentity.Header, h.glue.token(a))
	req.Header.Set("Limit", "1")
	rec := httptest.NewRecorder()
	h.glue.ServeHTTP(rec, req)
	h.expect(rec, http.StatusOK, "read")
	if got := strings.TrimSpace(rec.Body.String()); got != `{"n":1}` {
		t.Fatalf("expected the message for the next reader, got %q", got)
	}
	rec = h.do(&a, "GET", "/v1/queues/jobs", "")
	if !strings.Contains(rec.Body.String(), `"reads":1`) {
		t.Fatalf("expected exactly one read, got %s", rec.Body.String())
	}
}
