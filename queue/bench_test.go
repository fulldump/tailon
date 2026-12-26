package queue

import (
	"os"
	"strings"
	"testing"
)

func BenchmarkMemory(b *testing.B) {
	benchmarkService(b, NewMemoryService())
}

// BENCH_DIR chooses the disk: the temporary directory may be in memory.
func BenchmarkDisk(b *testing.B) {
	dir, err := os.MkdirTemp(os.Getenv("BENCH_DIR"), "bench")
	if err != nil {
		b.Fatal(err)
	}
	defer os.RemoveAll(dir)
	s, _ := openDisk(b, dir)
	benchmarkService(b, s)
}

func benchmarkService(b *testing.B, s Service) {
	q, err := s.CreateQueue("jobs")
	if err != nil {
		b.Fatal(err)
	}
	message := JSON(`{"id":1234567,"text":"` + strings.Repeat("x", 200) + `"}`)
	b.Run("write", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			q.Write(message)
		}
		b.StopTimer()
		for i := 0; i < b.N; i++ {
			q.Read()
		}
	})
	b.Run("write-parallel", func(b *testing.B) {
		b.RunParallel(func(pb *testing.PB) {
			for pb.Next() {
				q.Write(message)
			}
		})
		b.StopTimer()
		for i := 0; i < b.N; i++ {
			q.Read()
		}
	})
	b.Run("read", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			q.Write(message)
		}
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			q.Read()
		}
	})
}
