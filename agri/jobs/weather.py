"""AgroMonitoring fetch and the PostGIS write.

Set AGROMONITORING_API_KEY in .env. Each parcel is registered as a polygon.
The weather task then stores polygon metadata, satellite scene metadata and
zonal stats, NDVI history, current and forecast weather, accumulated
temperature and precipitation, current and historical soil, and current,
forecast, and historical UV. The API key is removed from anything stored.

Soil moisture is volumetric (m3/m3). It is scaled onto the 0..1 index the
fuzzy score already uses, and the raw reading stays in the payload.
"""

from __future__ import annotations

import json
import logging
import re
from dataclasses import dataclass
from datetime import datetime, timedelta, timezone
from urllib.parse import parse_qsl, urlencode, urlsplit, urlunsplit

import httpx
from psycopg.types.json import Json

from agri.config import get_settings
from agri.db import connect

logger = logging.getLogger(__name__)

# Volumetric water content treated as the wet end of the 0..1 moisture index.
FIELD_CAPACITY_M3 = 0.45
SOURCE = "agromonitoring"
# 10 C base. AgroMonitoring expects the accumulated-temperature threshold in Kelvin.
ACCUMULATED_TEMP_THRESHOLD_K = 283.15
HISTORY_DAYS = 30
SATELLITE_DAYS = 60
_APPID = re.compile(r"([?&])appid=[^&]*", re.IGNORECASE)


@dataclass(frozen=True)
class WeatherReading:
    observed_at: datetime
    latitude: float
    longitude: float
    temp_c: float | None
    humidity_pct: float | None
    wind_speed_ms: float | None
    clouds_pct: float | None
    rain_1h_mm: float | None
    weather_main: str | None
    weather_description: str | None
    moisture_index: float | None
    payload: dict


def _celsius(value: object) -> float | None:
    """AgroMonitoring soil temperatures are Kelvin. Weather is Celsius when units=metric."""
    if value is None:
        return None
    number = float(value)
    if number > 200:
        number -= 273.15
    return round(number, 2)


def soil_moisture_index(moisture_m3: float) -> float:
    """Map m3/m3 soil moisture onto the 0..1 index used by the fuzzy score.

    0.45 m3/m3 is treated as saturated, so a reading of 0.18 becomes 0.4.
    """
    return round(min(1.0, max(0.0, float(moisture_m3) / FIELD_CAPACITY_M3)), 4)


def _observed_at(payload: dict) -> datetime:
    observed = payload.get("dt")
    if observed is None:
        return datetime.now(timezone.utc)
    return datetime.fromtimestamp(int(observed), tz=timezone.utc)


def parse_reading(
    weather: dict,
    soil: dict,
    latitude: float,
    longitude: float,
    polygon_id: str,
) -> WeatherReading:
    """Combine current weather with the soil reading for one polygon."""
    main = weather.get("main") or {}
    wind = weather.get("wind") or {}
    rain = weather.get("rain") or {}
    if not isinstance(rain, dict):
        rain = {}
    condition = (weather.get("weather") or [{}])[0]
    clouds = weather.get("clouds")
    moisture_m3 = soil.get("moisture")
    if moisture_m3 is None:
        raise RuntimeError("AgroMonitoring soil response did not include moisture.")
    moisture = soil_moisture_index(float(moisture_m3))
    return WeatherReading(
        observed_at=_observed_at(soil) if soil.get("dt") is not None else _observed_at(weather),
        latitude=latitude,
        longitude=longitude,
        temp_c=_celsius(main.get("temp")),
        humidity_pct=main.get("humidity"),
        wind_speed_ms=wind.get("speed"),
        clouds_pct=clouds.get("all") if isinstance(clouds, dict) else None,
        rain_1h_mm=rain.get("1h"),
        weather_main=condition.get("main"),
        weather_description=condition.get("description"),
        moisture_index=moisture,
        payload={
            "polygon_id": polygon_id,
            "soil_moisture_m3": float(moisture_m3),
            "soil_t0_c": _celsius(soil.get("t0")),
            "soil_t10_c": _celsius(soil.get("t10")),
            "rain_3h_mm": rain.get("3h"),
            "weather": weather,
            "soil": soil,
        },
    )


