package queue

import (
	"bufio"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// Each queue is one file of the data directory, <sha256 of its name>.queue: a
// log of records, that is rewritten with only what is alive when it has too
// much garbage. A record is
//
//	length  uint32, of what follows crc
//	crc     uint32, Castagnoli, of what follows
//	kind    byte
//	id      uint64, of the message
//	data
//
// in little endian. The first one is the header.
const (
	recordHeader    = 'H' // id: the next one to use. data: logHeader
	recordWrite     = 'W' // data: the message, as it was sent
	recordDelivered = 'T' // data: uint32, times taken with ack
	recordDone      = 'D' // the message is not in the queue any more
)

const (
	logVersion = 1
	logSuffix  = ".queue"
	tmpSuffix  = ".tmp"

	recordOverhead = 4 + 4 + 1 + 8
	maxRecordData  = 1 << 30

	// flushSize is the most that waits in memory for the next flush.
	flushSize = 64 << 10

	// minGarbage is the least garbage worth compacting.
	minGarbage = 1 << 20
)

var (
	// syncInterval is how often what changed is synced. Not constant for
	// tests.
	syncInterval = time.Second

	crcTable = crc32.MakeTable(crc32.Castagnoli)

	// diskSlots limits the queues synced at once: each uses a thread.
	diskSlots = make(chan struct{}, 16)

	errMessageTooLarge = errors.New("message too large")
	errRemoving        = errors.New("the queue is being deleted")
	errNoHeader        = errors.New("the header is missing or damaged")
)

type logHeader struct {
	Version int       `json:"version"`
	Name    string    `json:"name"`
	Created time.Time `json:"created"`
	Writes  int64     `json:"writes"`
	Reads   int64     `json:"reads"`
}

// disk is where a service saves its queues.
type disk struct {
	dir        string
	syncWrites bool
	lock       *os.File
}

// NewDiskService returns a service whose queues are also saved in dir, with
// the ones that are already there.
//
// What Commit or Ack have confirmed survives the death of the process. The
// operating system may still lose the last second, unless syncWrites is set:
// then they wait for the disk. A message taken and not settled is again in
// its queue.
func NewDiskService(dir string, syncWrites bool) (*MemoryService, error) {

	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	lock, err := lockDir(dir)
	if err != nil {
		return nil, fmt.Errorf("data directory '%s' is in use: %w", dir, err)
	}

	m := NewMemoryService()
	m.disk = &disk{dir: dir, syncWrites: syncWrites, lock: lock}
	if err := m.disk.load(m.Queues); err != nil {
		lock.Close()
		return nil, err
	}
	return m, nil
}

// Close saves everything and leaves dir. Do not use the service afterwards.
func (m *MemoryService) Close() error {

	m.changing.Lock()
	defer m.changing.Unlock()

	if m.disk == nil {
		return nil
	}
	var failed error
	for name, q := range m.Queues {
		if err := q.(*MemoryQueue).closeLog(); err != nil {
			failed = fmt.Errorf("save queue '%s': %w", name, err)
		}
	}
	m.disk.lock.Close()
	return failed
}

func (d *disk) path(name string) string {
	hash := sha256.Sum256([]byte(name))
	return filepath.Join(d.dir, hex.EncodeToString(hash[:])+logSuffix)
}

func (d *disk) load(queues map[string]Queue) error {
	entries, err := os.ReadDir(d.dir)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		path := filepath.Join(d.dir, entry.Name())
		if strings.HasSuffix(path, logSuffix+tmpSuffix) {
			os.Remove(path) // a rewrite that did not finish
			continue
		}
		if !strings.HasSuffix(path, logSuffix) {
			continue
		}
		q, err := loadQueue(path)
		if err == errNoHeader {
			// nobody knows whose it is: the other queues must work
			log.Printf("ERROR: load '%s': %v. It is ignored", path, err)
			continue
		}
		if err != nil {
			return fmt.Errorf("load '%s': %w", path, err)
		}
		if path != d.path(q.log.name) {
			return fmt.Errorf("load '%s': it is the file of another queue", path)
		}
		q.log.syncWrites = d.syncWrites
		queues[q.log.name] = q
	}
	return nil
}

func (d *disk) create(name string, q *MemoryQueue) error {
	l := &diskLog{path: d.path(name), name: name, syncWrites: d.syncWrites}
	header := l.header(q)
	size, err := writeFile(l.path+tmpSuffix, func(w io.Writer) error {
		_, err := w.Write(header)
		return err
	})
	if err == nil {
		err = os.Rename(l.path+tmpSuffix, l.path)
	}
	if err != nil {
		os.Remove(l.path + tmpSuffix)
		return err
	}
	syncDir(d.dir)
	l.size = size
	q.log = l
	return nil
}

