package repo

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Repo struct {
	pool *pgxpool.Pool
}

type Parcel struct {
	ID          string
	Name        string
	Crop        *string
	AreaHa      *float64
	Geometry    *string
	NDVI        *float64
	NDVIDate    *time.Time
	Temp        *float64
	Humidity    *float64
	Rain        *float64
	Moisture    *float64
	WeatherMain *string
	WeatherDesc *string
	ObservedAt  *time.Time
	Stress      *float64
	Cause       *string
	Probability *float64
	Actions     []byte
	Explanation []byte
	AssessedAt  *time.Time
}

type Product struct {
	ParcelID   string
	Name       string
	OK         bool
	ObservedAt *time.Time
	LoadedAt   time.Time
	Payload    any
}

type Chunk struct {
	ID         string
	Cause      string
	SourceFile string
	Body       string
	Embedding  []float64
}

type Snapshot struct {
	ObservedAt  time.Time
	LoadedAt    time.Time
	Temp        *float64
	Humidity    *float64
	Rain        *float64
	Description *string
	Moisture    *float64
	Payload     any
}

type NDVIReading struct {
	ObservedAt time.Time
	Satellite  *string
	Clouds     *float64
	Mean       *float64
	Min        *float64
	Max        *float64
}

type SoilReading struct {
	ObservedAt time.Time
	Moisture   *float64
	T0         *float64
	T10        *float64
}

type WeatherReading struct {
	ObservedAt  time.Time
	Temp        *float64
	Humidity    *float64
	Rain1h      *float64
	Rain3h      *float64
	Description *string
}

type Accumulated struct {
	ObservedAt time.Time
	Value      *float64
	Count      *int
}

type UVIReading struct {
	ObservedAt time.Time
	UVI        *float64
}

type SatelliteRow struct {
	ID         int64
	ObservedAt *time.Time
	Satellite  *string
	Clouds     *float64
	Coverage   *float64
	IndexName  *string
	Mean       *float64
}

func New(ctx context.Context, databaseURL string) (*Repo, error) {
	pool, err := pgxpool.New(ctx, databaseURL)
	if err != nil {
		return nil, err
	}
	return &Repo{pool: pool}, nil
}

func (r *Repo) Close() {
	r.pool.Close()
}

func (r *Repo) Ping(ctx context.Context) error {
	return r.pool.Ping(ctx)
}

func (r *Repo) ListParcels(ctx context.Context) ([]Parcel, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT
			p.id,
			p.name,
			p.crop,
			p.area_ha,
			ST_AsGeoJSON(p.geom) AS geometry,
			n.ndvi_mean,
			n.obs_date,
			w.temp_c,
			w.humidity_pct,
			w.rain_1h_mm,
			w.moisture_index,
			w.weather_main,
			w.weather_description,
			w.observed_at,
			a.stress,
			a.top_cause,
			a.cause_probability,
			a.actions,
			a.explanation,
			a.assessed_at
		FROM parcels p
		LEFT JOIN LATERAL (
			SELECT ndvi_mean, obs_date
			FROM ndvi_observations
			WHERE parcel_id = p.id
			ORDER BY CASE WHEN source = 'agromonitoring' THEN 0 ELSE 1 END, obs_date DESC, loaded_at DESC
			LIMIT 1
		) n ON true
		LEFT JOIN LATERAL (
			SELECT temp_c, humidity_pct, rain_1h_mm, moisture_index,
			       weather_main, weather_description, observed_at
			FROM weather_observations
			WHERE parcel_id = p.id
			ORDER BY loaded_at DESC, observed_at DESC
			LIMIT 1
		) w ON true
		LEFT JOIN LATERAL (
			SELECT stress, top_cause, cause_probability, actions, explanation, assessed_at
			FROM parcel_assessments
			WHERE parcel_id = p.id
			ORDER BY assessed_at DESC
			LIMIT 1
		) a ON true
		ORDER BY p.id
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var parcels []Parcel
	for rows.Next() {
		var row Parcel
		if err := rows.Scan(
			&row.ID, &row.Name, &row.Crop, &row.AreaHa, &row.Geometry,
			&row.NDVI, &row.NDVIDate,
			&row.Temp, &row.Humidity, &row.Rain, &row.Moisture, &row.WeatherMain, &row.WeatherDesc, &row.ObservedAt,
			&row.Stress, &row.Cause, &row.Probability, &row.Actions, &row.Explanation, &row.AssessedAt,
		); err != nil {
			return nil, err
		}
		parcels = append(parcels, row)
	}
	return parcels, rows.Err()
}

