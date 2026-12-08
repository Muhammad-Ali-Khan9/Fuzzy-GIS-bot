"""Materialize the fuzzy knowledge graph: typed nodes and grounded season/cause/risk edges."""

from __future__ import annotations

import logging
from datetime import datetime, timezone

from psycopg.types.json import Json

from agri.db import connect
from agri.fuzzy_engine import CAUSES

logger = logging.getLogger(__name__)

# Neighbors within this distance (meters) get an ADJACENT_TO edge.
ADJACENCY_METERS = 150.0

# Relations rewritten on each sync (delete + insert) so refreshes stay idempotent.
MANAGED_RELS = (
    "EXPERIENCED_STRESS",
    "HAS_CAUSE",
    "HAS_RISK",
    "HAS_NDVI_TREND",
    "GROWS",
    "ADJACENT_TO",
    "NEAR_STRESS",
)

RISK_LABELS = ("insufficient", "low", "medium", "high")
NDVI_TRENDS = ("insufficient", "improving", "declining", "stable")


def season_for(when: datetime) -> str:
    """Map a timestamp to a Pakistan-oriented Rabi/Kharif season id."""
    if when.tzinfo is None:
        when = when.replace(tzinfo=timezone.utc)
    month = when.month
    year = when.year
    if 5 <= month <= 10:
        return f"Kharif_{year}"
    if month >= 11:
        return f"Rabi_{year}_{year + 1}"
    return f"Rabi_{year - 1}_{year}"


def _ensure_node(conn, node_id: str, kind: str, ref_id: str | None, props: dict, geom=None) -> None:
    if geom is not None:
        conn.execute(
            """
            INSERT INTO fkg_nodes (id, kind, ref_id, props, geom)
            VALUES (%s, %s, %s, %s, %s)
            ON CONFLICT (id) DO UPDATE SET
                props = EXCLUDED.props,
                geom = EXCLUDED.geom,
                ref_id = EXCLUDED.ref_id,
                kind = EXCLUDED.kind
            """,
            (node_id, kind, ref_id, Json(props), geom),
        )
        return
    conn.execute(
        """
        INSERT INTO fkg_nodes (id, kind, ref_id, props)
        VALUES (%s, %s, %s, %s)
        ON CONFLICT (id) DO UPDATE SET
            props = EXCLUDED.props,
            ref_id = EXCLUDED.ref_id,
            kind = EXCLUDED.kind
        """,
        (node_id, kind, ref_id, Json(props)),
    )


def _clear_managed_edges(conn) -> None:
    conn.execute(
        "DELETE FROM fkg_edges WHERE rel = ANY(%s)",
        (list(MANAGED_RELS),),
    )


def sync_ontology_nodes() -> dict[str, int]:
    """Upsert Cause / Crop / RiskLabel / Trend vocabulary nodes."""
    with connect() as conn:
        for cause in sorted(CAUSES):
            _ensure_node(
                conn,
                f"cause:{cause}",
                "Cause",
                cause,
                {"label": cause, "action": CAUSES[cause].get("action")},
            )
        crops = conn.execute(
            """
            SELECT DISTINCT NULLIF(TRIM(crop), '') AS crop
            FROM parcels
            WHERE crop IS NOT NULL AND TRIM(crop) <> ''
            """
        ).fetchall()
        crop_count = 0
        for row in crops:
            crop = row["crop"]
            _ensure_node(conn, f"crop:{crop}", "Crop", crop, {"label": crop})
            crop_count += 1
        for label in RISK_LABELS:
            _ensure_node(conn, f"risk:{label}", "RiskLabel", label, {"label": label})
        for trend in NDVI_TRENDS:
            _ensure_node(conn, f"trend:{trend}", "Trend", trend, {"label": trend})
        conn.commit()
    return {
        "causes": len(CAUSES),
        "crops": crop_count,
        "risk_labels": len(RISK_LABELS),
        "trends": len(NDVI_TRENDS),
    }


