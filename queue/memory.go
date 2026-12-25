package queue

import (
	"container/list"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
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

	// changing serializes creations and deletions, whose disk work must not
	// block QueuesMutex.
	changing sync.Mutex
	disk     *disk // nil: only memory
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

	m.changing.Lock()
	defer m.changing.Unlock()

	if _, err := m.GetQueue(name); err == nil {
		return nil, fmt.Errorf("queue '%s' %w", name, ErrQueueExists)
	}

	q := NewMemoryQueue()
	if m.disk != nil {
		if err := m.disk.create(name, q); err != nil {
			return nil, fmt.Errorf("create queue '%s': %w", name, err)
		}
	}

	m.QueuesMutex.Lock()
	m.Queues[name] = q
	m.QueuesMutex.Unlock()

	return q, nil
}

// DeleteQueue removes the queue and its file. If it fails, the queue is still
// there.
func (m *MemoryService) DeleteQueue(name string) error {

	m.changing.Lock()
	defer m.changing.Unlock()

	q, err := m.GetQueue(name)
	if err != nil {
		return err
	}

	if mq, ok := q.(*MemoryQueue); ok {
		if err := mq.remove(); err != nil {
			return fmt.Errorf("delete queue '%s': %w", name, err)
		}
	}

	m.QueuesMutex.Lock()
	delete(m.Queues, name)
	m.QueuesMutex.Unlock()

	return nil
}

const (
	// maxMessages is how many messages a queue holds: then writes wait.
	maxMessages = 10 * 1000 * 1000

	// maxReserved is how many messages of a queue can be waiting for their
	// Ack: then reads with ack wait.
	maxReserved = 10 * 1000
)

// MemoryQueue has its messages in memory and, when it belongs to a disk
// service, also in a log.
type MemoryQueue struct {
	Writes  int64
	Reads   int64
	Created time.Time

	// MaxMessages and MaxReserved are the limits. Set them before using the
	// queue.
	MaxMessages int
	MaxReserved int

	mutex  sync.Mutex
	nextId uint64
	// items are the messages never taken, and returned the ones given back,
	// both by id. All of returned go before items.
	items    fifo
	returned []item
	taken    map[uint64]taken
	reserved int // how many of taken are waiting for their Ack
	// waiters are the *waiter that found nothing to take, in order.
	waiters list.List
	// room tells a waiting writer that items is not full.
	room chan struct{}

	log *diskLog // nil: only memory
	// syncing serializes what is slow in the disk: sync, compact and remove.
	// Lock it before mutex.
	syncing  sync.Mutex
	removing atomic.Bool
}

type item struct {
	id         uint64
	deliveries int
	data       JSON
}

// fifo grows without copying what it has: a queue can be very long.
type fifo struct {
	blocks [][]item
	length int
}

const fifoBlock = 256

func (f *fifo) push(i item) {
	last := len(f.blocks) - 1
	if last < 0 || len(f.blocks[last]) == cap(f.blocks[last]) {
		f.blocks = append(f.blocks, make([]item, 0, fifoBlock))
		last++
	}
	f.blocks[last] = append(f.blocks[last], i)
	f.length++
}

// pop needs that length is not 0.
func (f *fifo) pop() item {
	first := f.blocks[0]
	i := first[0]
	first[0] = item{} // the block outlives it
	f.blocks[0] = first[1:]
	if cap(first) == 1 {
		f.blocks[0] = nil
		f.blocks = f.blocks[1:]
	}
	f.length--
	return i
}

type taken struct {
	item
	reader  string
	receipt string      // empty without ack
	timer   *time.Timer // gives it back, nil without ack
}

type waiter struct {
	reader  string
	ack     time.Duration
	message chan Message
}

func NewMemoryQueue() *MemoryQueue {
	return &MemoryQueue{
		Created:     time.Now(),
		MaxMessages: maxMessages,
		MaxReserved: maxReserved,
		taken:       map[uint64]taken{},
		room:        make(chan struct{}, 1),
	}
}

// Stats returns the counters of the queue: messages pending (written and
// not read yet), written and read since it was created. Safe to call
// concurrently with readers and writers; it never touches the messages.
func (m *MemoryQueue) Stats() (pending int, writes, reads int64) {
	m.mutex.Lock()
	defer m.mutex.Unlock()
	return len(m.returned) + m.items.length, m.Writes, m.Reads
}

// Reserved returns how many messages are waiting for their Ack. They are not
// pending, and count as read.
func (m *MemoryQueue) Reserved() int {
	m.mutex.Lock()
	defer m.mutex.Unlock()
	return m.reserved
}

func (m *MemoryQueue) Write(data JSON) error {
	return m.WriteContext(context.Background(), data)
}

