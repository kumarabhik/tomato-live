# k6 independent load profiles

These scripts are target-load probes, separate from the stateful Go lifecycle
simulator. They require an explicitly disposable deployment and credentials;
they do not seed actors or claim backend correctness.

- `gps.js`: 1,000 location requests/second target.
- `burst-orders.js`: concentrated order-arrival target.
- `sse.js`: 1,000 long-lived tracking connections target.

Run with a supplied URL/token only, for example:

```text
k6 run -e BASE_URL=https://isolated.example -e RIDER_ID=... -e TOKEN=... gps.js
```

Record achieved requests/sec, status failures, p50/p95/p99, duration, host
resources and backend SHA. Target rate is not an achieved result.
