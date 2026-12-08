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

const replySystemPrompt = `## Role
You help a loan officer check one farm parcel.
Use ONLY the locked field facts JSON.

## Use these facts (do not change them)
- loan_offer dollars and recovery_seasons (copy the exact numbers)
- loan risk label and score
- history / evidence
- diagnosis, confidence, action, ndvi, moisture, matching note

## Voice — simple English only
- Short words. Short sentences. Talk like a helpful person, not a report.
- Say "crop" not "canopy". Say "past seasons" not "land history". Say "loan" not "advance" or "principal".
- Say "pay back" not "recover/repayment window". Say "weak plants" not "greenness/NDVI" unless you must use a number from the facts.
- 3 to 5 short sentences. No bullet lists.
- Answer the question directly. Say if they should lend, lend less, or wait.
- For loan size: use recommended_principal_usd, no-interest totals, and with-interest totals exactly once, in plain speech.
- If the field reading matters, say it simply (for example: "the plants may be low on nitrogen").
- When diagnosis confidence is below 0.5, say we are only about XX% sure.
- Never say: fact_card, JSON, schema, locked, pinned, working-capital, assessment, canopy, greenness is very low.
- Do not invent causes, seasons, neighbors, forecasts, risk labels, or any dollar amount not in loan_offer.

## Output
Return JSON only: {"reply":"..."}
`

