package main

import (
	"bytes"
	"errors"
	"io"
	"strings"
	"testing"
)

type countingWriter struct {
	bytes.Buffer
	calls int
	err   error
}

func (c *countingWriter) Write(p []byte) (int, error) {
	c.calls++
	if c.err != nil {
		return 0, c.err
	}
	return c.Buffer.Write(p)
}

func TestWriteBufferedCoalescesAndFlushesTail(t *testing.T) {
	var w countingWriter
	total := 0
	err := writeBuffered(&w, "test", func(o io.Writer) error {
		for i := 0; i < 3*browserWriteBufferSize/4096+1; i++ {
			if _, err := o.Write(make([]byte, 4096)); err != nil {
				return err
			}
			total += 4096
		}
		_, err := o.Write([]byte("tail"))
		total += 4
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if w.Len() != total {
		t.Fatalf("emitted %d bytes, want %d (tail not flushed?)", w.Len(), total)
	}
	if w.calls > 5 {
		t.Fatalf("%d underlying writes for %d bytes; small writes not coalesced", w.calls, total)
	}
}

func TestWriteBufferedFlushErrorSurfaces(t *testing.T) {
	boom := errors.New("boom")
	w := countingWriter{err: boom}
	err := writeBuffered(&w, "ISO output", func(o io.Writer) error {
		_, err := o.Write([]byte("short")) // stays buffered; fails only at flush
		return err
	})
	if !errors.Is(err, boom) || !strings.Contains(err.Error(), "flush ISO output") {
		t.Fatalf("err = %v, want wrapped flush error", err)
	}
}

func TestWriteBufferedNoEmitAfterCallbackError(t *testing.T) {
	var w countingWriter
	bad := errors.New("bad")
	err := writeBuffered(&w, "x", func(o io.Writer) error {
		if _, err := o.Write([]byte("partial")); err != nil {
			return err
		}
		return bad
	})
	if err != bad {
		t.Fatalf("err = %v, want %v", err, bad)
	}
	if w.calls != 0 {
		t.Fatalf("%d writes after callback error, want 0", w.calls)
	}
}
