-- First-time schema for an empty database named agri.
-- In pgAdmin, select agri, open Query Tool, and run this whole script.
-- The same file is applied by: python -m agri init-db

CREATE EXTENSION IF NOT EXISTS postgis;

CREATE TABLE IF NOT EXISTS parcels (
    id TEXT PRIMARY KEY,
    name TEXT NOT NULL,
    crop TEXT,
    geom geometry(MultiPolygon, 4326) NOT NULL,
    agro_polygon_id TEXT,
    area_ha DOUBLE PRECISION,
    center_lon DOUBLE PRECISION,
    center_lat DOUBLE PRECISION
);

CREATE INDEX IF NOT EXISTS parcels_geom_gix ON parcels USING GIST (geom);

ALTER TABLE parcels ADD COLUMN IF NOT EXISTS area_ha DOUBLE PRECISION;
ALTER TABLE parcels ADD COLUMN IF NOT EXISTS center_lon DOUBLE PRECISION;
ALTER TABLE parcels ADD COLUMN IF NOT EXISTS center_lat DOUBLE PRECISION;

CREATE TABLE IF NOT EXISTS ndvi_observations (
    parcel_id TEXT NOT NULL REFERENCES parcels (id) ON DELETE CASCADE,
    obs_date DATE NOT NULL,
    ndvi_mean DOUBLE PRECISION NOT NULL,
    cog_path TEXT,
    source TEXT NOT NULL DEFAULT 'local_raster',
    loaded_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
    PRIMARY KEY (parcel_id, obs_date, source, loaded_at)
);

ALTER TABLE ndvi_observations DROP CONSTRAINT IF EXISTS ndvi_observations_pkey;
ALTER TABLE ndvi_observations ADD PRIMARY KEY (parcel_id, obs_date, source, loaded_at);

CREATE TABLE IF NOT EXISTS weather_observations (
    parcel_id TEXT NOT NULL REFERENCES parcels (id) ON DELETE CASCADE,
    observed_at TIMESTAMPTZ NOT NULL,
    source TEXT NOT NULL DEFAULT 'agromonitoring',
    latitude DOUBLE PRECISION NOT NULL,
    longitude DOUBLE PRECISION NOT NULL,
    temp_c DOUBLE PRECISION,
    humidity_pct DOUBLE PRECISION,
    wind_speed_ms DOUBLE PRECISION,
    clouds_pct DOUBLE PRECISION,
    rain_1h_mm DOUBLE PRECISION,
    weather_main TEXT,
    weather_description TEXT,
    moisture_index DOUBLE PRECISION,
    payload JSONB NOT NULL,
    loaded_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
    PRIMARY KEY (parcel_id, observed_at, source, loaded_at)
);

CREATE INDEX IF NOT EXISTS weather_parcel_time_idx
    ON weather_observations (parcel_id, observed_at DESC);

CREATE TABLE IF NOT EXISTS parcel_versions (
    id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    parcel_id TEXT NOT NULL REFERENCES parcels (id) ON DELETE CASCADE,
    name TEXT NOT NULL,
    crop TEXT,
    geom geometry(MultiPolygon, 4326) NOT NULL,
    loaded_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp()
);

CREATE INDEX IF NOT EXISTS parcel_versions_parcel_time_idx
    ON parcel_versions (parcel_id, loaded_at DESC);

CREATE TABLE IF NOT EXISTS agro_polygon_records (
    id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    parcel_id TEXT NOT NULL REFERENCES parcels (id) ON DELETE CASCADE,
    agro_polygon_id TEXT,
    area_ha DOUBLE PRECISION,
    center_lon DOUBLE PRECISION,
    center_lat DOUBLE PRECISION,
    loaded_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp()
);

CREATE INDEX IF NOT EXISTS agro_polygon_records_parcel_time_idx
    ON agro_polygon_records (parcel_id, loaded_at DESC);

CREATE TABLE IF NOT EXISTS parcel_assessments (
    parcel_id TEXT NOT NULL REFERENCES parcels (id) ON DELETE CASCADE,
    assessed_at TIMESTAMPTZ NOT NULL,
    ndvi DOUBLE PRECISION,
    moisture DOUBLE PRECISION,
    stress DOUBLE PRECISION NOT NULL,
    top_cause TEXT NOT NULL,
    cause_probability DOUBLE PRECISION NOT NULL,
    actions JSONB NOT NULL,
    explanation JSONB NOT NULL,
    PRIMARY KEY (parcel_id, assessed_at)
);

ALTER TABLE parcel_assessments DROP CONSTRAINT IF EXISTS parcel_assessments_pkey;
ALTER TABLE parcel_assessments ADD PRIMARY KEY (parcel_id, assessed_at);

CREATE TABLE IF NOT EXISTS agro_products (
    parcel_id TEXT NOT NULL REFERENCES parcels (id) ON DELETE CASCADE,
    product TEXT NOT NULL,
    observed_at TIMESTAMPTZ,
    ok BOOLEAN NOT NULL,
    payload JSONB NOT NULL,
    loaded_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
    PRIMARY KEY (parcel_id, product, loaded_at)
);

CREATE TABLE IF NOT EXISTS ndvi_readings (
    id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    parcel_id TEXT NOT NULL REFERENCES parcels (id) ON DELETE CASCADE,
    observed_at TIMESTAMPTZ NOT NULL,
    satellite TEXT,
    zoom INTEGER,
    coverage DOUBLE PRECISION,
    clouds DOUBLE PRECISION,
    mean DOUBLE PRECISION,
    min_value DOUBLE PRECISION,
    max_value DOUBLE PRECISION,
    median DOUBLE PRECISION,
    std DOUBLE PRECISION,
    p25 DOUBLE PRECISION,
    p75 DOUBLE PRECISION,
    pixel_count INTEGER,
    loaded_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp()
);