func (r *Repo) ParcelAreaHa(ctx context.Context, parcelID string) (float64, error) {
	var area *float64
	var geomArea *float64
	err := r.pool.QueryRow(ctx, `
		SELECT
			area_ha,
			CASE
				WHEN geom IS NULL THEN NULL
				ELSE ST_Area(geom::geography) / 10000.0
			END AS geom_area_ha
		FROM parcels
		WHERE id = $1
	`, parcelID).Scan(&area, &geomArea)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return 0, nil
		}
		return 0, err
	}
	if area != nil && *area > 0 {
		return *area, nil
	}
	if geomArea != nil && *geomArea > 0 {
		return *geomArea, nil
	}
	return 0, nil
}

func (r *Repo) ListProducts(ctx context.Context) ([]Product, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT parcel_id, product, ok, payload, loaded_at
		FROM agro_products
		ORDER BY loaded_at
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanProducts(rows, true)
}

func (r *Repo) ParcelExists(ctx context.Context, parcelID string) (bool, error) {
	var id string
	err := r.pool.QueryRow(ctx, `SELECT id FROM parcels WHERE id = $1`, parcelID).Scan(&id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return false, nil
		}
		return false, err
	}
	return true, nil
}

func (r *Repo) Products(ctx context.Context, parcelID string) ([]Product, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT product, ok, observed_at, payload, loaded_at
		FROM agro_products
		WHERE parcel_id = $1
		ORDER BY loaded_at, product
	`, parcelID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanProducts(rows, false)
}

func (r *Repo) Chunks(ctx context.Context) ([]Chunk, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT DISTINCT ON (id) id, cause, source_file, body, embedding
		FROM agronomy_chunks
		ORDER BY id, indexed_at DESC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var chunks []Chunk
	for rows.Next() {
		var row Chunk
		if err := rows.Scan(&row.ID, &row.Cause, &row.SourceFile, &row.Body, &row.Embedding); err != nil {
			return nil, err
		}
		chunks = append(chunks, row)
	}
	return chunks, rows.Err()
}

func (r *Repo) Snapshots(ctx context.Context, parcelID string) ([]Snapshot, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT observed_at, loaded_at, temp_c, humidity_pct, rain_1h_mm,
		       weather_description, moisture_index, payload
		FROM weather_observations
		WHERE parcel_id = $1
		ORDER BY observed_at, loaded_at
	`, parcelID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Snapshot
	for rows.Next() {
		var row Snapshot
		var payload []byte
		if err := rows.Scan(&row.ObservedAt, &row.LoadedAt, &row.Temp, &row.Humidity, &row.Rain, &row.Description, &row.Moisture, &payload); err != nil {
			return nil, err
		}
		row.Payload = decodeJSON(payload)
		out = append(out, row)
	}
	return out, rows.Err()
}

func (r *Repo) NDVI(ctx context.Context, parcelID string) ([]NDVIReading, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT observed_at, satellite, clouds, mean, min_value, max_value
		FROM ndvi_readings
		WHERE parcel_id = $1
		ORDER BY observed_at
	`, parcelID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []NDVIReading
	for rows.Next() {
		var row NDVIReading
		if err := rows.Scan(&row.ObservedAt, &row.Satellite, &row.Clouds, &row.Mean, &row.Min, &row.Max); err != nil {
			return nil, err
		}
		out = append(out, row)
	}
	return out, rows.Err()
}

func (r *Repo) Soil(ctx context.Context, parcelID string) ([]SoilReading, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT observed_at, moisture_m3, t0_c, t10_c
		FROM soil_readings
		WHERE parcel_id = $1
		ORDER BY observed_at
	`, parcelID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []SoilReading
	for rows.Next() {
		var row SoilReading
		if err := rows.Scan(&row.ObservedAt, &row.Moisture, &row.T0, &row.T10); err != nil {
			return nil, err
		}
		out = append(out, row)
	}
	return out, rows.Err()
}

