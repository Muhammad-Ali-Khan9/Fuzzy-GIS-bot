"""Build seasonal parcel history and rule-based loan-risk scores for research reporting."""

from __future__ import annotations

import logging
import math
from collections import defaultdict
from datetime import date, datetime, timezone
from typing import Any

from psycopg.types.json import Json

from agri.db import connect
from agri.jobs.fkg import season_for

logger = logging.getLogger(__name__)

STRESS_THRESHOLD = 0.5
HEALTHY_CAUSE = "healthy"


def season_bounds(season_id: str) -> tuple[date, date]:
    """Inclusive calendar window for a Pakistan Rabi/Kharif season id."""
    if season_id.startswith("Kharif_"):
        year = int(season_id.split("_")[1])
        return date(year, 5, 1), date(year, 10, 31)
    parts = season_id.split("_")
    if len(parts) >= 3 and parts[0] == "Rabi":
        y1, y2 = int(parts[1]), int(parts[2])
        return date(y1, 11, 1), date(y2, 4, 30)
    raise ValueError(f"unrecognized season_id: {season_id}")


def season_sort_key(season_id: str) -> date:
    return season_bounds(season_id)[0]


def _as_utc(when: datetime) -> datetime:
    if when.tzinfo is None:
        return when.replace(tzinfo=timezone.utc)
    return when


def _mean(values: list[float]) -> float | None:
    return sum(values) / len(values) if values else None


def _linear_slope(ys: list[float]) -> float | None:
    """Ordinary least-squares slope vs 0..n-1. Needs at least two points."""
    n = len(ys)
    if n < 2:
        return None
    xs = list(range(n))
    x_bar = (n - 1) / 2.0
    y_bar = sum(ys) / n
    denom = sum((x - x_bar) ** 2 for x in xs)
    if denom == 0:
        return 0.0
    numer = sum((x - x_bar) * (y - y_bar) for x, y in zip(xs, ys))
    return numer / denom


def _ndvi_trend_label(slope: float | None, seasons_with_ndvi: int) -> str:
    if seasons_with_ndvi < 2 or slope is None:
        return "insufficient"
    if slope > 0.02:
        return "improving"
    if slope < -0.02:
        return "declining"
    return "stable"


def _pick_top_cause(causes: list[tuple[str, float]]) -> tuple[str | None, float | None]:
    """Majority cause; ties broken by higher mean probability then name."""
    if not causes:
        return None, None
    by_cause: dict[str, list[float]] = defaultdict(list)
    for cause, prob in causes:
        by_cause[cause].append(prob)
    ranked = sorted(
        (
            (-len(probs), -(_mean(probs) or 0.0), name)
            for name, probs in by_cause.items()
        ),
    )
    top = ranked[0][2]
    return top, _mean(by_cause[top])


def _is_stressed(stress_mean: float | None, top_cause: str | None) -> bool:
    if stress_mean is not None and stress_mean >= STRESS_THRESHOLD:
        return True
    if top_cause and top_cause != HEALTHY_CAUSE:
        return True
    return False


def _risk_from_features(
    *,
    seasons_total: int,
    seasons_stressed: int,
    stressed_ratio: float,
    stress_streak: int,
    water_stress_seasons: int,
    waterlogging_seasons: int,
    ndvi_trend: str,
    recent_stressed: int,
) -> tuple[str, float, str]:
    """Return (label, score 0..1, human-readable rule). Weak labels are fine for a paper."""
    if seasons_total < 1:
        return "insufficient", 0.0, "no_seasonal_history"

    water_repeat = water_stress_seasons + waterlogging_seasons
    score = (
        min(max(stressed_ratio, 0.0), 1.0) * 0.45
        + min(stress_streak, 3) / 3.0 * 0.25
        + min(water_repeat / 3.0, 1.0) * 0.15
        + (0.15 if ndvi_trend == "declining" else 0.0)
    )
    score = round(min(max(score, 0.0), 1.0), 4)

    if recent_stressed >= 2 or stress_streak >= 2 or water_repeat >= 2:
        rule = (
            f">=2 stressed in last 3 seasons ({recent_stressed}) "
            f"or stress_streak>={stress_streak} or water_repeat={water_repeat}"
        )
        return "high", max(score, 0.7), rule
    if recent_stressed >= 1 or ndvi_trend == "declining" or water_stress_seasons >= 1:
        rule = (
            f"1 stressed in last 3 ({recent_stressed}) "
            f"or ndvi_trend={ndvi_trend} or water_stress_seasons={water_stress_seasons}"
        )
        return "medium", max(score, 0.4) if score < 0.4 else score, rule
    return "low", score, "no_recent_stress_and_ndvi_not_declining"


