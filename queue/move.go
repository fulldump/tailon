package queue

import (
	"bufio"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"os"
	"strings"
	"time"
)

// Copy is a queue at one moment, to take it to another service: its messages
// are the pending ones and the ones taken, as if the service had restarted.
type Copy struct {
	Created time.Time
	Writes  int64
	Reads   int64 // without the messages taken
	NextId  uint64

	items []item
}

func (m *MemoryQueue) Copy() *Copy {
	m.mutex.Lock()
	items, given := m.alive()
	c := &Copy{
		Created: m.Created.UTC().Round(0),
		Writes:  m.Writes,
		Reads:   m.Reads - int64(len(m.taken)),
		NextId:  m.nextId,
		items:   items,
	}
	m.mutex.Unlock()
	sortById(given)
	return c
}

// Len is the number of messages.
func (c *Copy) Len() int { return len(c.items) }

// Size is how many bytes NewReader has.
func (c *Copy) Size() int64 {
	size := int64(0)
	for _, i := range c.items {
		size += recordOverhead + int64(len(i.data))
		if i.deliveries > 0 {
			size += recordOverhead + 4
		}
	}
	return size
}

// NewReader reads the messages, with the records of a log and no header.
func (c *Copy) NewReader() io.Reader { return &copyReader{items: c.items} }

type copyReader struct {
	items   []item
	buf     []byte
	pending []byte // of buf
}

func (r *copyReader) Read(p []byte) (int, error) {
	if len(r.pending) == 0 {
		r.buf = r.buf[:0]
		for len(r.items) > 0 && len(r.buf) < flushSize {
			r.buf = appendItem(r.buf, r.items[0])
			r.items = r.items[1:]
		}
		if len(r.buf) == 0 {
			return 0, io.EOF
		}
		r.pending = r.buf
	}
	n := copy(p, r.pending)
	r.pending = r.pending[n:]
	return n, nil
}

func appendItem(buf []byte, i item) []byte {
	buf = appendRecord(buf, recordWrite, i.id, i.data)
	if i.deliveries > 0 {
		buf = appendDelivered(buf, i)
	}
	return buf
}

// importSuffix is of the files of an Import that is not committed. The
// service deletes them when it starts, as any other rewrite.
const importSuffix = ".import" + logSuffix + tmpSuffix

// Import adds queues to a service, all of them at once.
type Import struct {
	service *MemoryService
	names   []string
	queues  []*MemoryQueue
}

func (m *MemoryService) NewImport() *Import { return &Import{service: m} }

// Add prepares the queue called name with what c says and size bytes of r,
// the messages (see Copy.NewReader). Nobody sees it until Commit.
func (i *Import) Add(name string, c Copy, messages int, size int64, r io.Reader) error {
	if c.Writes < 0 || c.Reads < 0 {
		return errors.New("invalid counters")
	}
	q := NewMemoryQueue()
	q.Created, q.Writes, q.Reads, q.nextId = c.Created, c.Writes, c.Reads, c.NextId
	i.names, i.queues = append(i.names, name), append(i.queues, q)

	d := i.service.disk
	if d == nil {
		return q.receive(io.Discard, messages, size, r)
	}
	l := &diskLog{path: d.path(name), name: name, syncWrites: d.syncWrites}
	header := l.header(q)
	written, err := writeFile(importPath(l.path), func(w io.Writer) error {
		if _, err := w.Write(header); err != nil {
			return err
		}
		return q.receive(w, messages, size, r)
	})
	if err != nil {
		return err
	}
	l.size = written
	l.alive = 0
	for _, block := range q.items.blocks {
		for _, item := range block {
			l.alive += int64(recordOverhead + len(item.data))
		}
	}
	q.log = l
	return nil
}

func importPath(path string) string { return strings.TrimSuffix(path, logSuffix) + importSuffix }

// receive reads the messages into the queue, and writes them to w.
func (m *MemoryQueue) receive(w io.Writer, messages int, size int64, r io.Reader) error {
	br := bufio.NewReaderSize(r, flushSize)
	buf := []byte{}
	var last *item
	put := func() error {
		if last == nil {
			return nil
		}
		m.items.push(*last)
		buf = appendItem(buf[:0], *last)
		_, err := w.Write(buf)
		return err
	}
	for size > 0 {
		prefix := [8]byte{}
		if _, err := io.ReadFull(br, prefix[:]); err != nil {
			return noEOF(err)
		}
		length := int64(binary.LittleEndian.Uint32(prefix[:]))
		size -= int64(len(prefix)) + length
		if length < 1+8 || length > 1+8+maxRecordData || size < 0 {
			return errors.New("invalid length of a message")
		}
		record := make([]byte, length)
		if _, err := io.ReadFull(br, record); err != nil {
			return noEOF(err)
		}
		if crc32.Checksum(record, crcTable) != binary.LittleEndian.Uint32(prefix[4:]) {
			return errors.New("damaged message")
		}
		kind, id, data := record[0], binary.LittleEndian.Uint64(record[1:]), record[9:]
		switch {
		case kind == recordWrite && (last == nil || id > last.id) && id < m.nextId && json.Valid(data):
			if err := put(); err != nil {
				return err
			}
			last = &item{id: id, data: data}
		case kind == recordDelivered && last != nil && id == last.id && last.deliveries == 0 && len(data) == 4:
			last.deliveries = int(binary.LittleEndian.Uint32(data))
		default:
			return fmt.Errorf("message %d is not valid", id)
		}
	}
	if err := put(); err != nil {
		return err
	}
	if m.items.length != messages {
		return fmt.Errorf("%d messages, expected %d", m.items.length, messages)
	}
	return nil
}

func noEOF(err error) error {
	if err == io.EOF {
		return io.ErrUnexpectedEOF
	}
	return err
}

// Commit makes the queues visible. All of them belong to project, that must
// have none: otherwise it fails with ErrQueueExists.
func (i *Import) Commit(project string) error {
	m := i.service
	m.changing.Lock()
	defer m.changing.Unlock()

	if names, err := Namespaced(m, project).ListQueues(); err != nil {
		return err
	} else if len(names) > 0 {
		return ErrQueueExists
	}
	if m.disk != nil {
		for n, q := range i.queues {
			if err := os.Rename(importPath(q.log.path), q.log.path); err != nil {
				for _, q := range i.queues[:n] {
					os.Remove(q.log.path)
				}
				return err
			}
		}
		syncDir(m.disk.dir)
	}

	m.QueuesMutex.Lock()
	defer m.QueuesMutex.Unlock()
	for n, q := range i.queues {
		m.Queues[i.names[n]] = q
	}
	return nil
}

// Close deletes what was not committed.
func (i *Import) Close() {
	if d := i.service.disk; d != nil {
		for _, name := range i.names {
			os.Remove(importPath(d.path(name)))
		}
	}
}
