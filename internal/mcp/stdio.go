package mcp

import (
	"bufio"
	"context"
	"io"
)

// ServeStdio runs the newline-delimited JSON-RPC stdio transport. It reads one
// message per line from in, dispatches through core, and writes only responses
// to out. Diagnostics go to log (the caller passes os.Stderr); stdout carries
// protocol messages and nothing else.
func ServeStdio(ctx context.Context, in io.Reader, out io.Writer, log io.Writer, core *Core) error {
	scanner := bufio.NewScanner(in)
	// Agent responses can exceed the 64 KiB default (list/candidate pages).
	scanner.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	w := bufio.NewWriter(out)
	defer w.Flush()
	for scanner.Scan() {
		line := scanner.Bytes()
		if len(line) == 0 {
			continue
		}
		resp, write := core.Handle(ctx, line)
		if write {
			if _, err := w.Write(resp); err != nil {
				return err
			}
			if err := w.WriteByte('\n'); err != nil {
				return err
			}
			if err := w.Flush(); err != nil {
				return err
			}
		}
	}
	return scanner.Err()
}
