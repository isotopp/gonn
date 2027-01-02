//go:build !gonnfaults

package faults_test

import (
	"path/filepath"
	"testing"

	"github.com/isotopp/gonn/internal/faults"
)

func TestHooksAreNoOpsWithoutTheTag(t *testing.T) {
	dir := t.TempDir()
	writeFaults(t, dir,
		"sync metadata fail",
		"sync cycbuff:default hold",
		"write metadata ENOSPC",
		"write cycbuff:default EIO",
		"space metadata 1",
		"sync articles fail",
		"write articles EIO",
		"space articles 1",
		"hash hold",
		"samples 1",
	)
	set := faults.Open(dir)
	if set.FileSync("metadata") != nil {
		t.Error("FileSync returned a hook")
	}
	if set.CycbuffSync(dir) != nil {
		t.Error("CycbuffSync returned a hook")
	}
	if set.CycbuffWrite(dir) != nil {
		t.Error("CycbuffWrite returned a hook")
	}
	if set.Connector("metadata") != nil {
		t.Error("Connector returned a hook")
	}
	if set.StoreSync("articles") != nil || set.StoreWrite("articles") != nil || set.StoreSpace("articles") != nil {
		t.Error("StoreSync, StoreWrite or StoreSpace returned a hook")
	}
	if set.PasswordHash() != nil {
		t.Error("PasswordHash returned a hook")
	}
	if set.SampleTimer() != nil {
		t.Error("SampleTimer returned a hook")
	}
	got, err := set.FreeSpace("metadata", filepath.Join(dir, faults.FileName))
	if err != nil {
		t.Fatal(err)
	}
	if want := statfsAvailable(t, dir); got == 1 || !closeTo(got, want) {
		t.Fatalf("FreeSpace = %d, statfs reports %d available", got, want)
	}
}
