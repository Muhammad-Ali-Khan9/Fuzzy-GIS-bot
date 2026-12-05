-- Example research / reporting queries for seasonal history + loan risk.
-- Run manually after: python -m agri risk
-- Every statement below is commented so `python -m agri init-db` does not execute them.

-- 1) Seasonal history for one parcel
-- SELECT * FROM parcel_season_history WHERE parcel_id = 'PK01' ORDER BY season_id;

-- 2) Portfolio risk counts
-- SELECT risk_label, COUNT(*) AS parcels, ROUND(AVG(risk_score)::numeric, 3) AS avg_score
-- FROM parcel_loan_risk
-- GROUP BY risk_label
-- ORDER BY risk_label;

-- 3) High-risk parcels for loan screening
-- SELECT parcel_id, name, crop, seasons_total, seasons_stressed, stress_streak,
--        water_stress_seasons, waterlogging_seasons, ndvi_trend, risk_score, risk_rule
-- FROM v_parcel_loan_risk
-- WHERE risk_label = 'high'
-- ORDER BY risk_score DESC, parcel_id;

-- 4) Repeated water_stress / waterlogging seasons
-- SELECT parcel_id, season_id, top_cause, stress_mean, ndvi_mean, moisture_mean
-- FROM parcel_season_history
-- WHERE top_cause IN ('water_stress', 'waterlogging')
-- ORDER BY parcel_id, season_id;

-- 5) NDVI trend distribution
-- SELECT ndvi_trend, COUNT(*) AS parcels
-- FROM parcel_loan_risk
-- GROUP BY ndvi_trend
-- ORDER BY parcels DESC;

-- 6) Rule vs optional expert labels (fill expert_risk manually when available)
-- UPDATE parcel_loan_risk SET expert_risk = 4 WHERE parcel_id = 'PK01';
-- SELECT risk_label, expert_risk, COUNT(*) AS n
-- FROM parcel_loan_risk
-- WHERE expert_risk IS NOT NULL
-- GROUP BY risk_label, expert_risk
-- ORDER BY risk_label, expert_risk;

-- 7) Correlation: expert risk vs rule score
-- SELECT
--     CORR(expert_risk::double precision, risk_score) AS corr_expert_vs_score,
--     COUNT(*) AS labeled_parcels
-- FROM parcel_loan_risk
-- WHERE expert_risk IS NOT NULL;

-- 8) Confusion-style grid: expert 1-2→low, 3→medium, 4-5→high vs rule label
-- SELECT
--     CASE
--         WHEN expert_risk <= 2 THEN 'low'
--         WHEN expert_risk = 3 THEN 'medium'
--         ELSE 'high'
--     END AS expert_bucket,
--     risk_label AS rule_label,
--     COUNT(*) AS n
-- FROM parcel_loan_risk
-- WHERE expert_risk IS NOT NULL
-- GROUP BY 1, 2
-- ORDER BY 1, 2;

-- 9) Case-study dump: history + risk for a shortlist
-- SELECT h.parcel_id, h.season_id, h.ndvi_mean, h.ndvi_min, h.moisture_mean,
--        h.temp_c_mean, h.rain_mm_sum, h.top_cause, h.stress_mean, h.stressed,
--        r.risk_label, r.risk_score, r.stress_streak, r.ndvi_trend
-- FROM parcel_season_history h
-- JOIN parcel_loan_risk r ON r.parcel_id = h.parcel_id
-- WHERE h.parcel_id IN ('PK01', 'PK02', 'PK03')
-- ORDER BY h.parcel_id, h.season_id;

-- 10) History features for ML / AUC export
-- SELECT
--     parcel_id,
--     seasons_total,
--     seasons_stressed,
--     stressed_ratio,
--     stress_streak,
--     water_stress_seasons,
--     waterlogging_seasons,
--     nitrogen_seasons,
--     healthy_seasons,
--     ndvi_trend,
--     ndvi_slope,
--     risk_label,
--     risk_score,
--     expert_risk
-- FROM parcel_loan_risk
-- ORDER BY parcel_id;
