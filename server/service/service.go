package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode"

	"agri-api/config"
	"agri-api/repo"
)

const systemPrompt = `## Role and Objective
You are a field diagnostic compiler for one farm parcel.
Your job is to explain the pinned fuzzy assessment and the pinned history-based loan risk score in plain language.
You do not invent a new diagnosis, a new treatment plan, or a new risk label.

## Context
The user JSON contains assessment, loan_risk, seasonal_history, field_history, knowledge_graph, and notes.
assessment.top_cause, assessment.cause_probability, and assessment.actions are authoritative for the current diagnosis.
loan_risk.risk_label, loan_risk.risk_score, and loan_risk.risk_rule are authoritative for multi-season loan risk. Explain them; do not replace them.
seasonal_history lists per-season NDVI, moisture, stress, top_cause, rainfall, and temperature when stored.
field_history contains only dated stored readings. Read it from oldest to newest.
knowledge_graph contains only listed triples and their props.
notes support the matching cause; notes for other causes are contradictory background only.
Audience: a non-technical grower or loan officer.

## Output fields
diagnosis: copy assessment.top_cause exactly.
confidence: copy assessment.cause_probability exactly.
action: copy assessment.actions[0] when present, otherwise the matching-cause note action.
summary: exactly 1 sentence that answers whether the crop looks stressed or okay. Do not restate the action. Do not invent timing such as today or tonight.
reason: 1 or 2 sentences that cite only NDVI and moisture for the pinned cause. Put all recommendations only in action.
history: exactly 1 complete sentence about seasonal_history or loan_risk facts (stressed seasons, streak, NDVI trend, or risk_label). Never return a bare season name, timestamp, or label. Do not invent machine-learning or generic model explanations.
evidence: 2 to 5 complete sentences. Quote NDVI, moisture, dated field_history or seasonal_history readings when any exist, the pinned loan_risk.risk_label and risk_score when present, one graph fact when any exist, and one short phrase from the matching note. If field_history has no readings, say that no dated API history is stored yet. If notes do not support the cause, say so here and still keep the assessment action. Do not ask the user clarifying questions.
note_alignment: exactly 1 sentence saying whether the retrieved notes support the pinned cause.

## Tone
Use plain language, active voice, and short sentences.
Avoid slang and exclamation marks.
Keep each narrative field under three sentences.

## Guardrails
Use only facts present in assessment, loan_risk, seasonal_history, field_history, knowledge_graph, and notes.
Put advice only in action.
Use only numbers and dates present in the input.
Never invent a different loan risk class than loan_risk.risk_label.
If knowledge_graph has EXPERIENCED_STRESS or ADJACENT_TO triples, mention those season or neighbor facts only through their props.
Past irrigation, fertilizer, spraying, scouting, or inspection may be mentioned only when that exact event appears in field_history.
Extra cause names such as salt stress, nitrogen, heat, pests, waterlogging, or root rot may appear only as a short caution from the matching note, never as a replacement diagnosis or inside reason.

## Examples
Example A:
assessment.top_cause=water_stress, ndvi=0.28, moisture=0.31, loan_risk.risk_label=high, seasons_stressed=2
Good summary: This crop looks stressed rather than okay.
Good reason: NDVI is 0.28 and moisture index is 0.31, which supports water stress.
Good history: Two of the stored seasons were stressed, so the history-based loan risk stays high.
Bad reason: Irrigate immediately and watch for root rot if the soil is too wet.
Bad history: Kharif_2026

Example B:
assessment.top_cause=healthy, ndvi=0.72, moisture=0.55, loan_risk.risk_label=low
Good summary: This crop looks okay based on the current assessment.
Good reason: NDVI is 0.72 and moisture index is 0.55, which supports healthy.
Good history: Seasonal history shows no recent stress streak, matching the low loan risk label.
`

const hourlyWeatherLimit = 168

var ErrUnknownParcel = errors.New("unknown parcel")

type NoAssessmentError struct{ ParcelID string }

func (e NoAssessmentError) Error() string {
	return fmt.Sprintf("Parcel %s has no assessment yet. Run the precision_ag_pipeline DAG or `python -m agri pipeline`.", e.ParcelID)
}

type Service struct {
	repo *repo.Repo
	cfg  config.Settings
}

func New(store *repo.Repo, cfg config.Settings) *Service {
	return &Service{repo: store, cfg: cfg}
}