def _api_error(response: httpx.Response) -> RuntimeError:
    detail = response.text[:500]
    try:
        body = response.json()
        if isinstance(body, dict):
            detail = str(body.get("message") or body.get("detail") or detail)
    except Exception:
        pass
    if response.status_code in (401, 403):
        return RuntimeError(
            f"AgroMonitoring rejected the key (HTTP {response.status_code}). "
            "Check AGROMONITORING_API_KEY."
        )
    return RuntimeError(f"AgroMonitoring HTTP {response.status_code}: {detail}")


def _request(client: httpx.Client, method: str, path: str, **kwargs) -> httpx.Response:
    settings = get_settings()
    params = dict(kwargs.pop("params", {}) or {})
    params["appid"] = settings.agromonitoring_api_key
    response = client.request(method, f"{settings.agromonitoring_base_url}{path}", params=params, **kwargs)
    if response.is_error:
        raise _api_error(response)
    return response


def _require_key() -> None:
    if not get_settings().agromonitoring_configured:
        raise RuntimeError(
            "AgroMonitoring is not connected. Set AGROMONITORING_API_KEY in .env, then rerun the weather task. "
            "The request is built in agri/jobs/weather.py."
        )


def _polygon_geometry(geojson: dict) -> dict:
    geometry = geojson
    if geometry.get("type") == "Feature":
        geometry = geometry.get("geometry") or {}
    if geometry.get("type") != "Polygon":
        raise RuntimeError("AgroMonitoring accepts a Polygon. This parcel geometry is not a polygon.")
    return geometry


def _load_parcel(parcel_id: str) -> dict:
    with connect() as conn:
        row = conn.execute(
            """
            SELECT id,
                   name,
                   CASE
                       WHEN EXISTS (
                           SELECT 1 FROM agro_polygon_records WHERE parcel_id = parcels.id
                       )
                       THEN (
                           SELECT agro_polygon_id
                           FROM agro_polygon_records
                           WHERE parcel_id = parcels.id
                           ORDER BY loaded_at DESC
                           LIMIT 1
                       )
                       ELSE agro_polygon_id
                   END AS agro_polygon_id,
                   ST_AsGeoJSON(ST_GeometryN(ST_CollectionExtract(geom, 3), 1)) AS geojson,
                   ST_Y(ST_Centroid(geom)) AS lat,
                   ST_X(ST_Centroid(geom)) AS lon
            FROM parcels
            WHERE id = %s
            """,
            (parcel_id,),
        ).fetchone()
    if row is None:
        raise RuntimeError(f"Parcel {parcel_id} is not loaded.")
    if not row["geojson"]:
        raise RuntimeError(f"Parcel {parcel_id} has no polygon geometry.")
    return {
        "parcel_id": row["id"],
        "name": row["name"],
        "agro_polygon_id": row["agro_polygon_id"],
        "geometry": json.loads(row["geojson"]),
        "lat": float(row["lat"]),
        "lon": float(row["lon"]),
    }


def _save_polygon_id(parcel_id: str, polygon_id: str | None) -> None:
    with connect() as conn:
        conn.execute(
            """
            INSERT INTO agro_polygon_records (parcel_id, agro_polygon_id)
            VALUES (%s, %s)
            """,
            (parcel_id, polygon_id or None),
        )
        conn.commit()


def _find_polygon_id(client: httpx.Client, name: str) -> str | None:
    response = _request(client, "GET", "/polygons")
    body = response.json()
    if not isinstance(body, list):
        return None
    for polygon in body:
        if isinstance(polygon, dict) and polygon.get("name") == name and polygon.get("id"):
            return str(polygon["id"])
    return None


def _duplicate_polygon_id(message: str) -> str | None:
    match = re.search(r"already existed polygon ['\"]?([0-9a-fA-F]+)['\"]?", message)
    if match:
        return match.group(1)
        
    return None


