package observability

import (
	"context"
	"errors"
	"net"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/redis/go-redis/v9"
)

// DBCollector reads queue, outbox and lock state from PostgreSQL at scrape
// time (bounded by Timeout). Register it in ONE process per database (the
// worker) so fleet-wide gauges are not duplicated per replica; pool stats
// are per process and come from PoolCollector.
type DBCollector struct {
	Pool    *pgxpool.Pool
	Timeout time.Duration
}

var (
	dQueueDue      = prometheus.NewDesc(ns+"_queue_due_jobs", "Due, unfinished durable jobs (QUEUED or RUNNING with run_at <= now) by type.", []string{"job_type"}, nil)
	dQueueOldest   = prometheus.NewDesc(ns+"_queue_oldest_due_age_seconds", "Age of the oldest due QUEUED job by type (0 when none).", []string{"job_type"}, nil)
	dQueueState    = prometheus.NewDesc(ns+"_queue_jobs", "Durable jobs by type and unfinished/dead state.", []string{"job_type", "state"}, nil)
	dOutbox        = prometheus.NewDesc(ns+"_outbox_unpublished", "Outbox rows not yet published.", nil, nil)
	dOutboxOldest  = prometheus.NewDesc(ns+"_outbox_oldest_unpublished_age_seconds", "Age of the oldest unpublished outbox row.", nil, nil)
	dWake          = prometheus.NewDesc(ns+"_wake_events_unfinished", "Wake events QUEUED or RUNNING.", nil, nil)
	dActive        = prometheus.NewDesc(ns+"_orders_active", "Non-terminal orders by status.", []string{"status"}, nil)
	dReadyUnclaim  = prometheus.NewDesc(ns+"_orders_ready_unclaimed", "READY orders with no live claim (waiting for a rider).", nil, nil)
	dReadyOldest   = prometheus.NewDesc(ns+"_orders_ready_unclaimed_oldest_age_seconds", "Age since READY of the oldest unclaimed READY order.", nil, nil)
	dLiveClaims    = prometheus.NewDesc(ns+"_live_claims", "Live slot claims by state (RESERVED, ASSIGNED).", []string{"state"}, nil)
	dLockWaiters   = prometheus.NewDesc(ns+"_db_lock_waiters", "Backends of this database currently waiting on a lock.", nil, nil)
	dDeadlocks     = prometheus.NewDesc(ns+"_db_deadlocks", "Deadlocks detected in this database since stats reset (pg_stat_database).", nil, nil)
	dCollectErrors = prometheus.NewDesc(ns+"_metrics_collect_errors", "1 when the last database metrics scrape failed.", nil, nil)
)

func (c *DBCollector) Describe(ch chan<- *prometheus.Desc) {
	for _, d := range []*prometheus.Desc{dQueueDue, dQueueOldest, dQueueState, dOutbox, dOutboxOldest, dWake, dActive,
		dReadyUnclaim, dReadyOldest, dLiveClaims, dLockWaiters, dDeadlocks, dCollectErrors} {
		ch <- d
	}
}

