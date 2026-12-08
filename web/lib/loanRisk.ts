import type { LoanOffer, ParcelLoanRisk } from "@/lib/types";
import { sanitizeText, sanitizeTextSoft } from "@/lib/sanitizeText";

function asFiniteNumber(value: unknown): number | null {
  if (typeof value === "number" && Number.isFinite(value)) return value;
  if (typeof value === "string" && value.trim()) {
    const parsed = Number(value);
    return Number.isFinite(parsed) ? parsed : null;
  }
  return null;
}

function asInt(value: unknown): number | null {
  const number = asFiniteNumber(value);
  return number == null ? null : Math.round(number);
}

export function parseParcelLoanRisk(raw: Record<string, unknown> | null | undefined): ParcelLoanRisk | null {
  if (!raw || typeof raw !== "object") return null;
  const riskLabel = sanitizeText(String(raw.risk_label ?? ""), 32) || null;
  return {
    risk_label: riskLabel,
    risk_score: asFiniteNumber(raw.risk_score),
    seasons_total: asInt(raw.seasons_total),
    seasons_stressed: asInt(raw.seasons_stressed),
    stress_streak: asInt(raw.stress_streak),
    ndvi_trend: sanitizeText(String(raw.ndvi_trend ?? ""), 32) || null,
    risk_rule: sanitizeText(String(raw.risk_rule ?? ""), 240) || null,
  };
}

export function parseLoanOffer(raw: Record<string, unknown> | null | undefined): LoanOffer | null {
  if (!raw || typeof raw !== "object") return null;
  const without = (raw.without_interest as Record<string, unknown> | undefined) || undefined;
  const withInt = (raw.with_interest as Record<string, unknown> | undefined) || undefined;
  return {
    available: Boolean(raw.available),
    currency: sanitizeText(String(raw.currency ?? "USD"), 8) || "USD",
    area_ha: asFiniteNumber(raw.area_ha),
    usd_per_ha: asFiniteNumber(raw.usd_per_ha),
    annual_interest_rate: asFiniteNumber(raw.annual_interest_rate),
    recommended_principal_usd: asFiniteNumber(raw.recommended_principal_usd),
    season_input_need_usd: asFiniteNumber(raw.season_input_need_usd),
    recovery_seasons: asInt(raw.recovery_seasons),
    risk_capacity: asFiniteNumber(raw.risk_capacity),
    summary: raw.summary == null ? undefined : sanitizeTextSoft(String(raw.summary), 500),
    reason: raw.reason == null ? undefined : sanitizeTextSoft(String(raw.reason), 400),
    without_interest: without
      ? {
          total_repay_usd: asFiniteNumber(without.total_repay_usd),
          per_season_usd: asFiniteNumber(without.per_season_usd),
          recovery_seasons: asInt(without.recovery_seasons),
        }
      : undefined,
    with_interest: withInt
      ? {
          total_repay_usd: asFiniteNumber(withInt.total_repay_usd),
          interest_usd: asFiniteNumber(withInt.interest_usd),
          per_season_usd: asFiniteNumber(withInt.per_season_usd),
          recovery_seasons: asInt(withInt.recovery_seasons),
        }
      : undefined,
  };
}

export function riskTone(label: string | null | undefined): "low" | "medium" | "high" | "muted" {
  const value = (label || "").toLowerCase();
  if (value === "low") return "low";
  if (value === "medium") return "medium";
  if (value === "high") return "high";
  return "muted";
}

export function formatRiskScore(score: number | null | undefined): string {
  if (score == null || !Number.isFinite(score)) return "–";
  if (score >= 0 && score <= 1) return `${Math.round(score * 100)}%`;
  return score.toFixed(2);
}

export function formatUsd(amount: number | null | undefined): string {
  if (amount == null || !Number.isFinite(amount)) return "–";
  return `$${Math.round(amount).toLocaleString("en-US")}`;
}
