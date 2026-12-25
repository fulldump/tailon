package queue

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func openDisk(t testing.TB, dir string) (*MemoryService, string) {
	t.Helper()
	s, err := NewDiskService(dir, false)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s, dir
}

// crash opens a copy of dir, whose service has not been closed: what is left
// if the process is killed now.
func crash(t testing.TB, dir string) (copied string, s *MemoryService) {
	t.Helper()
	copied = t.TempDir()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		data, err := os.ReadFile(filepath.Join(dir, entry.Name()))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(copied, entry.Name()), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	s, _ = openDisk(t, copied)
	return copied, s
}

func getQueue(t testing.TB, s *MemoryService, name string) *MemoryQueue {
	t.Helper()
	q, err := s.GetQueue(name)
	if err != nil {
		t.Fatal(err)
	}
	return q.(*MemoryQueue)
}

func createQueue(t testing.TB, s *MemoryService, name string) *MemoryQueue {
	t.Helper()
	if _, err := s.CreateQueue(name); err != nil {
		t.Fatal(err)
	}
	return getQueue(t, s, name)
}

func expectMessages(t testing.TB, q Queue, want ...string) {
	t.Helper()
	for _, data := range want {
		if message, ok := q.TryTake("", 0); !ok || string(message.Data) != data {
			t.Fatalf("got %v %q, want %q", ok, message.Data, data)
		}
	}
	if message, ok := q.TryTake("", 0); ok {
		t.Fatalf("too many: %q", message.Data)
	}
}

func queueFiles(t testing.TB, dir string) []string {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(dir, "*"+logSuffix+"*"))
	if err != nil {
		t.Fatal(err)
	}
	return files
}

func TestDiskCrash(t *testing.T) {
	s, dir := openDisk(t, t.TempDir()+"/new/dir")
	q := createQueue(t, s, "project/jobs")
	createQueue(t, s, "project/empty")
	spaces := "{\n  \"text\": \"<ñ>\"\n}" // it is kept as it was sent
	q.Write(JSON(spaces))
	writeNumbers(t, q, 1, 6)
	reserve(t, q, spaces, 1)
	q.Ack([]string{reserve(t, q, "1", 1).Receipt})
	reserve(t, q, "2", 1)
	q.Nack([]string{reserve(t, q, "3", 1).Receipt})
	reserve(t, q, "3", 2)
	if data, _ := q.Read(); string(data) != "4" {
		t.Fatalf("got %s", data)
	}
	if err := q.Commit(); err != nil {
		t.Fatal(err)
	}

	dir, s = crash(t, dir)
	names, _ := s.ListQueues()
	if len(names) != 2 {
		t.Fatalf("queues: %v", names)
	}
	expectMessages(t, getQueue(t, s, "project/empty"))
	loaded := getQueue(t, s, "project/jobs")
	if pending, writes, reads := loaded.Stats(); pending != 4 || writes != 6 || reads != 2 {
		t.Fatalf("stats: %d %d %d", pending, writes, reads)
	}
	if !loaded.Created.Equal(q.Created) {
		t.Fatalf("created %s, want %s", loaded.Created, q.Created)
	}
	// with their deliveries
	first := reserve(t, loaded, spaces, 2)
	reserve(t, loaded, "2", 2)
	reserve(t, loaded, "3", 3)
	loaded.Ack([]string{first.Receipt})
	writeNumbers(t, loaded, 6, 7)

	// and now a clean one
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s, _ = openDisk(t, dir)
	expectMessages(t, getQueue(t, s, "project/jobs"), "2", "3", "5", "6")
}