const systemPrompt = `## Role and Objective
You are a field diagnostic compiler for one farm parcel.
Your job is to explain the pinned fuzzy assessment and the pinned history-based loan risk score in plain language.
You do not invent a new diagnosis, a new treatment plan, or a new risk label.
The server fills reason and history itself. You write summary, evidence, and note_alignment only.

## Context
The user JSON contains assessment, loan_risk, seasonal_history, field_history, knowledge_graph, and notes.
assessment.top_cause, assessment.cause_probability, and assessment.actions are authoritative for the current diagnosis.
loan_risk.risk_label, loan_risk.risk_score, and loan_risk.risk_rule are authoritative for multi-season loan risk.
seasonal_history lists per-season NDVI, moisture, stress, top_cause, rainfall, and temperature when stored.
field_history contains only dated stored readings. Read it from oldest to newest.
knowledge_graph.facts are plain-language graph facts; prefer them over raw triples.
notes support the matching cause; notes for other causes are contradictory background only.
Audience: a loan officer screening any farmer’s parcel; growers may read the same explanation.

## Output fields
Return ONLY this compact JSON object (no other keys):
summary: exactly 1 short sentence on whether the crop looks stressed or okay. You may name the pinned cause.
evidence: array of 2 or 3 short sentences with facts that are not just a repeat of NDVI+moisture. Prefer loan_risk, seasonal_history, knowledge_graph.facts, or a short note phrase. Do not invent forecast-stability claims.
note_alignment: exactly 1 short sentence on whether the retrieved notes support the pinned cause.
Do not output diagnosis, confidence, action, reason, or history — the server fills those.

## Tone
Use plain language, active voice, and short sentences.
Avoid slang and exclamation marks.
Keep each narrative field under three sentences.

## Guardrails
Use only facts present in assessment, loan_risk, seasonal_history, field_history, knowledge_graph.facts, and notes.
Put advice only in action.
Use only numbers and dates present in the input.
Never invent a different loan risk class than loan_risk.risk_label.
Never write relation identifiers or jargon such as EXPERIENCED_STRESS, HAS_CAUSE, HAS_RISK, HAS_NDVI_TREND, ADJACENT_TO, NEAR_STRESS, GROWS, or the phrase "experienced stress". Say "was stressed in …" or use knowledge_graph.facts wording instead.
Past irrigation, fertilizer, spraying, scouting, or inspection may be mentioned only when that exact event appears in field_history.
Other cause names may appear only as a short caution from the matching note, never as a replacement for the pinned diagnosis.

## Examples
Example A:
assessment.top_cause=water_stress, ndvi=0.28, moisture=0.31, loan_risk.risk_label=high, seasons_stressed=2
Good summary: This crop looks stressed from water stress rather than okay.
Good evidence: History-based loan risk is high after two stressed seasons. The matching note warns to irrigate before the canopy drops further.
Bad reason: Irrigate immediately and watch for root rot if the soil is too wet.
Bad history: The parcel was experienced stress during Kharif_2026.
Bad evidence: This season had 40 hourly forecast steps, indicating a stable weather pattern.

Example B:
assessment.top_cause=healthy, ndvi=0.72, moisture=0.55, loan_risk.risk_label=low
Good summary: This crop looks okay based on the current assessment.
Good evidence: History-based loan risk stays low with no recent stress streak. Retrieved notes agree the canopy looks healthy.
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
				"area_ha":             row.AreaHa,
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
	areaHa, areaErr := s.repo.ParcelAreaHa(ctx, parcelID)
	if areaErr != nil && riskErr == nil {
		riskErr = areaErr
	}
	loanOffer := computeLoanOffer(areaHa, loanRisk, s.cfg)

	// Grounded fields stay compiled; the LLM may only write a short reply over a locked fact card.
	answer := compileAnswer(assessment, actions, graph, loanRisk, seasons, passages, timeline)
	if pinnedRisk, ok := loanRisk["risk_label"].(string); ok && pinnedRisk != "" {
		answer["loan_risk_label"] = pinnedRisk
		answer["loan_risk_score"] = loanRisk["risk_score"]
	}
	answer["loan_offer"] = loanOffer

	responseModel := "compiled"
	var llmError any
	cause := causeKey(assessment["top_cause"])
	factCard := buildFactCard(assessment, answer, loanRisk, passages)
	userBlock, marshalErr := json.Marshal(map[string]any{
		"question":  question,
		"fact_card": factCard,
	})
	reply := ""
	if marshalErr != nil {
		llmError = marshalErr.Error()
	} else {
		raw, chatErr := chatReplyJSON(ctx, s.cfg, llmModel, replySystemPrompt, string(userBlock))
		if chatErr != nil {
			llmError = chatErr.Error()
		} else {
			reply = sanitizeLockedReply(stringify(raw["reply"]), cause)
			if reply != "" {
				responseModel = llmModel
			} else {
				llmError = "model reply failed safety checks; using locked fallback"
			}
		}
	}
	if reply == "" {
		reply = fallbackLockedReply(question, answer, assessment)
	}
	if asksLoanSizing(question) {
		grounded, keepLLM := preferGroundedLoanReply(reply, loanOffer, responseModel != "compiled")
		reply = grounded
		if !keepLLM {
			if available, _ := loanOffer["available"].(bool); available {
				responseModel = "compiled"
			}
		}
	}
	answer["reply"] = reply

	if searchErr != nil {
		if llmError != nil {
			llmError = fmt.Sprintf("%s; %s", llmError, searchErr.Error())
		} else {
			llmError = searchErr.Error()
		}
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
	return map[string]any{
		"parcel_id":        parcelID,
		"name":             name,
		"crop":             crop,
		"model":            responseModel,
		"assessment":       assessment,
		"loan_risk":        loanRisk,
		"loan_offer":       loanOffer,
		"seasonal_history": seasons,
		"knowledge_graph":  graph,
		"passages":         passages,
		"answer":           answer,
		"llm_error":        llmError,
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
	areaHa, areaErr := s.repo.ParcelAreaHa(ctx, parcelID)
	if areaErr != nil {
		return nil, areaErr
	}
	return map[string]any{
		"parcel_id":        parcelID,
		"area_ha":          areaHa,
		"loan_risk":        loanRisk,
		"loan_offer":       computeLoanOffer(areaHa, loanRisk, s.cfg),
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
	const maxTriples = 14
	if len(triples) > maxTriples {
		triples = prioritizeTriples(triples, maxTriples)
	}
	facts := make([]string, 0, len(triples))
	pretty := make([]map[string]any, 0, len(triples))
	seasonHint := ""
	for _, edge := range triples {
		if seasonHint == "" {
			seasonHint = seasonFromTriple(edge)
		}
		fact := humanizeTriple(edge)
		if fact == "" {
			continue
		}
		facts = append(facts, fact)
		pretty = append(pretty, map[string]any{
			"fact":  fact,
			"props": edge["props"],
		})
	}
	return map[string]any{
		"parcel_id":   parcelID,
		"node_id":     full["node_id"],
		"facts":       facts,
		"season_hint": seasonHint,
		"triples":     pretty,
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

func compileAnswer(assessment map[string]any, actions any, graph map[string]any, loanRisk map[string]any, seasons []map[string]any, passages []any, timeline map[string]any) map[string]any {
	cause := causeKey(assessment["top_cause"])
	causeLabel := strings.ReplaceAll(cause, "_", " ")
	out := map[string]any{
		"diagnosis":      assessment["top_cause"],
		"confidence":     assessment["cause_probability"],
		"summary":        defaultSummary(cause, causeLabel),
		"reason":         compileReason(assessment, cause, causeLabel),
		"history":        compileHistory(loanRisk, seasons, graph, causeLabel),
		"note_alignment": compileNoteAlignment(passages, cause, causeLabel),
		"evidence":       compileEvidence(assessment, loanRisk, seasons, graph, passages, timeline, cause),
		"action":         "",
	}
	if pinned := firstAction(actions); pinned != "" {
		out["action"] = pinned
	} else if causeLabel != "" {
		out["action"] = "Please follow the stored guidance for " + causeLabel + "."
	}
	return out
}

func buildFactCard(assessment, answer, loanRisk map[string]any, passages []any) map[string]any {
	cause := causeKey(assessment["top_cause"])
	note := ""
	for _, item := range passages {
		row, ok := item.(map[string]any)
		if !ok {
			continue
		}
		if causeKey(row["cause"]) != cause {
			continue
		}
		note = truncateRunes(strings.TrimSpace(stringify(row["text"])), 240)
		break
	}
	return map[string]any{
		"diagnosis":        assessment["top_cause"],
		"confidence":       assessment["cause_probability"],
		"action":           answer["action"],
		"ndvi":             assessment["ndvi"],
		"moisture":         assessment["moisture"],
		"stress":           assessment["stress"],
		"summary":          answer["summary"],
		"reason":           answer["reason"],
		"history":          answer["history"],
		"evidence":         answer["evidence"],
		"note_alignment":   answer["note_alignment"],
		"loan_risk_label":  loanRisk["risk_label"],
		"loan_risk_score":  loanRisk["risk_score"],
		"loan_offer":       answer["loan_offer"],
		"matching_note":    note,
	}
}

func sanitizeLockedReply(text, cause string) string {
	text = scrubSchemaJargon(strings.TrimSpace(text))
	if text == "" {
		return ""
	}
	// Soft checks only: contrast mentions of other causes are common in locked replies
	// (e.g. "nitrogen fits better than water stress") and must not wipe the answer.
	if inventedPastOp.MatchString(text) || hasRelationJargon(text) || looksLikeForecastGloss(text) {
		return ""
	}
	if isEvidenceFragment(text) || looksLikeBareLabel(text) {
		return ""
	}
	if assertsWrongCause(text, cause) {
		return ""
	}
	return truncateRunes(text, 600)
}

func scrubSchemaJargon(text string) string {
	if text == "" {
		return ""
	}
	replacements := []struct {
		pattern *regexp.Regexp
		repl    string
	}{
		{regexp.MustCompile(`(?i)\bthe\s+fact[_\s-]?card\s+recommends\b`), "I'd start by"},
		{regexp.MustCompile(`(?i)\bfact[_\s-]?card\s+recommends\b`), "I'd start by"},
		{regexp.MustCompile(`(?i)\bthe\s+action\s+says\s+to\b`), "I'd"},
		{regexp.MustCompile(`(?i)\bthe\s+action\s+says\b`), "the next step is"},
		{regexp.MustCompile(`(?i)\bfact[_\s-]?card\.action\b`), "the next step"},
		{regexp.MustCompile(`(?i)\bfrom\s+the\s+fact[_\s-]?card\b`), ""},
		{regexp.MustCompile(`(?i)\bin\s+the\s+fact[_\s-]?card\b`), ""},
		{regexp.MustCompile(`(?i)\bthe\s+fact[_\s-]?card\b`), "the field reading"},
		{regexp.MustCompile(`(?i)\bfact[_\s-]?card\b`), "field reading"},
		{regexp.MustCompile(`(?i)\blocked\s+facts?\b`), "field numbers"},
		{regexp.MustCompile(`(?i)\bpinned\s+(assessment|reading|diagnosis|cause)\b`), "current reading"},
		{regexp.MustCompile(`(?i)\b(top_cause|cause_probability|loan_risk_label|loan_risk_score|note_alignment|matching_note|ndvi_trend)\b`), ""},
		{regexp.MustCompile(`(?i)\bJSON\b`), ""},
	}
	out := text
	for _, item := range replacements {
		out = item.pattern.ReplaceAllString(out, item.repl)
	}
	out = regexp.MustCompile(`\s{2,}`).ReplaceAllString(out, " ")
	out = regexp.MustCompile(`\s+([,.!?])`).ReplaceAllString(out, "$1")
	return strings.TrimSpace(out)
}

func fallbackLockedReply(question string, answer, assessment map[string]any) string {
	q := strings.ToLower(question)
	asksLoan := strings.Contains(q, "loan") ||
		strings.Contains(q, "credit") ||
		strings.Contains(q, "lend") ||
		strings.Contains(q, "interest") ||
		strings.Contains(q, "repay") ||
		strings.Contains(q, "dollar") ||
		strings.Contains(q, "usd") ||
		strings.Contains(q, "how much") ||
		strings.Contains(q, "risk")
	if offer, ok := answer["loan_offer"].(map[string]any); ok && asksLoan {
		if text := formatLoanOfferReply(offer); text != "" {
			return text
		}
	}

	action := strings.TrimSpace(stringify(answer["action"]))
	causeLabel := strings.ReplaceAll(causeKey(assessment["top_cause"]), "_", " ")
	conf, hasConf := asFloat(assessment["cause_probability"])
	asksImprove := strings.Contains(q, "suggest") ||
		strings.Contains(q, "improv") ||
		strings.Contains(q, "better") ||
		strings.Contains(q, "what should") ||
		strings.Contains(q, "how can") ||
		strings.Contains(q, "what can") ||
		strings.Contains(q, "next step")

	parts := make([]string, 0, 3)
	if offer, ok := answer["loan_offer"].(map[string]any); ok {
		if text := formatLoanOfferReply(offer); text != "" {
			if available, _ := offer["available"].(bool); available || asksLoan {
				parts = append(parts, text)
			}
		}
	}
	if asksImprove && action != "" {
		parts = append(parts, paraphraseActionLead(action))
	} else if action != "" && len(parts) == 0 {
		parts = append(parts, paraphraseActionLead(action))
	}
	if hasConf && conf > 0 && conf < 0.5 && causeLabel != "" {
		parts = append(parts, fmt.Sprintf(
			"We're only about %.0f%% sure it's %s, so it's worth confirming in the field before you spend much.",
			conf*100, causeLabel,
		))
	} else if causeLabel != "" && asksImprove {
		parts = append(parts, fmt.Sprintf("That lines up with the current %s reading.", causeLabel))
	}
	if len(parts) == 0 {
		if summary := strings.TrimSpace(stringify(answer["summary"])); summary != "" {
			return summary
		}
		return "Here's what the land-history risk and latest field reading support."
	}
	return strings.Join(parts, " ")
}

func paraphraseActionLead(action string) string {
	action = firstSentence(action)
	if action == "" {
		return ""
	}
	trimmed := strings.TrimRight(action, ".!?")
	lower := strings.ToLower(trimmed)
	if strings.HasPrefix(lower, "confirm") || strings.HasPrefix(lower, "check") || strings.HasPrefix(lower, "look") {
		return "I'd " + lowerFirst(trimmed) + "."
	}
	if strings.HasPrefix(lower, "apply") || strings.HasPrefix(lower, "irrigate") || strings.HasPrefix(lower, "do not") || strings.HasPrefix(lower, "don't") {
		return "Next, " + lowerFirst(trimmed) + "."
	}
	return "Next step: " + ensureSentence(trimmed)
}

func firstSentence(text string) string {
	text = strings.TrimSpace(text)
	for i, r := range text {
		if r == '.' || r == '!' || r == '?' {
			return strings.TrimSpace(text[:i+1])
		}
	}
	return text
}

func ensureSentence(text string) string {
	text = strings.TrimSpace(text)
	if text == "" {
		return ""
	}
	if strings.HasSuffix(text, ".") || strings.HasSuffix(text, "!") || strings.HasSuffix(text, "?") {
		return text
	}
	return text + "."
}

func lowerFirst(text string) string {
	runes := []rune(strings.TrimSpace(text))
	if len(runes) == 0 {
		return ""
	}
	runes[0] = unicode.ToLower(runes[0])
	return string(runes)
}

func assertsWrongCause(text, cause string) bool {
	if cause == "" || text == "" {
		return false
	}
	lower := strings.ToLower(text)
	if mentionsPinnedCause(lower, cause) || hasContrastLanguage(lower) {
		return false
	}
	return driftsCause(text, cause)
}

func mentionsPinnedCause(lower, cause string) bool {
	pinned := strings.ToLower(strings.ReplaceAll(cause, "_", " "))
	pinnedCompact := strings.ToLower(cause)
	if strings.Contains(lower, pinned) || strings.Contains(lower, pinnedCompact) {
		return true
	}
	switch cause {
	case "nitrogen_deficiency":
		return strings.Contains(lower, "nitrogen") || strings.Contains(lower, "n deficiency")
	case "water_stress":
		return strings.Contains(lower, "water stress") || strings.Contains(lower, "drought") || strings.Contains(lower, "moisture stress")
	case "waterlogging":
		return strings.Contains(lower, "waterlog") || strings.Contains(lower, "water log") || strings.Contains(lower, "too wet")
	case "heat_stress":
		return strings.Contains(lower, "heat")
	case "pest_damage":
		return strings.Contains(lower, "pest") || strings.Contains(lower, "insect")
	case "healthy":
		return strings.Contains(lower, "healthy") || strings.Contains(lower, "looks fine")
	default:
		return false
	}
}

func hasContrastLanguage(lower string) bool {
	markers := []string{
		"rather than", "better than", "instead of", "not ",
		"than drought", "than water", "not drought", "not water",
		"more than drought", "more than water",
	}
	for _, marker := range markers {
		if strings.Contains(lower, marker) {
			return true
		}
	}
	return false
}

func defaultSummary(cause, causeLabel string) string {
	if cause == "healthy" {
		return "Good news — the crop looks healthy on the latest check."
	}
	if causeLabel == "" {
		return "The crop looks stressed right now, so it is worth a closer look."
	}
	switch cause {
	case "water_stress":
		return "The crop looks thirsty — this reading points more to lack of water than to a healthy stand."
	case "nitrogen_deficiency":
		return "The crop looks weak — more like low nitrogen than simple drought."
	case "waterlogging":
		return "The crop looks stressed, and the moisture pattern fits too much water better than drought."
	case "heat_stress":
		return "The crop looks heat-stressed on this reading, so midday heat is the main concern."
	case "pest_damage":
		return "The crop looks uneven in a way that can fit pest damage more than drought alone."
	default:
		return fmt.Sprintf("The crop looks stressed, and the current reading points to %s.", causeLabel)
	}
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

func looksLikeUnsafeReason(text, cause string) bool {
	lower := strings.ToLower(text)
	pinned := strings.ToLower(strings.ReplaceAll(cause, "_", " "))
	pinnedCompact := strings.ToLower(cause)
	unsafe := []string{
		"root rot", "fungus", "fungal", "chlorosis",
		"should be", "make sure", "too wet",
		"turgor", "canopy is short", "leaves lose",
	}
	for _, word := range unsafe {
		if strings.Contains(lower, word) {
			return true
		}
	}
	// Ban other-cause tokens; allow words that belong to the pinned cause.
	otherCauseTokens := []string{
		"waterlogging", "water logging", "salt stress",
		"nitrogen deficiency", "nitrogen", "heat stress", "heat",
		"pest damage", "pest", "water stress", "drought",
	}
	for _, word := range otherCauseTokens {
		if !strings.Contains(lower, word) {
			continue
		}
		if pinned != "" && (strings.Contains(pinned, word) || strings.Contains(pinnedCompact, strings.ReplaceAll(word, " ", "_")) || strings.Contains(word, pinned)) {
			continue
		}
		// Special cases: drought language is fine for water_stress; nitrogen alone is fine for nitrogen_deficiency.
		if cause == "water_stress" && (word == "drought" || word == "water stress") {
			continue
		}
		if cause == "nitrogen_deficiency" && (word == "nitrogen" || word == "nitrogen deficiency") {
			continue
		}
		if cause == "heat_stress" && (word == "heat" || word == "heat stress") {
			continue
		}
		if cause == "pest_damage" && (word == "pest" || word == "pest damage") {
			continue
		}
		if cause == "waterlogging" && (word == "waterlogging" || word == "water logging") {
			continue
		}
		return true
	}
	return false
}

func citesAssessmentNumbers(text string) bool {
	lower := strings.ToLower(text)
	return strings.Contains(lower, "ndvi") && strings.Contains(lower, "moisture")
}

func hasRelationJargon(text string) bool {
	lower := strings.ToLower(text)
	markers := []string{
		"experienced_stress", "experienced stress", "was experienced",
		"has_cause", "has_risk", "has_ndvi_trend", "near_stress",
		"adjacent_to", "knowledge_graph", "fkg_edges",
	}
	for _, marker := range markers {
		if strings.Contains(lower, marker) {
			return true
		}
	}
	upper := strings.ToUpper(text)
	for _, marker := range []string{"EXPERIENCED_STRESS", "HAS_CAUSE", "HAS_RISK", "HAS_NDVI_TREND", "NEAR_STRESS", "ADJACENT_TO"} {
		if strings.Contains(upper, marker) {
			return true
		}
	}
	return false
}

func looksLikeForecastGloss(text string) bool {
	lower := strings.ToLower(text)
	markers := []string{
		"forecast steps", "hourly forecast", "stable weather pattern",
		"rolled into calendar", "relatively stable weather",
	}
	for _, marker := range markers {
		if strings.Contains(lower, marker) {
			return true
		}
	}
	return false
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
		return "The agronomy note lines up with this assessment."
	}
	return fmt.Sprintf("The agronomy note agrees this looks like %s.", causeLabel)
}

func graphSeason(graph map[string]any) string {
	if graph == nil {
		return ""
	}
	if hint := strings.TrimSpace(stringify(graph["season_hint"])); hint != "" {
		return hint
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

func prettySeasonLabel(season string) string {
	season = strings.TrimSpace(season)
	if season == "" {
		return ""
	}
	season = strings.TrimPrefix(season, "season:")
	season = strings.ReplaceAll(season, "_", " ")
	parts := strings.Fields(season)
	if len(parts) >= 3 {
		y1, y2 := parts[len(parts)-2], parts[len(parts)-1]
		if isYearToken(y1) && isYearToken(y2) {
			name := titleWords(strings.Join(parts[:len(parts)-2], " "))
			return fmt.Sprintf("%s %s–%s", name, y1, y2)
		}
	}
	return titleWords(season)
}

func isYearToken(value string) bool {
	if len(value) != 4 {
		return false
	}
	for _, r := range value {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func titleWords(value string) string {
	parts := strings.Fields(strings.TrimSpace(value))
	for i, part := range parts {
		runes := []rune(strings.ToLower(part))
		if len(runes) == 0 {
			continue
		}
		runes[0] = unicode.ToUpper(runes[0])
		parts[i] = string(runes)
	}
	return strings.Join(parts, " ")
}

func formatRiskScoreHuman(score float64) string {
	if score >= 0 && score <= 1 {
		return fmt.Sprintf("%.0f%%", score*100)
	}
	return formatNum(roundN(score, 2))
}

func asInt(value any) int {
	switch v := value.(type) {
	case int:
		return v
	case int32:
		return int(v)
	case int64:
		return int(v)
	case float64:
		return int(v)
	case float32:
		return int(v)
	case json.Number:
		i, _ := v.Int64()
		return int(i)
	case string:
		var i int
		fmt.Sscanf(strings.TrimSpace(v), "%d", &i)
		return i
	default:
		return 0
	}
}

func ndviBand(ndvi float64) string {
	if ndvi < 0.40 {
		return "low"
	}
	if ndvi > 0.60 {
		return "high"
	}
	return "moderate"
}

func moistureBand(moisture float64) string {
	if moisture < 0.35 {
		return "dry"
	}
	if moisture > 0.75 {
		return "wet"
	}
	return "mid-range"
}

func formatNum(value any) string {
	if value == nil {
		return ""
	}
	if f, ok := asFloat(value); ok {
		return strings.TrimRight(strings.TrimRight(fmt.Sprintf("%.4f", f), "0"), ".")
	}
	text := strings.TrimSpace(stringify(value))
	if text == "" || text == "<nil>" || text == "null" {
		return ""
	}
	return text
}

func friendlyNDVIBand(band string) string {
	switch band {
	case "low":
		return "very low"
	case "high":
		return "strong"
	default:
		return "moderate"
	}
}

func friendlyMoistureBand(band string) string {
	switch band {
	case "dry":
		return "on the dry side"
	case "wet":
		return "quite wet"
	default:
		return "still okay"
	}
}

func compileReason(assessment map[string]any, cause, causeLabel string) string {
	ndvi, hasNDVI := asFloat(assessment["ndvi"])
	moisture, hasMoist := asFloat(assessment["moisture"])
	if !hasNDVI {
		ndvi, hasNDVI = asFloat(formatNum(assessment["ndvi"]))
	}
	if !hasMoist {
		moisture, hasMoist = asFloat(formatNum(assessment["moisture"]))
	}
	if !hasNDVI || !hasMoist {
		return defaultReason(assessment, causeLabel)
	}
	ndviText := formatNum(ndvi)
	moistText := formatNum(moisture)
	nBand := friendlyNDVIBand(ndviBand(ndvi))
	mBand := friendlyMoistureBand(moistureBand(moisture))
	if causeLabel == "" {
		causeLabel = "the current diagnosis"
	}
	switch cause {
	case "healthy":
		return fmt.Sprintf(
			"The crop looks %s (NDVI %s) and the soil moisture is %s (%s), so it looks healthy.",
			nBand, ndviText, mBand, moistText,
		)
	case "water_stress":
		return fmt.Sprintf(
			"The crop looks %s (NDVI %s) and moisture is %s (%s), so lack of water fits better.",
			nBand, ndviText, mBand, moistText,
		)
	case "nitrogen_deficiency":
		return fmt.Sprintf(
			"The crop looks %s (NDVI %s) while moisture is still %s (%s), so low nitrogen fits better than drought.",
			nBand, ndviText, mBand, moistText,
		)
	case "waterlogging":
		return fmt.Sprintf(
			"The crop looks %s (NDVI %s) and moisture is %s (%s), so too much water fits better.",
			nBand, ndviText, mBand, moistText,
		)
	case "heat_stress":
		return fmt.Sprintf(
			"The crop looks %s (NDVI %s) with moisture %s (%s); with heat, that fits heat stress.",
			nBand, ndviText, mBand, moistText,
		)
	case "pest_damage":
		return fmt.Sprintf(
			"The crop looks %s (NDVI %s) while moisture is %s (%s), which can fit pest damage more than drought alone.",
			nBand, ndviText, mBand, moistText,
		)
	default:
		return fmt.Sprintf(
			"The crop looks %s (NDVI %s) and moisture is %s (%s), which points to %s.",
			nBand, ndviText, mBand, moistText, causeLabel,
		)
	}
}

func cleanToken(value any) string {
	return strings.Trim(strings.TrimSpace(stringify(value)), "\"'`")
}

