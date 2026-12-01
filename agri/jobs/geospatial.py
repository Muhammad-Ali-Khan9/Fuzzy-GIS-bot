"""Load parcel boundaries and per-parcel NDVI into PostGIS."""

from __future__ import annotations

import json
import logging
from datetime import date

from agri.config import get_settings
from agri.db import connect

logger = logging.getLogger(__name__)


def load_parcels() -> int:
    settings = get_settings()
    if not settings.parcels_path.is_file():
        raise FileNotFoundError(f"Parcel file not found: {settings.parcels_path}")
    collection = json.loads(settings.parcels_path.read_text(encoding="utf-8"))
    written = 0
    with connect() as conn:
        for feature in collection["features"]:
            props = feature["properties"]
            parcel_id = str(props["id"])
            conn.execute(
                """
                INSERT INTO parcels (id, name, crop, geom)
                VALUES (
                    %s, %s, %s,
                    ST_Multi(ST_SetSRID(ST_GeomFromGeoJSON(%s), 4326))
                )
                ON CONFLICT (id) DO NOTHING
                """,
                (
                    parcel_id,
                    props.get("name") or parcel_id,
                    props.get("crop"),
                    json.dumps(feature["geometry"]),
                ),
            )
            conn.execute(
                """
                INSERT INTO parcel_versions (parcel_id, name, crop, geom)
                VALUES (
                    %s, %s, %s,
                    ST_Multi(ST_SetSRID(ST_GeomFromGeoJSON(%s), 4326))
                )
                """,
                (
                    parcel_id,
                    props.get("name") or parcel_id,
                    props.get("crop"),
                    json.dumps(feature["geometry"]),
                ),
            )
            written += 1
        conn.commit()
    logger.info("Stored %s parcel versions from %s", written, settings.parcels_path)
    return written


def compute_ndvi(obs_date: date | None = None) -> int:
    """Zonal mean of the sample COG for every parcel. TiTiler serves the same file."""
    import numpy as np
    import rasterio
    from rasterio.errors import WindowError
    from rasterio.features import geometry_mask
    from rasterio.windows import Window, from_bounds
    from shapely.geometry import shape

    settings = get_settings()
    if not settings.cog_path.is_file():
        raise FileNotFoundError(
            f"NDVI raster not found: {settings.cog_path}. Run: python scripts/make_sample_ndvi.py"
        )
    day = obs_date or date.today()
    written = 0
    with connect() as conn, rasterio.open(settings.cog_path) as src:
        rows = conn.execute("SELECT id, ST_AsGeoJSON(geom) AS geojson FROM parcels ORDER BY id").fetchall()
        if not rows:
            raise RuntimeError("No parcels in the database. Load parcels first.")
        for row in rows:
            geojson = row["geojson"]
            geometry = shape(json.loads(geojson) if isinstance(geojson, str) else geojson)
            bounds = geometry.bounds
            window = from_bounds(*bounds, transform=src.transform).round_offsets().round_lengths()
            try:
                window = window.intersection(Window(0, 0, src.width, src.height))
            except WindowError:
                window = Window(0, 0, 0, 0)
            if window.width <= 0 or window.height <= 0:
                logger.warning("Parcel %s is outside %s", row["id"], settings.cog_path)
                continue
            data = src.read(1, window=window, masked=True)
            transform = src.window_transform(window)
            inside = geometry_mask(
                [geometry],
                transform=transform,
                invert=True,
                out_shape=(data.shape[-2], data.shape[-1]),
                all_touched=True,
            )
            values = np.ma.array(np.asarray(data), mask=np.ma.getmaskarray(data) | ~inside)
            if values.count() == 0:
                logger.warning("Parcel %s has no NDVI pixels", row["id"])
                continue
            mean = float(values.mean())
            conn.execute(
                """
                INSERT INTO ndvi_observations (parcel_id, obs_date, ndvi_mean, cog_path, source)
                VALUES (%s, %s, %s, %s, 'local_raster')
                """,
                (row["id"], day, round(mean, 4), str(settings.cog_path)),
            )
            written += 1
        conn.commit()
    logger.info("Wrote NDVI for %s parcels on %s", written, day.isoformat())
    return written
