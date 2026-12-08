"""Pull ~10k Sentinel-2 L2A NDVI parcel-date rows via CDSE openEO.

Sizing (default):
  ~100 fields × 5 years × ~20 clear dates ≈ 10,000 rows

Run on CDSE JupyterLab (OpenEO kernel) or locally after:
  pip install openeo

Examples:
  python scripts/cdse_openeo_ndvi_10k.py --dry-run
  python scripts/cdse_openeo_ndvi_10k.py --geojson data/pakistan_farmland_sample.geojson
  python scripts/cdse_openeo_ndvi_10k.py --geojson fields.geojson --max-fields 80 --start 2020-01-01 --end 2024-12-31
"""

from __future__ import annotations

import argparse
import json
import math
import sys
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]

# ~10k target: fields × years × dates_per_year
DEFAULT_MAX_FIELDS = 100
DEFAULT_START = "2019-01-01"
DEFAULT_END = "2023-12-31"  # 5 years
DEFAULT_DATES_PER_YEAR = 20  # clear/usable after SCL mask (estimate)
DEFAULT_OUT = ROOT / "data" / "ndvi_s2_l2a_10k.csv"


def parse_args() -> argparse.Namespace:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument(
        "--geojson",
        type=Path,
        default=None,
        help="FeatureCollection of field polygons (EPSG:4326). "
        "Uses id / parcel_id property when present.",
    )
    parser.add_argument("--max-fields", type=int, default=DEFAULT_MAX_FIELDS)
    parser.add_argument("--start", default=DEFAULT_START, help="YYYY-MM-DD")
    parser.add_argument("--end", default=DEFAULT_END, help="YYYY-MM-DD")
    parser.add_argument(
        "--dates-per-year",
        type=int,
        default=DEFAULT_DATES_PER_YEAR,
        help="Estimated usable dates/year for --dry-run sizing only",
    )
    parser.add_argument("--out", type=Path, default=DEFAULT_OUT)
    parser.add_argument("--job-title", default="acre_risk_s2_ndvi_10k")
    parser.add_argument(
        "--max-cloud-cover",
        type=float,
        default=90.0,
        help="load_collection cloud cover filter (percent)",
    )
    parser.add_argument(
        "--pad-deg",
        type=float,
        default=0.01,
        help="Padding around parcel bbox in degrees",
    )
    parser.add_argument(
        "--dry-run",
        action="store_true",
        help="Print sizing / bbox only; do not call CDSE",
    )
    parser.add_argument(
        "--smoke",
        action="store_true",
        help="Sync-download one seasonal NDVI GeoTIFF for the bbox (no CSV)",
    )
    return parser.parse_args()


def years_between(start: str, end: str) -> float:
    y0, m0, d0 = (int(x) for x in start.split("-"))
    y1, m1, d1 = (int(x) for x in end.split("-"))
    return max((y1 - y0) + (m1 - m0) / 12.0 + (d1 - d0) / 365.0, 0.1)


def estimate_rows(n_fields: int, start: str, end: str, dates_per_year: int) -> int:
    return int(round(n_fields * years_between(start, end) * dates_per_year))


def iter_rings(geometry: dict) -> list[list[list[float]]]:
    gtype = geometry.get("type")
    coords = geometry.get("coordinates")
    if not gtype or coords is None:
        return []
    if gtype == "Polygon":
        return [coords[0]] if coords else []
    if gtype == "MultiPolygon":
        return [poly[0] for poly in coords if poly]
    return []


def feature_bbox(features: list[dict]) -> dict[str, float]:
    xs: list[float] = []
    ys: list[float] = []
    for feat in features:
        for ring in iter_rings(feat.get("geometry") or {}):
            for pt in ring:
                xs.append(float(pt[0]))
                ys.append(float(pt[1]))
    if not xs:
        raise ValueError("No polygon coordinates found in GeoJSON")
    return {
        "west": min(xs),
        "south": min(ys),
        "east": max(xs),
        "north": max(ys),
    }


def load_feature_collection(path: Path, max_fields: int) -> dict:
    with path.open(encoding="utf-8") as handle:
        data = json.load(handle)
    if data.get("type") != "FeatureCollection":
        raise ValueError(f"{path} must be a GeoJSON FeatureCollection")
    features = [f for f in data.get("features") or [] if f.get("geometry")]
    if not features:
        raise ValueError(f"No features with geometry in {path}")

    selected = features[: max(1, max_fields)]
    for i, feat in enumerate(selected):
        props = feat.setdefault("properties", {}) or {}
        feat["properties"] = props
        if not props.get("parcel_id"):
            props["parcel_id"] = str(props.get("id") or feat.get("id") or f"field_{i + 1}")
    return {"type": "FeatureCollection", "features": selected}


def print_sizing(n_fields: int, start: str, end: str, dates_per_year: int, extent: dict | None) -> None:
    rows = estimate_rows(n_fields, start, end, dates_per_year)
    print("=== CDSE openEO NDVI sizing ===")
    print(f"fields:          {n_fields}")
    print(f"temporal:        {start} → {end} (~{years_between(start, end):.1f} y)")
    print(f"est. dates/year: {dates_per_year} (after cloud mask; actual varies)")
    print(f"est. rows:       ~{rows:,}  (target ~10,000)")
    if extent:
        print(
            "bbox:            "
            f"{extent['west']:.5f},{extent['south']:.5f} → "
            f"{extent['east']:.5f},{extent['north']:.5f}"
        )
    if rows < 7000 or rows > 14000:
        scale = math.sqrt(10000 / max(rows, 1))
        suggest = max(10, int(round(n_fields * (10000 / max(rows, 1)))))
        print(
            f"note:            estimate off ~10k; try --max-fields {suggest} "
            f"or adjust --start/--end (scale≈{scale:.2f})"
        )


