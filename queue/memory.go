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
}

func NewMemoryQueue() *MemoryQueue {
	return &MemoryQueue{
		Queue:   make(chan JSON, 10*1000*1000),
		Created: time.Now(),
	}
}

// Stats returns the counters of the queue: messages pending (written and
// not read yet), written and read since it was created. Safe to call
// concurrently with readers and writers; it never touches the messages.
func (m *MemoryQueue) Stats() (pending int, writes, reads int64) {
	return len(m.Queue), atomic.LoadInt64(&m.Writes), atomic.LoadInt64(&m.Reads)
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

	item := <-m.Queue

	atomic.AddInt64(&m.Reads, 1)

	return item, nil
}

// ReadContext is Read that gives up with ctx's error when ctx is done before
// a message arrives, so a reader that went away does not take the next one.
func (m *MemoryQueue) ReadContext(ctx context.Context) (JSON, error) {

	select {
	case item := <-m.Queue:
		atomic.AddInt64(&m.Reads, 1)
		return item, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}
