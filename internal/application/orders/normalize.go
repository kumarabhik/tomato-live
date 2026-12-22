// Package orders holds order use cases. This file is the create-order
// normalization adapter (EVAL_COMPATIBILITY §2.1, A07-A10; ROADMAP P0-10).
package orders

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/google/uuid"

	"tomatolive/internal/application/apperr"
	"tomatolive/internal/domain/geo"
	"tomatolive/internal/domain/money"
	"tomatolive/internal/jsonx"
)

// ContractVersion is included in the canonical hash so a future change to
// normalization semantics cannot collide with stored hashes.
const ContractVersion = "create-order/v1"

const (
	maxItems    = 100
	maxItemName = 200
	maxQuantity = 1000
)

// Item is a normalized line item. Price is nil when not supplied.
type Item struct {
	Name     string        `json:"name"`
	Quantity int           `json:"quantity"`
	Price    *money.Amount `json:"price,omitempty"`
}

// Parsed is the syntactically valid, alias-normalized request before
// server-side context (restaurant location, customer seed) is applied.
type Parsed struct {
	RestaurantID uuid.UUID
	Total        *money.Amount
	Dropoff      *geo.Point
	PickupHint   *geo.Point
	Items        []Item
}

// Known top-level fields. Unknown fields are ignored in eval mode and rejected
// in normal mode.
var knownFields = map[string]bool{
	"restaurant_id": true, "restaurantId": true,
	"total": true, "items": true, "pickup": true,
	"dropoff": true, "delivery_location": true, "deliveryLocation": true,
}

func decodeObject(raw []byte) (map[string]json.RawMessage, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var m map[string]json.RawMessage
	if err := dec.Decode(&m); err != nil || m == nil {
		return nil, apperr.Invalid("body", "body must be a JSON object")
	}
	if dec.More() {
		return nil, apperr.Invalid("body", "body must contain a single JSON object")
	}
	return m, nil
}

func isNull(r json.RawMessage) bool { return strings.TrimSpace(string(r)) == "null" }

// pick resolves a set of alias keys to one value. Absent and null aliases are
// ignored; two present aliases must be semantically equal.
func pick[T any](m map[string]json.RawMessage, keys []string, parse func(string, json.RawMessage) (T, error), equal func(T, T) bool) (*T, string, error) {
	var out *T
	var from string
	for _, k := range keys {
		raw, ok := m[k]
		if !ok || isNull(raw) {
			continue
		}
		v, err := parse(k, raw)
		if err != nil {
			return nil, "", err
		}
		if out != nil && !equal(*out, v) {
			return nil, "", apperr.New(apperr.KindInvalid, "CONTRADICTORY_ALIASES",
				fmt.Sprintf("%s and %s disagree", from, k)).WithDetails(map[string]any{"fields": []string{from, k}})
		}
		if out == nil {
			vv := v
			out, from = &vv, k
		}
	}
	return out, from, nil
}

func parseUUID(field string, raw json.RawMessage) (uuid.UUID, error) {
	var s string
	if err := json.Unmarshal(raw, &s); err != nil {
		return uuid.Nil, apperr.Invalid(field, field+" must be a UUID string")
	}
	id, err := uuid.Parse(s)
	if err != nil || len(s) != 36 {
		return uuid.Nil, apperr.Invalid(field, field+" must be a UUID string")
	}
	return id, nil
}

func parsePoint(field string, raw json.RawMessage) (geo.Point, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var v struct {
		Lat *jsonx.Number `json:"lat"`
		Lng *jsonx.Number `json:"lng"`
	}
	if err := dec.Decode(&v); err != nil || v.Lat == nil || v.Lng == nil {
		return geo.Point{}, apperr.Invalid(field, field+" must be an object with numeric lat and lng")
	}
	lat, e1 := v.Lat.Float64()
	lng, e2 := v.Lng.Float64()
	if e1 != nil || e2 != nil {
		return geo.Point{}, apperr.Invalid(field, field+" must be an object with numeric lat and lng")
	}
	p := geo.Point{Lat: lat, Lng: lng}
	if p.Validate() != nil {
		return geo.Point{}, apperr.New(apperr.KindUnprocessable, "INVALID_LOCATION",
			field+" is outside the supported coordinate range").WithDetails(map[string]any{"field": field})
	}
	return p, nil
}

