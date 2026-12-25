package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/fulldump/box"
	"github.com/fulldump/box/boxopenapi"
	"github.com/google/uuid"

	"github.com/fulldump/tailon/holaidentity"
	"github.com/fulldump/tailon/queue"
	"github.com/fulldump/tailon/statics"
)

func InjectQueueService(qs queue.Service) box.I {
	return func(next box.H) box.H {
		return func(ctx context.Context) {
			next(SetQueueService(ctx, qs))
		}
	}
}

const QueueServiceKey = "6c6b0b2a-6c5b-11ed-b52b-e78c8b06a360"

func SetQueueService(ctx context.Context, qs queue.Service) context.Context {
	return context.WithValue(ctx, QueueServiceKey, qs)
}

func GetQueueService(ctx context.Context) queue.Service {
	return ctx.Value(QueueServiceKey).(queue.Service)
}

type Client struct {
	Id        string    `json:"id"`
	ProjectId string    `json:"-"` // project owning Queue
	Queue     string    `json:"queue"`
	Start     time.Time `json:"start"`
	IP        string    `json:"IP"`
	Reads     int64     `json:"reads"`
	Writes    int64     `json:"writes"`
	mode      string    // "reader" or "writer" (not part of the API)
	stop      func()    // disconnects the client. Call it with activeClientsMutex
}

var activeClients = map[string]*Client{}
var activeClientsMutex = sync.RWMutex{}

// Build returns the service API. Wrap it with holaidentity's
// Verifier.Middleware: every /v1 endpoint requires a verified identity with
// a project, and queues are namespaced per project (see queue.Namespaced).
func Build(version, staticsDir string, qs queue.Service) *box.B {

	b := box.NewBox()

	v1 := b.Resource("/v1").
		WithInterceptors(RequireProject)

	v1.Resource("/clients").
		WithActions(
			box.Get(func(ctx context.Context, w http.ResponseWriter) map[string]*Client {

				response := map[string]*Client{}
				project := projectId(ctx)

				activeClientsMutex.RLock()
				for k, v := range activeClients {
					if v.ProjectId != project {
						continue
					}
					response[k] = v
				}

				defer func() {
					activeClientsMutex.RUnlock()
				}()

				return response
			}).WithName("ListClients"),
		)

	v1.Resource("/queues").
		WithInterceptors(
			InjectQueueService(qs),
			ScopeQueuesToProject,
		).
		WithActions(
			box.Get(ListQueues),
			box.Post(CreateQueue).WithInterceptors(RequireOwner),
		)

	v1.Resource("/queues/{queue_id}").
		WithActions(
			box.Get(RetrieveQueue),
			box.Delete(DeleteQueue).WithInterceptors(RequireOwner),
			// reading consumes messages: it is a mutation
			box.Action(Read).WithInterceptors(RequireOwner),
			box.ActionPost(Write).WithInterceptors(RequireOwner),
			box.ActionPost(Ack).WithInterceptors(RequireOwner),
			box.ActionPost(Nack).WithInterceptors(RequireOwner),
		)

	b.Resource("/release").
		WithActions(box.Get(func() string {
			return version
		}).WithName("GetRelease"),
		)

	b.Resource("/me").
		WithInterceptors(RequireIdentity).
		WithActions(box.Get(GetMe).WithName("GetMe"))

	// Openapi automatic spec
	b.Handle("GET", "/openapi.json", func(w http.ResponseWriter) {
		e := json.NewEncoder(w)
		e.SetIndent("", "    ")
		e.Encode(boxopenapi.Spec(b))
	}).WithName("OpenApi")

	// Mount statics
	b.Resource("/*").
		WithActions(
			box.Get(statics.ServeStatics(staticsDir)).WithName("serveStatics"),
		)

	return b
}

func ListQueues(ctx context.Context) ([]string, error) {
	s := GetQueueService(ctx)
	return s.ListQueues()
}

type CreateQueueInput struct {
	Name string `json:"name"`
}

