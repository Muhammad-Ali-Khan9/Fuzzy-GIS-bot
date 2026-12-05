-- Seasonal field history and rule-based loan-risk scores for research / underwriting support.
-- Apply with: python -m agri init-db
-- Refresh with: python -m agri risk

CREATE TABLE IF NOT EXISTS parcel_season_history (
    parcel_id TEXT NOT NULL REFERENCES parcels (id) ON DELETE CASCADE,
    season_id TEXT NOT NULL,
    season_start DATE,
    season_end DATE,
    ndvi_mean DOUBLE PRECISION,
    ndvi_min DOUBLE PRECISION,
    ndvi_max DOUBLE PRECISION,
    moisture_mean DOUBLE PRECISION,
    temp_c_mean DOUBLE PRECISION,
    rain_mm_sum DOUBLE PRECISION,
    stress_mean DOUBLE PRECISION,
    top_cause TEXT,
    cause_probability DOUBLE PRECISION,
    stressed BOOLEAN NOT NULL DEFAULT FALSE,
    assessment_count INTEGER NOT NULL DEFAULT 0,
    ndvi_sample_count INTEGER NOT NULL DEFAULT 0,
    weather_sample_count INTEGER NOT NULL DEFAULT 0,
    refreshed_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
    PRIMARY KEY (parcel_id, season_id)
);

CREATE INDEX IF NOT EXISTS parcel_season_history_season_idx
    ON parcel_season_history (season_id);
CREATE INDEX IF NOT EXISTS parcel_season_history_stressed_idx
    ON parcel_season_history (parcel_id, stressed);

CREATE TABLE IF NOT EXISTS parcel_loan_risk (
    parcel_id TEXT PRIMARY KEY REFERENCES parcels (id) ON DELETE CASCADE,
    seasons_total INTEGER NOT NULL DEFAULT 0,
    seasons_stressed INTEGER NOT NULL DEFAULT 0,
    stressed_ratio DOUBLE PRECISION,
    stress_streak INTEGER NOT NULL DEFAULT 0,
    water_stress_seasons INTEGER NOT NULL DEFAULT 0,
    waterlogging_seasons INTEGER NOT NULL DEFAULT 0,
    nitrogen_seasons INTEGER NOT NULL DEFAULT 0,
    healthy_seasons INTEGER NOT NULL DEFAULT 0,
    ndvi_trend TEXT,
    ndvi_slope DOUBLE PRECISION,
    risk_label TEXT NOT NULL,
    risk_score DOUBLE PRECISION NOT NULL,
    risk_rule TEXT NOT NULL,
    expert_risk INTEGER,
    features JSONB NOT NULL DEFAULT '{}'::jsonb,
    refreshed_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
    CONSTRAINT parcel_loan_risk_expert_chk
        CHECK (expert_risk IS NULL OR (expert_risk BETWEEN 1 AND 5)),
    CONSTRAINT parcel_loan_risk_label_chk
        CHECK (risk_label IN ('insufficient', 'low', 'medium', 'high'))
);

CREATE INDEX IF NOT EXISTS parcel_loan_risk_label_idx
    ON parcel_loan_risk (risk_label, risk_score DESC);

-- Latest risk joined to parcel names (handy for maps / exports).
CREATE OR REPLACE VIEW v_parcel_loan_risk AS
SELECT
    p.id AS parcel_id,
    p.name,
    p.crop,
    p.area_ha,
    r.seasons_total,
    r.seasons_stressed,
    r.stressed_ratio,
    r.stress_streak,
    r.water_stress_seasons,
    r.waterlogging_seasons,
    r.ndvi_trend,
    r.ndvi_slope,
    r.risk_label,
    r.risk_score,
    r.risk_rule,
    r.expert_risk,
    r.features,
    r.refreshed_at
FROM parcels p
LEFT JOIN parcel_loan_risk r ON r.parcel_id = p.id;
