# redis_rate v10.0.1 isolated spike

Standalone module using the pinned `redis_rate/v10` GCRA limiter with the
existing Redis v9 client. It exercises 20 concurrent requests against the
disposable Redis instance. It does not alter Tomato application rate policy.

```text
cd spikes/rate
go mod download
go run .
```
