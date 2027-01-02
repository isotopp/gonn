package spool_test

import (
	"bytes"
	"path/filepath"
	"testing"

	"github.com/isotopp/gonn/internal/spool"
)

// BenchmarkStore measures appends of 4 KiB articles with the default sync
// settings, including the background syncs that run during the benchmark.
func BenchmarkStore(b *testing.B) {
	buffer := benchmarkBuffer(b)
	article := bytes.Repeat([]byte{'x'}, 4096)
	b.SetBytes(int64(len(article)))
	for b.Loop() {
		if _, err := buffer.Store(article); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkStoreParallel(b *testing.B) {
	buffer := benchmarkBuffer(b)
	article := bytes.Repeat([]byte{'x'}, 4096)
	b.SetBytes(int64(len(article)))
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			if _, err := buffer.Store(article); err != nil {
				b.Error(err)
				return
			}
		}
	})
}

func benchmarkBuffer(b *testing.B) *spool.Buffer {
	b.Helper()
	path := filepath.Join(b.TempDir(), "bench.cycbuff")
	if err := spool.Create(path, 256<<20); err != nil {
		b.Fatal(err)
	}
	buffer, err := spool.Open(path)
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() { _ = buffer.Close() })
	return buffer
}