func CreateQueue(ctx context.Context, input CreateQueueInput, w http.ResponseWriter) (any, error) {

	s := GetQueueService(ctx)

	_, err := s.CreateQueue(input.Name)
	if errors.Is(err, queue.ErrInvalidQueueName) {
		return errorBody(w, holaidentity.Error{
			Status:  http.StatusBadRequest,
			Code:    "invalid_queue_name",
			Message: err.Error(),
		}), nil
	}
	if errors.Is(err, queue.ErrQueueExists) {
		return errorBody(w, holaidentity.Error{
			Status:  http.StatusConflict,
			Code:    "queue_exists",
			Message: fmt.Sprintf("queue '%s' already exists in this project", input.Name),
			Hint:    "use the existing queue, or choose another name",
		}), nil
	}
	if err != nil {
		return nil, err
	}

	w.WriteHeader(http.StatusCreated)

	return nil, nil
}

// errorBody sends e's status and returns the uniform hola.cloud error body
// for box to serialize. Returning it as a value (not as an error) keeps the
// status: an error would make the error interceptor answer 500.
func errorBody(w http.ResponseWriter, e holaidentity.Error) map[string]holaidentity.Error {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(e.Status)
	return map[string]holaidentity.Error{"error": e}
}

// DeleteQueue removes a queue of the caller's project with its pending
// messages: 204, or 404 queue_not_found.
func DeleteQueue(ctx context.Context, w http.ResponseWriter) error {

	queueName := box.GetUrlParameter(ctx, "queue_id")

	err := GetQueueService(ctx).DeleteQueue(queueName)
	if errors.Is(err, queue.ErrQueueNotFound) {
		holaidentity.WriteError(w, errQueueNotFound(queueName))
		return nil
	}
	if err != nil {
		return err
	}

	w.WriteHeader(http.StatusNoContent)
	return nil
}

func errQueueNotFound(name string) holaidentity.Error {
	return holaidentity.Error{
		Status:  http.StatusNotFound,
		Code:    "queue_not_found",
		Message: fmt.Sprintf("queue '%s' does not exist in this project", name),
	}
}

func RetrieveQueue(ctx context.Context, w http.ResponseWriter) (map[string]any, error) {

	queueName := box.GetUrlParameter(ctx, "queue_id")

	s := GetQueueService(ctx)

	result := map[string]any{
		"name": queueName,
	}

	q, err := s.GetQueue(queueName)
	if err != nil {
		w.WriteHeader(http.StatusNotFound) // todo: check required!!
		return nil, err
	}

	if memq, ok := q.(*queue.MemoryQueue); ok {
		result["len"], result["writes"], result["reads"] = memq.Stats()
		result["reserved"] = memq.Reserved()
	}

	return result, nil
}

func Write(ctx context.Context, w http.ResponseWriter, r *http.Request) error {

	queueName := box.GetUrlParameter(ctx, "queue_id")

	// done when the project is purged (not when the client goes: what it
	// sent is still written)
	purged, cancel := context.WithCancel(context.Background())
	defer cancel()

	c := &Client{
		Id:        uuid.New().String(),
		ProjectId: projectId(ctx),
		Queue:     queueName,
		Start:     time.Now(),
		IP:        r.RemoteAddr,
		Reads:     0,
		Writes:    0,
		mode:      "writer",
		stop: func() {
			cancel()
			// stop waiting for the rest of the body
			http.NewResponseController(w).SetReadDeadline(time.Now())
		},
	}

	activeClientsMutex.Lock()
	activeClients[c.Id] = c
	activeClientsMutex.Unlock()
	defer func() {
		activeClientsMutex.Lock()
		delete(activeClients, c.Id)
		activeClientsMutex.Unlock()
	}()

	// duplicated code:
	s := GetQueueService(ctx)
	q, err := s.GetQueue(queueName)
	if err != nil {
		w.WriteHeader(http.StatusNotFound) // todo: check required!!
		return err
	}

	j := json.NewDecoder(r.Body)

	for {
		message := queue.JSON{}

		err := j.Decode(&message)
		if err == nil {
			err = q.WriteContext(purged, message)
		}
		if err != nil {
			// what came before is written, whatever this is
			if commitErr := q.Commit(); commitErr != nil && err == io.EOF {
				err = commitErr
			}
		}
		if purged.Err() != nil {
			holaidentity.WriteError(w, errQueueNotFound(queueName))
			return nil
		}
		if err == io.EOF {
			return nil // all is ok
		}
		if err != nil {
			return err // some error decoding or writing to the queue
		}

		c.Writes++
	}

}

// maxReadWait is the longest Wait of a read: a longer one counts as this.
const maxReadWait = 5 * time.Minute

