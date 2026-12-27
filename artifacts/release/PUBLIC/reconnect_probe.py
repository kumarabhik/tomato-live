"""Re-reads a finished order's stream with Last-Event-ID; creates nothing. STATE=<private file> python reconnect_probe.py <base>..."""
import http.client, json, os, sys, time
s = json.load(open(os.environ["STATE"])); bad = 0
for base in sys.argv[1:]:
    for lei in ("1", "4", "6", None):
        t = time.time(); c = http.client.HTTPSConnection(base.split("//")[1], timeout=30)
        h = {"Authorization": "Bearer " + s["actors"]["customers"][0]["token"], "Accept": "text/event-stream"}
        if lei: h["Last-Event-ID"] = lei
        c.request("GET", f"/api/orders/{s['order_id']}/track", headers=h); r = c.getresponse(); first = None; ev = []
        for line in r:
            line = line.decode().strip()
            if first is None: first = round(time.time() - t, 2)
            if line.startswith("event:"): e = line[6:].strip()
            elif line.startswith("id:"): i = int(line[3:])
            elif line.startswith("data:") and e in ("order_event", "order_status"): ev.append((e, i))
        rep = [i for e, i in ev if e == "order_event"]; ok = rep == (list(range(int(lei) + 1, 8)) if lei else []) and ev[-1] == ("order_status", 7); bad += not ok
        print("PASS" if ok else "FAIL", base.split("//")[1][:22], "Last-Event-ID", lei, "status", r.status, "replayed", rep, "last", ev[-1:], "first byte", first, "s, closed", round(time.time() - t, 2), "s")
sys.exit(bad)