// writeFile creates (or replaces) a file and syncs it.
func writeFile(path string, write func(io.Writer) error) (size int64, err error) {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0600)
	if err != nil {
		return 0, err
	}
	defer f.Close()
	w := bufio.NewWriterSize(f, flushSize)
	if err := write(w); err != nil {
		return 0, err
	}
	if err := w.Flush(); err != nil {
		return 0, err
	}
	if err := f.Sync(); err != nil {
		return 0, err
	}
	return f.Seek(0, io.SeekCurrent)
}

// syncDir makes creations, renames and deletions in dir last. Not every
// system can.
func syncDir(dir string) {
	if f, err := os.Open(dir); err == nil {
		f.Sync()
		f.Close()
	}
}

// diskLog is the file of a queue. It is guarded by the mutex of the queue.
type diskLog struct {
	path       string
	name       string
	syncWrites bool

	file  *os.File // nil when it is closed: idle queues have no open files
	size  int64    // of what is written in the file
	buf   []byte   // what goes next
	alive int64    // how much of all that is of messages in the queue

	dirty     bool // something is not synced
	scheduled bool // backgroundSync will run
	rewrite   bool // the file is not reliable
}

func appendRecord(buf []byte, kind byte, id uint64, data []byte) []byte {
	start := len(buf)
	buf = binary.LittleEndian.AppendUint32(buf, uint32(1+8+len(data)))
	buf = append(buf, 0, 0, 0, 0)
	buf = append(buf, kind)
	buf = binary.LittleEndian.AppendUint64(buf, id)
	buf = append(buf, data...)
	binary.LittleEndian.PutUint32(buf[start+4:], crc32.Checksum(buf[start+8:], crcTable))
	return buf
}

func (l *diskLog) header(q *MemoryQueue) []byte {
	data, _ := json.Marshal(logHeader{
		Version: logVersion,
		Name:    l.name,
		Created: q.Created,
		Writes:  q.Writes,
		Reads:   q.Reads - int64(len(q.taken)),
	})
	return appendRecord(nil, recordHeader, q.nextId, data)
}

func (l *diskLog) write(id uint64, data []byte) error {
	if len(data) > maxRecordData {
		return errMessageTooLarge
	}
	start := len(l.buf)
	l.buf = appendRecord(l.buf, recordWrite, id, data)
	if len(l.buf) >= flushSize {
		if err := l.flush(); err != nil {
			l.buf = l.buf[:start]
			return err
		}
	}
	l.dirty = true
	l.alive += int64(recordOverhead + len(data))
	return nil
}

func (l *diskLog) delivered(i item) {
	l.buf = appendDelivered(l.buf, i)
	l.dirty = true
}

func appendDelivered(buf []byte, i item) []byte {
	return appendRecord(buf, recordDelivered, i.id, binary.LittleEndian.AppendUint32(nil, uint32(i.deliveries)))
}

func (l *diskLog) done(i item) {
	l.buf = appendRecord(l.buf, recordDone, i.id, nil)
	l.dirty = true
	l.alive -= int64(recordOverhead + len(i.data))
}

func (l *diskLog) open() (err error) {
	if l.file == nil {
		l.file, err = os.OpenFile(l.path, os.O_RDWR, 0)
		if err != nil {
			l.file = nil
		}
	}
	return err
}

func (l *diskLog) close() {
	if l.file != nil {
		l.file.Close()
		l.file = nil
	}
}

// flush hands buf over to the operating system. If it fails, buf stays and
// the next flush writes it again in the same place.
func (l *diskLog) flush() error {
	if len(l.buf) == 0 {
		return nil
	}
	if err := l.open(); err != nil {
		return err
	}
	if _, err := l.file.WriteAt(l.buf, l.size); err != nil {
		l.file.Truncate(l.size)
		return err
	}
	l.size += int64(len(l.buf))
	l.buf = l.buf[:0]
	if cap(l.buf) > 2*flushSize {
		l.buf = nil
	}
	return nil
}

func (l *diskLog) garbage() int64 {
	return l.size + int64(len(l.buf)) - l.alive
}

func (l *diskLog) needsCompact() bool {
	return l.rewrite || l.garbage() > minGarbage && l.garbage() > l.alive
}