func (s *Service) Ping(ctx context.Context) error {
	return s.repo.Ping(ctx)
}

func (s *Service) Parcels(ctx context.Context) (map[string]any, error) {
	parcels, err := s.repo.ListParcels(ctx)
	if err != nil {
		return nil, err
	}
	products, err := s.repo.ListProducts(ctx)
	if err != nil {
		return nil, err
	}
	grouped := map[string][]productCall{}
	for _, product := range products {
		grouped[product.ParcelID] = append(grouped[product.ParcelID], productCall{
			Product:  product.Name,
			OK:       product.OK,
			LoadedAt: product.LoadedAt,
			Payload:  product.Payload,
		})
	}
	features := make([]any, 0, len(parcels))
	for _, row := range parcels {
		actions := json.RawMessage(row.Actions)
		if len(actions) == 0 || string(actions) == "null" {
			actions = json.RawMessage("[]")
		}
		var explanation any
		if len(row.Explanation) > 0 && string(row.Explanation) != "null" {
			explanation = json.RawMessage(row.Explanation)
		}
		var geometry any
		if row.Geometry != nil && *row.Geometry != "" {
			geometry = json.RawMessage(*row.Geometry)
		}
		features = append(features, map[string]any{
			"type":     "Feature",
			"geometry": geometry,
			"properties": map[string]any{
				"id":                  row.ID,
				"name":                row.Name,
				"crop":                row.Crop,
				"ndvi":                row.NDVI,
				"ndvi_date":           isoDate(row.NDVIDate),
				"temp_c":              row.Temp,
				"humidity_pct":        row.Humidity,
				"rain_1h_mm":          row.Rain,
				"moisture_index":      row.Moisture,
				"weather_main":        row.WeatherMain,
				"weather_description": row.WeatherDesc,
				"weather_observed_at": isoTime(row.ObservedAt),
				"stress":              row.Stress,
				"top_cause":           row.Cause,
				"cause_probability":   row.Probability,
				"actions":             actions,
				"explanation":         explanation,
				"assessed_at":         isoTime(row.AssessedAt),
				"agro":                summarizeProducts(grouped[row.ID]),
			},
		})
	}
	return map[string]any{"type": "FeatureCollection", "features": features}, nil
}

func (s *Service) Products(ctx context.Context, parcelID string) (map[string]any, error) {
	exists, err := s.repo.ParcelExists(ctx, parcelID)
	if err != nil {
		return nil, err
	}
	if !exists {
		return nil, ErrUnknownParcel
	}
	rows, err := s.repo.Products(ctx, parcelID)
	if err != nil {
		return nil, err
	}
	calls := []any{}
	for _, row := range rows {
		calls = append(calls, map[string]any{
			"product":     row.Name,
			"ok":          row.OK,
			"observed_at": isoTime(row.ObservedAt),
			"loaded_at":   isoTime(&row.LoadedAt),
			"payload":     row.Payload,
		})
	}
	return map[string]any{"parcel_id": parcelID, "calls": calls}, nil
}