def sync_nodes() -> dict[str, int]:
    """Upsert Parcel and CropSeason nodes from parcels, assessments, and season history."""
    parcels = 0
    seasons = 0
    with connect() as conn:
        rows = conn.execute(
            """
            SELECT id, name, crop, geom, area_ha, center_lon, center_lat
            FROM parcels
            ORDER BY id
            """
        ).fetchall()
        for row in rows:
            _ensure_node(
                conn,
                f"parcel:{row['id']}",
                "Parcel",
                row["id"],
                {
                    "name": row["name"],
                    "crop": row["crop"],
                    "area_ha": row["area_ha"],
                    "center_lon": row["center_lon"],
                    "center_lat": row["center_lat"],
                },
                geom=row["geom"],
            )
            parcels += 1

        season_ids: set[str] = set()
        for row in conn.execute("SELECT DISTINCT assessed_at FROM parcel_assessments").fetchall():
            season_ids.add(season_for(row["assessed_at"]))
        for row in conn.execute(
            """
            SELECT DISTINCT season_id
            FROM parcel_season_history
            WHERE season_id IS NOT NULL AND season_id <> ''
            """
        ).fetchall():
            season_ids.add(row["season_id"])
        season_ids.add(season_for(datetime.now(timezone.utc)))

        for season_id in sorted(season_ids):
            _ensure_node(
                conn,
                f"season:{season_id}",
                "CropSeason",
                season_id,
                {"label": season_id},
            )
            seasons += 1
        conn.commit()
    logger.info("FKG nodes: %s parcels, %s seasons", parcels, seasons)
    return {"parcels": parcels, "seasons": seasons}


def write_experienced_stress() -> int:
    """Write EXPERIENCED_STRESS edges: one per parcel-season from seasonal history."""
    written = 0
    with connect() as conn:
        rows = conn.execute(
            """
            SELECT
                parcel_id, season_id, season_start, season_end,
                ndvi_mean, ndvi_min, moisture_mean, temp_c_mean, rain_mm_sum,
                stress_mean, top_cause, cause_probability, stressed,
                assessment_count
            FROM parcel_season_history
            ORDER BY parcel_id, season_id
            """
        ).fetchall()

        # Fallback when season history is empty: latest assessment per parcel.
        if not rows:
            rows = conn.execute(
                """
                SELECT DISTINCT ON (parcel_id)
                    parcel_id,
                    NULL::text AS season_id,
                    NULL::date AS season_start,
                    NULL::date AS season_end,
                    ndvi AS ndvi_mean,
                    ndvi AS ndvi_min,
                    moisture AS moisture_mean,
                    NULL::double precision AS temp_c_mean,
                    NULL::double precision AS rain_mm_sum,
                    stress AS stress_mean,
                    top_cause,
                    cause_probability,
                    (stress >= 0.5 OR top_cause <> 'healthy') AS stressed,
                    1 AS assessment_count,
                    assessed_at
                FROM parcel_assessments
                ORDER BY parcel_id, assessed_at DESC
                """
            ).fetchall()

        now = datetime.now(timezone.utc)
        for row in rows:
            src = f"parcel:{row['parcel_id']}"
            season_id = row.get("season_id") or (
                season_for(row["assessed_at"]) if row.get("assessed_at") else season_for(now)
            )
            dst = f"season:{season_id}"
            _ensure_node(conn, dst, "CropSeason", season_id, {"label": season_id})
            if not conn.execute("SELECT 1 FROM fkg_nodes WHERE id = %s", (src,)).fetchone():
                logger.warning("Skipping stress edge; missing node %s", src)
                continue

            top_cause = row.get("top_cause")
            stressed = bool(row.get("stressed"))
            # Assessment fallback only: skip quiet rows with no cause label.
            if row.get("season_id") is None and not stressed and not top_cause:
                continue

            valid_at = now
            if row.get("season_end"):
                valid_at = datetime(
                    row["season_end"].year,
                    row["season_end"].month,
                    row["season_end"].day,
                    tzinfo=timezone.utc,
                )
            elif row.get("assessed_at"):
                valid_at = row["assessed_at"]

            conn.execute(
                """
                INSERT INTO fkg_edges (src, rel, dst, props, valid_at)
                VALUES (%s, 'EXPERIENCED_STRESS', %s, %s, %s)
                """,
                (
                    src,
                    dst,
                    Json(
                        {
                            "cause": top_cause,
                            "confidence": None
                            if row.get("cause_probability") is None
                            else float(row["cause_probability"]),
                            "stress": None if row.get("stress_mean") is None else float(row["stress_mean"]),
                            "stressed": stressed,
                            "season": season_id,
                            "ndvi": None if row.get("ndvi_mean") is None else float(row["ndvi_mean"]),
                            "ndvi_min": None if row.get("ndvi_min") is None else float(row["ndvi_min"]),
                            "moisture": None
                            if row.get("moisture_mean") is None
                            else float(row["moisture_mean"]),
                            "temp_c": None if row.get("temp_c_mean") is None else float(row["temp_c_mean"]),
                            "rain_mm": None if row.get("rain_mm_sum") is None else float(row["rain_mm_sum"]),
                            "assessment_count": int(row.get("assessment_count") or 0),
                        }
                    ),
                    valid_at,
                ),
            )
            written += 1
        conn.commit()
    logger.info("Wrote %s EXPERIENCED_STRESS edges", written)
    return written


