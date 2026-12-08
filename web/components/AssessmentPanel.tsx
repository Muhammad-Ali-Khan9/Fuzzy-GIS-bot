"use client";

import { useState } from "react";
import type { LoanOffer, ParcelLoanRisk, ParcelProps } from "@/lib/types";
import { label, num } from "@/lib/format";
import { formatRiskScore, formatUsd, riskTone } from "@/lib/loanRisk";
import AgroDetails from "@/components/AgroDetails";
import { sanitizeText, sanitizeTextSoft } from "@/lib/sanitizeText";

export default function AssessmentPanel({
  props,
  loanRisk,
  loanOffer,
  riskError,
  riskLoading,
  loadError,
}: {
  props?: ParcelProps;
  loanRisk: ParcelLoanRisk | null;
  loanOffer: LoanOffer | null;
  riskError: string | null;
  riskLoading: boolean;
  loadError: string | null;
}) {
  const [loanOpen, setLoanOpen] = useState(false);
  const [fieldOpen, setFieldOpen] = useState(false);
  const errorText = loadError ? sanitizeText(loadError, 500) : null;
  const riskErr = riskError ? sanitizeText(riskError, 500) : null;
  const weather = props?.weather_description
    ? sanitizeText(props.weather_description, 200)
    : "";
  const action = props?.actions?.[0] ? sanitizeTextSoft(props.actions[0], 500) : "";
  const tone = riskTone(loanRisk?.risk_label);
  const riskLabel = loanRisk?.risk_label ? label(loanRisk.risk_label) : null;
  const ratePct =
    loanOffer?.annual_interest_rate != null
      ? `${Math.round(loanOffer.annual_interest_rate * 1000) / 10}%`
      : null;

  const loanSummary =
    riskLoading && !loanRisk
      ? "Loading…"
      : riskLabel && riskLabel.toLowerCase() !== "insufficient"
        ? [
            riskLabel,
            loanOffer?.available ? formatUsd(loanOffer.recommended_principal_usd) : null,
          ]
            .filter(Boolean)
            .join(" · ")
        : "Unavailable";

  const fieldSummary = props?.top_cause ? label(props.top_cause) : "No reading";

  return (
    <div className="assessment-panel">
      {errorText ? <p className="error">{errorText}</p> : null}

      <div className="loan-risk-card" data-tone={tone}>
        <button
          type="button"
          className="loan-toggle"
          aria-expanded={loanOpen}
          onClick={() => setLoanOpen((value) => !value)}
        >
          <span className="loan-toggle-title">
            Risk from past seasons
            {!loanOpen ? <em>{loanSummary}</em> : null}
          </span>
          <span>{loanOpen ? "Hide" : "Show"}</span>
        </button>
        {loanOpen ? (
          <div className="loan-risk-body">
            {riskLoading && !loanRisk ? (
              <p className="muted">Loading seasonal risk…</p>
            ) : riskLabel && riskLabel.toLowerCase() !== "insufficient" ? (
              <>
                <h2 className="loan-risk-label">{riskLabel}</h2>
                <p className="loan-risk-meta">
                  Score {formatRiskScore(loanRisk?.risk_score)}
                  {loanRisk?.seasons_total != null
                    ? ` · ${loanRisk.seasons_stressed ?? 0}/${loanRisk.seasons_total} seasons stressed`
                    : null}
                  {loanRisk?.ndvi_trend && loanRisk.ndvi_trend !== "insufficient"
                    ? ` · crop looks ${label(loanRisk.ndvi_trend)}`
                    : null}
                  {props?.area_ha != null ? ` · ${num(props.area_ha)} ha` : null}
                </p>
                {loanOffer?.available ? (
                  <div className="loan-offer-block">
                    <p className="loan-offer-principal">
                      Suggested loan {formatUsd(loanOffer.recommended_principal_usd)} USD
                    </p>
                    <p className="muted">
                      No interest: pay back {formatUsd(loanOffer.without_interest?.total_repay_usd)} over{" "}
                      {loanOffer.recovery_seasons ?? "–"} season
                      {(loanOffer.recovery_seasons ?? 0) === 1 ? "" : "s"} (
                      {formatUsd(loanOffer.without_interest?.per_season_usd)}/season)
                    </p>
                    <p className="muted">
                      With interest{ratePct ? ` (${ratePct}/yr)` : ""}: pay back{" "}
                      {formatUsd(loanOffer.with_interest?.total_repay_usd)} including{" "}
                      {formatUsd(loanOffer.with_interest?.interest_usd)} interest (
                      {formatUsd(loanOffer.with_interest?.per_season_usd)}/season)
                    </p>
                  </div>
                ) : loanOffer?.reason ? (
                  <p className="muted">{sanitizeTextSoft(loanOffer.reason, 280)}</p>
                ) : null}
                {loanRisk?.risk_rule ? (
                  <p className="muted loan-risk-rule">{sanitizeTextSoft(loanRisk.risk_rule, 280)}</p>
                ) : null}
              </>
            ) : (
              <p className="muted">
                {riskErr
                  ? riskErr
                  : "Not enough past seasons yet to set a loan risk. Run the risk job after assessments exist."}
              </p>
            )}
          </div>
        ) : null}
      </div>

      <div className="field-reading-card">
        <button
          type="button"
          className="loan-toggle"
          aria-expanded={fieldOpen}
          onClick={() => setFieldOpen((value) => !value)}
        >
          <span className="loan-toggle-title">
            How the crop looks now
            {!fieldOpen ? <em>{fieldSummary}</em> : null}
          </span>
          <span>{fieldOpen ? "Hide" : "Show"}</span>
        </button>
        {fieldOpen ? (
          <div className="loan-risk-body">
            {!props?.top_cause ? (
              <p className="muted">
                {props
                  ? "No latest field check yet. Run the pipeline so NDVI and the fuzzy score are saved."
                  : "Select a parcel to see loan risk and the latest field check."}
              </p>
            ) : (
              <>
                <p className="field-reading-cause">{label(props.top_cause)}</p>
                {weather ? (
                  <p className="muted">
                    {weather}, {props.temp_c ?? "?"}°C, humidity {props.humidity_pct ?? "?"}%
                  </p>
                ) : (
                  <p className="muted">No weather data stored for this parcel yet.</p>
                )}
                {action ? <p className="assessment-action">{action}</p> : null}
                <p className="muted">
                  About {num(props.cause_probability)} confidence from the fuzzy score.
                </p>
              </>
            )}
          </div>
        ) : null}
      </div>

      <AgroDetails agro={props?.agro} />
    </div>
  );
}