func (s *Service) Answer(ctx context.Context, parcelID, question, model string) (map[string]any, error) {
	llmModel, err := s.cfg.ResolveLLM(model)
	if err != nil {
		return nil, err
	}
	collection, err := s.Parcels(ctx)
	if err != nil {
		return nil, err
	}
	features, _ := collection["features"].([]any)
	var props map[string]any
	var name, crop any
	for _, item := range features {
		feature, _ := item.(map[string]any)
		properties, _ := feature["properties"].(map[string]any)
		if properties["id"] == parcelID {
			props = properties
			name = properties["name"]
			crop = properties["crop"]
			break
		}
	}
	if props == nil {
		return nil, ErrUnknownParcel
	}
	if props["top_cause"] == nil || props["stress"] == nil {
		return nil, NoAssessmentError{ParcelID: parcelID}
	}
	actions := props["actions"]
	if actions == nil {
		actions = []any{}
	}
	assessment := map[string]any{
		"ndvi":                props["ndvi"],
		"moisture":            props["moisture_index"],
		"stress":              props["stress"],
		"top_cause":           props["top_cause"],
		"cause_probability":   props["cause_probability"],
		"actions":             actions,
		"temp_c":              props["temp_c"],
		"humidity_pct":        props["humidity_pct"],
		"rain_1h_mm":          props["rain_1h_mm"],
		"weather_description": props["weather_description"],
	}
	passages, searchErr := s.searchPassages(ctx, question, causeKey(assessment["top_cause"]))
	timeline, err := s.fieldTimeline(ctx, parcelID)
	if err != nil {
		return nil, err
	}
	graph, graphErr := s.graphForPrompt(ctx, parcelID)
	loanRisk, seasons, riskErr := s.loanRiskBundle(ctx, parcelID)
	// Compact JSON + trimmed history keeps prompts inside num_ctx on small GPUs.
	userBlock, err := json.Marshal(map[string]any{
		"question":          question,
		"assessment":        assessment,
		"loan_risk":         loanRisk,
		"seasonal_history":  compactSeasonalHistory(seasons),
		"field_history":     compactFieldHistory(timeline),
		"knowledge_graph":   graph,
		"notes":             passages,
	})
	if err != nil {
		return nil, err
	}
	var answer any
	var llmErr error
	raw, chatErr := chatJSON(ctx, s.cfg, llmModel, systemPrompt, string(userBlock))
	if chatErr != nil {
		llmErr = chatErr
	} else {
		raw["confidence"] = assessment["cause_probability"]
		raw["diagnosis"] = assessment["top_cause"]
		if pinned := firstAction(actions); pinned != "" {
			raw["action"] = pinned
		}
		answer = sanitizeAnswer(raw, assessment, graph)
		if pinnedRisk, ok := loanRisk["risk_label"].(string); ok && pinnedRisk != "" {
			if m, ok := answer.(map[string]any); ok {
				m["loan_risk_label"] = pinnedRisk
				m["loan_risk_score"] = loanRisk["risk_score"]
			}
		}
	}
	var llmError any
	if searchErr != nil {
		llmError = searchErr.Error()
	}
	if graphErr != nil {
		if llmError != nil {
			llmError = fmt.Sprintf("%s; %s", llmError, graphErr.Error())
		} else {
			llmError = graphErr.Error()
		}
	}
	if riskErr != nil {
		if llmError != nil {
			llmError = fmt.Sprintf("%s; %s", llmError, riskErr.Error())
		} else {
			llmError = riskErr.Error()
		}
	}
	if llmErr != nil {
		if llmError != nil {
			llmError = fmt.Sprintf("%s; %s", llmError, llmErr.Error())
		} else {
			llmError = llmErr.Error()
		}
	}
	return map[string]any{
		"parcel_id":         parcelID,
		"name":              name,
		"crop":              crop,
		"model":             llmModel,
		"assessment":        assessment,
		"loan_risk":         loanRisk,
		"seasonal_history":  seasons,
		"knowledge_graph":   graph,
		"passages":          passages,
		"answer":            answer,
		"llm_error":         llmError,
	}, nil
}

func (s *Service) ParcelRisk(ctx context.Context, parcelID string) (map[string]any, error) {
	exists, err := s.repo.ParcelExists(ctx, parcelID)
	if err != nil {
		return nil, err
	}
	if !exists {
		return nil, ErrUnknownParcel
	}
	loanRisk, seasons, err := s.loanRiskBundle(ctx, parcelID)
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"parcel_id":        parcelID,
		"loan_risk":        loanRisk,
		"seasonal_history": seasons,
	}, nil
}

func (s *Service) loanRiskBundle(ctx context.Context, parcelID string) (map[string]any, []map[string]any, error) {
	risk, err := s.repo.LoanRisk(ctx, parcelID)
	if err != nil {
		return map[string]any{
			"parcel_id":  parcelID,
			"risk_label": "insufficient",
			"note":       "loan risk table unavailable; run python -m agri risk",
		}, []map[string]any{}, err
	}
	history, histErr := s.repo.SeasonHistory(ctx, parcelID)
	if histErr != nil {
		return repo.LoanRiskMap(risk), []map[string]any{}, histErr
	}
	seasons := repo.SeasonHistoryMaps(history)
	if risk == nil {
		return map[string]any{
			"parcel_id":  parcelID,
			"risk_label": "insufficient",
			"risk_score": 0.0,
			"risk_rule":  "not_refreshed",
			"note":       "run python -m agri risk after assessments",
		}, seasons, nil
	}
	return repo.LoanRiskMap(risk), seasons, nil
}

func compactSeasonalHistory(seasons []map[string]any) []map[string]any {
	const maxSeasons = 6
	if len(seasons) <= maxSeasons {
		return seasons
	}
	return seasons[len(seasons)-maxSeasons:]
}