// Whatever the byte where the last write was cut, or garbage after it, what
// was before is there, and the queue works.
func TestDiskTruncated(t *testing.T) {
	s, dir := openDisk(t, t.TempDir())
	q := createQueue(t, s, "jobs")
	writeNumbers(t, q, 0, 2)
	q.Commit()
	path := queueFiles(t, dir)[0]
	good, _ := os.ReadFile(path)
	last := appendRecord(nil, recordWrite, 2, []byte(`"last"`))

	damaged := append([]byte{}, last...)
	damaged[len(damaged)-1] ^= 1
	tails := [][]byte{damaged, make([]byte, 5000), []byte(strings.Repeat("\xff", 50))}
	for cut := 0; cut < len(last); cut++ {
		tails = append(tails, last[:cut])
	}
	for _, tail := range tails {
		dir := t.TempDir()
		file := filepath.Join(dir, filepath.Base(path))
		if err := os.WriteFile(file, append(good[:len(good):len(good)], tail...), 0600); err != nil {
			t.Fatal(err)
		}
		s, err := NewDiskService(dir, false)
		if err != nil {
			t.Fatalf("%q: %v", tail, err)
		}
		writeNumbers(t, getQueue(t, s, "jobs"), 2, 3)
		s.Close()
		s, _ = openDisk(t, dir)
		expectMessages(t, getQueue(t, s, "jobs"), "0", "1", "2")
	}

	// one in the middle: only that one is lost
	first := len(good) - 2*(recordOverhead+1)
	good[first+recordOverhead] ^= 1
	os.WriteFile(filepath.Join(dir, "other"), nil, 0600)
	middle := t.TempDir()
	os.WriteFile(filepath.Join(middle, filepath.Base(path)), good, 0600)
	s, _ = openDisk(t, middle)
	expectMessages(t, getQueue(t, s, "jobs"), "1")

	// a file that is not a queue does not stop the others
	os.WriteFile(filepath.Join(dir, "x"+logSuffix), []byte("hello, this is not a queue"), 0600)
	_, s = crash(t, dir)
	expectMessages(t, getQueue(t, s, "jobs"), "0", "1")
}

func TestDiskCompacts(t *testing.T) {
	defer func(d time.Duration) { syncInterval = d }(syncInterval)
	syncInterval = 5 * time.Millisecond

	s, dir := openDisk(t, t.TempDir())
	q := createQueue(t, s, "jobs")
	writeNumbers(t, q, 0, 3)
	stuck := reserve(t, q, "0", 1) // the oldest one does not keep the rest
	given := reserve(t, q, "1", 1)
	q.Nack([]string{given.Receipt})
	reserve(t, q, "1", 2)
	taken, _ := q.TryTake("plain", 0) // nor one that is being sent

	message := JSON(`"` + strings.Repeat("x", 10000) + `"`)
	const total = 2000 // 20 MB
	for i := 0; i < total; i++ {
		if err := q.Write(message); err != nil {
			t.Fatal(err)
		}
		q.Read()
	}
	writeNumbers(t, q, 3, 5)
	path := queueFiles(t, dir)[0]
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		q.mutex.Lock()
		idle := !q.log.scheduled && q.log.file == nil
		q.mutex.Unlock()
		info, err := os.Stat(path)
		if err == nil && idle && info.Size() <= minGarbage+1000 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("idle %v, %d bytes, %v", idle, info.Size(), err)
		}
	}

	dir, s = crash(t, dir)
	loaded := getQueue(t, s, "jobs")
	if pending, writes, reads := loaded.Stats(); pending != 5 || writes != total+5 || reads != total {
		t.Fatalf("stats: %d %d %d", pending, writes, reads)
	}
	reserve(t, loaded, "0", 2)
	reserve(t, loaded, "1", 3)
	expectMessages(t, loaded, "2", "3", "4")

	q.Ack([]string{stuck.Receipt})
	q.Done(taken)
	if files := queueFiles(t, dir); len(files) != 1 {
		t.Fatalf("files: %v", files)
	}
}

