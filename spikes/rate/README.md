# redis_rate v10.0.1 isolated spike

Standalone module using the pinned `redis_rate/v10` GCRA limiter with the
existing Redis v9 client. It exercises 20 concurrent requests against the
disposable Redis instance. It does not alter Tomato application rate policy.

```text
cd spikes/rate
go mod download
go run .
```

`adapter.go` uses Redis `redis_rate` GCRA as the distributed path and a bounded
`x/time/rate` local fallback on Redis errors. Caller namespaces keep actor,
evaluator-IP, GPS, and normal API budgets isolated. Denials expose
`RetryAfter`; no application route is wired to this spike.
