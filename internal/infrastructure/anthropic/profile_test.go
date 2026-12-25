package anthropic

import (
	"context"
	"errors"
	"testing"
	"time"

	"tomatolive/internal/application/support"
)

// COPILOT-04: only customer support is wired for this adapter; a Profile
// (the operations copilot) is refused before any network call, so the
// copilot answers deterministically.
func TestProfileRefusedWithoutNetwork(t *testing.T) {
	p := New(Config{APIKey: "sk-ant-test-not-real", Timeout: time.Second})
	_, err := p.Run(context.Background(), support.ProviderRequest{Question: "q", Tools: support.ToolSpecs,
		Exec:    func(context.Context, string) (string, error) { t.Fatal("tool executed"); return "", nil },
		Profile: &support.Profile{System: "s", Tag: "t", Intents: []string{"A"}, Claims: []string{"B"}}})
	if !errors.Is(err, support.ErrProviderUnsupported) {
		t.Fatalf("%v", err)
	}
}
