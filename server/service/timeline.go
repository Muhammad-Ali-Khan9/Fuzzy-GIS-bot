package service

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"agri-api/repo"
)

// compactFieldHistory keeps only recent signal rows for the Ollama prompt.
// Full Agro catalogs (fetches, long forecasts, satellite galleries) blow num_ctx on small GPUs.
func compactFieldHistory(full map[string]any) map[string]any {
	if full == nil {
		return map[string]any{}
	}
	out := map[string]any{}
	if note, ok := full["weather_note"]; ok && note != nil {
		out["weather_note"] = note
	}
	out["snapshots"] = tailAny(full["snapshots"], 5)
	out["ndvi"] = tailAny(full["ndvi"], 5)
	out["soil"] = tailAny(full["soil"], 3)
	out["weather"] = tailAny(full["weather"], 7)
	out["accumulated_temperature"] = tailAny(full["accumulated_temperature"], 3)
	out["accumulated_precipitation"] = tailAny(full["accumulated_precipitation"], 3)
	out["uvi"] = tailAny(full["uvi"], 3)
	out["forecast_weather"] = tailAny(full["forecast_weather"], 3)
	out["satellite"] = tailAny(full["satellite"], 3)
	return out
}

func tailAny(value any, keep int) []any {
	items, ok := value.([]any)
	if !ok || len(items) == 0 {
		// weather daily rollup uses []map[string]any
		if maps, ok := value.([]map[string]any); ok {
			if keep > 0 && len(maps) > keep {
				maps = maps[len(maps)-keep:]
			}
			out := make([]any, 0, len(maps))
			for _, row := range maps {
				out = append(out, row)
			}
			return out
		}
		return []any{}
	}
	if keep > 0 && len(items) > keep {
		items = items[len(items)-keep:]
	}
	return items
}

func (s *Service) fieldTimeline(ctx context.Context, parcelID string) (map[string]any, error) {
	products, err := s.repo.Products(ctx, parcelID)
	if err != nil {
		return nil, err
	}
	fetches := []any{}
	for _, row := range products {
		var fetchErr any
		if !row.OK {
			if body, isMap := row.Payload.(map[string]any); isMap {
				if message, has := body["error"]; has {
					fetchErr = message
				}
			}
		}
		fetches = append(fetches, map[string]any{
			"loaded_at":   isoTime(&row.LoadedAt),
			"product":     row.Name,
			"observed_at": isoTime(row.ObservedAt),
			"ok":          row.OK,
			"error":       fetchErr,
		})
	}

	snapshots, err := s.snapshotRows(ctx, parcelID)
	if err != nil {
		return nil, err
	}
	ndvi, err := s.ndviRows(ctx, parcelID)
	if err != nil {
		return nil, err
	}
	soil, err := s.soilRows(ctx, parcelID)
	if err != nil {
		return nil, err
	}
	historyWeather, err := s.weatherPoints(ctx, parcelID, "history")
	if err != nil {
		return nil, err
	}
	forecastWeather, err := s.weatherPoints(ctx, parcelID, "forecast")
	if err != nil {
		return nil, err
	}
	temperature, err := s.accumulated(ctx, parcelID, "temp")
	if err != nil {
		return nil, err
	}
	rain, err := s.accumulated(ctx, parcelID, "rain_mm")
	if err != nil {
		return nil, err
	}
	uvi, err := s.uviRows(ctx, parcelID, "current", "history")
	if err != nil {
		return nil, err
	}
	uviForecast, err := s.uviRows(ctx, parcelID, "forecast")
	if err != nil {
		return nil, err
	}
	satellite, err := s.satelliteRows(ctx, parcelID)
	if err != nil {
		return nil, err
	}

	var weatherNote any
	weather := historyWeather
	if len(weather) > hourlyWeatherLimit {
		weatherNote = fmt.Sprintf("%d hourly weather rows were rolled into calendar days. hours is the number of stored hours in that day.", len(weather))
		weather = dailyWeather(weather)
	}
	var forecastNote any
	if len(forecastWeather) > 8 {
		forecastNote = fmt.Sprintf("%d hourly forecast steps were rolled into calendar days.", len(forecastWeather))
		forecastWeather = dailyWeather(forecastWeather)
	}
	return map[string]any{
		"fetches":                   fetches,
		"snapshots":                 snapshots,
		"ndvi":                      ndvi,
		"soil":                      soil,
		"weather":                   weather,
		"weather_note":              weatherNote,
		"accumulated_temperature":   temperature,
		"accumulated_precipitation": rain,
		"uvi":                       uvi,
		"forecast_weather":          forecastWeather,
		"forecast_note":             forecastNote,
		"forecast_uvi":              uviForecast,
		"satellite":                 satellite,
	}, nil
}

