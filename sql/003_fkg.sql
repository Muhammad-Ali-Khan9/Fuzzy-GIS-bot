-- Fuzzy knowledge graph nodes and edges (triples as Postgres rows).
-- Run on database agri, or: python -m agri init-db

CREATE TABLE IF NOT EXISTS fkg_nodes (
    id TEXT PRIMARY KEY,
    kind TEXT NOT NULL,
    ref_id TEXT,
    props JSONB NOT NULL DEFAULT '{}'::jsonb,
    geom geometry(Geometry, 4326),
    created_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp()
);

CREATE INDEX IF NOT EXISTS fkg_nodes_kind_idx ON fkg_nodes (kind);
CREATE INDEX IF NOT EXISTS fkg_nodes_ref_idx ON fkg_nodes (ref_id);
CREATE INDEX IF NOT EXISTS fkg_nodes_geom_gix ON fkg_nodes USING GIST (geom);

CREATE TABLE IF NOT EXISTS fkg_edges (
    id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    src TEXT NOT NULL REFERENCES fkg_nodes (id) ON DELETE CASCADE,
    rel TEXT NOT NULL,
    dst TEXT NOT NULL REFERENCES fkg_nodes (id) ON DELETE CASCADE,
    props JSONB NOT NULL DEFAULT '{}'::jsonb,
    valid_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp()
);

CREATE INDEX IF NOT EXISTS fkg_edges_src_rel_idx
    ON fkg_edges (src, rel, valid_at DESC);
CREATE INDEX IF NOT EXISTS fkg_edges_dst_rel_idx
    ON fkg_edges (dst, rel, valid_at DESC);
CREATE INDEX IF NOT EXISTS fkg_edges_rel_idx ON fkg_edges (rel);