// maxReadBody is the most that a read discards of its (meaningless) body.
const maxReadBody = 64 << 10

// readWait parses the Wait header, a Go duration ("20s"): the total time of
// the read. set is false without the header.
func readWait(r *http.Request) (wait time.Duration, set bool, invalid *holaidentity.Error) {
	value := strings.TrimSpace(r.Header.Get("Wait"))
	if value == "" {
		return 0, false, nil
	}
	wait, err := time.ParseDuration(value)
	if err != nil || wait < 0 {
		return 0, false, &holaidentity.Error{
			Status:  http.StatusBadRequest,
			Code:    "invalid_wait",
			Message: fmt.Sprintf("invalid Wait header %.40q", value),
			Hint:    "use a duration with its unit, for example 'Wait: 20s' or 'Wait: 500ms'; 'Wait: 0s' reads only what is already in the queue",
		}
	}
	if wait > maxReadWait {
		wait = maxReadWait
	}
	return wait, true, nil
}

// Limits of the Ack header.
const (
	minReadAck = time.Second
	maxReadAck = 12 * time.Hour
)

// readAck parses the Ack header, a Go duration ("30s"): how long the messages
// of the read are reserved. 0 without the header.
func readAck(r *http.Request) (ack time.Duration, invalid *holaidentity.Error) {
	values := r.Header.Values("Ack")
	if len(values) == 0 {
		return 0, nil
	}
	value := strings.TrimSpace(values[0])
	ack, err := time.ParseDuration(value)
	if err != nil || len(values) > 1 || ack < minReadAck || ack > maxReadAck {
		return 0, &holaidentity.Error{
			Status:  http.StatusBadRequest,
			Code:    "invalid_ack",
			Message: fmt.Sprintf("invalid Ack header %.40q", value),
			Hint:    "use a duration between 1s and 12h, for example 'Ack: 30s'",
		}
	}
	return ack, nil
}

// reservedMessage is each line of a read with Ack.
type reservedMessage struct {
	Receipt    string     `json:"receipt"`
	Deliveries int        `json:"deliveries"`
	Message    queue.JSON `json:"message"`
}

// Read sends messages, one per line, as they arrive. It ends after Limit
// messages (default 1000) or, with the Wait header, when that time is over:
// 200 with what it has sent, which may be nothing.
//
// A message is delivered once it is written to the connection. If the client
// is known to be gone, or the write fails, it goes back to the front of the
// queue. One written just before the server notices that the client has left
// is lost.
//
// With the Ack header messages are only reserved, for that time: they go back
// to the front of the queue unless their receipt is sent to :ack. They also go
// back if the client leaves before the end of the read.
func Read(ctx context.Context, w http.ResponseWriter, r *http.Request) error {

	queueName := box.GetUrlParameter(ctx, "queue_id")

	wait, hasWait, invalid := readWait(r)
	if invalid != nil {
		holaidentity.WriteError(w, *invalid)
		return nil
	}

	ack, invalid := readAck(r)
	if invalid != nil {
		holaidentity.WriteError(w, *invalid)
		return nil
	}

	// done when the client goes or the project is purged
	reading, cancel := context.WithCancel(r.Context())
	defer cancel()

	c := &Client{
		Id:        uuid.New().String(),
		ProjectId: projectId(ctx),
		Queue:     queueName,
		Start:     time.Now(),
		IP:        r.RemoteAddr,
		Reads:     0,
		Writes:    0,
		mode:      "reader",
		stop:      cancel,
	}

	activeClientsMutex.Lock()
	activeClients[c.Id] = c
	activeClientsMutex.Unlock()
	defer func() {
		activeClientsMutex.Lock()
		delete(activeClients, c.Id)
		activeClientsMutex.Unlock()
	}()

	// duplicated code:
	s := GetQueueService(ctx)
	q, err := s.GetQueue(queueName)
	if err != nil {
		w.WriteHeader(http.StatusNotFound) // todo: check required!!
		return err
	}

	// get limit
	limit := 1000 // Default limit
	if l, err := strconv.Atoi(r.Header.Get("Limit")); err == nil {
		limit = l
	}

	// net/http does not notice that the client left while there is a body to
	// read
	if r.ContentLength > 0 && r.ContentLength <= maxReadBody {
		io.Copy(io.Discard, r.Body)
	}

	// waiting is done when reading is, or when Wait is over
	waiting := reading
	if hasWait {
		var stop context.CancelFunc
		waiting, stop = context.WithTimeout(reading, wait)
		defer stop()
		w.WriteHeader(http.StatusOK) // also without messages
	}

	// A reader that went away (closed the connection, aborted the fetch)
	// must stop waiting: otherwise it would take the next message and lose it.
	take := func() (queue.Message, error) { return q.Take(waiting, c.Id, ack) }
	if hasWait && wait == 0 {
		take = func() (queue.Message, error) {
			if message, ok := q.TryTake(c.Id, ack); ok {
				return message, nil
			}
			return queue.Message{}, context.DeadlineExceeded
		}
	}

	for limit > 0 {
		limit--

		if r.Close {
			fmt.Println("CLOSED!!")
			break
		}

		message, err := take()
		if err != nil {
			if reading.Err() != nil {
				q.Release(c.Id) // the client is gone
				return nil
			}
			if waiting.Err() != nil || errors.Is(err, context.DeadlineExceeded) {
				return nil // Wait is over
			}
			return err // some error reading queue
		}

		data := message.Data
		if ack > 0 {
			data, err = encodeReserved(message)
		}
		if err != nil || reading.Err() != nil || sendMessage(w, data) != nil {
			q.Release(c.Id)
			return err // or the client is gone
		}
		if ack == 0 {
			q.Done(message)
		}

		c.Reads++
	}

	return nil
}