func (s *Service) graphForPrompt(ctx context.Context, parcelID string) (map[string]any, error) {
	full, err := s.ParcelGraph(ctx, parcelID)
	if err != nil {
		return map[string]any{
			"parcel_id": parcelID,
			"triples":   []any{},
			"note":      "knowledge graph unavailable",
		}, err
	}
	triples := make([]map[string]any, 0)
	switch edges := full["edges"].(type) {
	case []map[string]any:
		for _, edge := range edges {
			triples = append(triples, map[string]any{
				"src":   edge["src"],
				"rel":   edge["rel"],
				"dst":   edge["dst"],
				"props": edge["props"],
			})
		}
	case []any:
		for _, item := range edges {
			edge, ok := item.(map[string]any)
			if !ok {
				continue
			}
			triples = append(triples, map[string]any{
				"src":   edge["src"],
				"rel":   edge["rel"],
				"dst":   edge["dst"],
				"props": edge["props"],
			})
		}
	}
	const maxTriples = 8
	if len(triples) > maxTriples {
		triples = triples[:maxTriples]
	}
	return map[string]any{
		"parcel_id": parcelID,
		"node_id":   full["node_id"],
		"triples":   triples,
	}, nil
}

func (s *Service) searchPassages(ctx context.Context, question, cause string) ([]any, error) {
	vector, err := embedText(ctx, s.cfg, strings.TrimSpace(cause+" "+question))
	if err != nil {
		return []any{}, err
	}
	chunks, err := s.repo.Chunks(ctx)
	if err != nil {
		return []any{}, err
	}
	type scored struct {
		score float64
		cause string
		item  map[string]any
	}
	var ranked []scored
	for _, chunk := range chunks {
		score := cosine(vector, chunk.Embedding)
		if cause != "" && chunk.Cause == cause {
			score += 0.05
		}
		ranked = append(ranked, scored{
			score: score,
			cause: chunk.Cause,
			item: map[string]any{
				"id":          chunk.ID,
				"cause":       chunk.Cause,
				"source_file": chunk.SourceFile,
				"text":        truncateRunes(chunk.Body, 500),
			},
		})
	}
	sort.Slice(ranked, func(i, j int) bool { return ranked[i].score > ranked[j].score })
	supporting := make([]scored, 0, len(ranked))
	contradicting := make([]scored, 0, len(ranked))
	for _, row := range ranked {
		if cause != "" && row.cause == cause {
			supporting = append(supporting, row)
			continue
		}
		contradicting = append(contradicting, row)
	}
	selected := contradicting
	if len(supporting) > 0 {
		selected = supporting
	}
	limit := 2
	if len(selected) < limit {
		limit = len(selected)
	}
	passages := make([]any, 0, limit)
	for _, row := range selected[:limit] {
		row.item["score"] = roundN(row.score, 4)
		passages = append(passages, row.item)
	}
	return passages, nil
}

func cosine(left, right []float64) float64 {
	limit := len(left)
	if len(right) < limit {
		limit = len(right)
	}
	var dot, leftNorm, rightNorm float64
	for i := 0; i < limit; i++ {
		dot += left[i] * right[i]
		leftNorm += left[i] * left[i]
		rightNorm += right[i] * right[i]
	}
	denom := math.Sqrt(leftNorm) * math.Sqrt(rightNorm)
	if denom == 0 {
		return 0
	}
	return dot / denom
}

var (
	inventedPastOp = regexp.MustCompile(`(?i)(\b(irrigated|fertilized|sprayed|scouted|inspected|applied|watered)\b.*\b(ago|already|yesterday|earlier|last\s+\w+)\b|\b(ago|already|yesterday|earlier)\b.*\b(irrigat|fertiliz|spray|scout|inspect|watered|application)\w*\b|\b(irrigation|fertilizer|spray|scouting|inspection)\b[^.!?]{0,40}\b(ago|already|yesterday)\b)`)
	knownCauses    = []string{
		"water_stress", "water stress",
		"waterlogging", "water logging",
		"nitrogen_deficiency", "nitrogen deficiency",
		"heat_stress", "heat stress",
		"pest_damage", "pest damage",
		"healthy",
		"salt stress", "salt_stress",
	}
)