def connect():
    try:
        import openeo
    except ImportError as exc:
        raise SystemExit(
            "Missing openeo. On CDSE Jupyter use the OpenEO kernel, "
            "or locally: pip install openeo"
        ) from exc
    connection = openeo.connect("openeo.dataspace.copernicus.eu")
    connection.authenticate_oidc()
    return connection


def build_ndvi_cube(connection, spatial_extent: dict, start: str, end: str, max_cloud_cover: float):
    cube = connection.load_collection(
        "SENTINEL2_L2A",
        spatial_extent=spatial_extent,
        temporal_extent=[start, end],
        bands=["B04", "B08", "SCL"],
        max_cloud_cover=max_cloud_cover,
    )
    b04 = cube.band("B04")
    b08 = cube.band("B08")
    scl = cube.band("SCL")
    ndvi = (b08 - b04) / (b08 + b04)
    # SCL: 4 veg, 5 bare, 6 water, 7 unclassified
    keep = (scl == 4) | (scl == 5) | (scl == 6) | (scl == 7)
    return ndvi.mask(~keep)


def run_smoke(connection, spatial_extent: dict, start: str, end: str, max_cloud_cover: float, out: Path) -> None:
    # Short Kharif-ish window from start year for a quick sync check
    y = start[:4]
    short_extent = [f"{y}-06-01", f"{y}-09-30"]
    cube = connection.load_collection(
        "SENTINEL2_L2A",
        spatial_extent=spatial_extent,
        temporal_extent=short_extent,
        bands=["B04", "B08", "SCL"],
        max_cloud_cover=max_cloud_cover,
    )
    b04 = cube.band("B04")
    b08 = cube.band("B08")
    scl = cube.band("SCL")
    ndvi = (b08 - b04) / (b08 + b04)
    keep = (scl == 4) | (scl == 5) | (scl == 6) | (scl == 7)
    ndvi = ndvi.mask(~keep).median_time()
    out = out.with_suffix(".tif")
    out.parent.mkdir(parents=True, exist_ok=True)
    print(f"Smoke download → {out} ({short_extent[0]} → {short_extent[1]})")
    ndvi.download(str(out))
    print("OK smoke test")


def run_batch(
    connection,
    fc: dict,
    spatial_extent: dict,
    start: str,
    end: str,
    max_cloud_cover: float,
    out: Path,
    job_title: str,
) -> None:
    ndvi = build_ndvi_cube(connection, spatial_extent, start, end, max_cloud_cover)
    timeseries = ndvi.aggregate_spatial(geometries=fc, reducer="mean")
    out.parent.mkdir(parents=True, exist_ok=True)
    job = timeseries.create_job(title=job_title, out_format="CSV")
    print(f"Starting batch job: {job_title}")
    job.start_and_wait()
    print(f"Job {job.job_id} status={job.status()}")
    job.get_results().download_file(str(out))
    print(f"Saved CSV → {out.resolve()}")
    print("Map columns to ndvi_observations: parcel_id, obs_date, ndvi_mean, source='sentinel2_l2a'")


def default_geojson_candidates() -> list[Path]:
    return [
        ROOT / "data" / "pakistan_farmland_sample.geojson",
        ROOT / "data" / "pakistan_fields.geojson",
        ROOT / "data" / "parcels.geojson",
        ROOT / "fields_pilot.geojson",
    ]


def resolve_geojson(path: Path | None) -> Path:
    if path is not None:
        if not path.is_file():
            raise FileNotFoundError(path)
        return path
    for candidate in default_geojson_candidates():
        if candidate.is_file():
            print(f"Using GeoJSON: {candidate}")
            return candidate
    raise FileNotFoundError(
        "No GeoJSON found. Pass --geojson path/to/fields.geojson "
        f"(looked for: {', '.join(str(p) for p in default_geojson_candidates())})"
    )


def main() -> int:
    args = parse_args()

    if args.smoke and args.geojson is None and args.dry_run:
        # bbox-only dry smoke sizing
        extent = {"west": 73.05, "south": 31.38, "east": 73.15, "north": 31.48}
        print_sizing(0, args.start, args.end, args.dates_per_year, extent)
        return 0

    geojson_path = resolve_geojson(args.geojson)
    fc = load_feature_collection(geojson_path, args.max_fields)
    n_fields = len(fc["features"])
    raw_extent = feature_bbox(fc["features"])
    spatial_extent = {
        "west": raw_extent["west"] - args.pad_deg,
        "south": raw_extent["south"] - args.pad_deg,
        "east": raw_extent["east"] + args.pad_deg,
        "north": raw_extent["north"] + args.pad_deg,
    }

    print_sizing(n_fields, args.start, args.end, args.dates_per_year, spatial_extent)
    print(f"geojson:         {geojson_path} (using first {n_fields} features)")
    print(f"out:             {args.out}")

    if args.dry_run:
        print("dry-run: no CDSE job started")
        return 0

    connection = connect()
    if args.smoke:
        run_smoke(connection, spatial_extent, args.start, args.end, args.max_cloud_cover, args.out)
        return 0

    run_batch(
        connection,
        fc,
        spatial_extent,
        args.start,
        args.end,
        args.max_cloud_cover,
        args.out,
        args.job_title,
    )
    return 0


if __name__ == "__main__":
    try:
        raise SystemExit(main())
    except KeyboardInterrupt:
        print("Interrupted", file=sys.stderr)
        raise SystemExit(130)