def write_attribute_edges() -> dict[str, int]:
    """HAS_CAUSE, HAS_RISK, HAS_NDVI_TREND, and GROWS edges from risk + season history."""
    counts = {"HAS_CAUSE": 0, "HAS_RISK": 0, "HAS_NDVI_TREND": 0, "GROWS": 0}
    now = datetime.now(timezone.utc)
    with connect() as conn:
        # Latest seasonal cause per parcel (prefer stressed seasons).
        cause_rows = conn.execute(
            """
            SELECT DISTINCT ON (parcel_id)
                parcel_id, top_cause, cause_probability, season_id, stress_mean, stressed
            FROM parcel_season_history
            WHERE top_cause IS NOT NULL AND top_cause <> ''
            ORDER BY parcel_id,
                     stressed DESC,
                     season_end DESC NULLS LAST,
                     season_id DESC
            """
        ).fetchall()
        if not cause_rows:
            cause_rows = conn.execute(
                """
                SELECT DISTINCT ON (parcel_id)
                    parcel_id, top_cause, cause_probability,
                    NULL::text AS season_id, stress AS stress_mean,
                    (stress >= 0.5 OR top_cause <> 'healthy') AS stressed
                FROM parcel_assessments
                ORDER BY parcel_id, assessed_at DESC
                """
            ).fetchall()

        for row in cause_rows:
            cause = row["top_cause"]
            src = f"parcel:{row['parcel_id']}"
            dst = f"cause:{cause}"
            _ensure_node(
                conn,
                dst,
                "Cause",
                cause,
                {"label": cause, "action": (CAUSES.get(cause) or {}).get("action")},
            )
            if not conn.execute("SELECT 1 FROM fkg_nodes WHERE id = %s", (src,)).fetchone():
                continue
            conn.execute(
                """
                INSERT INTO fkg_edges (src, rel, dst, props, valid_at)
                VALUES (%s, 'HAS_CAUSE', %s, %s, %s)
                """,
                (
                    src,
                    dst,
                    Json(
                        {
                            "cause": cause,
                            "confidence": None
                            if row.get("cause_probability") is None
                            else float(row["cause_probability"]),
                            "stress": None if row.get("stress_mean") is None else float(row["stress_mean"]),
                            "season": row.get("season_id"),
                            "stressed": bool(row.get("stressed")),
                        }
                    ),
                    now,
                ),
            )
            counts["HAS_CAUSE"] += 1

        risk_rows = conn.execute(
            """
            SELECT parcel_id, risk_label, risk_score, risk_rule, ndvi_trend, ndvi_slope,
                   seasons_total, seasons_stressed, stress_streak
            FROM parcel_loan_risk
            """
        ).fetchall()
        for row in risk_rows:
            src = f"parcel:{row['parcel_id']}"
            if not conn.execute("SELECT 1 FROM fkg_nodes WHERE id = %s", (src,)).fetchone():
                continue
            label = row["risk_label"] or "insufficient"
            _ensure_node(conn, f"risk:{label}", "RiskLabel", label, {"label": label})
            conn.execute(
                """
                INSERT INTO fkg_edges (src, rel, dst, props, valid_at)
                VALUES (%s, 'HAS_RISK', %s, %s, %s)
                """,
                (
                    src,
                    f"risk:{label}",
                    Json(
                        {
                            "risk_label": label,
                            "risk_score": float(row["risk_score"] or 0.0),
                            "risk_rule": row["risk_rule"],
                            "seasons_total": row["seasons_total"],
                            "seasons_stressed": row["seasons_stressed"],
                            "stress_streak": row["stress_streak"],
                        }
                    ),
                    now,
                ),
            )
            counts["HAS_RISK"] += 1

            trend = row["ndvi_trend"] or "insufficient"
            _ensure_node(conn, f"trend:{trend}", "Trend", trend, {"label": trend})
            conn.execute(
                """
                INSERT INTO fkg_edges (src, rel, dst, props, valid_at)
                VALUES (%s, 'HAS_NDVI_TREND', %s, %s, %s)
                """,
                (
                    src,
                    f"trend:{trend}",
                    Json(
                        {
                            "ndvi_trend": trend,
                            "ndvi_slope": None if row["ndvi_slope"] is None else float(row["ndvi_slope"]),
                        }
                    ),
                    now,
                ),
            )
            counts["HAS_NDVI_TREND"] += 1

        crop_rows = conn.execute(
            """
            SELECT id, NULLIF(TRIM(crop), '') AS crop
            FROM parcels
            WHERE crop IS NOT NULL AND TRIM(crop) <> ''
            """
        ).fetchall()
        for row in crop_rows:
            crop = row["crop"]
            src = f"parcel:{row['id']}"
            dst = f"crop:{crop}"
            _ensure_node(conn, dst, "Crop", crop, {"label": crop})
            conn.execute(
                """
                INSERT INTO fkg_edges (src, rel, dst, props, valid_at)
                VALUES (%s, 'GROWS', %s, %s, %s)
                """,
                (src, dst, Json({"crop": crop}), now),
            )
            counts["GROWS"] += 1

        conn.commit()
    logger.info("Wrote attribute edges %s", counts)
    return counts


