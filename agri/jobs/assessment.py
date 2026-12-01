"""Write one fuzzy assessment per parcel from the latest NDVI and weather rows."""

from __future__ import annotations

import logging
from datetime import datetime, timezone

from psycopg.types.json import Json

from agri.db import connect
from agri.fuzzy_engine import infer_cause, stress_score

logger = logging.getLogger(__name__)

# Used only when AgroMonitoring has not been stored yet, so NDVI scoring can still run.
ASSUMED_MOISTURE = 0.5


def assess_all() -> int:
    written = 0
    with connect() as conn:
        rows = conn.execute(
            """
            SELECT
                p.id,
                n.ndvi_mean,
                w.moisture_index,
                w.temp_c,
                w.observed_at
            FROM parcels p
            LEFT JOIN LATERAL (
                SELECT ndvi_mean
                FROM ndvi_observations
                WHERE parcel_id = p.id
                ORDER BY CASE WHEN source = 'agromonitoring' THEN 0 ELSE 1 END, obs_date DESC, loaded_at DESC
                LIMIT 1
            ) n ON true
            LEFT JOIN LATERAL (
                SELECT moisture_index, temp_c, observed_at
                FROM weather_observations
                WHERE parcel_id = p.id
                ORDER BY loaded_at DESC, observed_at DESC
                LIMIT 1
            ) w ON true
            ORDER BY p.id
            """
        ).fetchall()
        if not rows:
            raise RuntimeError("No parcels to assess.")
        now = datetime.now(timezone.utc)
        for row in rows:
            if row["ndvi_mean"] is None:
                logger.warning("Skipping %s because it has no NDVI row", row["id"])
                continue
            ndvi = float(row["ndvi_mean"])
            ndvi_unit = min(1.0, max(0.0, ndvi))
            weather_missing = row["moisture_index"] is None
            moisture = ASSUMED_MOISTURE if weather_missing else float(row["moisture_index"])
            temp_c = None if row["temp_c"] is None else float(row["temp_c"])
            stress = stress_score(ndvi_unit, moisture)
            decision = infer_cause(ndvi_unit, moisture, stress, temp_c)
            decision["explanation"]["ndvi_raw"] = ndvi
            decision["explanation"]["ndvi_used"] = ndvi_unit
            decision["explanation"]["moisture_used"] = moisture
            decision["explanation"]["moisture_source"] = (
                "assumed_0.5_until_weather_is_stored" if weather_missing else "weather_observations"
            )
            if weather_missing:
                decision["explanation"]["weather_observed_at"] = None
            else:
                observed = row["observed_at"]
                decision["explanation"]["weather_observed_at"] = observed.isoformat()
            conn.execute(
                """
                INSERT INTO parcel_assessments (
                    parcel_id, assessed_at, ndvi, moisture, stress,
                    top_cause, cause_probability, actions, explanation
                )
                VALUES (%s, %s, %s, %s, %s, %s, %s, %s, %s)
                """,
                (
                    row["id"],
                    now,
                    ndvi,
                    moisture,
                    stress,
                    decision["top_cause"],
                    decision["cause_probability"],
                    Json(decision["actions"]),
                    Json(decision["explanation"]),
                ),
            )
            written += 1
        conn.commit()
    if written == 0:
        raise RuntimeError("No assessments written. Compute NDVI before this task.")
    logger.info("Wrote %s parcel assessments", written)
    return written
