package service

import (
	"fmt"
	"math"
	"strings"

	"agri-api/config"
)

// computeLoanOffer sizes a research working-capital loan from parcel area and land-history risk.
// Amounts are deterministic so the LLM may only narrate them, never invent dollars.
func computeLoanOffer(areaHa float64, loanRisk map[string]any, cfg config.Settings) map[string]any {
	label := strings.ToLower(strings.TrimSpace(cleanToken(loanRisk["risk_label"])))
	usdPerHa := cfg.LoanUSDPerHa
	if usdPerHa <= 0 {
		usdPerHa = 650
	}
	annualRate := cfg.LoanAnnualInterest
	if annualRate < 0 {
		annualRate = 0.12
	}
	seasonFrac := cfg.LoanSeasonYearFraction
	if seasonFrac <= 0 || seasonFrac > 1 {
		seasonFrac = 0.5
	}

	out := map[string]any{
		"currency":             "USD",
		"available":            false,
		"area_ha":              roundMoney(areaHa, 4),
		"usd_per_ha":           roundMoney(usdPerHa, 2),
		"annual_interest_rate": annualRate,
		"season_year_fraction": seasonFrac,
		"assumptions":          "Research sizing: working capital ≈ area_ha × USD/ha, then risk-capped so repayment fits a short recovery window. Not a bank credit decision.",
	}
	if areaHa <= 0 || label == "" || label == "insufficient" {
		out["reason"] = "We still need the field size and a risk score from past seasons before we can name a loan amount."
		return out
	}

	capacity, seasons, ok := riskLoanCapacity(label)
	if !ok {
		out["reason"] = "Unrecognized risk label."
		return out
	}

	seasonNeed := areaHa * usdPerHa
	principal := math.Round(seasonNeed * capacity)
	if principal < 1 {
		principal = 1
	}
	years := float64(seasons) * seasonFrac
	interest := math.Round(principal * annualRate * years)
	withTotal := principal + interest
	withoutPer := math.Round(principal / float64(seasons))
	withPer := math.Round(withTotal / float64(seasons))

	out["available"] = true
	out["risk_label"] = label
	out["risk_capacity"] = capacity
	out["recovery_seasons"] = seasons
	out["season_input_need_usd"] = math.Round(seasonNeed)
	out["recommended_principal_usd"] = principal
	out["minimum_safe_loan_usd"] = principal
	out["without_interest"] = map[string]any{
		"total_repay_usd":  principal,
		"per_season_usd":   withoutPer,
		"recovery_seasons": seasons,
	}
	out["with_interest"] = map[string]any{
		"total_repay_usd":  withTotal,
		"interest_usd":     interest,
		"per_season_usd":   withPer,
		"recovery_seasons": seasons,
		"simple_interest":  true,
	}
	out["summary"] = humanLoanOfferReply(out)
	return out
}

func riskLoanCapacity(label string) (capacity float64, seasons int, ok bool) {
	switch label {
	case "low":
		return 0.90, 1, true
	case "medium":
		return 0.55, 2, true
	case "high":
		return 0.30, 3, true
	default:
		return 0, 0, false
	}
}

func roundMoney(value float64, places int) float64 {
	if places < 0 {
		places = 0
	}
	scale := math.Pow(10, float64(places))
	return math.Round(value*scale) / scale
}

func formatLoanOfferReply(offer map[string]any) string {
	return humanLoanOfferReply(offer)
}

