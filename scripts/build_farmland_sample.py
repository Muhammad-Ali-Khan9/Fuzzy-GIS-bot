"""Sample farmland polygons from the Geofabrik landuse shapefile into project GeoJSON."""

from __future__ import annotations

import json
import math
from pathlib import Path

import shapefile

ROOT = Path(__file__).resolve().parents[1]
SHP = ROOT / "data cog" / "gis_osm_landuse_a_free_1.shp"
OUT = ROOT / "data" / "pakistan_farmland_sample.geojson"

# (label, south, west, north, east), roughly regional boxes across Pakistan
REGIONS = [
    ("Okara", 30.55, 73.20, 30.95, 73.70),
    ("Faisalabad", 31.10, 72.80, 31.60, 73.50),
    ("Lahore", 31.20, 74.00, 31.70, 74.60),
    ("Multan", 29.90, 71.20, 30.40, 71.80),
    ("Bahawalpur", 29.10, 71.40, 29.60, 72.00),
    ("Sargodha", 31.90, 72.40, 32.30, 73.00),
    ("Hyderabad", 25.20, 68.10, 25.60, 68.60),
    ("Peshawar", 33.80, 71.30, 34.20, 71.80),
]

PER_REGION = 8
MIN_HA = 5.0
MAX_HA = 400.0
ALLOWED = {"farmland", "orchard", "farm"}


def ring_area_ha(coords: list[list[float]]) -> float:
    if len(coords) < 4:
        return 0.0
    lat0 = sum(point[1] for point in coords) / len(coords)
    meters_lat = 110540.0
    meters_lon = 111320.0 * math.cos(math.radians(lat0))
    area = 0.0
    for (lon1, lat1), (lon2, lat2) in zip(coords, coords[1:]):
        area += lon1 * meters_lon * lat2 * meters_lat - lon2 * meters_lon * lat1 * meters_lat
    return abs(area) / 2.0 / 10000.0


def shape_to_polygon(shape_obj) -> list[list[float]] | None:
    try:
        points = shape_obj.points
        parts = shape_obj.parts
        shape_type = int(shape_obj.shapeType)
    except Exception:
        return None
    if not points or shape_type not in (5, 15, 25):  # POLYGON, POLYGONZ, POLYGONM
        return None
    # pyshp: parts mark ring starts; use exterior (first) ring only
    starts = list(parts) + [len(points)]
    start, end = starts[0], starts[1]
    ring = [[float(x), float(y)] for x, y in points[start:end]]
    if len(ring) < 4:
        return None
    if ring[0] != ring[-1]:
        ring.append(ring[0])
    return ring


def centroid(ring: list[list[float]]) -> tuple[float, float]:
    xs = [p[0] for p in ring[:-1]]
    ys = [p[1] for p in ring[:-1]]
    return sum(xs) / len(xs), sum(ys) / len(ys)


def in_region(lon: float, lat: float, south: float, west: float, north: float, east: float) -> bool:
    return west <= lon <= east and south <= lat <= north


def main() -> None:
    if not SHP.is_file():
        raise FileNotFoundError(f"Missing shapefile: {SHP}")

    reader = shapefile.Reader(str(SHP))
    field_names = [field[0].lower() for field in reader.fields[1:]]
    fclass_i = field_names.index("fclass")
    osm_i = field_names.index("osm_id")
    name_i = field_names.index("name")

    buckets: dict[str, list[tuple[float, dict]]] = {label: [] for label, *_ in REGIONS}
    scanned = 0
    farmland = 0

    for index in range(len(reader)):
        scanned += 1
        try:
            rec = reader.record(index)
            shape_obj = reader.shape(index)
        except Exception:
            continue
        fclass = str(rec[fclass_i] or "").strip().lower()
        if fclass not in ALLOWED:
            continue
        farmland += 1
        ring = shape_to_polygon(shape_obj)
        if ring is None:
            continue
        area = ring_area_ha(ring)
        if area < MIN_HA or area > MAX_HA:
            continue
        lon, lat = centroid(ring)
        for label, south, west, north, east in REGIONS:
            if not in_region(lon, lat, south, west, north, east):
                continue
            if len(buckets[label]) >= PER_REGION * 3:
                break
            osm_id = str(rec[osm_i] or "").strip()
            raw_name = str(rec[name_i] or "").strip()
            buckets[label].append(
                (
                    area,
                    {
                        "osm_id": osm_id,
                        "fclass": fclass,
                        "raw_name": raw_name,
                        "lon": lon,
                        "lat": lat,
                        "area_ha": round(area, 2),
                        "ring": ring,
                    },
                )
            )
            break

    features = []
    seq = 1
    for label, *_ in REGIONS:
        chosen = sorted(buckets[label], key=lambda item: item[0])[:PER_REGION]
        for area, item in chosen:
            parcel_id = f"PK{seq:02d}"
            name = item["raw_name"] or f"{label} field {seq}"
            features.append(
                {
                    "type": "Feature",
                    "properties": {
                        "id": parcel_id,
                        "name": name,
                        "crop": item["fclass"] if item["fclass"] != "farm" else "farmland",
                        "osm_id": item["osm_id"],
                        "area_ha": item["area_ha"],
                        "region": label,
                    },
                    "geometry": {"type": "Polygon", "coordinates": [item["ring"]]},
                }
            )
            seq += 1

    collection = {"type": "FeatureCollection", "features": features}
    OUT.parent.mkdir(parents=True, exist_ok=True)
    OUT.write_text(json.dumps(collection, indent=2), encoding="utf-8")
    print(f"scanned={scanned} farmland_like={farmland} wrote={len(features)} -> {OUT}")
    for label, *_ in REGIONS:
        count = sum(1 for f in features if f["properties"]["region"] == label)
        print(f"  {label}: {count}")


if __name__ == "__main__":
    main()
