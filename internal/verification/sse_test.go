package verification

import (
	"context"
	"strings"
	"testing"
)

func TestReadSSEPreservesIDsOrderingAndMultilineData(t *testing.T) {
	raw := ": keepalive\n\nid: 1\nevent: order_status\ndata: {\"version\":1}\n\nid: 2\nevent: rider_location\ndata: line-a\ndata: line-b\n\n"
	var got []SSEEvent
	if err := ReadSSE(context.Background(), strings.NewReader(raw), func(e SSEEvent) error { got = append(got, e); return nil }); err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].ID != "1" || got[1].Data != "line-a\nline-b" {
		t.Fatalf("%#v", got)
	}
}