func humanLoanOfferReply(offer map[string]any) string {
	if offer == nil {
		return ""
	}
	if available, _ := offer["available"].(bool); !available {
		if reason := strings.TrimSpace(stringify(offer["reason"])); reason != "" {
			return reason
		}
		return "I can't name a loan amount yet. We still need the field size and a risk score from past seasons."
	}
	principal, _ := asFloat(offer["recommended_principal_usd"])
	seasons := asInt(offer["recovery_seasons"])
	if seasons < 1 {
		seasons = 1
	}
	label := strings.TrimSpace(stringify(offer["risk_label"]))
	rate, _ := asFloat(offer["annual_interest_rate"])
	without, _ := offer["without_interest"].(map[string]any)
	withInt, _ := offer["with_interest"].(map[string]any)
	withoutPer, _ := asFloat(without["per_season_usd"])
	withTotal, _ := asFloat(withInt["total_repay_usd"])
	withPer, _ := asFloat(withInt["per_season_usd"])
	interest, _ := asFloat(withInt["interest_usd"])

	seasonWord := "season"
	if seasons != 1 {
		seasonWord = "seasons"
	}
	riskBit := "based on past seasons"
	switch label {
	case "low":
		riskBit = "because past seasons look fairly steady"
	case "medium":
		riskBit = "because past seasons show medium risk"
	case "high":
		riskBit = "because past seasons show high risk"
	}

	return fmt.Sprintf(
		"I would only lend about $%.0f %s. With no interest, pay back $%.0f over %d %s (about $%.0f each season). With %.0f%% interest, pay back about $%.0f in total (about $%.0f each season, including about $%.0f interest). That amount should be safer to pay back.",
		principal, riskBit, principal, seasons, seasonWord, withoutPer, rate*100, withTotal, withPer, interest,
	)
}

func preferGroundedLoanReply(reply string, offer map[string]any, hadLLM bool) (string, bool) {
	human := humanLoanOfferReply(offer)
	if offer == nil {
		if reply != "" {
			return reply, hadLLM
		}
		return human, false
	}
	if available, _ := offer["available"].(bool); !available {
		if reply != "" {
			return reply, hadLLM
		}
		return human, false
	}
	principal, ok := asFloat(offer["recommended_principal_usd"])
	if !ok {
		if reply != "" {
			return reply, hadLLM
		}
		return human, false
	}
	compact := strings.ReplaceAll(reply, ",", "")
	needle := fmt.Sprintf("%.0f", principal)
	if hadLLM && reply != "" && strings.Contains(compact, needle) && !looksLikeLoanSpreadsheet(reply) {
		return reply, true
	}
	if hadLLM && reply != "" && !looksLikeLoanSpreadsheet(reply) && !strings.Contains(compact, needle) {
		// Keep the model's voice; tack on the locked amounts once.
		return strings.TrimSpace(reply) + " " + shortLoanAmounts(offer), true
	}
	return human, false
}

func shortLoanAmounts(offer map[string]any) string {
	principal, _ := asFloat(offer["recommended_principal_usd"])
	seasons := asInt(offer["recovery_seasons"])
	if seasons < 1 {
		seasons = 1
	}
	without, _ := offer["without_interest"].(map[string]any)
	withInt, _ := offer["with_interest"].(map[string]any)
	withoutPer, _ := asFloat(without["per_season_usd"])
	withTotal, _ := asFloat(withInt["total_repay_usd"])
	withPer, _ := asFloat(withInt["per_season_usd"])
	rate, _ := asFloat(offer["annual_interest_rate"])
	return fmt.Sprintf(
		"Suggested loan: about $%.0f over %d season(s). No interest: about $%.0f each season. With %.0f%% interest: about $%.0f total (about $%.0f each season).",
		principal, seasons, withoutPer, rate*100, withTotal, withPer,
	)
}

func looksLikeLoanSpreadsheet(text string) bool {
	lower := strings.ToLower(text)
	markers := []string{
		"safe working-capital loan about",
		"working-capital loan about",
		"repay $", "total with", "annual simple interest",
	}
	hits := 0
	for _, marker := range markers {
		if strings.Contains(lower, marker) {
			hits++
		}
	}
	return hits >= 2 || strings.HasPrefix(lower, "safe working-capital")
}

func asksLoanSizing(question string) bool {
	q := strings.ToLower(question)
	markers := []string{
		"loan", "credit", "lend", "interest", "repay", "repayment",
		"dollar", "usd", "how much", "principal", "advance", "disburs",
		"working capital", "safe loan", "minimum loan",
	}
	for _, marker := range markers {
		if strings.Contains(q, marker) {
			return true
		}
	}
	return false
}
