"""Pull mapped farmland polygons in Punjab from OpenStreetMap."""

from __future__ import annotations

import json
import math
from pathlib import Path

import httpx

ROOT = Path(__file__).resolve().parents[1]
OUT = ROOT / "data" / "pakistan_fields.geojson"

BBOXES = [
    (30.70, 73.40, 30.82, 73.55),  # Okara canal colony
    (30.55, 73.00, 30.68, 73.18),  # Sahiwal
    (31.25, 73.20, 31.38, 73.38),  # Faisalabad countryside
    (32.00, 72.55, 32.12, 72.75),  # Sargodha orchards
]


def ring_area_ha(coords: list[list[float]]) -> float:
    if len(coords) < 4:
        return 0.0
    lat0 = sum(point[1] for point in coords) / len(coords)
    meters_lat = 110540
    meters_lon = 111320 * math.cos(math.radians(lat0))
    area = 0.0
    for (lon1, lat1), (lon2, lat2) in zip(coords, coords[1:]):
        area += lon1 * meters_lon * lat2 * meters_lat - lon2 * meters_lon * lat1 * meters_lat
    return abs(area) / 2 / 10000


def fetch(bbox: tuple[float, float, float, float]) -> list[dict]:
    south, west, north, east = bbox
    query = f"""
    [out:json][timeout:40];
    (
      way["landuse"="farmland"]({south},{west},{north},{east});
      way["landuse"="orchard"]({south},{west},{north},{east});
      way["landuse"="farm"]({south},{west},{north},{east});
    );
    out geom 80;
    """
    response = httpx.post(
        "https://overpass-api.de/api/interpreter",
        data={"data": query},
        timeout=60,
        headers={"User-Agent": "agri-prototype/0.1 (research prototype)"},
    )
    response.raise_for_status()
    return response.json().get("elements", [])


def main() -> None:
    chosen = []
    seen = set()
    for bbox in BBOXES:
        elements = fetch(bbox)
        print(f"{bbox}: {len(elements)} ways")
        for element in elements:
            geometry = element.get("geometry") or []
            if len(geometry) < 4:
                continue
            ring = [[point["lon"], point["lat"]] for point in geometry]
            if ring[0] != ring[-1]:
                ring.append(ring[0])
            area = ring_area_ha(ring)
            if area < 8 or area > 400:
                continue
            key = (round(ring[0][0], 4), round(ring[0][1], 4))
            if key in seen:
                continue
            seen.add(key)
            tags = element.get("tags") or {}
            chosen.append((area, element["id"], tags, ring))
        if len(chosen) >= 4:
            break
    chosen.sort(key=lambda item: item[0])
    features = []
    for index, (area, osm_id, tags, ring) in enumerate(chosen[:4], start=1):
        crop = tags.get("crop") or tags.get("produce") or tags.get("landuse") or "farmland"
        name = tags.get("name") or f"Punjab field {index}"
        features.append(
            {
                "type": "Feature",
                "properties": {
                    "id": f"PK{index:02d}",
                    "name": name,
                    "crop": crop,
                    "osm_id": osm_id,
                    "area_ha": round(area, 1),
                },
                "geometry": {"type": "Polygon", "coordinates": [ring]},
            }
        )
        print(f"PK{index:02d} osm:{osm_id} {area:.1f} ha {crop} {name}")
    if len(features) < 4:
        raise SystemExit(f"only found {len(features)} fields in range")
    OUT.write_text(json.dumps({"type": "FeatureCollection", "features": features}, indent=2), encoding="utf-8")
    print(f"wrote {OUT}")


if __name__ == "__main__":
    main()
