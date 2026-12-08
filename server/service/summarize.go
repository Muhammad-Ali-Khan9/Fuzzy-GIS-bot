package service

import (
	"encoding/json"
	"math"
	"strconv"
	"strings"
	"time"
)

type productCall struct {
	Product  string
	OK       bool
	LoadedAt time.Time
	Payload  any
}

func summarizeProducts(rows []productCall) any {
	if len(rows) == 0 {
		return nil
	}
	byName := map[string]productCall{}
	for _, row := range rows {
		current, ok := byName[row.Product]
		if !ok || !row.LoadedAt.Before(current.LoadedAt) {
			byName[row.Product] = row
		}
	}
	payload := func(name string) any {
		row, ok := byName[name]
		if !ok || !row.OK {
			return nil
		}
		return row.Payload
	}
	soil, _ := payload("soil").(map[string]any)
	uvi, _ := payload("uvi").(map[string]any)
	satellite, _ := payload("satellite").(map[string]any)
	var sceneCount any
	if scenes, ok := satellite["scenes"].([]any); ok {
		sceneCount = len(scenes)
	}
	ndvi := lastRecord(payload("ndvi_history"))
	var ndviMean any
	if data, ok := ndvi["data"].(map[string]any); ok && data["mean"] != nil {
		if number, ok := asFloat(data["mean"]); ok {
			ndviMean = roundN(number, 4)
		}
	}
	temperature := lastRecord(payload("accumulated_temperature"))
	rain := lastRecord(payload("accumulated_precipitation"))
	forecast := payload("weather_forecast")
	var forecastSteps any
	if steps, ok := forecast.([]any); ok {
		forecastSteps = len(steps)
	}
	status := map[string]string{}
	for name, row := range byName {
		if row.OK {
			status[name] = "ok"
			continue
		}
		message := "unavailable"
		if body, ok := row.Payload.(map[string]any); ok {
			if errText, ok := body["error"]; ok && errText != nil {
				message = truncate(stringify(errText), 180)
			}
		}
		status[name] = message
	}
	var soilMoisture, soilTemp any
	if len(soil) > 0 {
		soilMoisture = soil["moisture"]
		soilTemp = celsius(soil["t10"])
	}
	var uviValue, tempValue, rainValue any
	if len(uvi) > 0 {
		uviValue = uvi["uvi"]
	}
	if temperature != nil {
		tempValue = temperature["temp"]
	}
	if rain != nil {
		rainValue = rain["rain"]
	}
	return map[string]any{
		"uvi":                 uviValue,
		"soil_moisture_m3":    soilMoisture,
		"soil_t10_c":          soilTemp,
		"ndvi_history_mean":   ndviMean,
		"satellite_scenes":    sceneCount,
		"accumulated_temp":    tempValue,
		"accumulated_rain_mm": rainValue,
		"forecast_steps":      forecastSteps,
		"products":            status,
	}
}

func lastRecord(body any) map[string]any {
	var best map[string]any
	var bestDT int64
	found := false
	for _, record := range asRecords(body) {
		stamp, ok := coerceUnix(record["dt"])
		if !ok {
			continue
		}
		if !found || stamp > bestDT {
			best = record
			bestDT = stamp
			found = true
		}
	}
	return best
}

func asRecords(body any) []map[string]any {
	switch value := body.(type) {
	case []any:
		out := make([]map[string]any, 0, len(value))
		for _, item := range value {
			if record, ok := item.(map[string]any); ok {
				out = append(out, record)
			}
		}
		return out
	case map[string]any:
		if _, ok := value["dt"]; ok {
			return []map[string]any{value}
		}
		if _, ok := value["data"]; ok {
			return []map[string]any{value}
		}
		nested := []map[string]any{}
		for _, item := range value {
			record, ok := item.(map[string]any)
			if !ok {
				continue
			}
			if _, has := record["dt"]; has {
				nested = append(nested, record)
			}
		}
		return nested
	default:
		return nil
	}
}

func celsius(value any) any {
	number, ok := asFloat(value)
	if !ok {
		return nil
	}
	if number > 200 {
		number -= 273.15
	}
	return roundN(number, 2)
}

func asFloat(value any) (float64, bool) {
	switch number := value.(type) {
	case float64:
		return number, true
	case float32:
		return float64(number), true
	case int:
		return float64(number), true
	case int32:
		return float64(number), true
	case int64:
		return float64(number), true
	case uint:
		return float64(number), true
	case uint32:
		return float64(number), true
	case uint64:
		return float64(number), true
	case json.Number:
		parsed, err := number.Float64()
		return parsed, err == nil
	case json.RawMessage:
		parsed, err := strconv.ParseFloat(strings.TrimSpace(string(number)), 64)
		return parsed, err == nil
	case []byte:
		parsed, err := strconv.ParseFloat(strings.TrimSpace(string(number)), 64)
		return parsed, err == nil
	case string:
		parsed, err := strconv.ParseFloat(strings.TrimSpace(number), 64)
		return parsed, err == nil
	default:
		return 0, false
	}
}

func coerceUnix(value any) (int64, bool) {
	number, ok := asFloat(value)
	if !ok {
		return 0, false
	}
	return int64(number), true
}

func roundN(value float64, places int) float64 {
	scale := math.Pow(10, float64(places))
	return math.Round(value*scale) / scale
}

func truncate(value string, limit int) string {
	if len(value) <= limit {
		return value
	}
	return value[:limit]
}

func stringify(value any) string {
	switch typed := value.(type) {
	case string:
		return typed
	default:
		raw, err := json.Marshal(typed)
		if err != nil {
			return ""
		}
		return string(raw)
	}
}