func (m *MemoryQueue) Commit() error {
	m.mutex.Lock()
	if m.log == nil || !m.log.syncWrites {
		defer m.mutex.Unlock()
		if m.log == nil {
			return nil
		}
		return m.log.flush()
	}
	m.mutex.Unlock()
	return m.sync()
}

// sync returns when everything until now is in the disk. Calls that wait for
// another one find their work done.
func (m *MemoryQueue) sync() error {
	m.syncing.Lock()
	defer m.syncing.Unlock()
	return m.syncLocked()
}

func (m *MemoryQueue) closeLog() error {
	m.syncing.Lock()
	defer m.syncing.Unlock()
	err := m.syncLocked()
	m.mutex.Lock()
	defer m.mutex.Unlock()
	if m.log != nil {
		m.log.close()
		m.log = nil
	}
	return err
}

// syncLocked needs syncing.
func (m *MemoryQueue) syncLocked() error {

	m.mutex.Lock()
	l := m.log
	if l == nil || !l.dirty {
		m.mutex.Unlock()
		return nil
	}
	err := l.flush()
	if err == nil {
		err = l.open()
	}
	if err != nil {
		m.mutex.Unlock()
		return err
	}
	file := l.file // only who has syncing closes it
	l.dirty = false
	m.mutex.Unlock()

	if err = file.Sync(); err != nil {
		m.mutex.Lock()
		// the system may have dropped what it could not write, and say that
		// the next sync is right
		l.dirty, l.rewrite = true, true
		m.mutex.Unlock()
	}
	return err
}

// scheduleSync needs mutex.
func (m *MemoryQueue) scheduleSync() {
	if !m.log.scheduled {
		m.log.scheduled = true
		time.AfterFunc(syncInterval, m.backgroundSync)
	}
}

// backgroundSync syncs and compacts the log, until there is nothing to do.
func (m *MemoryQueue) backgroundSync() {

	diskSlots <- struct{}{}
	defer func() { <-diskSlots }()

	m.syncing.Lock()
	defer m.syncing.Unlock()

	err := m.syncLocked()

	m.mutex.Lock()
	defer m.mutex.Unlock()
	if m.log == nil {
		return
	}
	if m.log.needsCompact() {
		m.mutex.Unlock()
		err = m.compact()
		m.mutex.Lock()
	}
	if err != nil && err != errRemoving {
		log.Printf("ERROR: save queue '%s': %v", m.log.name, err)
	}

	m.log.scheduled = false
	if m.log.dirty || m.log.rewrite {
		m.scheduleSync()
	} else {
		m.log.close()
		m.log.buf = nil
	}
}

// compact rewrites the log with only what is alive. The queue works
// meanwhile: what is added to the log is copied at the end. It needs syncing.
func (m *MemoryQueue) compact() error {

	m.mutex.Lock()
	l := m.log
	err := l.flush()
	if err == nil {
		err = l.open()
	}
	if err != nil {
		m.mutex.Unlock()
		return err
	}
	old, start := l.file, l.size
	header := l.header(m)
	items, given := m.alive()
	m.mutex.Unlock()
	sortById(given)

	tmp := l.path + tmpSuffix
	defer os.Remove(tmp) // when it fails

	copied := start
	copyNew := func(w io.Writer) error { // of what the queue has written since start
		m.mutex.Lock()
		end := l.size
		m.mutex.Unlock()
		_, err := io.Copy(w, io.NewSectionReader(old, copied, end-copied))
		copied = end
		return err
	}
	size, err := writeFile(tmp, func(w io.Writer) error {
		if _, err := w.Write(header); err != nil {
			return err
		}
		buf := []byte{}
		for _, i := range items {
			if m.removing.Load() {
				return errRemoving
			}
			buf = appendRecord(buf[:0], recordWrite, i.id, i.data)
			if i.deliveries > 0 {
				buf = appendDelivered(buf, i)
			}
			if _, err := w.Write(buf); err != nil {
				return err
			}
		}
		return copyNew(w)
	})
	if err != nil {
		return err
	}

	// The little that is left, with the queue stopped. It is dirty, so it
	// will be synced.
	m.mutex.Lock()
	defer m.mutex.Unlock()
	if err := l.flush(); err != nil {
		return err
	}
	if copied < l.size {
		f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_APPEND, 0)
		if err != nil {
			return err
		}
		n, err := io.Copy(f, io.NewSectionReader(old, copied, l.size-copied))
		if closeErr := f.Close(); err == nil {
			err = closeErr
		}
		if err != nil {
			return err
		}
		size += n
	}
	l.close() // not every system renames open files
	if err := os.Rename(tmp, l.path); err != nil {
		return err
	}
	syncDir(filepath.Dir(l.path))
	l.size = size
	l.rewrite = false
	return nil
}