func (c *DBCollector) Collect(ch chan<- prometheus.Metric) {
	timeout := c.Timeout
	if timeout <= 0 {
		timeout = 2 * time.Second
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	failed := 0.0
	if err := c.collect(ctx, ch); err != nil {
		failed = 1
	}
	ch <- prometheus.MustNewConstMetric(dCollectErrors, prometheus.GaugeValue, failed)
}

func (c *DBCollector) collect(ctx context.Context, ch chan<- prometheus.Metric) error {
	gauge := func(d *prometheus.Desc, v float64, labels ...string) {
		ch <- prometheus.MustNewConstMetric(d, prometheus.GaugeValue, v, labels...)
	}
	rows, err := c.Pool.Query(ctx, `
		SELECT type,
		       count(*) FILTER (WHERE state IN ('QUEUED','RUNNING') AND run_at <= clock_timestamp()),
		       coalesce(extract(epoch FROM clock_timestamp() - min(run_at) FILTER (WHERE state='QUEUED' AND run_at <= clock_timestamp())), 0),
		       count(*) FILTER (WHERE state='QUEUED'), count(*) FILTER (WHERE state='RUNNING'), count(*) FILTER (WHERE state='DEAD')
		FROM dispatch_jobs WHERE state IN ('QUEUED','RUNNING','DEAD') GROUP BY type`)
	if err != nil {
		return err
	}
	for rows.Next() {
		var typ string
		var due, queued, running, dead int64
		var oldest float64
		if err := rows.Scan(&typ, &due, &oldest, &queued, &running, &dead); err != nil {
			rows.Close()
			return err
		}
		gauge(dQueueDue, float64(due), typ)
		gauge(dQueueOldest, oldest, typ)
		gauge(dQueueState, float64(queued), typ, "QUEUED")
		gauge(dQueueState, float64(running), typ, "RUNNING")
		gauge(dQueueState, float64(dead), typ, "DEAD")
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	var outbox, wakes, readyUnclaimed, lockWaiters, deadlocks int64
	var outboxOldest, readyOldest float64
	err = c.Pool.QueryRow(ctx, `
		SELECT (SELECT count(*) FROM outbox_events WHERE published_at IS NULL),
		       coalesce((SELECT extract(epoch FROM clock_timestamp() - min(created_at)) FROM outbox_events WHERE published_at IS NULL), 0),
		       (SELECT count(*) FROM wake_events WHERE state IN ('QUEUED','RUNNING')),
		       (SELECT count(*) FROM orders d WHERE d.status='READY' AND NOT EXISTS (SELECT 1 FROM slot_claims c WHERE c.order_id=d.id AND c.state IN ('RESERVED','ASSIGNED'))),
		       coalesce((SELECT extract(epoch FROM clock_timestamp() - min(d.ready_at)) FROM orders d WHERE d.status='READY' AND NOT EXISTS (SELECT 1 FROM slot_claims c WHERE c.order_id=d.id AND c.state IN ('RESERVED','ASSIGNED'))), 0),
		       (SELECT count(*) FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock'),
		       coalesce((SELECT deadlocks FROM pg_stat_database WHERE datname = current_database()), 0)`).
		Scan(&outbox, &outboxOldest, &wakes, &readyUnclaimed, &readyOldest, &lockWaiters, &deadlocks)
	if err != nil {
		return err
	}
	gauge(dOutbox, float64(outbox))
	gauge(dOutboxOldest, outboxOldest)
	gauge(dWake, float64(wakes))
	gauge(dReadyUnclaim, float64(readyUnclaimed))
	gauge(dReadyOldest, readyOldest)
	gauge(dLockWaiters, float64(lockWaiters))
	gauge(dDeadlocks, float64(deadlocks))
	rows, err = c.Pool.Query(ctx, `SELECT status, count(*) FROM orders WHERE status NOT IN ('DELIVERED','CANCELLED') GROUP BY status`)
	if err != nil {
		return err
	}
	for rows.Next() {
		var st string
		var n int64
		if err := rows.Scan(&st, &n); err != nil {
			rows.Close()
			return err
		}
		gauge(dActive, float64(n), st)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	rows, err = c.Pool.Query(ctx, `SELECT state, count(*) FROM slot_claims WHERE state IN ('RESERVED','ASSIGNED') GROUP BY state`)
	if err != nil {
		return err
	}
	seen := map[string]bool{}
	for rows.Next() {
		var st string
		var n int64
		if err := rows.Scan(&st, &n); err != nil {
			rows.Close()
			return err
		}
		seen[st] = true
		gauge(dLiveClaims, float64(n), st)
	}
	rows.Close()
	for _, st := range []string{"RESERVED", "ASSIGNED"} {
		if !seen[st] {
			gauge(dLiveClaims, 0, st)
		}
	}
	return rows.Err()
}

// PoolCollector exports this process's pgxpool statistics.
type PoolCollector struct {
	Pool *pgxpool.Pool
	Role string // api or worker
}

var (
	dPoolConns   = prometheus.NewDesc(ns+"_db_pool_connections", "Pool connections by state.", []string{"role", "state"}, nil)
	dPoolMax     = prometheus.NewDesc(ns+"_db_pool_max_connections", "Pool size limit.", []string{"role"}, nil)
	dPoolEmpty   = prometheus.NewDesc(ns+"_db_pool_empty_acquire_total", "Acquires that had to wait for a connection (pool contention).", []string{"role"}, nil)
	dPoolAcqWait = prometheus.NewDesc(ns+"_db_pool_acquire_wait_seconds_total", "Total time spent acquiring connections.", []string{"role"}, nil)
	dPoolCancel  = prometheus.NewDesc(ns+"_db_pool_canceled_acquire_total", "Acquires cancelled by their context.", []string{"role"}, nil)
)

func (c *PoolCollector) Describe(ch chan<- *prometheus.Desc) {
	for _, d := range []*prometheus.Desc{dPoolConns, dPoolMax, dPoolEmpty, dPoolAcqWait, dPoolCancel} {
		ch <- d
	}
}

func (c *PoolCollector) Collect(ch chan<- prometheus.Metric) {
	s := c.Pool.Stat()
	ch <- prometheus.MustNewConstMetric(dPoolConns, prometheus.GaugeValue, float64(s.AcquiredConns()), c.Role, "acquired")
	ch <- prometheus.MustNewConstMetric(dPoolConns, prometheus.GaugeValue, float64(s.IdleConns()), c.Role, "idle")
	ch <- prometheus.MustNewConstMetric(dPoolConns, prometheus.GaugeValue, float64(s.TotalConns()), c.Role, "total")
	ch <- prometheus.MustNewConstMetric(dPoolMax, prometheus.GaugeValue, float64(s.MaxConns()), c.Role)
	ch <- prometheus.MustNewConstMetric(dPoolEmpty, prometheus.CounterValue, float64(s.EmptyAcquireCount()), c.Role)
	ch <- prometheus.MustNewConstMetric(dPoolAcqWait, prometheus.CounterValue, s.AcquireDuration().Seconds(), c.Role)
	ch <- prometheus.MustNewConstMetric(dPoolCancel, prometheus.CounterValue, float64(s.CanceledAcquireCount()), c.Role)
}

// PGTracer counts failed PostgreSQL statements by error class. It records
// nothing about statement text or arguments.
type PGTracer struct{}

func (PGTracer) TraceQueryStart(ctx context.Context, _ *pgx.Conn, _ pgx.TraceQueryStartData) context.Context {
	return ctx
}

func (PGTracer) TraceQueryEnd(_ context.Context, _ *pgx.Conn, d pgx.TraceQueryEndData) {
	if d.Err != nil {
		DBError(PGErrorClass(d.Err))
	}
}

// PGErrorClass maps an error to a small fixed vocabulary.
func PGErrorClass(err error) string {
	var pe *pgconn.PgError
	if errors.As(err, &pe) {
		switch pe.Code {
		case "40P01":
			return "deadlock"
		case "40001":
			return "serialization"
		case "55P03":
			return "lock_not_available"
		case "57014":
			return "query_canceled"
		case "23505":
			return "unique_violation"
		case "23503":
			return "foreign_key_violation"
		case "23514":
			return "check_violation"
		case "25P02":
			return "in_failed_transaction"
		}
		if len(pe.Code) >= 2 {
			return "sqlstate_" + pe.Code[:2]
		}
		return "sqlstate_other"
	}
	switch {
	case errors.Is(err, context.Canceled):
		return "context_canceled"
	case errors.Is(err, context.DeadlineExceeded):
		return "context_deadline"
	}
	var ne net.Error
	if errors.As(err, &ne) || pgconn.SafeToRetry(err) {
		return "connection"
	}
	return "other"
}

// RedisHook records every Redis command (name, result, latency).
type RedisHook struct{}

func (RedisHook) DialHook(next redis.DialHook) redis.DialHook { return next }

func (RedisHook) ProcessHook(next redis.ProcessHook) redis.ProcessHook {
	return func(ctx context.Context, cmd redis.Cmder) error {
		start := time.Now()
		err := next(ctx, cmd)
		Redis(strings.ToLower(cmd.Name()), redisResult(err), time.Since(start))
		return err
	}
}

func (RedisHook) ProcessPipelineHook(next redis.ProcessPipelineHook) redis.ProcessPipelineHook {
	return func(ctx context.Context, cmds []redis.Cmder) error {
		start := time.Now()
		err := next(ctx, cmds)
		Redis("pipeline", redisResult(err), time.Since(start))
		return err
	}
}

func redisResult(err error) string {
	switch {
	case err == nil:
		return "ok"
	case errors.Is(err, redis.Nil):
		return "nil"
	}
	return "error"
}