func compileHistory(loanRisk map[string]any, seasons []map[string]any, graph map[string]any, causeLabel string) string {
	total := asInt(loanRisk["seasons_total"])
	stressed := asInt(loanRisk["seasons_stressed"])
	streak := asInt(loanRisk["stress_streak"])
	label := cleanToken(loanRisk["risk_label"])
	trend := strings.ToLower(cleanToken(loanRisk["ndvi_trend"]))

	if total > 0 && label != "" && !strings.EqualFold(label, "insufficient") {
		var sentence string
		switch {
		case total == 1 && stressed == 1:
			sentence = fmt.Sprintf(
				"We only have one past season on file, and it looked stressed, so loan risk looks %s.",
				label,
			)
		case total == 1:
			sentence = fmt.Sprintf(
				"We only have one past season on file so far, so loan risk looks %s.",
				label,
			)
		case streak > 1:
			sentence = fmt.Sprintf(
				"%d of the last %d seasons looked stressed, including a streak of %d, so loan risk looks %s.",
				stressed, total, streak, label,
			)
		default:
			sentence = fmt.Sprintf(
				"%d of the last %d seasons looked stressed, so loan risk looks %s.",
				stressed, total, label,
			)
		}
		// "insufficient" means not enough seasons to estimate a trend — never say "NDVI is insufficient".
		switch trend {
		case "improving":
			sentence = strings.TrimSuffix(sentence, ".") + ", and the crop has been getting greener over time."
		case "declining":
			sentence = strings.TrimSuffix(sentence, ".") + ", and the crop has been getting less green over time."
		case "stable":
			sentence = strings.TrimSuffix(sentence, ".") + ", and the crop color has stayed fairly steady."
		}
		return sentence
	}

	for i := len(seasons) - 1; i >= 0; i-- {
		row := seasons[i]
		season := prettySeasonLabel(stringify(row["season_id"]))
		if season == "" {
			continue
		}
		if stressedFlag, ok := row["stressed"].(bool); ok && stressedFlag {
			if causeLabel != "" {
				return fmt.Sprintf("%s looked stressed in the records, which lines up with today’s %s reading.", season, causeLabel)
			}
			return fmt.Sprintf("%s looked stressed in the records.", season)
		}
	}

	if season := prettySeasonLabel(graphSeason(graph)); season != "" {
		return fmt.Sprintf("We have activity on file for %s, but there is not enough multi-season history yet for a solid loan-risk call.", season)
	}
	return "There is not enough multi-season history yet, so this answer sticks to the latest field reading."
}