def build_adjacent_edges() -> int:
    """Write undirected ADJACENT_TO pairs within ADJACENCY_METERS (stored both ways)."""
    written = 0
    with connect() as conn:
        pairs = conn.execute(
            """
            SELECT
                a.id AS id_a,
                b.id AS id_b,
                CASE
                    WHEN ST_IsEmpty(ST_Intersection(ST_Boundary(a.geom), ST_Boundary(b.geom)))
                    THEN 0::double precision
                    ELSE ST_Length(
                        ST_Intersection(ST_Boundary(a.geom), ST_Boundary(b.geom))::geography
                    )
                END AS shared_boundary_m,
                ST_Distance(a.geom::geography, b.geom::geography) AS distance_m
            FROM parcels a
            JOIN parcels b ON a.id < b.id
             AND ST_DWithin(a.geom::geography, b.geom::geography, %s)
            """,
            (ADJACENCY_METERS,),
        ).fetchall()
        now = datetime.now(timezone.utc)
        for row in pairs:
            shared = float(row["shared_boundary_m"] or 0.0)
            distance = float(row["distance_m"] or 0.0)
            pest = round(
                min(
                    1.0,
                    shared / 150.0 if shared > 0 else max(0.0, 1.0 - distance / ADJACENCY_METERS),
                ),
                4,
            )
            props = Json(
                {
                    "shared_boundary_m": round(shared, 2),
                    "distance_m": round(distance, 2),
                    "pest_contagion_risk": pest,
                    "adjacency_meters": ADJACENCY_METERS,
                }
            )
            src = f"parcel:{row['id_a']}"
            dst = f"parcel:{row['id_b']}"
            for left, right in ((src, dst), (dst, src)):
                conn.execute(
                    """
                    INSERT INTO fkg_edges (src, rel, dst, props, valid_at)
                    VALUES (%s, 'ADJACENT_TO', %s, %s, %s)
                    """,
                    (left, right, props, now),
                )
                written += 1
        conn.commit()
    logger.info("Wrote %s ADJACENT_TO edges", written)
    return written