def ensure_polygon(client: httpx.Client, parcel: dict) -> str:
    """Return the AgroMonitoring polygon id, creating the field if this account does not have it."""
    stored = parcel.get("agro_polygon_id")
    if stored:
        return str(stored)
    name = str(parcel["parcel_id"])
    existing = _find_polygon_id(client, name)
    if existing:
        _save_polygon_id(name, existing)
        return existing
    try:
        response = _request(
            client,
            "POST",
            "/polygons",
            json={
                "name": name,
                "duplicated": True,
                "geo_json": {
                    "type": "Feature",
                    "properties": {},
                    "geometry": _polygon_geometry(parcel["geometry"]),
                },
            },
        )
    except RuntimeError as exc:
        reused = _duplicate_polygon_id(str(exc))
        if reused:
            _save_polygon_id(name, reused)
            return reused
        existing = _find_polygon_id(client, name)
        if existing:
            _save_polygon_id(name, existing)
            return existing
        raise
    created = response.json()
    polygon_id = created.get("id") if isinstance(created, dict) else None
    if not polygon_id:
        raise RuntimeError(f"AgroMonitoring did not return a polygon id for {name}.")
    _save_polygon_id(name, str(polygon_id))
    return str(polygon_id)


def _unix_window(days: int) -> tuple[int, int]:
    end = datetime.now(timezone.utc)
    start = end - timedelta(days=days)
    return int(start.timestamp()), int(end.timestamp())


def _redact(value):
    """Drop the API key from URLs nested in an API body before it is stored."""
    if isinstance(value, str):
        return _APPID.sub(r"\1", value).replace("?&", "?").rstrip("?&")
    if isinstance(value, list):
        return [_redact(item) for item in value]
    if isinstance(value, dict):
        return {key: _redact(item) for key, item in value.items()}
    return value


def _as_records(body) -> list[dict]:
    if isinstance(body, list):
        return [item for item in body if isinstance(item, dict)]
    if isinstance(body, dict):
        if "dt" in body or "data" in body:
            return [body]
        nested = [item for item in body.values() if isinstance(item, dict) and "dt" in item]
        if nested:
            return nested
    return []


def _coerce_dt(value) -> datetime | None:
    if value is None:
        return None
    try:
        return datetime.fromtimestamp(int(value), tz=timezone.utc)
    except (TypeError, ValueError, OSError):
        return None


def _observed_from_body(body) -> datetime:
    if isinstance(body, dict):
        found = _coerce_dt(body.get("dt"))
        if found is not None:
            return found
    stamps = [_coerce_dt(item.get("dt")) for item in _as_records(body)]
    stamps = [item for item in stamps if item is not None]
    if stamps:
        return max(stamps)
    return datetime.now(timezone.utc)


def _call(client: httpx.Client, path: str, params: dict | None = None) -> tuple[bool, object]:
    try:
        body = _request(client, "GET", path, params=params or {}).json()
    except RuntimeError as exc:
        logger.warning("AgroMonitoring %s was not stored: %s", path, exc)
        return False, {"error": str(exc)}
    return True, _redact(body)


def _get_json_url(client: httpx.Client, url: str):
    parts = urlsplit(url)
    query = [(key, value) for key, value in parse_qsl(parts.query, keep_blank_values=True) if key.lower() != "appid"]
    query.append(("appid", get_settings().agromonitoring_api_key))
    signed = urlunsplit((parts.scheme, parts.netloc, parts.path, urlencode(query), ""))
    response = client.get(signed)
    if response.is_error:
        raise _api_error(response)
    return _redact(response.json())


def _fill_scene_stats(client: httpx.Client, scenes) -> list[dict]:
    """Fetch zonal statistics for every scene and keep the original URLs."""
    filled = []
    for scene in _as_records(scenes):
        copy = dict(scene)
        stats = copy.get("stats") if isinstance(copy.get("stats"), dict) else {}
        urls = {}
        resolved = {}
        for name, url in stats.items():
            if isinstance(url, str) and url.startswith("http"):
                urls[name] = url
                try:
                    resolved[name] = _get_json_url(client, url)
                except RuntimeError as exc:
                    resolved[name] = {"error": str(exc)}
            else:
                resolved[name] = url
        copy["stats_url"] = urls
        copy["stats"] = resolved
        filled.append(copy)
    return filled


