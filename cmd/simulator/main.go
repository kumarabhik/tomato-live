package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"tomatolive/internal/simulator"
)

func main() {
	cfg := simulator.DefaultConfig()
	simulator.AddFlags(flag.CommandLine, &cfg)
	output := flag.String("metrics-out", "", "machine-readable JSON output path")
	flag.Parse()
	if err := cfg.Validate(); err != nil {
		fmt.Fprintln(os.Stderr, "configuration error:", err)
		os.Exit(2)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	m := simulator.NewMetrics(cfg.Seed)
	m.SetConfig(cfg)
	client := simulator.NewClient(cfg.BaseURL, cfg.HTTPTimeout, m)
	runner := simulator.NewRunner(cfg, client, m)
	if err := runner.Run(ctx); err != nil {
		fmt.Fprintln(os.Stderr, "simulation error:", err)
		os.Exit(1)
	}
	raw, _ := m.JSON()
	if *output != "" {
		if err := os.WriteFile(*output, raw, 0600); err != nil {
			fmt.Fprintln(os.Stderr, "metrics output:", err)
			os.Exit(1)
		}
	}
	var pretty map[string]any
	_ = json.Unmarshal(raw, &pretty)
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	_ = enc.Encode(pretty)
}
