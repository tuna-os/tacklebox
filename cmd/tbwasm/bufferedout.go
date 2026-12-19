package main

import (
	"bufio"
	"fmt"
	"io"
)

// browserWriteBufferSize bounds how much output is coalesced before it
// crosses the JS boundary (OPFS arena writes, ISO chunk callbacks).
const browserWriteBufferSize = 1 << 20

// writeBuffered runs fn against a browserWriteBufferSize buffer in front of
// w, then flushes. Buffered bytes are only emitted on success: if fn fails
// its error is returned and nothing further is written to w; a flush error
// is returned wrapped with what.
func writeBuffered(w io.Writer, what string, fn func(io.Writer) error) error {
	bw := bufio.NewWriterSize(w, browserWriteBufferSize)
	if err := fn(bw); err != nil {
		return err
	}
	if err := bw.Flush(); err != nil {
		return fmt.Errorf("flush %s: %w", what, err)
	}
	return nil
}