def _collect_products(client: httpx.Client, parcel: dict, polygon_id: str) -> dict[str, dict]:
    """Call every AgroMonitoring product. A refused history call is stored, not fatal."""
    history_start, history_end = _unix_window(HISTORY_DAYS)
    satellite_start, satellite_end = _unix_window(SATELLITE_DAYS)
    point = {"lat": parcel["lat"], "lon": parcel["lon"]}
    poly = {"polyid": polygon_id}
    calls = [
        ("polygon", f"/polygons/{polygon_id}", {}),
        ("satellite", "/image/search", {**poly, "start": satellite_start, "end": satellite_end}),
        ("ndvi_history", "/ndvi/history", {**poly, "start": satellite_start, "end": satellite_end}),
        ("weather", "/weather", {**point, "units": "metric"}),
        ("weather_forecast", "/weather/forecast", {**point, "units": "metric"}),
        ("weather_history", "/weather/history", {**point, "start": history_start, "end": history_end}),
        (
            "accumulated_temperature",
            "/weather/history/accumulated_temperature",
            {**point, "start": history_start, "end": history_end, "threshold": ACCUMULATED_TEMP_THRESHOLD_K},
        ),
        (
            "accumulated_precipitation",
            "/weather/history/accumulated_precipitation",
            {**point, "start": history_start, "end": history_end},
        ),
        ("soil", "/soil", poly),
        ("soil_history", "/soil/history", {**poly, "start": history_start, "end": history_end}),
        ("uvi", "/uvi", poly),
        ("uvi_forecast", "/uvi/forecast", poly),
        ("uvi_history", "/uvi/history", {**poly, "start": history_start, "end": history_end}),
    ]
    products: dict[str, dict] = {}
    for name, path, params in calls:
        ok, body = _call(client, path, params)
        if name == "satellite" and ok:
            body = {"scenes": _fill_scene_stats(client, body)}
        products[name] = {"ok": ok, "payload": body}
    return products


def _current_bodies(products: dict[str, dict]) -> tuple[dict | None, dict | None]:
    weather = products["weather"]["payload"] if products["weather"]["ok"] else None
    soil = products["soil"]["payload"] if products["soil"]["ok"] else None
    if not isinstance(weather, dict):
        weather = None
    if not isinstance(soil, dict) or soil.get("moisture") is None:
        soil = None
    return weather, soil


def fetch_agromonitoring(parcel_id: str) -> tuple[WeatherReading | None, dict[str, dict]]:
    """Register the parcel, then read the full AgroMonitoring catalog."""
    _require_key()
    parcel = _load_parcel(parcel_id)
    with httpx.Client(timeout=180) as client:
        polygon_id = ensure_polygon(client, parcel)
        products = _collect_products(client, parcel, polygon_id)
        weather, soil = _current_bodies(products)
        soil_payload = (products.get("soil") or {}).get("payload")
        soil_error = soil_payload.get("error", "") if isinstance(soil_payload, dict) else ""
        if soil is None and "HTTP 404" in soil_error:
            _save_polygon_id(parcel_id, None)
            parcel["agro_polygon_id"] = None
            polygon_id = ensure_polygon(client, parcel)
            products = _collect_products(client, parcel, polygon_id)
            weather, soil = _current_bodies(products)
    reading = None
    if soil is not None:
        reading = parse_reading(weather or {}, soil, parcel["lat"], parcel["lon"], polygon_id)
    return reading, products


def list_targets() -> list[dict]:
    """Parcel ids the weather task maps over. JSON-serializable for Airflow."""
    with connect() as conn:
        rows = conn.execute("SELECT id FROM parcels ORDER BY id").fetchall()
    if not rows:
        raise RuntimeError("No parcels to query. Load parcels before fetching weather.")
    return [{"parcel_id": row["id"]} for row in rows]


