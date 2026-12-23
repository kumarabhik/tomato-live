// Copied from internal/transport/http/web/sse.mjs (repo-internal, ADR D37)
// unchanged except for this header. Keep the two in step.

// Incremental Server-Sent Events parser (WHATWG "event stream" format).
// Feed it decoded text chunks in any split; it calls onEvent({id, event, data})
// for every dispatched event and onComment(text) for ":" lines. Used by the
// tracker because the tracking endpoint needs an Authorization header, which
// the browser EventSource API cannot send.

export function createSSEParser(onEvent, onComment) {
  let buf = "";
  let data = [];
  let event = "";
  let id = null;
  let sawCR = false;

  function line(l) {
    if (l === "") {
      if (data.length > 0) {
        onEvent({ id, event: event || "message", data: data.join("\n") });
      }
      data = [];
      event = "";
      // Per spec the last event id persists across events; we report the id
      // of each event as sent (null when the event had no id line).
      id = null;
      return;
    }
    if (l[0] === ":") {
      if (onComment) onComment(l.slice(1).trimStart());
      return;
    }
    const i = l.indexOf(":");
    let field = l, value = "";
    if (i >= 0) {
      field = l.slice(0, i);
      value = l.slice(i + 1);
      if (value[0] === " ") value = value.slice(1);
    }
    if (field === "data") data.push(value);
    else if (field === "event") event = value;
    else if (field === "id" && !value.includes("\0")) id = value;
    // "retry" and unknown fields are ignored: the tracker has its own backoff.
  }

  return {
    push(chunk) {
      buf += chunk;
      let start = 0;
      for (let k = 0; k < buf.length; k++) {
        const c = buf[k];
        if (c === "\n") {
          if (sawCR) { sawCR = false; start = k + 1; continue; } // "\r\n"
          line(buf.slice(start, k));
          start = k + 1;
        } else if (c === "\r") {
          line(buf.slice(start, k));
          start = k + 1;
          sawCR = true;
        } else {
          sawCR = false;
        }
      }
      buf = buf.slice(start);
    },
  };
}
