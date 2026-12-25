package queue

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"time"
)

var (
	ErrQueueNotFound = errors.New("does not exist")
	ErrQueueExists   = errors.New("already exists")
)

type MemoryService struct {
	Queues      map[string]Queue // todo: replace by sync.Map
	QueuesMutex sync.RWMutex
}

func NewMemoryService() *MemoryService {
	return &MemoryService{
		Queues: map[string]Queue{},
	}
}

func (m *MemoryService) GetQueue(name string) (Queue, error) {

	m.QueuesMutex.RLock()
	defer m.QueuesMutex.RUnlock()

	q, exists := m.Queues[name]
	if !exists {
		return nil, fmt.Errorf("queue '%s' %w", name, ErrQueueNotFound)
	}

	return q, nil
}

func (m *MemoryService) ListQueues() ([]string, error) {

	m.QueuesMutex.RLock()
	defer m.QueuesMutex.RUnlock()

	result := []string{}

	for name := range m.Queues {
		result = append(result, name)
	}

	return result, nil
}

func (m *MemoryService) CreateQueue(name string) (Queue, error) {

	m.QueuesMutex.Lock()
	defer m.QueuesMutex.Unlock()

	if _, exists := m.Queues[name]; exists {
		return nil, fmt.Errorf("queue '%s' %w", name, ErrQueueExists)
	}

	q := NewMemoryQueue()
	m.Queues[name] = q

	return q, nil
}

func (m *MemoryService) DeleteQueue(name string) error {

	m.QueuesMutex.Lock()
	defer m.QueuesMutex.Unlock()

	if _, exists := m.Queues[name]; !exists {
		return fmt.Errorf("queue '%s' %w", name, ErrQueueNotFound)
	}

	delete(m.Queues, name)
	return nil
}

type MemoryQueue struct {
	Queue   chan JSON
	Writes  int64
	Reads   int64
	Created time.Time

	// returned holds the messages given back with Unread, in order. All of
	// them go before those in Queue. It needs no limit: a reader gives back
	// at most the message it has just taken.
	returned      []JSON
	returnedMutex sync.Mutex
	// wakeup tells a waiting reader that returned is not empty.
	wakeup chan struct{}
}

func NewMemoryQueue() *MemoryQueue {
	return &MemoryQueue{
		Queue:   make(chan JSON, 10*1000*1000),
		Created: time.Now(),
		wakeup:  make(chan struct{}, 1),
	}
}

// Stats returns the counters of the queue: messages pending (written and
// not read yet), written and read since it was created. Safe to call
// concurrently with readers and writers; it never touches the messages.
func (m *MemoryQueue) Stats() (pending int, writes, reads int64) {
	m.returnedMutex.Lock()
	returned := len(m.returned)
	m.returnedMutex.Unlock()
	return returned + len(m.Queue), atomic.LoadInt64(&m.Writes), atomic.LoadInt64(&m.Reads)
}

func (m *MemoryQueue) Write(item JSON) error {

	atomic.AddInt64(&m.Writes, 1)

	m.Queue <- item // todo: make it sync?

	return nil
}

// WriteContext is Write that gives up with ctx's error when ctx is done while
// the queue is full.
func (m *MemoryQueue) WriteContext(ctx context.Context, item JSON) error {

	select {
	case m.Queue <- item:
		atomic.AddInt64(&m.Writes, 1)
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (m *MemoryQueue) Read() (JSON, error) {
	return m.ReadContext(context.Background())
}

// ReadContext is Read that gives up with ctx's error when ctx is done before
// a message arrives, so a reader that went away does not take the next one.
func (m *MemoryQueue) ReadContext(ctx context.Context) (JSON, error) {

	for {
		// select chooses at random when several are ready
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if item, ok := m.TryRead(); ok {
			return item, nil
		}
		select {
		case item := <-m.Queue:
			return m.took(item), nil
		case <-m.wakeup:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
}

// TryRead is Read that does not wait: false when the queue is empty.
func (m *MemoryQueue) TryRead() (JSON, bool) {

	m.returnedMutex.Lock()
	item, ok := m.popReturned()
	m.returnedMutex.Unlock()
	if ok {
		atomic.AddInt64(&m.Reads, 1)
		return item, true
	}

	select {
	case item := <-m.Queue:
		return m.took(item), true
	default:
		return nil, false
	}
}

// Unread gives back a message that was read and could not be delivered: it is
// again the first one of the queue. It never blocks, not even when the queue
// is full. Messages that other readers took in the meantime are ahead of it.
func (m *MemoryQueue) Unread(item JSON) {

	m.returnedMutex.Lock()
	m.returned = append([]JSON{item}, m.returned...)
	m.wake()
	m.returnedMutex.Unlock()

	atomic.AddInt64(&m.Reads, -1)
}

// took returns the message to deliver after taking item from Queue: the first
// one given back meanwhile, if any, and then item goes after them.
func (m *MemoryQueue) took(item JSON) JSON {

	m.returnedMutex.Lock()
	if len(m.returned) > 0 {
		m.returned = append(m.returned, item)
		item, _ = m.popReturned()
	}
	m.returnedMutex.Unlock()

	atomic.AddInt64(&m.Reads, 1)

	return item
}

// popReturned needs returnedMutex. When something is left it wakes up another
// reader: wakeup holds one notice, whatever the number of messages.
func (m *MemoryQueue) popReturned() (JSON, bool) {
	if len(m.returned) == 0 {
		return nil, false
	}
	item := m.returned[0]
	m.returned = m.returned[1:]
	if len(m.returned) > 0 {
		m.wake()
	} else {
		m.returned = nil
	}
	return item, true
}

func (m *MemoryQueue) wake() {
	select {
	case m.wakeup <- struct{}{}:
	default:
	}
}