CREATE INDEX IF NOT EXISTS ndvi_readings_parcel_time_idx
    ON ndvi_readings (parcel_id, observed_at);

CREATE TABLE IF NOT EXISTS soil_readings (
    id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    parcel_id TEXT NOT NULL REFERENCES parcels (id) ON DELETE CASCADE,
    observed_at TIMESTAMPTZ NOT NULL,
    kind TEXT NOT NULL,
    moisture_m3 DOUBLE PRECISION,
    t0_c DOUBLE PRECISION,
    t10_c DOUBLE PRECISION,
    loaded_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp()
);

CREATE INDEX IF NOT EXISTS soil_readings_parcel_time_idx
    ON soil_readings (parcel_id, observed_at);

CREATE TABLE IF NOT EXISTS weather_readings (
    id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    parcel_id TEXT NOT NULL REFERENCES parcels (id) ON DELETE CASCADE,
    observed_at TIMESTAMPTZ NOT NULL,
    kind TEXT NOT NULL,
    temp_c DOUBLE PRECISION,
    feels_like_c DOUBLE PRECISION,
    temp_min_c DOUBLE PRECISION,
    temp_max_c DOUBLE PRECISION,
    pressure_hpa DOUBLE PRECISION,
    humidity_pct DOUBLE PRECISION,
    wind_speed_ms DOUBLE PRECISION,
    wind_deg DOUBLE PRECISION,
    wind_gust_ms DOUBLE PRECISION,
    clouds_pct DOUBLE PRECISION,
    rain_1h_mm DOUBLE PRECISION,
    rain_3h_mm DOUBLE PRECISION,
    snow_3h_mm DOUBLE PRECISION,
    weather_id INTEGER,
    weather_main TEXT,
    weather_description TEXT,
    loaded_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp()
);

CREATE INDEX IF NOT EXISTS weather_readings_parcel_time_idx
    ON weather_readings (parcel_id, kind, observed_at);

CREATE TABLE IF NOT EXISTS uvi_readings (
    id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    parcel_id TEXT NOT NULL REFERENCES parcels (id) ON DELETE CASCADE,
    observed_at TIMESTAMPTZ NOT NULL,
    kind TEXT NOT NULL,
    uvi DOUBLE PRECISION,
    loaded_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp()
);

CREATE INDEX IF NOT EXISTS uvi_readings_parcel_time_idx
    ON uvi_readings (parcel_id, observed_at);

CREATE TABLE IF NOT EXISTS accumulated_temperature (
    id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    parcel_id TEXT NOT NULL REFERENCES parcels (id) ON DELETE CASCADE,
    observed_at TIMESTAMPTZ NOT NULL,
    temp DOUBLE PRECISION,
    sample_count INTEGER,
    loaded_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp()
);

CREATE INDEX IF NOT EXISTS accumulated_temperature_parcel_time_idx
    ON accumulated_temperature (parcel_id, observed_at);

CREATE TABLE IF NOT EXISTS accumulated_precipitation (
    id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    parcel_id TEXT NOT NULL REFERENCES parcels (id) ON DELETE CASCADE,
    observed_at TIMESTAMPTZ NOT NULL,
    rain_mm DOUBLE PRECISION,
    sample_count INTEGER,
    loaded_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp()
);

CREATE INDEX IF NOT EXISTS accumulated_precipitation_parcel_time_idx
    ON accumulated_precipitation (parcel_id, observed_at);

CREATE TABLE IF NOT EXISTS satellite_scenes (
    id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    parcel_id TEXT NOT NULL REFERENCES parcels (id) ON DELETE CASCADE,
    observed_at TIMESTAMPTZ NOT NULL,
    satellite TEXT,
    clouds DOUBLE PRECISION,
    coverage DOUBLE PRECISION,
    loaded_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp()
);

CREATE INDEX IF NOT EXISTS satellite_scenes_parcel_time_idx
    ON satellite_scenes (parcel_id, observed_at);

CREATE TABLE IF NOT EXISTS satellite_stats (
    id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    scene_id BIGINT NOT NULL REFERENCES satellite_scenes (id) ON DELETE CASCADE,
    index_name TEXT NOT NULL,
    mean DOUBLE PRECISION,
    min_value DOUBLE PRECISION,
    max_value DOUBLE PRECISION,
    median DOUBLE PRECISION,
    std DOUBLE PRECISION,
    p25 DOUBLE PRECISION,
    p75 DOUBLE PRECISION,
    pixel_count INTEGER
);

CREATE TABLE IF NOT EXISTS satellite_assets (
    id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    scene_id BIGINT NOT NULL REFERENCES satellite_scenes (id) ON DELETE CASCADE,
    group_name TEXT NOT NULL,
    name TEXT NOT NULL,
    url TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS agronomy_chunks (
    id TEXT NOT NULL,
    cause TEXT NOT NULL,
    source_file TEXT NOT NULL,
    body TEXT NOT NULL,
    embedding DOUBLE PRECISION[] NOT NULL,
    indexed_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
    PRIMARY KEY (id, indexed_at)
);

ALTER TABLE agronomy_chunks DROP CONSTRAINT IF EXISTS agronomy_chunks_pkey;
ALTER TABLE agronomy_chunks ADD PRIMARY KEY (id, indexed_at);