def refresh_all() -> dict[str, int]:
    """Rebuild parcel_season_history and parcel_loan_risk for every parcel."""
    with connect() as conn:
        experts = {
            row["parcel_id"]: row["expert_risk"]
            for row in conn.execute(
                """
                SELECT parcel_id, expert_risk
                FROM parcel_loan_risk
                WHERE expert_risk IS NOT NULL
                """
            ).fetchall()
        }

        assessments = conn.execute(
            """
            SELECT parcel_id, assessed_at, ndvi, moisture, stress, top_cause, cause_probability
            FROM parcel_assessments
            ORDER BY parcel_id, assessed_at
            """
        ).fetchall()

        ndvi_rows = conn.execute(
            """
            SELECT parcel_id, observed_at, mean, min_value, max_value
            FROM ndvi_readings
            ORDER BY parcel_id, observed_at
            """
        ).fetchall()

        weather_rows = conn.execute(
            """
            SELECT parcel_id, observed_at, temp_c, moisture_index, rain_1h_mm
            FROM weather_observations
            ORDER BY parcel_id, observed_at
            """
        ).fetchall()

        precip_rows = conn.execute(
            """
            SELECT parcel_id, observed_at, rain_mm
            FROM accumulated_precipitation
            ORDER BY parcel_id, observed_at
            """
        ).fetchall()

        temp_rows = conn.execute(
            """
            SELECT parcel_id, observed_at, temp
            FROM accumulated_temperature
            ORDER BY parcel_id, observed_at
            """
        ).fetchall()

        parcel_ids = [
            row["id"]
            for row in conn.execute("SELECT id FROM parcels ORDER BY id").fetchall()
        ]

        # Group raw rows by parcel for in-window filtering.
        ndvi_by_parcel: dict[str, list[Any]] = defaultdict(list)
        for row in ndvi_rows:
            ndvi_by_parcel[row["parcel_id"]].append(row)
        weather_by_parcel: dict[str, list[Any]] = defaultdict(list)
        for row in weather_rows:
            weather_by_parcel[row["parcel_id"]].append(row)
        precip_by_parcel: dict[str, list[Any]] = defaultdict(list)
        for row in precip_rows:
            precip_by_parcel[row["parcel_id"]].append(row)
        temp_by_parcel: dict[str, list[Any]] = defaultdict(list)
        for row in temp_rows:
            temp_by_parcel[row["parcel_id"]].append(row)

        # parcel -> season -> assessment list
        assess_by: dict[str, dict[str, list[Any]]] = defaultdict(lambda: defaultdict(list))
        for row in assessments:
            sid = season_for(_as_utc(row["assessed_at"]))
            assess_by[row["parcel_id"]][sid].append(row)

        # Also create seasons that only have NDVI/weather (no assessment yet).
        for parcel_id, rows in ndvi_by_parcel.items():
            for row in rows:
                sid = season_for(_as_utc(row["observed_at"]))
                assess_by[parcel_id].setdefault(sid, [])
        for parcel_id, rows in weather_by_parcel.items():
            for row in rows:
                sid = season_for(_as_utc(row["observed_at"]))
                assess_by[parcel_id].setdefault(sid, [])

        conn.execute("DELETE FROM parcel_season_history")
        seasons_written = 0
        history_by_parcel: dict[str, list[dict[str, Any]]] = defaultdict(list)

        for parcel_id in parcel_ids:
            for season_id in sorted(assess_by.get(parcel_id, {}), key=season_sort_key):
                start, end = season_bounds(season_id)
                assess_list = assess_by[parcel_id][season_id]

                ndvi_means: list[float] = []
                ndvi_mins: list[float] = []
                ndvi_maxs: list[float] = []
                for row in ndvi_by_parcel.get(parcel_id, []):
                    day = _as_utc(row["observed_at"]).date()
                    if start <= day <= end:
                        if row["mean"] is not None:
                            ndvi_means.append(float(row["mean"]))
                        if row["min_value"] is not None:
                            ndvi_mins.append(float(row["min_value"]))
                        if row["max_value"] is not None:
                            ndvi_maxs.append(float(row["max_value"]))
                # Fallback to assessment NDVI when readings are missing.
                if not ndvi_means:
                    for row in assess_list:
                        if row["ndvi"] is not None:
                            ndvi_means.append(float(row["ndvi"]))

                moisture_vals: list[float] = []
                temp_vals: list[float] = []
                rain_vals: list[float] = []
                weather_count = 0
                for row in weather_by_parcel.get(parcel_id, []):
                    day = _as_utc(row["observed_at"]).date()
                    if start <= day <= end:
                        weather_count += 1
                        if row["moisture_index"] is not None:
                            moisture_vals.append(float(row["moisture_index"]))
                        if row["temp_c"] is not None:
                            temp_vals.append(float(row["temp_c"]))
                        if row["rain_1h_mm"] is not None:
                            rain_vals.append(float(row["rain_1h_mm"]))
                if not moisture_vals:
                    for row in assess_list:
                        if row["moisture"] is not None:
                            moisture_vals.append(float(row["moisture"]))

                # Prefer accumulated precip/temp when present in the window.
                precip_window = [
                    float(row["rain_mm"])
                    for row in precip_by_parcel.get(parcel_id, [])
                    if row["rain_mm"] is not None
                    and start <= _as_utc(row["observed_at"]).date() <= end
                ]
                temp_acc = [
                    float(row["temp"])
                    for row in temp_by_parcel.get(parcel_id, [])
                    if row["temp"] is not None
                    and start <= _as_utc(row["observed_at"]).date() <= end
                ]
                rain_mm_sum = max(precip_window) if precip_window else (sum(rain_vals) if rain_vals else None)
                temp_c_mean = _mean(temp_acc) if temp_acc else _mean(temp_vals)

                stress_vals = [float(row["stress"]) for row in assess_list if row["stress"] is not None]
                causes = [
                    (row["top_cause"], float(row["cause_probability"] or 0.0))
                    for row in assess_list
                    if row["top_cause"]
                ]
                top_cause, cause_prob = _pick_top_cause(causes)
                stress_mean = _mean(stress_vals)
                stressed = _is_stressed(stress_mean, top_cause)

                # Skip empty seasons with no useful signals.
                if (
                    not assess_list
                    and not ndvi_means
                    and weather_count == 0
                    and rain_mm_sum is None
                    and temp_c_mean is None
                ):
                    continue

                record = {
                    "parcel_id": parcel_id,
                    "season_id": season_id,
                    "season_start": start,
                    "season_end": end,
                    "ndvi_mean": _mean(ndvi_means),
                    "ndvi_min": min(ndvi_mins) if ndvi_mins else (_mean(ndvi_means) if ndvi_means else None),
                    "ndvi_max": max(ndvi_maxs) if ndvi_maxs else (_mean(ndvi_means) if ndvi_means else None),
                    "moisture_mean": _mean(moisture_vals),
                    "temp_c_mean": temp_c_mean,
                    "rain_mm_sum": rain_mm_sum,
                    "stress_mean": stress_mean,
                    "top_cause": top_cause,
                    "cause_probability": cause_prob,
                    "stressed": stressed,
                    "assessment_count": len(assess_list),
                    "ndvi_sample_count": len(ndvi_means),
                    "weather_sample_count": weather_count,
                }
                conn.execute(
                    """
                    INSERT INTO parcel_season_history (
                        parcel_id, season_id, season_start, season_end,
                        ndvi_mean, ndvi_min, ndvi_max, moisture_mean,
                        temp_c_mean, rain_mm_sum, stress_mean, top_cause,
                        cause_probability, stressed, assessment_count,
                        ndvi_sample_count, weather_sample_count
                    ) VALUES (
                        %(parcel_id)s, %(season_id)s, %(season_start)s, %(season_end)s,
                        %(ndvi_mean)s, %(ndvi_min)s, %(ndvi_max)s, %(moisture_mean)s,
                        %(temp_c_mean)s, %(rain_mm_sum)s, %(stress_mean)s, %(top_cause)s,
                        %(cause_probability)s, %(stressed)s, %(assessment_count)s,
                        %(ndvi_sample_count)s, %(weather_sample_count)s
                    )
                    """,
                    record,
                )
                history_by_parcel[parcel_id].append(record)
                seasons_written += 1

        conn.execute("DELETE FROM parcel_loan_risk")
        risk_written = 0
        for parcel_id in parcel_ids:
            seasons = sorted(history_by_parcel.get(parcel_id, []), key=lambda r: season_sort_key(r["season_id"]))
            seasons_total = len(seasons)
            seasons_stressed = sum(1 for s in seasons if s["stressed"])
            stressed_ratio = (seasons_stressed / seasons_total) if seasons_total else 0.0

            streak = 0
            for s in reversed(seasons):
                if s["stressed"]:
                    streak += 1
                else:
                    break

            water_stress_seasons = sum(1 for s in seasons if s["top_cause"] == "water_stress")
            waterlogging_seasons = sum(1 for s in seasons if s["top_cause"] == "waterlogging")
            nitrogen_seasons = sum(
                1 for s in seasons if s["top_cause"] in {"nitrogen", "nitrogen_deficiency"}
            )
            healthy_seasons = sum(1 for s in seasons if s["top_cause"] == HEALTHY_CAUSE)

            ndvi_series = [s["ndvi_mean"] for s in seasons if s["ndvi_mean"] is not None]
            slope = _linear_slope([float(v) for v in ndvi_series])
            ndvi_trend = _ndvi_trend_label(slope, len(ndvi_series))

            recent = seasons[-3:]
            recent_stressed = sum(1 for s in recent if s["stressed"])

            label, score, rule = _risk_from_features(
                seasons_total=seasons_total,
                seasons_stressed=seasons_stressed,
                stressed_ratio=stressed_ratio,
                stress_streak=streak,
                water_stress_seasons=water_stress_seasons,
                waterlogging_seasons=waterlogging_seasons,
                ndvi_trend=ndvi_trend,
                recent_stressed=recent_stressed,
            )

            features = {
                "recent_seasons": [s["season_id"] for s in recent],
                "recent_stressed": recent_stressed,
                "top_causes": [s["top_cause"] for s in seasons if s["top_cause"]],
                "rule_thresholds": {
                    "stress": STRESS_THRESHOLD,
                    "high_min_stressed_in_3": 2,
                    "high_min_streak": 2,
                },
            }
            if slope is not None and math.isnan(slope):
                slope = None

            conn.execute(
                """
                INSERT INTO parcel_loan_risk (
                    parcel_id, seasons_total, seasons_stressed, stressed_ratio,
                    stress_streak, water_stress_seasons, waterlogging_seasons,
                    nitrogen_seasons, healthy_seasons, ndvi_trend, ndvi_slope,
                    risk_label, risk_score, risk_rule, expert_risk, features
                ) VALUES (
                    %s, %s, %s, %s,
                    %s, %s, %s,
                    %s, %s, %s, %s,
                    %s, %s, %s, %s, %s
                )
                """,
                (
                    parcel_id,
                    seasons_total,
                    seasons_stressed,
                    round(stressed_ratio, 4) if seasons_total else None,
                    streak,
                    water_stress_seasons,
                    waterlogging_seasons,
                    nitrogen_seasons,
                    healthy_seasons,
                    ndvi_trend,
                    None if slope is None else round(slope, 6),
                    label,
                    score,
                    rule,
                    experts.get(parcel_id),
                    Json(features),
                ),
            )
            risk_written += 1

        conn.commit()

    logger.info(
        "loan risk refresh: seasons=%s risk_rows=%s",
        seasons_written,
        risk_written,
    )
    return {"seasons": seasons_written, "risk_rows": risk_written}
