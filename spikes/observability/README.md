# Observability readiness spike

This isolated module uses the official Prometheus Go client and OpenTelemetry
HTTP instrumentation. It prepares bounded metric names for HTTP latency and
counts, queue lag, offer outcomes, GPS ingestion, database failures, worker
execution, Redis failures, and SSE connections. Labels are route/method/status
or bounded operation/outcome names; order, customer, and rider IDs are never
labels. Production exporters, sampling, and composition-root wiring remain
Claude-owned P2 work.
