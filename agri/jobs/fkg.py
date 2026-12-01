"""Materialize the small fuzzy knowledge graph: parcel/season nodes and stress/adjacency edges."""

from __future__ import annotations

import logging
from datetime import datetime, timezone

from psycopg.types.json import Json

from agri.db import connect

logger = logging.getLogger(__name__)

# Neighbors within this distance (meters) get an ADJACENT_TO edge.
ADJACENCY_METERS = 50.0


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


def sync_nodes() -> dict[str, int]:
    """Upsert Parcel nodes from parcels and ensure CropSeason nodes exist for recent assessments."""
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
            node_id = f"parcel:{row['id']}"
            conn.execute(
                """
                INSERT INTO fkg_nodes (id, kind, ref_id, props, geom)
                VALUES (%s, 'Parcel', %s, %s, %s)
                ON CONFLICT (id) DO UPDATE SET
                    props = EXCLUDED.props,
                    geom = EXCLUDED.geom,
                    ref_id = EXCLUDED.ref_id
                """,
                (
                    node_id,
                    row["id"],
                    Json(
                        {
                            "name": row["name"],
                            "crop": row["crop"],
                            "area_ha": row["area_ha"],
                            "center_lon": row["center_lon"],
                            "center_lat": row["center_lat"],
                        }
                    ),
                    row["geom"],
                ),
            )
            parcels += 1

        season_rows = conn.execute(
            """
            SELECT DISTINCT assessed_at
            FROM parcel_assessments
            """
        ).fetchall()
        season_ids = {season_for(row["assessed_at"]) for row in season_rows}
        # Always keep a current-season node so stress edges have a destination.
        season_ids.add(season_for(datetime.now(timezone.utc)))
        for season_id in sorted(season_ids):
            conn.execute(
                """
                INSERT INTO fkg_nodes (id, kind, ref_id, props)
                VALUES (%s, 'CropSeason', %s, %s)
                ON CONFLICT (id) DO UPDATE SET props = EXCLUDED.props
                """,
                (f"season:{season_id}", season_id, Json({"label": season_id})),
            )
            seasons += 1
        conn.commit()
    logger.info("FKG nodes: %s parcels, %s seasons", parcels, seasons)
    return {"parcels": parcels, "seasons": seasons}


def write_experienced_stress() -> int:
    """Append EXPERIENCED_STRESS edges from the newest assessment per parcel."""
    written = 0
    with connect() as conn:
        rows = conn.execute(
            """
            SELECT DISTINCT ON (parcel_id)
                parcel_id, assessed_at, stress, top_cause, cause_probability, ndvi, moisture
            FROM parcel_assessments
            ORDER BY parcel_id, assessed_at DESC
            """
        ).fetchall()
        for row in rows:
            src = f"parcel:{row['parcel_id']}"
            season_id = season_for(row["assessed_at"])
            dst = f"season:{season_id}"
            # Ensure endpoints exist (idempotent).
            conn.execute(
                """
                INSERT INTO fkg_nodes (id, kind, ref_id, props)
                VALUES (%s, 'CropSeason', %s, %s)
                ON CONFLICT (id) DO NOTHING
                """,
                (dst, season_id, Json({"label": season_id})),
            )
            exists = conn.execute(
                "SELECT 1 FROM fkg_nodes WHERE id = %s",
                (src,),
            ).fetchone()
            if not exists:
                logger.warning("Skipping stress edge; missing node %s", src)
                continue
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
                            "cause": row["top_cause"],
                            "confidence": float(row["cause_probability"]),
                            "stress": float(row["stress"]),
                            "season": season_id,
                            "ndvi": None if row["ndvi"] is None else float(row["ndvi"]),
                            "moisture": None if row["moisture"] is None else float(row["moisture"]),
                            "assessed_at": row["assessed_at"].isoformat(),
                        }
                    ),
                    row["assessed_at"],
                ),
            )
            written += 1
        conn.commit()
    logger.info("Wrote %s EXPERIENCED_STRESS edges", written)
    return written


def build_adjacent_edges() -> int:
    """Append ADJACENT_TO edges for parcel pairs within ADJACENCY_METERS."""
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
            # Soft neighbor risk: longer shared boundary → higher contagion score.
            pest = round(min(1.0, shared / 150.0 if shared > 0 else max(0.0, 1.0 - distance / ADJACENCY_METERS)), 4)
            props = Json(
                {
                    "shared_boundary_m": round(shared, 2),
                    "distance_m": round(distance, 2),
                    "pest_contagion_risk": pest,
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


def sync_all() -> dict[str, int]:
    """Full small-slice refresh: nodes, stress edges, adjacency edges."""
    nodes = sync_nodes()
    stress = write_experienced_stress()
    adjacent = build_adjacent_edges()
    return {
        "parcel_nodes": nodes["parcels"],
        "season_nodes": nodes["seasons"],
        "experienced_stress_edges": stress,
        "adjacent_edges": adjacent,
    }