func (m *MemoryQueue) WriteContext(ctx context.Context, data JSON) error {

	for {
		m.mutex.Lock()
		if m.items.length < m.MaxMessages {
			err := m.push(data)
			m.signalRoom()
			m.mutex.Unlock()
			return err
		}
		m.mutex.Unlock()

		select {
		case <-m.room:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

// push needs mutex.
func (m *MemoryQueue) push(data JSON) error {
	if m.log != nil {
		if err := m.log.write(m.nextId, data); err != nil {
			return err
		}
		m.scheduleSync()
	}
	m.items.push(item{id: m.nextId, data: data})
	m.nextId++
	m.Writes++
	m.dispatch()
	return nil
}

// signalRoom needs mutex. room holds one notice, whatever the room: each
// writer that uses it tells the next one.
func (m *MemoryQueue) signalRoom() {
	if m.items.length < m.MaxMessages {
		select {
		case m.room <- struct{}{}:
		default:
		}
	}
}

func (m *MemoryQueue) Read() (JSON, error) {
	message, err := m.Take(context.Background(), "", 0)
	if err != nil {
		return nil, err
	}
	m.Done(message)
	return message.Data, nil
}

func (m *MemoryQueue) Take(ctx context.Context, reader string, ack time.Duration) (Message, error) {

	if err := ctx.Err(); err != nil {
		return Message{}, err
	}

	m.mutex.Lock()
	message, ok := m.take(reader, ack)
	if ok {
		m.mutex.Unlock()
		return message, nil
	}
	w := &waiter{reader: reader, ack: ack, message: make(chan Message, 1)}
	waiting := m.waiters.PushBack(w)
	m.mutex.Unlock()

	select {
	case message := <-w.message:
		return message, nil
	case <-ctx.Done():
	}

	m.mutex.Lock()
	defer m.mutex.Unlock()
	select {
	case message := <-w.message: // it has just arrived
		m.settle(message.id, message.Receipt, false)
	default:
		m.waiters.Remove(waiting)
	}
	return Message{}, ctx.Err()
}

func (m *MemoryQueue) TryTake(reader string, ack time.Duration) (Message, bool) {
	m.mutex.Lock()
	defer m.mutex.Unlock()
	return m.take(reader, ack)
}

// take needs mutex.
func (m *MemoryQueue) take(reader string, ack time.Duration) (Message, bool) {

	if ack > 0 && m.reserved >= m.MaxReserved {
		return Message{}, false
	}

	t := taken{reader: reader}
	switch {
	case len(m.returned) > 0:
		t.item = m.returned[0]
		m.returned[0] = item{} // the array outlives it
		m.returned = m.returned[1:]
		if len(m.returned) == 0 {
			m.returned = nil
		}
	case m.items.length > 0:
		t.item = m.items.pop()
		m.signalRoom()
	default:
		return Message{}, false
	}
	m.Reads++

	if ack > 0 {
		id, receipt := t.id, newReceipt(t.id)
		t.deliveries++
		t.receipt = receipt
		t.timer = time.AfterFunc(ack, func() {
			m.mutex.Lock()
			defer m.mutex.Unlock()
			m.settle(id, receipt, false)
		})
		m.reserved++
		if m.log != nil {
			m.log.delivered(t.item)
			m.scheduleSync()
		}
	}
	m.taken[t.id] = t

	return Message{Data: t.data, Receipt: t.receipt, Deliveries: t.deliveries, id: t.id}, true
}

// settle removes a taken message from the queue (done) or gives it back. It
// does nothing if the message is not taken, or was taken again with another
// receipt. It needs mutex.
func (m *MemoryQueue) settle(id uint64, receipt string, done bool) bool {

	t, ok := m.taken[id]
	if !ok || subtle.ConstantTimeCompare([]byte(t.receipt), []byte(receipt)) != 1 {
		return false
	}
	delete(m.taken, id)
	if t.timer != nil {
		t.timer.Stop()
		m.reserved--
	}

	if done {
		if m.log != nil {
			m.log.done(t.item)
			m.scheduleSync()
		}
	} else {
		m.Reads--
		i := sort.Search(len(m.returned), func(i int) bool { return m.returned[i].id > id })
		m.returned = append(m.returned, item{})
		copy(m.returned[i+1:], m.returned[i:])
		m.returned[i] = t.item
	}
	m.dispatch()
	return true
}

// dispatch gives messages to the readers that were waiting. Call it, with
// mutex, when there may be something new to take.
func (m *MemoryQueue) dispatch() {
	for e := m.waiters.Front(); e != nil && len(m.returned)+m.items.length > 0; {
		w, next := e.Value.(*waiter), e.Next()
		if message, ok := m.take(w.reader, w.ack); ok {
			w.message <- message
			m.waiters.Remove(e)
		}
		e = next
	}
}

func (m *MemoryQueue) Done(message Message) {
	m.mutex.Lock()
	defer m.mutex.Unlock()
	m.settle(message.id, message.Receipt, true)
	if m.log != nil {
		m.log.flush() // if it fails, scheduleSync tries again
	}
}

func (m *MemoryQueue) Release(reader string) {
	m.mutex.Lock()
	defer m.mutex.Unlock()
	released := []taken{}
	for _, t := range m.taken {
		if t.reader == reader {
			released = append(released, t)
		}
	}
	sort.Slice(released, func(i, j int) bool { return released[i].id < released[j].id })
	for _, t := range released {
		m.settle(t.id, t.receipt, false)
	}
}

func (m *MemoryQueue) Ack(receipts []string) (n int, unknown []string, err error) {
	return m.settleReceipts(receipts, true)
}

func (m *MemoryQueue) Nack(receipts []string) (n int, unknown []string, err error) {
	return m.settleReceipts(receipts, false)
}

func (m *MemoryQueue) settleReceipts(receipts []string, done bool) (n int, unknown []string, err error) {
	unknown = []string{}
	m.mutex.Lock()
	for _, receipt := range receipts {
		// taken without ack have no receipt: an empty one is never valid
		id, ok := receiptId(receipt)
		if ok && m.settle(id, receipt, done) {
			n++
		} else {
			unknown = append(unknown, receipt)
		}
	}
	m.mutex.Unlock()
	return n, unknown, m.Commit()
}

// newReceipt returns "<id>-<128 random bits>".
func newReceipt(id uint64) string {
	secret := make([]byte, 16)
	if _, err := rand.Read(secret); err != nil {
		panic(err) // the system has no randomness
	}
	return strconv.FormatUint(id, 10) + "-" + hex.EncodeToString(secret)
}

func receiptId(receipt string) (id uint64, ok bool) {
	prefix, _, ok := strings.Cut(receipt, "-")
	id, err := strconv.ParseUint(prefix, 10, 64)
	return id, ok && err == nil
}
