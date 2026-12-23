# VROOM Batch 7 isolated spike

This is an isolated P5 preparation spike. It does not modify the application
dispatch path.

Upstream inspected: `VROOM-Project/vroom` and `VROOM-Project/vroom-docker`.
The official Docker README identifies `ghcr.io/vroom-project/vroom-docker:v1.15.0`
as the pinned image, with VROOM core v1.15.0 and vroom-express v0.12.0. VROOM
is BSD-2-Clause; routing/map data has separate upstream licensing and
attribution requirements.

The API requires coordinates in `[longitude, latitude]`, durations in seconds
and distances in metres. This proof uses VROOM's directed custom `car` matrix,
so it exercises the solver without replacing the existing OSRM adapter.

Run:

```powershell
docker run -d --rm --name codex-batch07-vroom -p 13000:3000 `
  -e VROOM_ROUTER=osrm ghcr.io/vroom-project/vroom-docker:v1.15.0
./verify.ps1
docker stop codex-batch07-vroom
```

The input has one capacity-2 vehicle and two pickup/delivery shipments. The
verification checks both pickups precede their matching deliveries, capacity
is respected, pickup/delivery service times and pickup/delivery time windows
are accepted, and the directed matrix is used. A malformed request and a
capacity-infeasible request are negative controls for solver failure. Timeout
behavior requires a deliberately large instance and was not run in this
timeboxed spike; it is pending before production consideration.