// Compactions while the queue is in use lose nothing and repeat nothing.
func TestDiskCompactsInUse(t *testing.T) {
	s, dir := openDisk(t, t.TempDir())
	q := createQueue(t, s, "jobs")
	const total = 50000
	written := make(chan struct{})
	go func() {
		defer close(written)
		for i := 0; i < total; i++ {
			q.Write(JSON(fmt.Sprint(i)))
			if i%3 == 0 {
				q.Read()
			}
		}
	}()
	for n, end := 0, false; !end; n++ {
		select {
		case <-written:
			end = true
		default:
		}
		q.syncing.Lock()
		err := q.compact()
		q.syncing.Unlock()
		if err != nil {
			t.Fatal(err)
		}
		if n%5 != 0 && !end {
			continue
		}
		q.mutex.Lock() // nothing is changing while it is copied
		q.log.flush()
		pending, writes, reads := q.items.length, q.Writes, q.Reads-int64(len(q.taken))
		copied, crashed := crash(t, dir)
		q.mutex.Unlock()
		loaded := getQueue(t, crashed, "jobs")
		gotPending, gotWrites, gotReads := loaded.Stats()
		if int64(gotPending) != writes-reads || gotPending < pending || gotWrites != writes || gotReads != reads {
			t.Fatalf("%s: %d %d %d, want %d %d %d", copied, gotPending, gotWrites, gotReads, pending, writes, reads)
		}
		if gotPending > 0 && string(loaded.items.blocks[0][0].data) != fmt.Sprint(reads) {
			t.Fatalf("first %s, want %d", loaded.items.blocks[0][0].data, reads)
		}
	}
}

func TestDiskDelete(t *testing.T) {
	s, dir := openDisk(t, t.TempDir())
	names := []string{"a/jobs", "a/..", "a/" + strings.Repeat("long", 200), "a/\x00\n", "A/jobs"}
	for _, name := range names {
		writeNumbers(t, createQueue(t, s, name), 0, 1)
	}
	if files := queueFiles(t, dir); len(files) != len(names) {
		t.Fatalf("files: %v", files)
	}
	q := getQueue(t, s, "a/jobs")
	reserve(t, q, "0", 1)
	if err := s.DeleteQueue("a/jobs"); err != nil {
		t.Fatal(err)
	}
	// who was using it does not create its file again, nor writes to the next
	writeNumbers(t, q, 1, 2)
	if err := q.Commit(); err != nil {
		t.Fatal(err)
	}
	if files := queueFiles(t, dir); len(files) != len(names)-1 {
		t.Fatalf("files: %v", files)
	}
	createQueue(t, s, "a/jobs")
	writeNumbers(t, q, 2, 3)
	q.Commit()

	_, s = crash(t, dir)
	expectMessages(t, getQueue(t, s, "a/jobs"))
	list, _ := s.ListQueues()
	if len(list) != len(names) {
		t.Fatalf("queues: %q", list)
	}
}

// If the disk fails the caller knows, and it goes on when it works again.
func TestDiskFails(t *testing.T) {
	s, dir := openDisk(t, t.TempDir())
	q := createQueue(t, s, "jobs")
	path := queueFiles(t, dir)[0]
	if err := os.Rename(path, path+".away"); err != nil {
		t.Fatal(err)
	}
	writeNumbers(t, q, 0, 1)
	if err := q.Commit(); err == nil {
		t.Fatal("confirmed")
	}
	if err := q.Write(make(JSON, flushSize)); err == nil {
		t.Fatal("written")
	}
	os.Rename(path+".away", path)
	writeNumbers(t, q, 1, 2)
	if err := q.Commit(); err != nil {
		t.Fatal(err)
	}
	_, s = crash(t, dir)
	expectMessages(t, getQueue(t, s, "jobs"), "0", "1")
}

func TestDiskInUse(t *testing.T) {
	_, dir := openDisk(t, t.TempDir())
	if _, err := NewDiskService(dir, false); err == nil {
		t.Fatal("two services in the same directory")
	}
}

func TestDiskSyncWrites(t *testing.T) {
	dir := t.TempDir()
	s, err := NewDiskService(dir, true)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	q := createQueue(t, s, "jobs")
	writeNumbers(t, q, 0, 2)
	if err := q.Commit(); err != nil || q.log.dirty {
		t.Fatalf("dirty %v, %v", q.log.dirty, err)
	}
	_, s = crash(t, dir)
	expectMessages(t, getQueue(t, s, "jobs"), "0", "1")
}