def store_reading(parcel_id: str, reading: WeatherReading) -> None:
    with connect() as conn:
        conn.execute(
            """
            INSERT INTO weather_observations (
                parcel_id, observed_at, source, latitude, longitude,
                temp_c, humidity_pct, wind_speed_ms, clouds_pct, rain_1h_mm,
                weather_main, weather_description, moisture_index, payload
            )
            VALUES (%s, %s, %s, %s, %s, %s, %s, %s, %s, %s, %s, %s, %s, %s)
            """,
            (
                parcel_id,
                reading.observed_at,
                SOURCE,
                reading.latitude,
                reading.longitude,
                reading.temp_c,
                reading.humidity_pct,
                reading.wind_speed_ms,
                reading.clouds_pct,
                reading.rain_1h_mm,
                reading.weather_main,
                reading.weather_description,
                reading.moisture_index,
                Json(reading.payload),
            ),
        )
        conn.commit()


def _store_ndvi_history(conn, parcel_id: str, body) -> None:
    for point in _as_records(body):
        data = point.get("data") if isinstance(point.get("data"), dict) else {}
        mean = data.get("mean")
        observed = _coerce_dt(point.get("dt"))
        if mean is None or observed is None:
            continue
        conn.execute(
            """
            INSERT INTO ndvi_observations (parcel_id, obs_date, ndvi_mean, cog_path, source)
            VALUES (%s, %s, %s, NULL, 'agromonitoring')
            """,
            (parcel_id, observed.date(), round(float(mean), 4)),
        )


def _store_products(parcel_id: str, products: dict[str, dict]) -> None:
    with connect() as conn:
        for name, product in products.items():
            payload = product["payload"]
            if not isinstance(payload, (dict, list)):
                payload = {"value": payload}
            conn.execute(
                """
                INSERT INTO agro_products (parcel_id, product, observed_at, ok, payload)
                VALUES (%s, %s, %s, %s, %s)
                """,
                (
                    parcel_id,
                    name,
                    _observed_from_body(payload),
                    bool(product["ok"]),
                    Json(payload),
                ),
            )
            if product["ok"]:
                _store_readings(conn, parcel_id, name, payload)
        ndvi = products.get("ndvi_history")
        if ndvi and ndvi["ok"]:
            _store_ndvi_history(conn, parcel_id, ndvi["payload"])
        conn.commit()


def _num(value) -> float | None:
    if isinstance(value, bool) or value is None:
        return None
    try:
        return float(value)
    except (TypeError, ValueError):
        return None


def _int(value) -> int | None:
    number = _num(value)
    if number is None:
        return None
    return int(number)


def _store_polygon(conn, parcel_id: str, payload: dict) -> None:
    center = payload.get("center") if isinstance(payload.get("center"), list) else []
    lon = _num(center[0]) if len(center) >= 2 else None
    lat = _num(center[1]) if len(center) >= 2 else None
    conn.execute(
        """
        INSERT INTO agro_polygon_records (
            parcel_id, agro_polygon_id, area_ha, center_lon, center_lat
        )
        VALUES (%s, %s, %s, %s, %s)
        """,
        (parcel_id, payload.get("id"), _num(payload.get("area")), lon, lat),
    )


def _store_ndvi_points(conn, parcel_id: str, payload) -> None:
    for item in _as_records(payload):
        observed = _coerce_dt(item.get("dt"))
        data = item.get("data") if isinstance(item.get("data"), dict) else {}
        if observed is None:
            continue
        conn.execute(
            """
            INSERT INTO ndvi_readings (
                parcel_id, observed_at, satellite, zoom, coverage, clouds,
                mean, min_value, max_value, median, std, p25, p75, pixel_count
            )
            VALUES (%s, %s, %s, %s, %s, %s, %s, %s, %s, %s, %s, %s, %s, %s)
            """,
            (
                parcel_id,
                observed,
                item.get("source"),
                _int(item.get("zoom")),
                _num(item.get("dc")),
                _num(item.get("cl")),
                _num(data.get("mean")),
                _num(data.get("min")),
                _num(data.get("max")),
                _num(data.get("median")),
                _num(data.get("std")),
                _num(data.get("p25")),
                _num(data.get("p75")),
                _int(data.get("num")),
            ),
        )