func sanitizeAnswer(raw map[string]any, assessment map[string]any, graph map[string]any) map[string]any {
	cause := causeKey(assessment["top_cause"])
	causeLabel := strings.ReplaceAll(cause, "_", " ")
	raw["summary"] = cleanNarrative(stringify(raw["summary"]), cause)
	raw["reason"] = cleanNarrative(stringify(raw["reason"]), cause)
	raw["history"] = cleanNarrative(stringify(raw["history"]), cause)
	raw["note_alignment"] = cleanNarrative(stringify(raw["note_alignment"]), cause)

	summary := strings.TrimSpace(stringify(raw["summary"]))
	if summary == "" || inventedPastOp.MatchString(summary) || !isStatusSummary(summary) || looksLikeActionSummary(summary) {
		raw["summary"] = defaultSummary(cause)
	}
	reason := strings.TrimSpace(stringify(raw["reason"]))
	if reason == "" ||
		inventedPastOp.MatchString(reason) ||
		driftsCause(reason, cause) ||
		looksLikeActionSummary(reason) ||
		looksLikeUnsafeReason(reason) ||
		isEvidenceFragment(reason) ||
		!citesAssessmentNumbers(reason) {
		raw["reason"] = defaultReason(assessment, causeLabel)
	}
	history := strings.TrimSpace(stringify(raw["history"]))
	if history == "" ||
		inventedPastOp.MatchString(history) ||
		isEvidenceFragment(history) ||
		looksLikeBareLabel(history) ||
		looksLikeInventedHistory(history) ||
		!isGroundedHistory(history) {
		raw["history"] = defaultHistory(graph, causeLabel)
	}
	noteAlignment := strings.TrimSpace(stringify(raw["note_alignment"]))
	if noteAlignment == "" ||
		inventedPastOp.MatchString(noteAlignment) ||
		isEvidenceFragment(noteAlignment) ||
		looksLikeBareLabel(noteAlignment) ||
		looksLikeActionSummary(noteAlignment) {
		raw["note_alignment"] = defaultNoteAlignment(causeLabel)
	}

	evidence := cleanEvidence(raw["evidence"], cause)
	if len(evidence) == 0 {
		evidence = defaultEvidence(assessment)
	}
	raw["evidence"] = evidence
	return raw
}

func defaultSummary(cause string) string {
	if cause == "healthy" {
		return "This crop looks okay based on the current assessment."
	}
	return "This crop looks stressed rather than okay."
}

func isStatusSummary(text string) bool {
	lower := strings.ToLower(text)
	markers := []string{"stressed", "okay", "ok", "healthy", "not okay", "not ok", "looks fine", "looks good"}
	for _, marker := range markers {
		if strings.Contains(lower, marker) {
			return true
		}
	}
	return false
}

func looksLikeActionSummary(text string) bool {
	lower := strings.ToLower(text)
	actionWords := []string{"irrigate", "irrigation", "water the", "water today", "fertiliz", "spray", "apply", "recheck", "within 48", "tonight", "today", "immediately"}
	for _, word := range actionWords {
		if strings.Contains(lower, word) {
			return true
		}
	}
	return false
}

func looksLikeUnsafeReason(text string) bool {
	lower := strings.ToLower(text)
	unsafe := []string{
		"root rot", "waterlogging", "water logging", "salt stress",
		"nitrogen", "heat stress", "pest", "fungus", "fungal",
		"chlorosis", "should be", "make sure", "too wet",
		"turgor", "canopy is short", "leaves lose",
	}
	for _, word := range unsafe {
		if strings.Contains(lower, word) {
			return true
		}
	}
	return false
}

func citesAssessmentNumbers(text string) bool {
	lower := strings.ToLower(text)
	return strings.Contains(lower, "ndvi") && strings.Contains(lower, "moisture")
}

func looksLikeBareLabel(text string) bool {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return true
	}
	lower := strings.ToLower(trimmed)
	if strings.HasPrefix(lower, "parcel:") || strings.HasPrefix(lower, "season:") {
		return true
	}
	if !strings.ContainsAny(trimmed, " \t") && (strings.Contains(trimmed, "_") || strings.Contains(trimmed, ":")) {
		return true
	}
	return false
}

func looksLikeInventedHistory(text string) bool {
	lower := strings.ToLower(text)
	phrases := []string{
		"machine learning", "ml model", "neural network", "deep learning",
		"artificial intelligence", "ai model", "trained model", "predictive model",
		"takes into account", "using a model that", "made using a",
	}
	for _, phrase := range phrases {
		if strings.Contains(lower, phrase) {
			return true
		}
	}
	return false
}