func compileNoteAlignment(passages []any, cause, causeLabel string) string {
	if len(passages) == 0 {
		return "There is no agronomy note on file for this cause yet."
	}
	matched := false
	for _, item := range passages {
		row, ok := item.(map[string]any)
		if !ok {
			continue
		}
		if causeKey(row["cause"]) == cause {
			matched = true
			break
		}
	}
	if matched {
		return defaultNoteAlignment(causeLabel)
	}
	return "The retrieved notes do not clearly back this cause, so we are still sticking with the stored assessment action."
}

func timelineHasReadings(timeline map[string]any) bool {
	if timeline == nil {
		return false
	}
	for _, key := range []string{"ndvi", "soil", "weather", "snapshots", "uvi", "accumulated_temperature", "accumulated_precipitation"} {
		if len(tailAny(timeline[key], 1)) > 0 {
			return true
		}
	}
	return false
}

func compileEvidence(assessment, loanRisk map[string]any, seasons []map[string]any, graph map[string]any, passages []any, timeline map[string]any, cause string) []string {
	// Keep evidence additive only. History already covers N-of-M + risk label;
	// Retrieved notes already show full note text — do not repeat either here.
	_ = assessment
	_ = passages
	_ = cause
	out := make([]string, 0, 3)

	for i := len(seasons) - 1; i >= 0; i-- {
		row := seasons[i]
		season := prettySeasonLabel(stringify(row["season_id"]))
		if season == "" {
			continue
		}
		if stressedFlag, ok := row["stressed"].(bool); ok && stressedFlag {
			top := strings.ReplaceAll(cleanToken(row["top_cause"]), "_", " ")
			if top != "" {
				out = append(out, fmt.Sprintf("In %s, the main problem on file was %s.", season, top))
			} else {
				out = append(out, fmt.Sprintf("%s looked stressed in the past-season record.", season))
			}
			break
		}
	}

	if facts, ok := graph["facts"].([]string); ok {
		for _, fact := range facts {
			fact = strings.TrimSpace(fact)
			if fact == "" || hasRelationJargon(fact) {
				continue
			}
			lower := strings.ToLower(fact)
			// Skip crop filler and anything that restates loan-risk / season stress.
			if strings.Contains(lower, "grows ") ||
				strings.Contains(lower, "loan risk") ||
				strings.Contains(lower, "was stressed in") ||
				strings.Contains(lower, "diagnosis link") {
				continue
			}
			if strings.Contains(lower, "nearby") ||
				strings.Contains(lower, "adjacent") ||
				strings.Contains(lower, "ndvi trend") {
				out = append(out, fact)
				break
			}
		}
	}

	label := cleanToken(loanRisk["risk_label"])
	if score, ok := asFloat(loanRisk["risk_score"]); ok && label != "" && !strings.EqualFold(label, "insufficient") {
		// Score is the only risk detail history does not include.
		out = append(out, fmt.Sprintf("That %s risk score is about %s.", label, formatRiskScoreHuman(score)))
	}

	if len(out) == 0 && !timelineHasReadings(timeline) {
		out = append(out, "We do not have dated field-history readings for this parcel yet.")
	}
	if len(out) > 2 {
		out = out[:2]
	}
	return out
}