def _store_soil_points(conn, parcel_id: str, payload, kind: str) -> None:
    for item in _as_records(payload):
        observed = _coerce_dt(item.get("dt"))
        if observed is None:
            continue
        conn.execute(
            """
            INSERT INTO soil_readings (parcel_id, observed_at, kind, moisture_m3, t0_c, t10_c)
            VALUES (%s, %s, %s, %s, %s, %s)
            """,
            (
                parcel_id,
                observed,
                kind,
                _num(item.get("moisture")),
                _celsius(item.get("t0")),
                _celsius(item.get("t10")),
            ),
        )


def _store_weather_points(conn, parcel_id: str, payload, kind: str) -> None:
    for item in _as_records(payload):
        observed = _coerce_dt(item.get("dt"))
        if observed is None:
            continue
        main = item.get("main") if isinstance(item.get("main"), dict) else {}
        wind = item.get("wind") if isinstance(item.get("wind"), dict) else {}
        rain = item.get("rain") if isinstance(item.get("rain"), dict) else {}
        snow = item.get("snow") if isinstance(item.get("snow"), dict) else {}
        clouds = item.get("clouds") if isinstance(item.get("clouds"), dict) else {}
        condition = (item.get("weather") or [{}])[0] if isinstance(item.get("weather"), list) else {}
        conn.execute(
            """
            INSERT INTO weather_readings (
                parcel_id, observed_at, kind, temp_c, feels_like_c, temp_min_c, temp_max_c,
                pressure_hpa, humidity_pct, wind_speed_ms, wind_deg, wind_gust_ms, clouds_pct,
                rain_1h_mm, rain_3h_mm, snow_3h_mm, weather_id, weather_main, weather_description
            )
            VALUES (%s, %s, %s, %s, %s, %s, %s, %s, %s, %s, %s, %s, %s, %s, %s, %s, %s, %s, %s)
            """,
            (
                parcel_id,
                observed,
                kind,
                _celsius(main.get("temp")),
                _celsius(main.get("feels_like")),
                _celsius(main.get("temp_min")),
                _celsius(main.get("temp_max")),
                _num(main.get("pressure")),
                _num(main.get("humidity")),
                _num(wind.get("speed")),
                _num(wind.get("deg")),
                _num(wind.get("gust")),
                _num(clouds.get("all")),
                _num(rain.get("1h")),
                _num(rain.get("3h")),
                _num(snow.get("3h")),
                _int(condition.get("id")),
                condition.get("main"),
                condition.get("description"),
            ),
        )


def _store_uvi_points(conn, parcel_id: str, payload, kind: str) -> None:
    for item in _as_records(payload):
        observed = _coerce_dt(item.get("dt"))
        if observed is None or item.get("uvi") is None:
            continue
        conn.execute(
            """
            INSERT INTO uvi_readings (parcel_id, observed_at, kind, uvi)
            VALUES (%s, %s, %s, %s)
            """,
            (parcel_id, observed, kind, _num(item.get("uvi"))),
        )


def _store_accumulated(conn, parcel_id: str, payload, table: str, value_column: str, value_key: str) -> None:
    for item in _as_records(payload):
        observed = _coerce_dt(item.get("dt"))
        if observed is None:
            continue
        conn.execute(
            f"""
            INSERT INTO {table} (parcel_id, observed_at, {value_column}, sample_count)
            VALUES (%s, %s, %s, %s)
            """,
            (parcel_id, observed, _num(item.get(value_key)), _int(item.get("count"))),
        )