func isGroundedHistory(text string) bool {
	lower := strings.ToLower(text)
	markers := []string{
		"season", "kharif", "rabi", "stored", "reading", "readings",
		"field history", "field_history", "assessed", "observed",
		"timestamp", "ndvi", "moisture index", "graph", "experienced_stress",
	}
	for _, marker := range markers {
		if strings.Contains(lower, marker) {
			return true
		}
	}
	return false
}

func defaultNoteAlignment(causeLabel string) string {
	if causeLabel == "" {
		return "The retrieved notes support the pinned assessment cause."
	}
	return fmt.Sprintf("The retrieved notes support the pinned %s assessment.", causeLabel)
}

func defaultHistory(graph map[string]any, causeLabel string) string {
	if season := graphSeason(graph); season != "" {
		if causeLabel == "" {
			return fmt.Sprintf("The %s stress record supports the current assessment.", season)
		}
		return fmt.Sprintf("The %s stress record supports the current %s assessment.", season, causeLabel)
	}
	return "No dated change in stored field operations is available; the answer uses the latest assessment readings only."
}

func graphSeason(graph map[string]any) string {
	if graph == nil {
		return ""
	}
	triples, ok := graph["triples"].([]map[string]any)
	if !ok {
		if raw, ok := graph["triples"].([]any); ok {
			for _, item := range raw {
				edge, ok := item.(map[string]any)
				if !ok {
					continue
				}
				if season := seasonFromTriple(edge); season != "" {
					return season
				}
			}
		}
		return ""
	}
	for _, edge := range triples {
		if season := seasonFromTriple(edge); season != "" {
			return season
		}
	}
	return ""
}

func seasonFromTriple(edge map[string]any) string {
	rel := strings.TrimSpace(stringify(edge["rel"]))
	if !strings.EqualFold(rel, "EXPERIENCED_STRESS") {
		return ""
	}
	if props, ok := edge["props"].(map[string]any); ok {
		if season := strings.TrimSpace(stringify(props["season"])); season != "" {
			return strings.ReplaceAll(season, "_", " ")
		}
	}
	dst := strings.TrimSpace(stringify(edge["dst"]))
	if strings.HasPrefix(dst, "season:") {
		return strings.ReplaceAll(strings.TrimPrefix(dst, "season:"), "_", " ")
	}
	return ""
}

func cleanNarrative(text, cause string) string {
	text = strings.TrimSpace(text)
	if text == "" {
		return ""
	}
	if inventedPastOp.MatchString(text) {
		return ""
	}
	if driftsCause(text, cause) {
		return ""
	}
	return text
}

func cleanEvidence(value any, cause string) []string {
	items := stringList(value)
	out := make([]string, 0, len(items))
	seen := map[string]bool{}
	for _, item := range items {
		line := strings.TrimSpace(item)
		if line == "" || seen[line] {
			continue
		}
		if inventedPastOp.MatchString(line) ||
			driftsCause(line, cause) ||
			isEvidenceFragment(line) ||
			looksLikeBareLabel(line) ||
			looksLikeClarifyingQuestion(line) ||
			!isGroundedEvidence(line) {
			continue
		}
		seen[line] = true
		out = append(out, line)
	}
	return out
}

func stringList(value any) []string {
	switch v := value.(type) {
	case []string:
		return v
	case []any:
		out := make([]string, 0, len(v))
		for _, item := range v {
			if s, ok := item.(string); ok {
				out = append(out, s)
			}
		}
		return out
	default:
		return nil
	}
}

func looksLikeClarifyingQuestion(text string) bool {
	lower := strings.ToLower(strings.TrimSpace(text))
	if strings.Contains(lower, "?") {
		return true
	}
	phrases := []string{
		"please provide", "could you", "can you provide", "more information",
		"more context", "tell me more", "any observations", "surroundings",
		"need more", "additional details",
	}
	for _, phrase := range phrases {
		if strings.Contains(lower, phrase) {
			return true
		}
	}
	return false
}

func isGroundedEvidence(text string) bool {
	lower := strings.ToLower(text)
	markers := []string{
		"ndvi", "moisture", "season", "kharif", "rabi", "dry", "wet",
		"stress", "canopy", "reading", "stored", "graph", "note",
		"turgor", "yellow", "irrigation", "assess",
	}
	for _, marker := range markers {
		if strings.Contains(lower, marker) {
			return true
		}
	}
	return false
}