func (s *Service) snapshotRows(ctx context.Context, parcelID string) ([]any, error) {
	rows, err := s.repo.Snapshots(ctx, parcelID)
	if err != nil {
		return nil, err
	}
	out := []any{}
	for _, row := range rows {
		var soilMoisture, soilTemp any
		if body, ok := row.Payload.(map[string]any); ok {
			soilMoisture = body["soil_moisture_m3"]
			soilTemp = body["soil_t10_c"]
		}
		out = append(out, map[string]any{
			"observed_at":      isoTime(&row.ObservedAt),
			"loaded_at":        isoTime(&row.LoadedAt),
			"temp_c":           row.Temp,
			"humidity_pct":     row.Humidity,
			"rain_1h_mm":       row.Rain,
			"description":      row.Description,
			"moisture_index":   row.Moisture,
			"soil_moisture_m3": soilMoisture,
			"soil_t10_c":       soilTemp,
		})
	}
	return out, nil
}

func (s *Service) ndviRows(ctx context.Context, parcelID string) ([]any, error) {
	rows, err := s.repo.NDVI(ctx, parcelID)
	if err != nil {
		return nil, err
	}
	out := []any{}
	for _, row := range rows {
		out = append(out, map[string]any{
			"t":      isoTime(&row.ObservedAt),
			"mean":   row.Mean,
			"min":    row.Min,
			"max":    row.Max,
			"clouds": row.Clouds,
			"source": row.Satellite,
		})
	}
	return out, nil
}

func (s *Service) soilRows(ctx context.Context, parcelID string) ([]any, error) {
	rows, err := s.repo.Soil(ctx, parcelID)
	if err != nil {
		return nil, err
	}
	out := []any{}
	for _, row := range rows {
		out = append(out, map[string]any{
			"t":           isoTime(&row.ObservedAt),
			"moisture_m3": row.Moisture,
			"t0_c":        row.T0,
			"t10_c":       row.T10,
		})
	}
	return out, nil
}

func (s *Service) weatherPoints(ctx context.Context, parcelID, kind string) ([]map[string]any, error) {
	rows, err := s.repo.Weather(ctx, parcelID, kind)
	if err != nil {
		return nil, err
	}
	out := []map[string]any{}
	for _, row := range rows {
		rain := row.Rain1h
		if rain == nil {
			rain = row.Rain3h
		}
		out = append(out, map[string]any{
			"t":            isoTime(&row.ObservedAt),
			"temp_c":       row.Temp,
			"humidity_pct": row.Humidity,
			"rain_mm":      rain,
			"description":  row.Description,
		})
	}
	return out, nil
}

func (s *Service) accumulated(ctx context.Context, parcelID, column string) ([]any, error) {
	var rows []repo.Accumulated
	var err error
	valueKey := "temp"
	if column == "rain_mm" {
		rows, err = s.repo.AccumulatedPrecipitation(ctx, parcelID)
		valueKey = "rain_mm"
	} else {
		rows, err = s.repo.AccumulatedTemperature(ctx, parcelID)
	}
	if err != nil {
		return nil, err
	}
	out := []any{}
	for _, row := range rows {
		out = append(out, map[string]any{
			"t":      isoTime(&row.ObservedAt),
			valueKey: row.Value,
			"count":  row.Count,
		})
	}
	return out, nil
}

