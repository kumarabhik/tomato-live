package orders

import (
	"testing"

	"tomatolive/internal/application/apperr"
	"tomatolive/internal/domain/geo"
)

const rid = "6f1c2b0e-8a9d-4c3e-9b1a-2d3e4f5a6b7c"

var (
	pickup = geo.Point{Lat: 12.9716, Lng: 77.5946}
	seed   = geo.Point{Lat: 12.98, Lng: 77.6}
)

func mustNorm(t *testing.T, body string, evalMode bool, c Context) Normalized {
	t.Helper()
	p, err := Parse([]byte(body), evalMode)
	if err != nil {
		t.Fatalf("parse %s: %v", body, err)
	}
	n, err := Resolve(p, c, evalMode)
	if err != nil {
		t.Fatalf("resolve %s: %v", body, err)
	}
	return n
}

func wantErr(t *testing.T, body string, evalMode bool, c Context, kind apperr.Kind, code string) {
	t.Helper()
	p, err := Parse([]byte(body), evalMode)
	if err == nil {
		_, err = Resolve(p, c, evalMode)
	}
	e, ok := apperr.As(err)
	if !ok || e.Kind != kind || e.Code != code {
		t.Fatalf("%s: want kind=%d code=%s, got %v", body, kind, code, err)
	}
}

func TestCanonicalBody(t *testing.T) {
	n := mustNorm(t, `{"restaurant_id":"`+rid+`","total":499.00,"dropoff":{"lat":12.9761,"lng":77.6012},"items":[{"name":"Meal","quantity":1,"price":449.00}]}`,
		true, Context{RestaurantPickup: pickup})
	if n.Total.String() != "499.00" || n.TotalSource != "supplied" || !n.ItemsDiscrepant {
		t.Fatalf("eval supplied total should be authoritative and flagged: %+v", n)
	}
	if n.Pickup != pickup || n.DropoffSource != "request" {
		t.Fatalf("pickup must come from restaurant: %+v", n)
	}
}

func TestEquivalentSpellingsHashEqual(t *testing.T) {
	c := Context{RestaurantPickup: pickup}
	bodies := []string{
		`{"restaurant_id":"` + rid + `","total":499,"dropoff":{"lat":12.9761,"lng":77.6012}}`,
		`{"restaurantId":"` + rid + `","total":499.00,"delivery_location":{"lng":77.6012,"lat":12.97610}}`,
		`  {"deliveryLocation":{"lat":12.9761,"lng":77.6012},"total":4.99e2,"restaurant_id":"` + rid + `","restaurantId":"` + rid + `"}`,
		// Non-authoritative pickup hint and unknown fields (eval) do not change identity.
		`{"restaurant_id":"` + rid + `","total":499.0,"dropoff":{"lat":12.9761,"lng":77.6012},"pickup":{"lat":1,"lng":2},"note":"x"}`,
	}
	first := mustNorm(t, bodies[0], true, c).Hash()
	for _, b := range bodies[1:] {
		if h := mustNorm(t, b, true, c).Hash(); h != first {
			t.Fatalf("hash differs for %s", b)
		}
	}
	// Item order does not change identity; content does.
	a := mustNorm(t, `{"restaurant_id":"`+rid+`","total":10,"dropoff":{"lat":1,"lng":1},"items":[{"name":"A","quantity":1,"price":4},{"name":"B","quantity":2,"price":3}]}`, true, c).Hash()
	b := mustNorm(t, `{"restaurant_id":"`+rid+`","total":10,"dropoff":{"lat":1,"lng":1},"items":[{"name":"B","quantity":2,"price":3.00},{"name":"A","quantity":1,"price":4}]}`, true, c).Hash()
	d := mustNorm(t, `{"restaurant_id":"`+rid+`","total":10,"dropoff":{"lat":1,"lng":1},"items":[{"name":"B","quantity":1,"price":3},{"name":"A","quantity":1,"price":4}]}`, true, c).Hash()
	if a != b || a == d {
		t.Fatal("item ordering/content hash semantics wrong")
	}
}