func isEvidenceFragment(line string) bool {
	trimmed := strings.TrimSpace(line)
	if trimmed == "" {
		return true
	}
	words := strings.Fields(trimmed)
	if len(words) < 4 {
		return true
	}
	hasLetter := false
	for _, r := range trimmed {
		if unicode.IsLetter(r) {
			hasLetter = true
			break
		}
	}
	if !hasLetter {
		return true
	}
	lower := strings.ToLower(trimmed)
	if !strings.ContainsAny(trimmed, ".!?") && !strings.Contains(lower, " is ") && !strings.Contains(lower, " are ") && !strings.Contains(lower, " shows ") && !strings.Contains(lower, " means ") {
		// allow short complete clauses without punctuation if they read as sentences
		if len(words) < 6 {
			return true
		}
	}
	return false
}

func driftsCause(text, cause string) bool {
	if cause == "" || text == "" {
		return false
	}
	lower := strings.ToLower(text)
	pinned := strings.ToLower(strings.ReplaceAll(cause, "_", " "))
	pinnedCompact := strings.ToLower(cause)
	for _, name := range knownCauses {
		candidate := strings.ToLower(name)
		if candidate == pinned || candidate == pinnedCompact {
			continue
		}
		if candidate == "salt stress" || candidate == "salt_stress" {
			// salt stress is only a caution phrase in water_stress notes; treat as drift when used as the main claim
			if strings.Contains(lower, "salt stress") && !strings.Contains(lower, pinned) && !strings.Contains(lower, pinnedCompact) {
				return true
			}
			continue
		}
		compact := strings.ReplaceAll(candidate, " ", "_")
		spaced := strings.ReplaceAll(candidate, "_", " ")
		if strings.Contains(lower, compact) || strings.Contains(lower, spaced) {
			if !strings.Contains(lower, pinned) && !strings.Contains(lower, pinnedCompact) {
				return true
			}
		}
	}
	return false
}

func defaultReason(assessment map[string]any, causeLabel string) string {
	ndvi := stringify(assessment["ndvi"])
	moisture := stringify(assessment["moisture"])
	if ndvi != "" && moisture != "" {
		return fmt.Sprintf("NDVI is %s and moisture index is %s, which supports %s.", ndvi, moisture, causeLabel)
	}
	if causeLabel == "" {
		return "The stored assessment numbers support the pinned diagnosis."
	}
	return fmt.Sprintf("The stored assessment numbers support %s.", causeLabel)
}

func defaultEvidence(assessment map[string]any) []string {
	out := make([]string, 0, 2)
	if ndvi := stringify(assessment["ndvi"]); ndvi != "" {
		out = append(out, fmt.Sprintf("NDVI is %s.", ndvi))
	}
	if moisture := stringify(assessment["moisture"]); moisture != "" {
		out = append(out, fmt.Sprintf("Moisture index is %s.", moisture))
	}
	return out
}

func truncateRunes(text string, max int) string {
	text = strings.TrimSpace(text)
	if max <= 0 || text == "" {
		return text
	}
	runes := []rune(text)
	if len(runes) <= max {
		return text
	}
	cut := max
	for cut > 0 && unicode.IsSpace(runes[cut-1]) {
		cut--
	}
	return strings.TrimSpace(string(runes[:cut])) + "…"
}

func firstAction(actions any) string {
	switch v := actions.(type) {
	case []any:
		if len(v) == 0 {
			return ""
		}
		if s, ok := v[0].(string); ok {
			return strings.TrimSpace(s)
		}
	case []string:
		if len(v) == 0 {
			return ""
		}
		return strings.TrimSpace(v[0])
	case json.RawMessage:
		var list []string
		if json.Unmarshal(v, &list) == nil && len(list) > 0 {
			return strings.TrimSpace(list[0])
		}
	}
	return ""
}

func causeKey(value any) string {
	switch v := value.(type) {
	case string:
		return strings.TrimSpace(v)
	case *string:
		if v == nil {
			return ""
		}
		return strings.TrimSpace(*v)
	default:
		return strings.Trim(strings.TrimSpace(stringify(value)), "\"")
	}
}

func isoTime(value *time.Time) any {
	if value == nil {
		return nil
	}
	return value.UTC().Format("2006-01-02T15:04:05Z07:00")
}

func isoDate(value *time.Time) any {
	if value == nil {
		return nil
	}
	return value.UTC().Format("2006-01-02")
}