func humanizeTriple(edge map[string]any) string {
	rel := strings.ToUpper(strings.TrimSpace(stringify(edge["rel"])))
	props, _ := edge["props"].(map[string]any)
	if props == nil {
		props = map[string]any{}
	}
	switch rel {
	case "EXPERIENCED_STRESS":
		season := prettySeasonLabel(stringify(props["season"]))
		if season == "" {
			season = prettySeasonLabel(stringify(edge["dst"]))
		}
		cause := strings.ReplaceAll(strings.TrimSpace(stringify(props["cause"])), "_", " ")
		stressed := false
		switch v := props["stressed"].(type) {
		case bool:
			stressed = v
		case string:
			stressed = strings.EqualFold(v, "true")
		}
		if season == "" {
			return ""
		}
		if stressed {
			if cause != "" {
				return fmt.Sprintf("The parcel was stressed in %s (cause: %s).", season, cause)
			}
			return fmt.Sprintf("The parcel was stressed in %s.", season)
		}
		if cause != "" {
			return fmt.Sprintf("Season %s is on record with cause %s.", season, cause)
		}
		return fmt.Sprintf("Season %s is on record in the knowledge graph.", season)
	case "HAS_CAUSE":
		cause := strings.ReplaceAll(strings.TrimSpace(stringify(props["cause"])), "_", " ")
		if cause == "" {
			cause = strings.ReplaceAll(strings.TrimPrefix(stringify(edge["dst"]), "cause:"), "_", " ")
		}
		if cause == "" {
			return ""
		}
		return fmt.Sprintf("Current diagnosis link: %s.", cause)
	case "HAS_RISK":
		label := strings.TrimSpace(stringify(props["risk_label"]))
		if label == "" {
			label = strings.TrimPrefix(stringify(edge["dst"]), "risk:")
		}
		if label == "" {
			return ""
		}
		if score, ok := asFloat(props["risk_score"]); ok {
			return fmt.Sprintf("Loan risk from history looks %s (around %s).", label, formatRiskScoreHuman(score))
		}
		return fmt.Sprintf("Loan risk from history looks %s.", label)
	case "HAS_NDVI_TREND":
		trend := strings.ToLower(cleanToken(props["ndvi_trend"]))
		if trend == "" {
			trend = strings.ToLower(cleanToken(strings.TrimPrefix(stringify(edge["dst"]), "trend:")))
		}
		if trend != "improving" && trend != "declining" && trend != "stable" {
			return ""
		}
		switch trend {
		case "improving":
			return "Over several seasons, the crop has been getting greener."
		case "declining":
			return "Over several seasons, the crop has been getting less green."
		default:
			return "Over several seasons, the crop color has stayed fairly steady."
		}
	case "GROWS":
		crop := strings.TrimSpace(stringify(props["crop"]))
		if crop == "" {
			crop = strings.TrimPrefix(stringify(edge["dst"]), "crop:")
		}
		if crop == "" {
			return ""
		}
		return fmt.Sprintf("This parcel grows %s.", crop)
	case "NEAR_STRESS":
		season := prettySeasonLabel(stringify(props["season"]))
		neighbor := strings.TrimSpace(stringify(props["neighbor_id"]))
		cause := strings.ReplaceAll(strings.TrimSpace(stringify(props["neighbor_cause"])), "_", " ")
		if season == "" {
			return ""
		}
		if neighbor != "" && cause != "" {
			return fmt.Sprintf("A nearby parcel (%s) was stressed in %s with %s.", neighbor, season, cause)
		}
		if neighbor != "" {
			return fmt.Sprintf("A nearby parcel (%s) was stressed in %s.", neighbor, season)
		}
		return fmt.Sprintf("A nearby parcel was stressed in %s.", season)
	case "ADJACENT_TO":
		dst := strings.TrimPrefix(strings.TrimSpace(stringify(edge["dst"])), "parcel:")
		if dst == "" {
			return ""
		}
		if dist, ok := asFloat(props["distance_m"]); ok {
			return fmt.Sprintf("Adjacent to parcel %s about %s m away.", dst, formatNum(dist))
		}
		return fmt.Sprintf("Adjacent to parcel %s.", dst)
	default:
		return ""
	}
}