def _store_satellite(conn, parcel_id: str, payload) -> None:
    scenes = payload.get("scenes") if isinstance(payload, dict) else payload
    for scene in _as_records(scenes):
        observed = _coerce_dt(scene.get("dt"))
        if observed is None:
            continue
        row = conn.execute(
            """
            INSERT INTO satellite_scenes (parcel_id, observed_at, satellite, clouds, coverage)
            VALUES (%s, %s, %s, %s, %s)
            RETURNING id
            """,
            (
                parcel_id,
                observed,
                scene.get("type") or scene.get("source"),
                _num(scene.get("cl")),
                _num(scene.get("dc")),
            ),
        ).fetchone()
        scene_id = row["id"]
        stats = scene.get("stats") if isinstance(scene.get("stats"), dict) else {}
        for name, value in stats.items():
            if not isinstance(value, dict) or "error" in value and "mean" not in value:
                continue
            conn.execute(
                """
                INSERT INTO satellite_stats (
                    scene_id, index_name, mean, min_value, max_value, median, std, p25, p75, pixel_count
                )
                VALUES (%s, %s, %s, %s, %s, %s, %s, %s, %s, %s)
                """,
                (
                    scene_id,
                    name,
                    _num(value.get("mean")),
                    _num(value.get("min")),
                    _num(value.get("max")),
                    _num(value.get("median")),
                    _num(value.get("std")),
                    _num(value.get("p25")),
                    _num(value.get("p75")),
                    _int(value.get("num")),
                ),
            )
        for group_name in ("image", "tile", "data", "stats_url"):
            group = scene.get(group_name)
            if not isinstance(group, dict):
                continue
            for name, url in group.items():
                if not isinstance(url, str):
                    continue
                conn.execute(
                    """
                    INSERT INTO satellite_assets (scene_id, group_name, name, url)
                    VALUES (%s, %s, %s, %s)
                    """,
                    (scene_id, group_name, name, url),
                )


def _store_readings(conn, parcel_id: str, product: str, payload) -> None:
    """Copy known JSON fields into their own tables. The raw body stays on agro_products."""
    if product == "polygon" and isinstance(payload, dict):
        _store_polygon(conn, parcel_id, payload)
    elif product == "ndvi_history":
        _store_ndvi_points(conn, parcel_id, payload)
    elif product == "soil":
        _store_soil_points(conn, parcel_id, payload, "current")
    elif product == "soil_history":
        _store_soil_points(conn, parcel_id, payload, "history")
    elif product == "weather":
        _store_weather_points(conn, parcel_id, payload, "current")
    elif product == "weather_history":
        _store_weather_points(conn, parcel_id, payload, "history")
    elif product == "weather_forecast":
        _store_weather_points(conn, parcel_id, payload, "forecast")
    elif product == "uvi":
        _store_uvi_points(conn, parcel_id, payload, "current")
    elif product == "uvi_history":
        _store_uvi_points(conn, parcel_id, payload, "history")
    elif product == "uvi_forecast":
        _store_uvi_points(conn, parcel_id, payload, "forecast")
    elif product == "accumulated_temperature":
        _store_accumulated(conn, parcel_id, payload, "accumulated_temperature", "temp", "temp")
    elif product == "accumulated_precipitation":
        _store_accumulated(conn, parcel_id, payload, "accumulated_precipitation", "rain_mm", "rain")
    elif product == "satellite":
        _store_satellite(conn, parcel_id, payload)


def fetch_and_store(target: dict) -> str:
    parcel_id = target["parcel_id"]
    reading, products = fetch_agromonitoring(parcel_id)
    _store_products(parcel_id, products)
    if reading is not None:
        store_reading(parcel_id, reading)
        logger.info(
            "Stored AgroMonitoring for %s at %s (moisture_index=%s, products=%s)",
            parcel_id,
            reading.observed_at.isoformat(),
            reading.moisture_index,
            ",".join(sorted(products)),
        )
    else:
        logger.warning("Stored AgroMonitoring products for %s without a current soil reading", parcel_id)
    return parcel_id


def ingest_all() -> int:
    targets = list_targets()
    for target in targets:
        fetch_and_store(target)
    return len(targets)
