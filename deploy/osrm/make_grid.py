"""Generate a small SYNTHETIC road grid as OSM XML for exercising a real,
self-hosted OSRM engine in tests (no map download, no ODbL data).

The grid is centred on the default demo coordinate (12.9716, 77.5946) with
N x N intersections spaced ~250 m apart and two-way residential streets.
It is NOT a real city road network: durations returned by OSRM on it prove
the integration path, not real-world travel times.

Usage: python deploy/osrm/make_grid.py out.osm [N] [spacing_m]
"""
import math, sys

out = sys.argv[1]
n = int(sys.argv[2]) if len(sys.argv) > 2 else 21
spacing = float(sys.argv[3]) if len(sys.argv) > 3 else 250.0
lat0, lng0 = 12.9716, 77.5946
dlat = spacing / 111320.0
dlng = spacing / (111320.0 * math.cos(math.radians(lat0)))
half = n // 2
with open(out, "w", encoding="utf-8", newline="\n") as f:
    f.write("<?xml version='1.0' encoding='UTF-8'?>\n<osm version='0.6' generator='tomato-live make_grid.py'>\n")
    nid = lambda i, j: 1 + i * n + j
    for i in range(n):
        for j in range(n):
            f.write(f"  <node id='{nid(i, j)}' version='1' lat='{lat0 + (i - half) * dlat:.7f}' lon='{lng0 + (j - half) * dlng:.7f}'/>\n")
    wid = 1
    for i in range(n):  # east-west streets
        f.write(f"  <way id='{wid}' version='1'>\n")
        for j in range(n):
            f.write(f"    <nd ref='{nid(i, j)}'/>\n")
        f.write("    <tag k='highway' v='residential'/>\n  </way>\n")
        wid += 1
    for j in range(n):  # north-south streets
        f.write(f"  <way id='{wid}' version='1'>\n")
        for i in range(n):
            f.write(f"    <nd ref='{nid(i, j)}'/>\n")
        f.write("    <tag k='highway' v='residential'/>\n  </way>\n")
        wid += 1
    f.write("</osm>\n")
print(f"wrote {out}: {n}x{n} nodes, spacing {spacing} m")
