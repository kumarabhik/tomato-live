package postgres

import "testing"

func TestPoolConfigSize(t *testing.T) {
	cfg, err := PoolConfig("postgres://u:p@localhost:5432/db?sslmode=disable")
	if err != nil {
		t.Fatal(err)
	}
	if cfg.MaxConns != DefaultMaxConns {
		t.Fatalf("default MaxConns = %d, want %d (pgxpool's NumCPU default must not leak through)", cfg.MaxConns, DefaultMaxConns)
	}
	cfg, err = PoolConfig("postgres://u:p@localhost:5432/db?sslmode=disable&pool_max_conns=7")
	if err != nil {
		t.Fatal(err)
	}
	if cfg.MaxConns != 7 {
		t.Fatalf("explicit pool_max_conns ignored: %d", cfg.MaxConns)
	}
	rp := cfg.ConnConfig.RuntimeParams
	if rp["statement_timeout"] != "10000" || rp["lock_timeout"] != "5000" || rp["timezone"] != "UTC" {
		t.Fatalf("runtime params: %v", rp)
	}
}
