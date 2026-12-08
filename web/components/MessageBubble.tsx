"use client";

import type { ChatMessage } from "@/lib/chat";
import type { QueryResponse } from "@/lib/types";
import { label, num } from "@/lib/format";
import { formatRiskScore, formatUsd, riskTone } from "@/lib/loanRisk";
import { sanitizeQueryResponse } from "@/lib/sanitizeAnswer";
import { sanitizeModelId, sanitizeText, sanitizeTextSoft } from "@/lib/sanitizeText";

export default function MessageBubble({ message }: { message: ChatMessage }) {
  if (message.role === "user") {
    const text = sanitizeTextSoft(message.text, 4000);
    return (
      <article className="msg msg-user">
        <div className="msg-avatar" aria-hidden>
          You
        </div>
        <div className="msg-body">
          {text ? <p>{text}</p> : null}
        </div>
      </article>
    );
  }

  return (
    <article className="msg msg-assistant">
      <div className="msg-avatar" aria-hidden>
        AI
      </div>
      <div className="msg-body">
        <AssistantBody message={message} />
      </div>
    </article>
  );
}

function AssistantBody({ message }: { message: ChatMessage }) {
  if (message.kind === "welcome" || message.kind === "error") {
    const text = sanitizeTextSoft(message.text, 1000);
    return text ? <p className="muted">{text}</p> : null;
  }

  if (message.answer) {
    return <DiagnosisBlock answer={message.answer} />;
  }

  const text = sanitizeTextSoft(message.text, 4000);
  return text ? <p>{text}</p> : null;
}

function DiagnosisBlock({ answer }: { answer: QueryResponse }) {
  const safe = sanitizeQueryResponse(answer);
  if (!safe?.answer) {
    return (
      <p className="error">
        {sanitizeText(safe?.llm_error || answer.llm_error || "The model did not answer.", 500)}
      </p>
    );
  }
  const body = safe.answer;
  const evidence = body.evidence;
  const model = sanitizeModelId(safe.model);
  const reply = body.reply?.trim() || "";
  const hasReply = reply.length > 0;
  const riskLabel = body.loan_risk_label ? label(body.loan_risk_label) : "";
  const tone = riskTone(body.loan_risk_label);
  const confidencePct =
    typeof body.confidence === "number" && Number.isFinite(body.confidence)
      ? Math.round(body.confidence <= 1 ? body.confidence * 100 : body.confidence)
      : null;
  return (
    <>
      {hasReply ? <p className="msg-reply">{reply}</p> : body.summary ? <p className="msg-reply">{body.summary}</p> : null}

      {riskLabel && riskLabel.toLowerCase() !== "insufficient" ? (
        <p className="msg-risk-line" data-tone={tone}>
          <b>Risk from past seasons:</b> {riskLabel}
          {body.loan_risk_score != null ? ` (${formatRiskScore(body.loan_risk_score)})` : ""}
        </p>
      ) : null}

      {body.loan_offer?.available ? (
        <div className="msg-loan-offer">
          <p>
            <b>Suggested loan:</b> {formatUsd(body.loan_offer.recommended_principal_usd)} USD ·{" "}
            {body.loan_offer.recovery_seasons ?? "–"} season
            {(body.loan_offer.recovery_seasons ?? 0) === 1 ? "" : "s"}
          </p>
          <p className="muted">
            No interest: {formatUsd(body.loan_offer.without_interest?.total_repay_usd)} total (
            {formatUsd(body.loan_offer.without_interest?.per_season_usd)}/season)
          </p>
          <p className="muted">
            With interest: {formatUsd(body.loan_offer.with_interest?.total_repay_usd)} total including{" "}
            {formatUsd(body.loan_offer.with_interest?.interest_usd)} (
            {formatUsd(body.loan_offer.with_interest?.per_season_usd)}/season)
          </p>
        </div>
      ) : null}

      {body.history ? <p>{body.history}</p> : null}

      <p className="muted notes-label">How the crop looks now</p>
      <h3>{label(body.diagnosis)}</h3>
      {body.reason ? <p>{body.reason}</p> : null}
      {!hasReply && body.action ? (
        <p>
          <b>Next field step:</b> {body.action}
        </p>
      ) : null}
      <p className="muted">
        {confidencePct != null
          ? `About ${confidencePct}% sure from the latest field check`
          : "Confidence from the latest field check"}
        {model === "compiled"
          ? " · written from this farm’s records."
          : model
            ? ` · ${model} explained from this farm’s records.`
            : "."}
      </p>
      {!hasReply && body.note_alignment ? <p className="muted">{body.note_alignment}</p> : null}
      {evidence.length ? (
        <ul>
          {evidence.map((line, index) => (
            <li key={`ev-${index}`}>{line}</li>
          ))}
        </ul>
      ) : null}
      <p className="muted notes-label">Field notes</p>
      <ul>
        {safe.passages.length === 0 ? (
          <li>No notes yet for this problem.</li>
        ) : (
          safe.passages.map((item, index) => (
            <li key={`note-${index}-${item.id}`}>
              <b>{label(item.cause)}</b> ({num(item.score)}): {item.text}
            </li>
          ))
        )}
      </ul>
      {safe.llm_error ? <p className="error">{safe.llm_error}</p> : null}
    </>
  );
}