func parseAmount(field string, raw json.RawMessage) (money.Amount, error) {
	a, err := money.ParseJSON(raw)
	switch err {
	case nil:
		return a, nil
	case money.ErrNotNumber:
		return money.Amount{}, apperr.Invalid(field, field+" must be a JSON number")
	default:
		return money.Amount{}, apperr.New(apperr.KindUnprocessable, "INVALID_AMOUNT",
			fmt.Sprintf("%s: %v", field, err)).WithDetails(map[string]any{"field": field})
	}
}

func parseItems(raw json.RawMessage) ([]Item, error) {
	var arr []json.RawMessage
	if err := json.Unmarshal(raw, &arr); err != nil {
		return nil, apperr.Invalid("items", "items must be an array")
	}
	if len(arr) > maxItems {
		return nil, apperr.Invalid("items", fmt.Sprintf("at most %d items", maxItems))
	}
	out := make([]Item, 0, len(arr))
	for i, r := range arr {
		f := fmt.Sprintf("items[%d]", i)
		m, err := decodeObject(r)
		if err != nil {
			return nil, apperr.Invalid(f, f+" must be an object")
		}
		var it Item
		if n, ok := m["name"]; ok && !isNull(n) {
			if err := json.Unmarshal(n, &it.Name); err != nil {
				return nil, apperr.Invalid(f+".name", "name must be a string")
			}
		}
		it.Name = strings.TrimSpace(it.Name)
		if it.Name == "" || len(it.Name) > maxItemName {
			return nil, apperr.Invalid(f+".name", fmt.Sprintf("name is required, at most %d bytes", maxItemName))
		}
		q, ok := m["quantity"]
		if !ok || isNull(q) {
			return nil, apperr.Invalid(f+".quantity", "quantity is required")
		}
		qn, err := strconv.ParseInt(strings.TrimSpace(string(q)), 10, 64)
		if err != nil || qn < 1 || qn > maxQuantity {
			return nil, apperr.Invalid(f+".quantity", fmt.Sprintf("quantity must be an integer 1..%d", maxQuantity))
		}
		it.Quantity = int(qn)
		if p, ok := m["price"]; ok && !isNull(p) {
			a, err := parseAmount(f+".price", p)
			if err != nil {
				return nil, err
			}
			it.Price = &a
		}
		out = append(out, it)
	}
	return out, nil
}

// Parse validates syntax and resolves documented aliases. In normal mode,
// unknown top-level fields are rejected; in eval mode they are ignored.
func Parse(body []byte, evalMode bool) (Parsed, error) {
	m, err := decodeObject(body)
	if err != nil {
		return Parsed{}, err
	}
	if !evalMode {
		for k := range m {
			if !knownFields[k] {
				return Parsed{}, apperr.Invalid(k, "unknown field "+strconv.Quote(k))
			}
		}
	}
	var p Parsed
	rid, _, err := pick(m, []string{"restaurant_id", "restaurantId"}, parseUUID, func(a, b uuid.UUID) bool { return a == b })
	if err != nil {
		return Parsed{}, err
	}
	if rid == nil {
		return Parsed{}, apperr.Invalid("restaurant_id", "restaurant_id is required")
	}
	p.RestaurantID = *rid

	pointEq := func(a, b geo.Point) bool { return a == b }
	if p.Dropoff, _, err = pick(m, []string{"dropoff", "delivery_location", "deliveryLocation"}, parsePoint, pointEq); err != nil {
		return Parsed{}, err
	}
	if p.PickupHint, _, err = pick(m, []string{"pickup"}, parsePoint, pointEq); err != nil {
		return Parsed{}, err
	}
	if p.Total, _, err = pick(m, []string{"total"}, parseAmount, func(a, b money.Amount) bool { return a == b }); err != nil {
		return Parsed{}, err
	}
	if p.Total != nil && !p.Total.IsPositive() {
		return Parsed{}, apperr.New(apperr.KindUnprocessable, "INVALID_AMOUNT", "total must be greater than zero").
			WithDetails(map[string]any{"field": "total"})
	}
	if raw, ok := m["items"]; ok && !isNull(raw) {
		if p.Items, err = parseItems(raw); err != nil {
			return Parsed{}, err
		}
	}
	return p, nil
}

// Context is the trusted server-side data needed to resolve a request.
type Context struct {
	RestaurantPickup geo.Point  // authoritative pickup (restaurant actor location)
	CustomerDropoff  *geo.Point // seeded customer default dropoff, if any
}