func prioritizeTriples(triples []map[string]any, limit int) []map[string]any {
	if len(triples) <= limit {
		return triples
	}
	priority := map[string]int{
		"EXPERIENCED_STRESS": 0,
		"HAS_CAUSE":         1,
		"HAS_RISK":          2,
		"HAS_NDVI_TREND":    3,
		"GROWS":             4,
		"NEAR_STRESS":       5,
		"ADJACENT_TO":       6,
		"MANAGED_BY":        7,
	}
	indexed := make([]struct {
		edge map[string]any
		idx  int
	}, len(triples))
	for i, edge := range triples {
		indexed[i].edge = edge
		indexed[i].idx = i
	}
	sort.SliceStable(indexed, func(i, j int) bool {
		ri := strings.ToUpper(strings.TrimSpace(stringify(indexed[i].edge["rel"])))
		rj := strings.ToUpper(strings.TrimSpace(stringify(indexed[j].edge["rel"])))
		pi, okI := priority[ri]
		if !okI {
			pi = 50
		}
		pj, okJ := priority[rj]
		if !okJ {
			pj = 50
		}
		if pi != pj {
			return pi < pj
		}
		return indexed[i].idx < indexed[j].idx
	})
	out := make([]map[string]any, 0, limit)
	for _, item := range indexed[:limit] {
		out = append(out, item.edge)
	}
	return out
}