// encodeReserved returns the line of a message, without its end.
func encodeReserved(message queue.Message) (queue.JSON, error) {
	line := &bytes.Buffer{}
	e := json.NewEncoder(line)
	e.SetEscapeHTML(false)
	err := e.Encode(reservedMessage{
		Receipt:    message.Receipt,
		Deliveries: message.Deliveries,
		Message:    message.Data,
	})
	return bytes.TrimSuffix(line.Bytes(), []byte("\n")), err
}

// sendMessage writes a message to the connection, not just to its buffer.
func sendMessage(w http.ResponseWriter, message queue.JSON) error {
	if _, err := w.Write(message); err != nil {
		return err
	}
	if _, err := w.Write([]byte("\n")); err != nil {
		return err
	}
	err := http.NewResponseController(w).Flush()
	if errors.Is(err, http.ErrNotSupported) {
		return nil
	}
	return err
}

// maxReceiptsBody is the longest body of Ack and Nack: more than enough for
// all the messages that a queue can have reserved.
const maxReceiptsBody = 1 << 20

// Ack removes from the queue the messages of the given receipts:
//
//	{"receipts": ["…"]} -> 200 {"acked": 1, "unknown": []}
//
// unknown are the receipts that are not valid, or not any more: their
// messages went back to the queue, or were already acknowledged.
func Ack(ctx context.Context, w http.ResponseWriter, r *http.Request) (any, error) {
	return settle(ctx, w, r, "acked", queue.Queue.Ack)
}

// Nack is Ack that gives the messages back to the front of the queue.
func Nack(ctx context.Context, w http.ResponseWriter, r *http.Request) (any, error) {
	return settle(ctx, w, r, "nacked", queue.Queue.Nack)
}

func settle(ctx context.Context, w http.ResponseWriter, r *http.Request, counter string,
	do func(q queue.Queue, receipts []string) (n int, unknown []string, err error)) (any, error) {

	queueName := box.GetUrlParameter(ctx, "queue_id")

	q, err := GetQueueService(ctx).GetQueue(queueName)
	if errors.Is(err, queue.ErrQueueNotFound) {
		return errorBody(w, errQueueNotFound(queueName)), nil
	}
	if err != nil {
		return nil, err
	}

	input := struct {
		Receipts []string `json:"receipts"`
	}{}
	err = json.NewDecoder(http.MaxBytesReader(w, r.Body, maxReceiptsBody)).Decode(&input)
	if err != nil || len(input.Receipts) == 0 {
		return errorBody(w, holaidentity.Error{
			Status:  http.StatusBadRequest,
			Code:    "invalid_body",
			Message: `the body must be {"receipts": ["<receipt>", ...]}, at most 1 MiB`,
		}), nil
	}

	n, unknown, err := do(q, input.Receipts)
	if err != nil {
		return nil, err
	}
	return map[string]any{counter: n, "unknown": unknown}, nil
}