func (r *Repo) Weather(ctx context.Context, parcelID, kind string) ([]WeatherReading, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT observed_at, temp_c, humidity_pct, rain_1h_mm, rain_3h_mm, weather_description
		FROM weather_readings
		WHERE parcel_id = $1 AND kind = $2
		ORDER BY observed_at
	`, parcelID, kind)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []WeatherReading
	for rows.Next() {
		var row WeatherReading
		if err := rows.Scan(&row.ObservedAt, &row.Temp, &row.Humidity, &row.Rain1h, &row.Rain3h, &row.Description); err != nil {
			return nil, err
		}
		out = append(out, row)
	}
	return out, rows.Err()
}

func (r *Repo) AccumulatedTemperature(ctx context.Context, parcelID string) ([]Accumulated, error) {
	return r.accumulated(ctx, parcelID, "accumulated_temperature", "temp")
}

func (r *Repo) AccumulatedPrecipitation(ctx context.Context, parcelID string) ([]Accumulated, error) {
	return r.accumulated(ctx, parcelID, "accumulated_precipitation", "rain_mm")
}

func (r *Repo) accumulated(ctx context.Context, parcelID, table, column string) ([]Accumulated, error) {
	if table != "accumulated_temperature" && table != "accumulated_precipitation" {
		return nil, fmt.Errorf("unknown accumulated table")
	}
	if column != "temp" && column != "rain_mm" {
		return nil, fmt.Errorf("unknown accumulated column")
	}
	query := fmt.Sprintf(`
		SELECT observed_at, %s, sample_count
		FROM %s
		WHERE parcel_id = $1
		ORDER BY observed_at
	`, column, table)
	rows, err := r.pool.Query(ctx, query, parcelID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Accumulated
	for rows.Next() {
		var row Accumulated
		if err := rows.Scan(&row.ObservedAt, &row.Value, &row.Count); err != nil {
			return nil, err
		}
		out = append(out, row)
	}
	return out, rows.Err()
}

func (r *Repo) UVI(ctx context.Context, parcelID string, kinds ...string) ([]UVIReading, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT observed_at, uvi
		FROM uvi_readings
		WHERE parcel_id = $1 AND kind = ANY($2)
		ORDER BY observed_at
	`, parcelID, kinds)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []UVIReading
	for rows.Next() {
		var row UVIReading
		if err := rows.Scan(&row.ObservedAt, &row.UVI); err != nil {
			return nil, err
		}
		out = append(out, row)
	}
	return out, rows.Err()
}

func (r *Repo) Satellite(ctx context.Context, parcelID string) ([]SatelliteRow, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT s.id, s.observed_at, s.satellite, s.clouds, s.coverage, st.index_name, st.mean
		FROM satellite_scenes s
		LEFT JOIN satellite_stats st ON st.scene_id = s.id
		WHERE s.parcel_id = $1
		ORDER BY s.observed_at, st.index_name
	`, parcelID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []SatelliteRow
	for rows.Next() {
		var row SatelliteRow
		if err := rows.Scan(&row.ID, &row.ObservedAt, &row.Satellite, &row.Clouds, &row.Coverage, &row.IndexName, &row.Mean); err != nil {
			return nil, err
		}
		out = append(out, row)
	}
	return out, rows.Err()
}

func scanProducts(rows pgx.Rows, withParcel bool) ([]Product, error) {
	var out []Product
	for rows.Next() {
		var row Product
		var payload []byte
		var err error
		if withParcel {
			err = rows.Scan(&row.ParcelID, &row.Name, &row.OK, &payload, &row.LoadedAt)
		} else {
			err = rows.Scan(&row.Name, &row.OK, &row.ObservedAt, &payload, &row.LoadedAt)
		}
		if err != nil {
			return nil, err
		}
		row.Payload = decodeJSON(payload)
		out = append(out, row)
	}
	return out, rows.Err()
}

func decodeJSON(raw []byte) any {
	if len(raw) == 0 {
		return nil
	}
	var value any
	if err := json.Unmarshal(raw, &value); err != nil {
		return string(raw)
	}
	return value
}
