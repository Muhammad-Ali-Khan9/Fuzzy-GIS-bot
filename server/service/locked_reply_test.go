package service

import (
	"strings"
	"testing"
)

func TestSanitizeLockedReplyAllowsContrast(t *testing.T) {
	text := "Lead with a nitrogen top-dress. Confidence is only moderate, so confirm before treating for water stress."
	got := sanitizeLockedReply(text, "nitrogen_deficiency")
	if got == "" {
		t.Fatalf("expected contrast reply to pass, got empty")
	}
}

func TestSanitizeLockedReplyScrubsFactCard(t *testing.T) {
	text := "The fact_card recommends confirming with a leaf check before applying nitrogen."
	got := sanitizeLockedReply(text, "nitrogen_deficiency")
	if got == "" {
		t.Fatal("expected scrubbed reply to survive")
	}
	if strings.Contains(strings.ToLower(got), "fact_card") || strings.Contains(strings.ToLower(got), "fact card") {
		t.Fatalf("fact_card still present: %q", got)
	}
}

func TestSanitizeLockedReplyRejectsInventedPast(t *testing.T) {
	text := "You already fertilized yesterday, so just wait."
	got := sanitizeLockedReply(text, "nitrogen_deficiency")
	if got != "" {
		t.Fatalf("expected invented past to fail, got %q", got)
	}
}

func TestPrettySeasonLabelYearRange(t *testing.T) {
	got := prettySeasonLabel("season:rabi_2026_2027")
	if got != "Rabi 2026–2027" {
		t.Fatalf("got %q", got)
	}
}

func TestFormatRiskScoreHuman(t *testing.T) {
	if got := formatRiskScoreHuman(0.5333); got != "53%" {
		t.Fatalf("got %q", got)
	}
}

func TestFallbackLockedReplySuggestions(t *testing.T) {
	answer := map[string]any{"action": "Apply a light nitrogen top-dress and recheck NDVI."}
	assessment := map[string]any{
		"top_cause":         "nitrogen_deficiency",
		"cause_probability": 0.42,
	}
	got := fallbackLockedReply("any suggestions to make it better?", answer, assessment)
	if got == "" {
		t.Fatal("expected fallback reply")
	}
	if !strings.Contains(got, "42%") || strings.Contains(strings.ToLower(got), "assessment") {
		t.Fatalf("unexpected fallback: %q", got)
	}
}
