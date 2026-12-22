package verification

import (
	"bufio"
	"context"
	"io"
	"strings"
)

type SSEEvent struct{ ID, Event, Data string }

// ReadSSE parses a bounded, reconnectable SSE stream. It keeps no event
// history and therefore cannot accidentally turn a duplicate into a new fact.
// The caller owns Last-Event-ID/reconnect policy and backend authorization.
func ReadSSE(ctx context.Context, r io.Reader, emit func(SSEEvent) error) error {
	s := bufio.NewScanner(r)
	s.Buffer(make([]byte, 4096), 1024*1024)
	var ev SSEEvent
	var data []string
	flush := func() error {
		if ev.ID == "" && ev.Event == "" && len(data) == 0 {
			return nil
		}
		ev.Data = strings.Join(data, "\n")
		if err := emit(ev); err != nil {
			return err
		}
		ev = SSEEvent{}
		data = nil
		return nil
	}
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
		}
		if !s.Scan() {
			if err := s.Err(); err != nil {
				return err
			}
			return flush()
		}
		line := s.Text()
		if line == "" {
			if err := flush(); err != nil {
				return err
			}
			continue
		}
		if strings.HasPrefix(line, ":") {
			continue
		}
		k, v, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		v = strings.TrimPrefix(v, " ")
		switch k {
		case "id":
			ev.ID = v
		case "event":
			ev.Event = v
		case "data":
			data = append(data, v)
		}
	}
}
