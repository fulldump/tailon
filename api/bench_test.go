package api

import (
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/fulldump/tailon/holaidentity"
	"github.com/fulldump/tailon/queue"
)

func BenchmarkHTTPMemory(b *testing.B) {
	benchmarkHTTP(b, queue.NewMemoryService())
}

// BENCH_DIR chooses the disk: the temporary directory may be in memory.
func BenchmarkHTTPDisk(b *testing.B) {
	for _, syncWrites := range []bool{false, true} {
		b.Run(fmt.Sprintf("sync=%v", syncWrites), func(b *testing.B) {
			dir, err := os.MkdirTemp(os.Getenv("BENCH_DIR"), "bench")
			if err != nil {
				b.Fatal(err)
			}
			defer os.RemoveAll(dir)
			qs, err := queue.NewDiskService(dir, syncWrites)
			if err != nil {
				b.Fatal(err)
			}
			defer qs.Close()
			benchmarkHTTP(b, qs)
		})
	}
}

func benchmarkHTTP(b *testing.B, qs queue.Service) {
	t := &testing.T{}
	h := &identityHarness{t: t, glue: newFakeGlue(t, qs)}
	a := userIdentity("project-a")
	h.do(&a, "POST", "/v1/queues", `{"name":"jobs"}`)
	server := httptest.NewServer(h.glue)
	defer server.Close()
	server.Config.ErrorLog = log.New(io.Discard, "", 0)
	message := `{"id":1234567,"text":"` + strings.Repeat("x", 200) + `"}` + "\n"
	do := func(b *testing.B, method, action, body string, headers ...string) {
		req, _ := http.NewRequest(method, server.URL+"/v1/queues/jobs:"+action, strings.NewReader(body))
		req.Header.Set(holaidentity.Header, h.glue.token(a))
		for i := 0; i < len(headers); i += 2 {
			req.Header.Set(headers[i], headers[i+1])
		}
		res, err := server.Client().Do(req)
		if err != nil {
			b.Fatal(err)
		}
		defer res.Body.Close()
		io.Copy(io.Discard, res.Body)
		if res.StatusCode >= 300 {
			b.Fatal(res.Status)
		}
	}
	b.Run("write1", func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			do(b, "POST", "write", message)
		}
	})
	b.Run("read1", func(b *testing.B) {
		do(b, "POST", "write", strings.Repeat(message, b.N))
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			do(b, "GET", "read", "", "Limit", "1")
		}
	})
	b.Run("write-stream", func(b *testing.B) {
		do(b, "POST", "write", strings.Repeat(message, b.N))
	})
	b.Run("read-stream", func(b *testing.B) {
		do(b, "POST", "write", strings.Repeat(message, b.N))
		b.ResetTimer()
		do(b, "GET", "read", "", "Limit", fmt.Sprint(b.N))
	})
}
