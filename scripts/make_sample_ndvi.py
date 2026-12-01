"""Write data/ndvi_sample.tif so TiTiler and the zonal-stats task share one raster."""

from __future__ import annotations

import json
from pathlib import Path

import rasterio
from rasterio.enums import Resampling
from rasterio.features import rasterize
from rasterio.transform import from_bounds
from shapely.geometry import shape

ROOT = Path(__file__).resolve().parents[1]
PARCELS = ROOT / "data" / "parcels.geojson"
OUT = ROOT / "data" / "ndvi_sample.tif"

# Fixed means so the demo has one healthy, one watch, and one stressed field.
NDVI = {
    "P01": 0.78,
    "P02": 0.47,
    "P03": 0.23,
    "P04": 0.66,
}


def main() -> None:
    collection = json.loads(PARCELS.read_text(encoding="utf-8"))
    shapes = []
    minx = miny = 1e9
    maxx = maxy = -1e9
    for feature in collection["features"]:
        parcel_id = feature["properties"]["id"]
        geometry = shape(feature["geometry"])
        shapes.append((geometry, NDVI[parcel_id]))
        left, bottom, right, top = geometry.bounds
        minx, miny = min(minx, left), min(miny, bottom)
        maxx, maxy = max(maxx, right), max(maxy, top)

    pad = 0.002
    minx -= pad
    miny -= pad
    maxx += pad
    maxy += pad
    pixel = 0.00008
    width = max(1, int(round((maxx - minx) / pixel)))
    height = max(1, int(round((maxy - miny) / pixel)))
    transform = from_bounds(minx, miny, maxx, maxy, width, height)
    array = rasterize(
        shapes,
        out_shape=(height, width),
        transform=transform,
        fill=0.12,
        dtype="float32",
        all_touched=True,
    )
    block = 256 if min(width, height) >= 256 else 64
    profile = {
        "driver": "GTiff",
        "height": height,
        "width": width,
        "count": 1,
        "dtype": "float32",
        "crs": "EPSG:4326",
        "transform": transform,
        "tiled": True,
        "blockxsize": block,
        "blockysize": block,
        "compress": "deflate",
    }
    OUT.parent.mkdir(parents=True, exist_ok=True)
    with rasterio.open(OUT, "w", **profile) as dataset:
        dataset.write(array, 1)
    with rasterio.open(OUT, "r+") as dataset:
        dataset.build_overviews([2, 4], Resampling.average)
        dataset.update_tags(ns="rio_overview", resampling="average")
    print(f"Wrote {OUT} ({width} x {height})")


if __name__ == "__main__":
    main()