func TestDifferentSemanticsHashDiffer(t *testing.T) {
	c := Context{RestaurantPickup: pickup}
	base := mustNorm(t, `{"restaurant_id":"`+rid+`","total":499,"dropoff":{"lat":12.9761,"lng":77.6012}}`, true, c).Hash()
	for _, b := range []string{
		`{"restaurant_id":"` + rid + `","total":499.01,"dropoff":{"lat":12.9761,"lng":77.6012}}`,
		`{"restaurant_id":"` + rid + `","total":499,"dropoff":{"lat":12.9762,"lng":77.6012}}`,
		`{"restaurant_id":"00000000-0000-4000-8000-000000000001","total":499,"dropoff":{"lat":12.9761,"lng":77.6012}}`,
	} {
		if mustNorm(t, b, true, c).Hash() == base {
			t.Fatalf("expected different hash for %s", b)
		}
	}
}

func TestSeededDropoffFallback(t *testing.T) {
	n := mustNorm(t, `{"restaurant_id":"`+rid+`","total":100}`, true, Context{RestaurantPickup: pickup, CustomerDropoff: &seed})
	if n.Dropoff != seed || n.DropoffSource != "customer_seed" {
		t.Fatalf("expected seeded fallback, got %+v", n)
	}
	// No fallback in normal mode, and none without a seed.
	wantErr(t, `{"restaurant_id":"`+rid+`","total":100,"items":[{"name":"x","quantity":1,"price":100}]}`, false,
		Context{RestaurantPickup: pickup, CustomerDropoff: &seed}, apperr.KindUnprocessable, "DROPOFF_REQUIRED")
	wantErr(t, `{"restaurant_id":"`+rid+`","total":100}`, true, Context{RestaurantPickup: pickup}, apperr.KindUnprocessable, "DROPOFF_REQUIRED")
}

func TestTotalRules(t *testing.T) {
	c := Context{RestaurantPickup: pickup}
	dz := `"dropoff":{"lat":1,"lng":1}`
	// Derived from fully priced items (both modes).
	n := mustNorm(t, `{"restaurant_id":"`+rid+`",`+dz+`,"items":[{"name":"a","quantity":3,"price":0.10},{"name":"b","quantity":1,"price":2}]}`, true, c)
	if n.Total.String() != "2.30" || n.TotalSource != "derived_items" {
		t.Fatalf("derived total: %+v", n)
	}
	n = mustNorm(t, `{"restaurant_id":"`+rid+`",`+dz+`,"total":2.3,"items":[{"name":"a","quantity":3,"price":0.10},{"name":"b","quantity":1,"price":2}]}`, false, c)
	if n.Total.String() != "2.30" || n.ItemsDiscrepant {
		t.Fatalf("normal matching total: %+v", n)
	}
	// Never invent a price.
	wantErr(t, `{"restaurant_id":"`+rid+`",`+dz+`,"items":[{"name":"a","quantity":1}]}`, true, c, apperr.KindUnprocessable, "TOTAL_REQUIRED")
	wantErr(t, `{"restaurant_id":"`+rid+`",`+dz+`}`, true, c, apperr.KindUnprocessable, "TOTAL_REQUIRED")
	// Normal mode rejects mismatched or unverifiable totals.
	wantErr(t, `{"restaurant_id":"`+rid+`",`+dz+`,"total":5,"items":[{"name":"a","quantity":1,"price":4}]}`, false, c, apperr.KindUnprocessable, "TOTAL_MISMATCH")
	wantErr(t, `{"restaurant_id":"`+rid+`",`+dz+`,"total":5}`, false, c, apperr.KindUnprocessable, "TOTAL_UNVERIFIABLE")
	// Amount validation.
	wantErr(t, `{"restaurant_id":"`+rid+`",`+dz+`,"total":0}`, true, c, apperr.KindUnprocessable, "INVALID_AMOUNT")
	wantErr(t, `{"restaurant_id":"`+rid+`",`+dz+`,"total":-1}`, true, c, apperr.KindUnprocessable, "INVALID_AMOUNT")
	wantErr(t, `{"restaurant_id":"`+rid+`",`+dz+`,"total":1.005}`, true, c, apperr.KindUnprocessable, "INVALID_AMOUNT")
	wantErr(t, `{"restaurant_id":"`+rid+`",`+dz+`,"total":"499"}`, true, c, apperr.KindInvalid, "INVALID_REQUEST")
	wantErr(t, `{"restaurant_id":"`+rid+`",`+dz+`,"total":99999999}`, true, c, apperr.KindUnprocessable, "INVALID_AMOUNT")
}