def write_near_stress() -> int:
    """NEAR_STRESS: parcel → season when an adjacent neighbor was stressed in that season."""
    written = 0
    now = datetime.now(timezone.utc)
    with connect() as conn:
        rows = conn.execute(
            """
            SELECT
                replace(a.src, 'parcel:', '') AS parcel_id,
                replace(a.dst, 'parcel:', '') AS neighbor_id,
                replace(s.dst, 'season:', '') AS season_id,
                s.props AS stress_props,
                a.props AS adjacent_props,
                s.valid_at
            FROM fkg_edges a
            JOIN fkg_edges s
              ON s.src = a.dst
             AND s.rel = 'EXPERIENCED_STRESS'
            WHERE a.rel = 'ADJACENT_TO'
              AND COALESCE((s.props->>'stressed')::boolean, false) = true
            """
        ).fetchall()
        for row in rows:
            src = f"parcel:{row['parcel_id']}"
            dst = f"season:{row['season_id']}"
            stress = row["stress_props"] or {}
            adjacent = row["adjacent_props"] or {}
            if isinstance(stress, str):
                continue
            conn.execute(
                """
                INSERT INTO fkg_edges (src, rel, dst, props, valid_at)
                VALUES (%s, 'NEAR_STRESS', %s, %s, %s)
                """,
                (
                    src,
                    dst,
                    Json(
                        {
                            "neighbor_id": row["neighbor_id"],
                            "season": row["season_id"],
                            "neighbor_cause": stress.get("cause"),
                            "neighbor_stress": stress.get("stress"),
                            "distance_m": adjacent.get("distance_m"),
                            "pest_contagion_risk": adjacent.get("pest_contagion_risk"),
                        }
                    ),
                    row["valid_at"] or now,
                ),
            )
            written += 1
        conn.commit()
    logger.info("Wrote %s NEAR_STRESS edges", written)
    return written


def sync_all() -> dict[str, int]:
    """Full refresh: ontology + parcels/seasons, then managed edges (idempotent rewrite)."""
    ontology = sync_ontology_nodes()
    nodes = sync_nodes()
    with connect() as conn:
        _clear_managed_edges(conn)
        conn.commit()
    stress = write_experienced_stress()
    attrs = write_attribute_edges()
    adjacent = build_adjacent_edges()
    near = write_near_stress()
    return {
        "parcel_nodes": nodes["parcels"],
        "season_nodes": nodes["seasons"],
        "cause_nodes": ontology["causes"],
        "crop_nodes": ontology["crops"],
        "experienced_stress_edges": stress,
        "has_cause_edges": attrs["HAS_CAUSE"],
        "has_risk_edges": attrs["HAS_RISK"],
        "has_ndvi_trend_edges": attrs["HAS_NDVI_TREND"],
        "grows_edges": attrs["GROWS"],
        "adjacent_edges": adjacent,
        "near_stress_edges": near,
        "adjacency_meters": int(ADJACENCY_METERS),
    }
