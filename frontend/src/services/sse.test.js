import { describe, it, expect } from "vitest";
import { createSSEParser } from "./sse.js";

function collect() {
  const events = [];
  const comments = [];
  const p = createSSEParser((e) => events.push(e), (c) => comments.push(c));
  return { p, events, comments };
}

describe("createSSEParser", () => {
  it("parses id/event/data and dispatches on blank line", () => {
    const { p, events } = collect();
    p.push('id: 3\nevent: order_status\ndata: {"status":"PLACED"}\n\n');
    expect(events).toEqual([{ id: "3", event: "order_status", data: '{"status":"PLACED"}' }]);
  });

  it("handles arbitrary chunk splits, CRLF and CR line endings", () => {
    const { p, events } = collect();
    const raw = "event: a\r\ndata: x\r\n\r\nevent: b\rdata: y\r\r";
    for (const ch of raw) p.push(ch);
    expect(events.map((e) => [e.event, e.data])).toEqual([["a", "x"], ["b", "y"]]);
  });

  it("joins multi-line data, reports comments, and does not carry ids across events", () => {
    const { p, events, comments } = collect();
    p.push(": keepalive\n\nid: 1\ndata: a\ndata: b\n\nevent: rider_location\ndata: {}\n\n");
    expect(comments).toEqual(["keepalive"]);
    expect(events[0]).toEqual({ id: "1", event: "message", data: "a\nb" });
    expect(events[1].id).toBeNull();
  });

  it("ignores events without data", () => {
    const { p, events } = collect();
    p.push("event: nothing\n\n");
    expect(events).toHaveLength(0);
  });
});
