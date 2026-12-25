"""AI batch 1 negative control: apply one mutant at a time to a scratch export
of the groq adapter, run its tests, expect failure, restore. Usage:
python -I negative_control.py <export_root>"""
import pathlib, subprocess, sys

root = pathlib.Path(sys.argv[1])
src = root / "internal/infrastructure/groq/provider.go"
orig = src.read_text(encoding="utf-8")

MUTANTS = [
    ("redirects followed (CheckRedirect removed)",
     "cc.CheckRedirect = func(*http.Request, []*http.Request) error { return errRedirect }", "_ = errRedirect"),
    ("tool arguments accepted (order_id passes)",
     "if len(m) != 0 {\n\t\treturn fmt.Errorf(\"%w: tools take no arguments\"", "if len(m) > 99 {\n\t\treturn fmt.Errorf(\"%w: tools take no arguments\""),
    ("unknown tool not rejected by adapter",
     "if !allowed[c.Function.Name] {\n\t\t\t\treturn support.ProviderResult{}, support.ErrProviderUnsupported", "if false && !allowed[c.Function.Name] {\n\t\t\t\treturn support.ProviderResult{}, support.ErrProviderUnsupported"),
    ("tool call budget not enforced",
     "if executed+len(calls) > p.calls {", "if false && executed+len(calls) > p.calls {"),
    ("tool round limit not enforced",
     "if round >= p.rounds {", "if round >= 1000 {"),
    ("per-request instead of overall deadline",
     "ctx, cancel := context.WithTimeout(ctx, p.timeout) // one deadline for every round", "cancel := func() {}"),
    ("max_tokens instead of max_completion_tokens",
     'json:"max_completion_tokens"', 'json:"max_tokens"'),
    ("parallel_tool_calls true",
     "ParallelToolCalls:   false,", "ParallelToolCalls:   true,"),
    ("assistant tool_calls not preserved",
     'body.Messages = append(body.Messages, message{Role: "assistant", Content: ch.Message.Content, ToolCalls: calls})', '_ = ch.Message.Content'),
    ("tool_call_id not matched",
     'message{Role: "tool", Content: str(content), ToolCallID: c.ID}', 'message{Role: "tool", Content: str(content), ToolCallID: "x"}'),
    ("reasoning controls sent to every model",
     'return strings.HasPrefix(strings.ToLower(model), "openai/gpt-oss-")', 'return true'),
    ("duplicate tool_call id accepted",
     "if c.ID == \"\" || len(c.ID) > maxCallIDLen || seen[c.ID] {", "if c.ID == \"\" || len(c.ID) > maxCallIDLen {"),
    ("upstream error message surfaced",
     'return fmt.Errorf("groq api status %d", status)', 'return fmt.Errorf("groq api status %d: %s", status, body)'),
    ("respond extra fields accepted",
     "dec.DisallowUnknownFields()", ""),
    # Both the limited reader and the length check must go: with only the check
    # loosened, LimitReader still truncates and the JSON fails to parse (an
    # equivalent mutant, found in the first run and retargeted).
    ("response size not capped (uncapped reader)",
     "data, err := io.ReadAll(io.LimitReader(res.Body, maxResponseBytes+1))\n\tif err != nil {\n\t\treturn nil, classifyTransport(ctx, err)\n\t}\n\tif len(data) > maxResponseBytes {",
     "data, err := io.ReadAll(res.Body)\n\tif err != nil {\n\t\treturn nil, classifyTransport(ctx, err)\n\t}\n\tif len(data) > 100*maxResponseBytes {"),
    ("tool error text forwarded to the model",
     'content = `{"error":"tool failed: data unavailable"}`', 'content = err.Error()'),
    ("content_filter not treated as refusal",
     'case "content_filter":\n\t\t\treturn support.ProviderResult{}, support.ErrProviderRefused', 'case "content_filter_x":\n\t\t\treturn support.ProviderResult{}, support.ErrProviderRefused'),
]

caught = 0
for name, old, new in MUTANTS:
    if orig.count(old) != 1:
        print(f"SETUP-ERROR {name}: anchor found {orig.count(old)} times"); continue
    src.write_text(orig.replace(old, new), encoding="utf-8")
    try:
        r = subprocess.run(["go", "test", "-count=1", "./internal/infrastructure/groq/"], cwd=root, capture_output=True, text=True, timeout=300)
    finally:
        src.write_text(orig, encoding="utf-8")
    failed = r.returncode != 0
    caught += failed
    first = next((l for l in r.stdout.splitlines() if l.startswith("--- FAIL") or "build failed" in l or l.startswith("#")), "")
    print(f"{'CAUGHT' if failed else 'MISSED'}  {name}  {first.strip()}")
print(f"negative control: {caught}/{len(MUTANTS)} mutants caught")
r = subprocess.run(["go", "test", "-count=1", "./internal/infrastructure/groq/"], cwd=root, capture_output=True, text=True)
print("restored source passes:", r.returncode == 0)
