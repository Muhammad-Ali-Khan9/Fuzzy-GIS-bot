package repo

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

type SeasonHistory struct {
	ParcelID           string
	SeasonID           string
	SeasonStart        *time.Time
	SeasonEnd          *time.Time
	NDVIMean           *float64
	NDVIMin            *float64
	NDVIMax            *float64
	MoistureMean       *float64
	TempCMean          *float64
	RainMMSum          *float64
	StressMean         *float64
	TopCause           *string
	CauseProbability   *float64
	Stressed           bool
	AssessmentCount    int
	NDVISampleCount    int
	WeatherSampleCount int
	RefreshedAt        time.Time
}

type LoanRisk struct {
	ParcelID             string
	SeasonsTotal         int
	SeasonsStressed      int
	StressedRatio        *float64
	StressStreak         int
	WaterStressSeasons   int
	WaterloggingSeasons  int
	NitrogenSeasons      int
	HealthySeasons       int
	NDVITrend            *string
	NDVISlope            *float64
	RiskLabel            string
	RiskScore            float64
	RiskRule             string
	ExpertRisk           *int
	Features             []byte
	RefreshedAt          time.Time
}

func (r *Repo) LoanRisk(ctx context.Context, parcelID string) (*LoanRisk, error) {
	row := r.pool.QueryRow(ctx, `
		SELECT parcel_id, seasons_total, seasons_stressed, stressed_ratio,
		       stress_streak, water_stress_seasons, waterlogging_seasons,
		       nitrogen_seasons, healthy_seasons, ndvi_trend, ndvi_slope,
		       risk_label, risk_score, risk_rule, expert_risk, features, refreshed_at
		FROM parcel_loan_risk
		WHERE parcel_id = $1
	`, parcelID)
	var out LoanRisk
	err := row.Scan(
		&out.ParcelID,
		&out.SeasonsTotal,
		&out.SeasonsStressed,
		&out.StressedRatio,
		&out.StressStreak,
		&out.WaterStressSeasons,
		&out.WaterloggingSeasons,
		&out.NitrogenSeasons,
		&out.HealthySeasons,
		&out.NDVITrend,
		&out.NDVISlope,
		&out.RiskLabel,
		&out.RiskScore,
		&out.RiskRule,
		&out.ExpertRisk,
		&out.Features,
		&out.RefreshedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if len(out.Features) == 0 {
		out.Features = []byte("{}")
	}
	return &out, nil
}

func (r *Repo) SeasonHistory(ctx context.Context, parcelID string) ([]SeasonHistory, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT parcel_id, season_id, season_start, season_end,
		       ndvi_mean, ndvi_min, ndvi_max, moisture_mean,
		       temp_c_mean, rain_mm_sum, stress_mean, top_cause,
		       cause_probability, stressed, assessment_count,
		       ndvi_sample_count, weather_sample_count, refreshed_at
		FROM parcel_season_history
		WHERE parcel_id = $1
		ORDER BY season_start NULLS LAST, season_id
	`, parcelID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []SeasonHistory
	for rows.Next() {
		var item SeasonHistory
		if err := rows.Scan(
			&item.ParcelID,
			&item.SeasonID,
			&item.SeasonStart,
			&item.SeasonEnd,
			&item.NDVIMean,
			&item.NDVIMin,
			&item.NDVIMax,
			&item.MoistureMean,
			&item.TempCMean,
			&item.RainMMSum,
			&item.StressMean,
			&item.TopCause,
			&item.CauseProbability,
			&item.Stressed,
			&item.AssessmentCount,
			&item.NDVISampleCount,
			&item.WeatherSampleCount,
			&item.RefreshedAt,
		); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func LoanRiskMap(risk *LoanRisk) map[string]any {
	if risk == nil {
		return nil
	}
	var features any = map[string]any{}
	if len(risk.Features) > 0 {
		_ = json.Unmarshal(risk.Features, &features)
	}
	out := map[string]any{
		"parcel_id":              risk.ParcelID,
		"seasons_total":          risk.SeasonsTotal,
		"seasons_stressed":       risk.SeasonsStressed,
		"stressed_ratio":         risk.StressedRatio,
		"stress_streak":          risk.StressStreak,
		"water_stress_seasons":   risk.WaterStressSeasons,
		"waterlogging_seasons":   risk.WaterloggingSeasons,
		"nitrogen_seasons":       risk.NitrogenSeasons,
		"healthy_seasons":        risk.HealthySeasons,
		"ndvi_trend":             risk.NDVITrend,
		"ndvi_slope":             risk.NDVISlope,
		"risk_label":             risk.RiskLabel,
		"risk_score":             risk.RiskScore,
		"risk_rule":              risk.RiskRule,
		"expert_risk":            risk.ExpertRisk,
		"features":               features,
		"refreshed_at":           risk.RefreshedAt.UTC().Format(time.RFC3339Nano),
	}
	return out
}

func SeasonHistoryMaps(rows []SeasonHistory) []map[string]any {
	out := make([]map[string]any, 0, len(rows))
	for _, row := range rows {
		item := map[string]any{
			"parcel_id":            row.ParcelID,
			"season_id":            row.SeasonID,
			"ndvi_mean":            row.NDVIMean,
			"ndvi_min":             row.NDVIMin,
			"ndvi_max":             row.NDVIMax,
			"moisture_mean":        row.MoistureMean,
			"temp_c_mean":          row.TempCMean,
			"rain_mm_sum":          row.RainMMSum,
			"stress_mean":          row.StressMean,
			"top_cause":            row.TopCause,
			"cause_probability":    row.CauseProbability,
			"stressed":             row.Stressed,
			"assessment_count":     row.AssessmentCount,
			"ndvi_sample_count":    row.NDVISampleCount,
			"weather_sample_count": row.WeatherSampleCount,
		}
		if row.SeasonStart != nil {
			item["season_start"] = row.SeasonStart.Format("2006-01-02")
		}
		if row.SeasonEnd != nil {
			item["season_end"] = row.SeasonEnd.Format("2006-01-02")
		}
		out = append(out, item)
	}
	return out
}