func seasonFromTriple(edge map[string]any) string {
	rel := strings.TrimSpace(stringify(edge["rel"]))
	if !strings.EqualFold(rel, "EXPERIENCED_STRESS") && !strings.EqualFold(rel, "NEAR_STRESS") {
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
	if inventedPastOp.MatchString(text) || hasRelationJargon(text) || looksLikeForecastGloss(text) {
		return ""
	}
	if driftsCause(text, cause) {
		return ""
	}
	return text
}

func cleanEvidence(value any, cause, reason, history string) []string {
	items := stringList(value)
	out := make([]string, 0, len(items))
	seen := map[string]bool{}
	for _, item := range items {
		line := strings.TrimSpace(item)
		if line == "" || seen[strings.ToLower(line)] {
			continue
		}
		if inventedPastOp.MatchString(line) ||
			hasRelationJargon(line) ||
			looksLikeForecastGloss(line) ||
			driftsCause(line, cause) ||
			isEvidenceFragment(line) ||
			looksLikeBareLabel(line) ||
			looksLikeClarifyingQuestion(line) ||
			overlapsNarrative(line, reason, history) ||
			!isGroundedEvidence(line) {
			continue
		}
		seen[strings.ToLower(line)] = true
		out = append(out, line)
	}
	return out
}

func overlapsNarrative(line, reason, history string) bool {
	norm := func(s string) string {
		s = strings.ToLower(strings.TrimSpace(s))
		s = strings.TrimRight(s, ".!?")
		return strings.Join(strings.Fields(s), " ")
	}
	lineN := norm(line)
	if lineN == "" {
		return true
	}
	reasonN := norm(reason)
	historyN := norm(history)
	if reasonN != "" && (lineN == reasonN || strings.Contains(reasonN, lineN) || strings.Contains(lineN, reasonN)) {
		return true
	}
	if historyN != "" && (lineN == historyN || strings.Contains(historyN, lineN) || strings.Contains(lineN, historyN)) {
		return true
	}
	// Drop evidence that only restates NDVI+moisture when reason already did.
	if reasonN != "" && strings.Contains(lineN, "ndvi") && strings.Contains(lineN, "moisture") {
		return true
	}
	return false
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
		"stress", "canopy", "reading", "stored", "note", "loan risk",
		"risk", "trend", "yellow", "irrigation", "assess", "adjacent",
		"nearby", "parcel", "history",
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
	if mentionsPinnedCause(lower, cause) || hasContrastLanguage(lower) {
		return false
	}
	pinned := strings.ToLower(strings.ReplaceAll(cause, "_", " "))
	pinnedCompact := strings.ToLower(cause)
	for _, name := range knownCauses {
		candidate := strings.ToLower(name)
		if candidate == pinned || candidate == pinnedCompact {
			continue
		}
		if candidate == "salt stress" || candidate == "salt_stress" {
			// salt stress is only a caution phrase in water_stress notes; treat as drift when used as the main claim
			if strings.Contains(lower, "salt stress") && !mentionsPinnedCause(lower, cause) {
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
	ndvi := formatNum(assessment["ndvi"])
	moisture := formatNum(assessment["moisture"])
	if ndvi != "" && moisture != "" && ndvi != "<nil>" && moisture != "<nil>" {
		if causeLabel == "" {
			return fmt.Sprintf("NDVI is %s and moisture is %s on the latest reading.", ndvi, moisture)
		}
		return fmt.Sprintf("NDVI is %s and moisture is %s on the latest reading, which points to %s.", ndvi, moisture, causeLabel)
	}
	if causeLabel == "" {
		return "The latest stored reading supports the current assessment."
	}
	return fmt.Sprintf("The latest stored reading supports %s.", causeLabel)
}

func defaultEvidence(assessment, loanRisk map[string]any, seasons []map[string]any, graph map[string]any) []string {
	out := make([]string, 0, 3)
	label := strings.TrimSpace(stringify(loanRisk["risk_label"]))
	if label != "" && label != "insufficient" {
		if score, ok := asFloat(loanRisk["risk_score"]); ok {
			out = append(out, fmt.Sprintf("Loan risk from history looks %s (around %s).", label, formatRiskScoreHuman(score)))
		} else {
			out = append(out, fmt.Sprintf("Loan risk from history looks %s.", label))
		}
	}
	if facts, ok := graph["facts"].([]string); ok {
		for _, fact := range facts {
			fact = strings.TrimSpace(fact)
			if fact == "" || hasRelationJargon(fact) {
				continue
			}
			// Prefer neighbor / crop / trend facts over repeating season stress already in history.
			lower := strings.ToLower(fact)
			if strings.Contains(lower, "nearby") || strings.Contains(lower, "grows") || strings.Contains(lower, "trend") || strings.Contains(lower, "loan risk") {
				out = append(out, fact)
				break
			}
		}
	}
	for i := len(seasons) - 1; i >= 0; i-- {
		row := seasons[i]
		season := prettySeasonLabel(stringify(row["season_id"]))
		if season == "" {
			continue
		}
		if stressedFlag, ok := row["stressed"].(bool); ok && stressedFlag {
			cause := strings.ReplaceAll(strings.TrimSpace(stringify(row["top_cause"])), "_", " ")
			if cause != "" {
				out = append(out, fmt.Sprintf("%s was stressed with top cause %s.", season, cause))
			} else {
				out = append(out, fmt.Sprintf("%s was stressed in seasonal history.", season))
			}
			break
		}
	}
	if len(out) == 0 {
		if ndvi := formatNum(assessment["ndvi"]); ndvi != "" && ndvi != "<nil>" {
			out = append(out, fmt.Sprintf("Latest NDVI reading is %s.", ndvi))
		}
		if moisture := formatNum(assessment["moisture"]); moisture != "" && moisture != "<nil>" {
			out = append(out, fmt.Sprintf("Latest moisture index is %s.", moisture))
		}
	}
	if len(out) > 3 {
		out = out[:3]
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