// Normalized is the canonical order request.
type Normalized struct {
	RestaurantID    uuid.UUID
	Pickup          geo.Point
	Dropoff         geo.Point
	DropoffSource   string // "request" | "customer_seed"
	Total           money.Amount
	TotalSource     string // "supplied" | "derived_items"
	ItemsDiscrepant bool   // eval: supplied total differs from priced items (fees/tax)
	Items           []Item
}

// itemsSum returns the exact sum of priced items, and false if any item is
// unpriced or the sum overflows.
func itemsSum(items []Item) (money.Amount, bool) {
	if len(items) == 0 {
		return money.Amount{}, false
	}
	var sum money.Amount
	for _, it := range items {
		if it.Price == nil {
			return money.Amount{}, false
		}
		line, ok := it.Price.Mul(int64(it.Quantity))
		if !ok {
			return money.Amount{}, false
		}
		if sum, ok = sum.Add(line); !ok {
			return money.Amount{}, false
		}
	}
	return sum, true
}

// Resolve applies trusted context and money rules.
//
// Eval mode: a valid supplied total is authoritative (it may include fees or
// tax); a mismatch with priced items is flagged, not rejected. A missing total
// is derived only from fully priced items.
//
// Normal mode: there is no trusted catalogue in scope, so the total must be
// derivable from priced items and a supplied total must equal that sum.
func Resolve(p Parsed, c Context, evalMode bool) (Normalized, error) {
	n := Normalized{RestaurantID: p.RestaurantID, Pickup: c.RestaurantPickup, Items: p.Items}
	switch {
	case p.Dropoff != nil:
		n.Dropoff, n.DropoffSource = *p.Dropoff, "request"
	case evalMode && c.CustomerDropoff != nil:
		n.Dropoff, n.DropoffSource = *c.CustomerDropoff, "customer_seed"
	default:
		return Normalized{}, apperr.New(apperr.KindUnprocessable, "DROPOFF_REQUIRED",
			"a dropoff location is required").WithDetails(map[string]any{"field": "dropoff"})
	}
	sum, priced := itemsSum(p.Items)
	switch {
	case p.Total != nil && evalMode:
		n.Total, n.TotalSource = *p.Total, "supplied"
		n.ItemsDiscrepant = priced && sum != *p.Total
	case p.Total != nil:
		if !priced {
			return Normalized{}, apperr.New(apperr.KindUnprocessable, "TOTAL_UNVERIFIABLE",
				"items with prices are required to verify the total")
		}
		if sum != *p.Total {
			return Normalized{}, apperr.New(apperr.KindUnprocessable, "TOTAL_MISMATCH",
				"total does not equal the sum of item prices").WithDetails(map[string]any{"expected": sum.String()})
		}
		n.Total, n.TotalSource = *p.Total, "supplied"
	case priced && sum.IsPositive():
		n.Total, n.TotalSource = sum, "derived_items"
	default:
		return Normalized{}, apperr.New(apperr.KindUnprocessable, "TOTAL_REQUIRED",
			"total is required unless every item has a price").WithDetails(map[string]any{"field": "total"})
	}
	return n, nil
}

func fmtFloat(f float64) string { return strconv.FormatFloat(f, 'f', -1, 64) }

// Hash is the canonical semantic hash used for idempotency comparison. It
// covers contract version, restaurant, resolved dropoff, total and items
// (sorted, so item order does not change identity). It excludes whitespace,
// key order, alias spelling, numeric spelling (499 vs 499.00) and the
// non-authoritative pickup hint.
func (n Normalized) Hash() string {
	items := make([]string, len(n.Items))
	for i, it := range n.Items {
		price := "-"
		if it.Price != nil {
			price = it.Price.String()
		}
		items[i] = strconv.Quote(it.Name) + "|" + strconv.Itoa(it.Quantity) + "|" + price
	}
	sort.Strings(items)
	var b strings.Builder
	b.WriteString(ContractVersion)
	b.WriteString("\nrestaurant=" + n.RestaurantID.String())
	b.WriteString("\ndropoff=" + fmtFloat(n.Dropoff.Lat) + "," + fmtFloat(n.Dropoff.Lng))
	b.WriteString("\ntotal=" + n.Total.String())
	b.WriteString("\nitems=" + strings.Join(items, ";"))
	sum := sha256.Sum256([]byte(b.String()))
	return hex.EncodeToString(sum[:])
}