func TestStructuralValidation(t *testing.T) {
	c := Context{RestaurantPickup: pickup}
	dz := `"dropoff":{"lat":1,"lng":1},"total":1`
	cases := map[string]string{
		`not json`:                            "INVALID_REQUEST",
		`[]`:                                  "INVALID_REQUEST",
		`{"total":1}`:                         "INVALID_REQUEST", // missing restaurant
		`{"restaurant_id":"nope",` + dz + `}`: "INVALID_REQUEST",
		`{"restaurant_id":123,` + dz + `}`:    "INVALID_REQUEST",
		`{"restaurant_id":"` + rid + `","restaurantId":"00000000-0000-4000-8000-000000000001",` + dz + `}`:            "CONTRADICTORY_ALIASES",
		`{"restaurant_id":"` + rid + `","total":1,"dropoff":{"lat":1,"lng":1},"delivery_location":{"lat":1,"lng":2}}`: "CONTRADICTORY_ALIASES",
		`{"restaurant_id":"` + rid + `","total":1,"dropoff":{"lat":"1","lng":1}}`:                                     "INVALID_REQUEST",
		`{"restaurant_id":"` + rid + `","total":1,"dropoff":{"lat":1}}`:                                               "INVALID_REQUEST",
		`{"restaurant_id":"` + rid + `",` + dz + `,"items":[{"name":"","quantity":1}]}`:                               "INVALID_REQUEST",
		`{"restaurant_id":"` + rid + `",` + dz + `,"items":[{"name":"a","quantity":0}]}`:                              "INVALID_REQUEST",
		`{"restaurant_id":"` + rid + `",` + dz + `,"items":[{"name":"a","quantity":1.5}]}`:                            "INVALID_REQUEST",
		`{"restaurant_id":"` + rid + `",` + dz + `,"items":{}}`:                                                       "INVALID_REQUEST",
		`{"restaurant_id":"` + rid + `",` + dz + `} {}`:                                                               "INVALID_REQUEST",
	}
	for body, code := range cases {
		wantErr(t, body, true, c, apperr.KindInvalid, code)
	}
	wantErr(t, `{"restaurant_id":"`+rid+`","total":1,"dropoff":{"lat":95,"lng":1}}`, true, c, apperr.KindUnprocessable, "INVALID_LOCATION")
	// Unknown fields: ignored in eval, rejected in normal mode.
	wantErr(t, `{"restaurant_id":"`+rid+`",`+dz+`,"items":[{"name":"a","quantity":1,"price":1}],"note":"x"}`, false, c, apperr.KindInvalid, "INVALID_REQUEST")
	mustNorm(t, `{"restaurant_id":"`+rid+`",`+dz+`,"note":"x"}`, true, c)
}

func TestGlobalCoordinatesNoGeofence(t *testing.T) {
	for _, d := range []string{`{"lat":28.6139,"lng":77.209}`, `{"lat":51.5074,"lng":-0.1278}`, `{"lat":-33.86,"lng":151.2}`} {
		mustNorm(t, `{"restaurant_id":"`+rid+`","total":1,"dropoff":`+d+`}`, true, Context{RestaurantPickup: geo.Point{Lat: 51.5, Lng: -0.12}})
	}
}
