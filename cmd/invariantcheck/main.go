package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"tomatolive/internal/invariantcheck"
)

func main() {
	url := flag.String("database-url", os.Getenv("DATABASE_URL"), "PostgreSQL URL (or DATABASE_URL)")
	jsonOut := flag.Bool("json", false, "emit machine-readable JSON")
	flag.Parse()
	if *url == "" {
		fmt.Fprintln(os.Stderr, "database-url or DATABASE_URL is required")
		os.Exit(2)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	pool, err := pgxpool.New(ctx, *url)
	if err != nil {
		fmt.Fprintln(os.Stderr, "database pool:", err)
		os.Exit(2)
	}
	defer pool.Close()
	r, err := invariantcheck.Run(ctx, pool, "configured database")
	if err != nil {
		fmt.Fprintln(os.Stderr, "invariant check:", err)
		os.Exit(1)
	}
	if *jsonOut {
		b, _ := r.JSON()
		fmt.Println(string(b))
	} else {
		fmt.Printf("read_only=%t checked_at=%s\n", r.ReadOnly, r.CheckedAt.Format(time.RFC3339))
		for _, x := range r.Results {
			fmt.Printf("%-9s %-9s %-45s violations=%d rows=%d %s\n", x.Invariant, x.Status, x.Name, x.Violations, x.RowsExamined, x.Details)
		}
		fmt.Printf("pending=%v\n", r.PendingInvariants)
	}
	if r.HasViolations() {
		os.Exit(3)
	}
}
