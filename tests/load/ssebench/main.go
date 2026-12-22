// Command ssebench opens N concurrent tracking streams (P3-06) and reports
// connect-to-first-frame latency percentiles, how many streams stayed open
// for the hold period, and errors. It seeds its own actors and orders through
// the eval hook (EVAL_MODE stack only) and reuses Codex's SSE parser
// (internal/verification.ReadSSE). Nothing is extrapolated: it reports the
// streams it actually held.
package main

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"sort"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"tomatolive/internal/verification"
)

type actor struct {
	ID    string `json:"id"`
	Token string `json:"token"`
}

func main() {
	base := flag.String("base-url", "http://api:8080", "API base URL")
	secret := flag.String("webhook-secret", "", "payment webhook secret (eval stack)")
	streams := flag.Int("streams", 500, "concurrent streams to open")
	orders := flag.Int("orders", 50, "orders to spread streams over")
	hold := flag.Duration("hold", 60*time.Second, "how long to hold every stream open")
	out := flag.String("out", "", "write JSON result here")
	flag.Parse()
	hc := &http.Client{Transport: &http.Transport{MaxIdleConns: 4096, MaxIdleConnsPerHost: 4096, MaxConnsPerHost: 0}}

	// One customer per order; the server caps streams per actor at 20.
	if (*streams+*orders-1) / *orders > 20 {
		must(fmt.Errorf("streams/orders = %d exceeds the 20-per-actor cap; raise -orders", (*streams+*orders-1) / *orders))
	}
	customers := *orders
	var seed struct {
		Restaurants []actor `json:"restaurants"`
		Customers   []actor `json:"customers"`
	}
	must(post(hc, *base+"/api/eval/actors", "", nil, map[string]any{"riders": 0, "restaurants": 5, "customers": customers,
		"near": map[string]float64{"lat": 12.9716, "lng": 77.5946}}, &seed, 201))
	type ord struct{ id, token string }
	var os_ []ord
	for i := 0; i < *orders; i++ {
		c := seed.Customers[i%len(seed.Customers)]
		var o struct {
			ID string `json:"id"`
		}
		must(post(hc, *base+"/api/orders", c.Token, map[string]string{"Idempotency-Key": fmt.Sprintf("sse-%d-%d", time.Now().UnixNano(), i)},
			map[string]any{"restaurant_id": seed.Restaurants[i%len(seed.Restaurants)].ID, "total": 499.0,
				"dropoff": map[string]float64{"lat": 12.9761, "lng": 77.6012}, "items": []map[string]any{{"name": "x", "quantity": 1, "price": 499.0}}}, &o, 201))
		body := []byte(fmt.Sprintf(`{"id":"evt_%s","type":"payment.succeeded","data":{"order_id":"%s","amount":499.00}}`, o.ID, o.ID))
		must(postRaw(hc, *base+"/api/payments/webhook", body, sign(*secret, body), 200))
		os_ = append(os_, ord{o.ID, c.Token})
	}

	ctx, cancel := context.WithTimeout(context.Background(), *hold+2*time.Minute)
	defer cancel()
	var (
		mu        sync.Mutex
		firsts    []float64
		errs      = map[string]int{}
		open      atomic.Int64
		peak      atomic.Int64
		heldFully atomic.Int64
		wg        sync.WaitGroup
	)
	fail := func(k string) { mu.Lock(); errs[k]++; mu.Unlock() }
	for i := 0; i < *streams; i++ {
		// Streams are opened by each order's owner; streams/orders per
		// customer must stay within the server's 20-per-actor cap.
		o := os_[i%len(os_)]
		token := o.token
		wg.Add(1)
		go func() {
			defer wg.Done()
			sctx, scancel := context.WithTimeout(ctx, *hold)
			defer scancel()
			req, _ := http.NewRequestWithContext(sctx, http.MethodGet, *base+"/api/orders/"+o.id+"/track", nil)
			req.Header.Set("Authorization", "Bearer "+token)
			start := time.Now()
			resp, err := hc.Do(req)
			if err != nil {
				fail("connect_error")
				return
			}
			defer resp.Body.Close()
			if resp.StatusCode != 200 {
				fail("http_" + strconv.Itoa(resp.StatusCode))
				return
			}
			n := open.Add(1)
			for {
				p := peak.Load()
				if n <= p || peak.CompareAndSwap(p, n) {
					break
				}
			}
			defer open.Add(-1)
			gotFirst := false
			err = verification.ReadSSE(sctx, resp.Body, func(e verification.SSEEvent) error {
				if !gotFirst {
					gotFirst = true
					mu.Lock()
					firsts = append(firsts, float64(time.Since(start).Microseconds())/1000)
					mu.Unlock()
				}
				if e.Event == "stream_end" {
					return errors.New("stream_end: " + e.Data)
				}
				return nil
			})
			switch {
			case errors.Is(sctx.Err(), context.DeadlineExceeded):
				heldFully.Add(1) // still open when the hold period ended
			case err != nil:
				fail("ended_early: " + err.Error())
			default:
				fail("ended_early: EOF")
			}
		}()
		if i%50 == 49 {
			time.Sleep(50 * time.Millisecond) // ramp: avoid a SYN burst on the host
		}
	}
	wg.Wait()
	sort.Float64s(firsts)
	pct := func(p float64) float64 {
		if len(firsts) == 0 {
			return 0
		}
		return firsts[min(len(firsts)-1, int(p*float64(len(firsts))))]
	}
	res := map[string]any{"requested_streams": *streams, "orders": len(os_), "customers": customers, "hold_seconds": hold.Seconds(),
		"first_frame_received": len(firsts), "held_full_period": heldFully.Load(), "peak_open": peak.Load(),
		"first_frame_ms": map[string]float64{"p50": pct(.50), "p95": pct(.95), "p99": pct(.99), "max": pct(1)}, "errors": errs}
	b, _ := json.MarshalIndent(res, "", "  ")
	fmt.Println(string(b))
	if *out != "" {
		must(os.WriteFile(*out, b, 0o644))
	}
}

func sign(secret string, body []byte) string {
	t := strconv.FormatInt(time.Now().Unix(), 10)
	h := hmac.New(sha256.New, []byte(secret))
	h.Write([]byte(t + "."))
	h.Write(body)
	return "t=" + t + ",v1=" + hex.EncodeToString(h.Sum(nil))
}

func post(hc *http.Client, url, token string, hdr map[string]string, in, out any, want int) error {
	b, _ := json.Marshal(in)
	req, _ := http.NewRequest(http.MethodPost, url, bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	resp, err := hc.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != want {
		return fmt.Errorf("POST %s: %d", url, resp.StatusCode)
	}
	return json.Unmarshal(raw, out)
}

func postRaw(hc *http.Client, url string, body []byte, sig string, want int) error {
	req, _ := http.NewRequest(http.MethodPost, url, bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Signature", sig)
	resp, err := hc.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, resp.Body)
	if resp.StatusCode != want {
		return fmt.Errorf("POST %s: %d", url, resp.StatusCode)
	}
	return nil
}

func must(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, "ssebench:", err)
		os.Exit(1)
	}
}