func (s *Service) uviRows(ctx context.Context, parcelID string, kinds ...string) ([]any, error) {
	rows, err := s.repo.UVI(ctx, parcelID, kinds...)
	if err != nil {
		return nil, err
	}
	out := []any{}
	for _, row := range rows {
		out = append(out, map[string]any{"t": isoTime(&row.ObservedAt), "uvi": row.UVI})
	}
	return out, nil
}

func (s *Service) satelliteRows(ctx context.Context, parcelID string) ([]any, error) {
	rows, err := s.repo.Satellite(ctx, parcelID)
	if err != nil {
		return nil, err
	}
	type scene struct {
		item  map[string]any
		means map[string]any
	}
	order := []int64{}
	scenes := map[int64]*scene{}
	for _, row := range rows {
		current, ok := scenes[row.ID]
		if !ok {
			current = &scene{means: map[string]any{}, item: map[string]any{
				"t":        isoTime(row.ObservedAt),
				"source":   row.Satellite,
				"clouds":   row.Clouds,
				"coverage": row.Coverage,
			}}
			scenes[row.ID] = current
			order = append(order, row.ID)
		}
		if row.IndexName != nil && row.Mean != nil && strings.EqualFold(*row.IndexName, "ndvi") {
			current.means["ndvi"] = *row.Mean
		}
	}
	out := make([]any, 0, len(order))
	for _, id := range order {
		scene := scenes[id]
		if len(scene.means) > 0 {
			scene.item["index_means"] = scene.means
		}
		out = append(out, scene.item)
	}
	return out, nil
}

func dailyWeather(points []map[string]any) []map[string]any {
	buckets := map[string][]map[string]any{}
	var days []string
	for _, point := range points {
		stamp, _ := point["t"].(string)
		day := stamp
		if len(stamp) >= 10 {
			day = stamp[:10]
		}
		if _, ok := buckets[day]; !ok {
			days = append(days, day)
		}
		buckets[day] = append(buckets[day], point)
	}
	sort.Strings(days)
	out := make([]map[string]any, 0, len(days))
	for _, day := range days {
		items := buckets[day]
		row := map[string]any{"t": day, "hours": len(items)}
		if temps := numericField(items, "temp_c"); len(temps) > 0 {
			row["temp_c_min"] = roundN(minFloat(temps), 2)
			row["temp_c_max"] = roundN(maxFloat(temps), 2)
			row["temp_c_mean"] = roundN(sumFloat(temps)/float64(len(temps)), 2)
		}
		if humidity := numericField(items, "humidity_pct"); len(humidity) > 0 {
			row["humidity_pct_mean"] = roundN(sumFloat(humidity)/float64(len(humidity)), 2)
		}
		if rain := numericField(items, "rain_mm"); len(rain) > 0 {
			row["rain_mm_sum"] = roundN(sumFloat(rain), 2)
		}
		out = append(out, row)
	}
	return out
}

func numericField(items []map[string]any, key string) []float64 {
	var values []float64
	for _, item := range items {
		if number, ok := asFloat(item[key]); ok {
			values = append(values, number)
		}
	}
	return values
}

func minFloat(values []float64) float64 {
	best := values[0]
	for _, value := range values[1:] {
		if value < best {
			best = value
		}
	}
	return best
}

func maxFloat(values []float64) float64 {
	best := values[0]
	for _, value := range values[1:] {
		if value > best {
			best = value
		}
	}
	return best
}

func sumFloat(values []float64) float64 {
	var total float64
	for _, value := range values {
		total += value
	}
	return total
}
