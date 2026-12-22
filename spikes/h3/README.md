# h3-go v4.6.0 isolated spike

This is a nested standalone module so the optional spike does not alter the
Tomato application dependency graph. It uses the pinned pure-Go `h3-go/v4`
release, maps fixed global coordinates to resolution-8 cells, and aggregates
counts by cell. Verify with:

```text
cd spikes/h3
go mod download
CGO_ENABLED=0 go run .
CGO_ENABLED=0 go build .
```

`aggregation.go` also provides an isolated demand/supply aggregation: only
`READY` orders count as demand, and only free rider slots with a fresh location
count as supply. It does not calculate surge or alter nearest-rider dispatch.
