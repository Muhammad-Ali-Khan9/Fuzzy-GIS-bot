package service

import (
	"strings"
	"testing"

	"agri-api/config"
)

func TestComputeLoanOfferMedium(t *testing.T) {
	cfg := config.Settings{
		LoanUSDPerHa:           650,
		LoanAnnualInterest:     0.12,
		LoanSeasonYearFraction: 0.5,
	}
	offer := computeLoanOffer(2.0, map[string]any{"risk_label": "medium"}, cfg)
	if available, _ := offer["available"].(bool); !available {
		t.Fatalf("expected available offer: %#v", offer)
	}
	principal, _ := offer["recommended_principal_usd"].(float64)
	// 2 ha * 650 * 0.55 = 715
	if principal != 715 {
		t.Fatalf("principal=%v", principal)
	}
	with, ok := offer["with_interest"].(map[string]any)
	if !ok {
		t.Fatal("missing with_interest")
	}
	total, _ := with["total_repay_usd"].(float64)
	// 715 * (1 + 0.12 * 1.0) = 715 * 1.12 = 800.8 → rounds interest then sum
	if total < 800 || total > 801 {
		t.Fatalf("with interest total=%v", total)
	}
	summary := stringify(offer["summary"])
	if summary == "" || !strings.Contains(summary, "I would only lend about") {
		t.Fatalf("expected simple summary, got %q", summary)
	}
}

func TestPreferGroundedLoanReplyKeepsHumanLLM(t *testing.T) {
	offer := computeLoanOffer(2.0, map[string]any{"risk_label": "medium"}, config.Settings{
		LoanUSDPerHa:           650,
		LoanAnnualInterest:     0.12,
		LoanSeasonYearFraction: 0.5,
	})
	llm := "I'd stay cautious here and only advance about $715. Two seasons feels right for repayment."
	got, keep := preferGroundedLoanReply(llm, offer, true)
	if !keep || !strings.Contains(got, "715") {
		t.Fatalf("keep=%v got=%q", keep, got)
	}
}

func TestComputeLoanOfferInsufficient(t *testing.T) {
	offer := computeLoanOffer(1.5, map[string]any{"risk_label": "insufficient"}, config.Settings{
		LoanUSDPerHa: 650,
	})
	if available, _ := offer["available"].(bool); available {
		t.Fatalf("expected unavailable: %#v", offer)
	}
}