// alive returns the messages of the queue, the ones taken too. given are the
// first of them: sort them by id, the rest are in order and after these. It
// needs mutex.
func (m *MemoryQueue) alive() (items, given []item) {
	items = make([]item, 0, len(m.taken)+len(m.returned)+m.items.length)
	for _, t := range m.taken {
		items = append(items, t.item)
	}
	items = append(items, m.returned...)
	given = items
	for _, block := range m.items.blocks {
		items = append(items, block...)
	}
	return items, given
}

func sortById(items []item) {
	sort.Slice(items, func(i, j int) bool { return items[i].id < items[j].id })
}

// remove deletes the file. The queue still works, only in memory, for the
// clients that are using it.
func (m *MemoryQueue) remove() error {

	m.removing.Store(true) // compact, if it is running, gives up
	defer m.removing.Store(false)
	m.syncing.Lock()
	defer m.syncing.Unlock()
	m.mutex.Lock()
	defer m.mutex.Unlock()

	if m.log != nil {
		m.log.close()
		if err := os.Remove(m.log.path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		syncDir(filepath.Dir(m.log.path))
		m.log = nil
	}
	for _, t := range m.taken {
		if t.timer != nil {
			t.timer.Stop() // it would keep the queue in memory
		}
	}
	return nil
}

// loadQueue reads the file of a queue. It drops an incomplete end, what the
// last write leaves when the process or the system die.
func loadQueue(path string) (*MemoryQueue, error) {

	f, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	fileSize := info.Size()

	q := NewMemoryQueue()
	l := &diskLog{path: path}
	q.log = l

	items := []item{}
	index := map[uint64]int{} // id -> position in items
	r := bufio.NewReaderSize(f, 1<<20)
	prefix := [8]byte{}
	damaged := 0
	for offset := int64(0); offset+int64(len(prefix)) <= fileSize; {
		if _, err := io.ReadFull(r, prefix[:]); err != nil {
			return nil, err
		}
		length := int64(binary.LittleEndian.Uint32(prefix[:]))
		offset += int64(len(prefix))
		if length < 1+8 || length > 1+8+maxRecordData || offset+length > fileSize {
			break
		}
		record := make([]byte, length)
		if _, err := io.ReadFull(r, record); err != nil {
			return nil, err
		}
		offset += length
		if crc32.Checksum(record, crcTable) != binary.LittleEndian.Uint32(prefix[4:]) {
			damaged++ // maybe only this one
			continue
		}
		kind, id, data := record[0], binary.LittleEndian.Uint64(record[1:]), record[9:]
		if l.size == 0 && kind != recordHeader {
			break
		}
		l.size = offset

		position, exists := index[id]
		switch kind {
		case recordHeader:
			header := logHeader{}
			if err := json.Unmarshal(data, &header); err != nil {
				return nil, err
			}
			if header.Version != logVersion {
				return nil, fmt.Errorf("unknown version %d", header.Version)
			}
			l.name = header.Name
			q.Created, q.Writes, q.Reads, q.nextId = header.Created, header.Writes, header.Reads, id
		case recordWrite:
			index[id] = len(items)
			items = append(items, item{id: id, data: data})
			l.alive += int64(recordOverhead + len(data))
			// a compacted log counts in its header the ones it has
			if id >= q.nextId {
				q.nextId = id + 1
				q.Writes++
			}
		case recordDelivered:
			if exists && len(data) == 4 {
				items[position].deliveries = int(binary.LittleEndian.Uint32(data))
			}
		case recordDone:
			if exists {
				l.alive -= int64(recordOverhead + len(items[position].data))
				items[position].data = nil
				delete(index, id)
				q.Reads++
			}
		}
	}
	if l.size == 0 {
		return nil, errNoHeader
	}

	if lost := fileSize - l.size; lost > 0 || damaged > 0 {
		log.Printf("WARNING: queue '%s': %d damaged records, and %d bytes dropped at the end of %s", l.name, damaged, lost, path)
		if err := f.Truncate(l.size); err != nil {
			return nil, err
		}
	}

	for _, i := range items {
		if _, exists := index[i.id]; exists {
			q.items.push(i)
		}
	}
	if l.needsCompact() {
		q.scheduleSync()
	}
	return q, nil
}
