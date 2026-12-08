import type { Passage, QueryResponse } from "@/lib/types";
import { parseLoanOffer } from "@/lib/loanRisk";
import { sanitizeModelId, sanitizeText, sanitizeTextSoft } from "@/lib/sanitizeText";

function sanitizePassage(item: Passage): Passage {
  return {
    id: sanitizeText(item.id, 128) || "note",
    cause: sanitizeText(item.cause, 128),
    text: sanitizeTextSoft(item.text, 2000),
    score: typeof item.score === "number" && Number.isFinite(item.score) ? item.score : 0,
  };
}

export function sanitizeQueryResponse(raw: QueryResponse | null | undefined): QueryResponse | undefined {
  if (!raw || typeof raw !== "object") return undefined;
  const answer = raw.answer;
  const passages = Array.isArray(raw.passages) ? raw.passages.map(sanitizePassage) : [];
  const llmError = raw.llm_error == null ? null : sanitizeText(raw.llm_error, 500);
  const model = sanitizeModelId(raw.model) ?? undefined;

  if (!answer || typeof answer !== "object") {
    return { model, answer: null, passages, llm_error: llmError };
  }

  const evidence = Array.isArray(answer.evidence)
    ? answer.evidence
        .map((line) => sanitizeTextSoft(line, 500))
        .filter(Boolean)
        .slice(0, 12)
    : [];

  return {
    model,
    answer: {
      diagnosis: sanitizeText(answer.diagnosis, 128),
      confidence:
        typeof answer.confidence === "number" && Number.isFinite(answer.confidence)
          ? answer.confidence
          : 0,
      reply: answer.reply == null ? undefined : sanitizeTextSoft(answer.reply, 800),
      summary: answer.summary == null ? undefined : sanitizeTextSoft(answer.summary, 500),
      reason: answer.reason == null ? undefined : sanitizeTextSoft(answer.reason, 500),
      evidence,
      action: sanitizeTextSoft(answer.action, 500),
      history: answer.history == null ? undefined : sanitizeTextSoft(answer.history, 500),
      note_alignment:
        answer.note_alignment == null ? undefined : sanitizeTextSoft(answer.note_alignment, 500),
      loan_risk_label:
        answer.loan_risk_label == null ? undefined : sanitizeText(answer.loan_risk_label, 64),
      loan_risk_score:
        typeof answer.loan_risk_score === "number" && Number.isFinite(answer.loan_risk_score)
          ? answer.loan_risk_score
          : undefined,
      loan_offer:
        parseLoanOffer(
          (answer.loan_offer as Record<string, unknown> | null | undefined) ??
            (raw.loan_offer as Record<string, unknown> | null | undefined),
        ) ?? undefined,
    },
    passages,
    llm_error: llmError,
    loan_offer:
      parseLoanOffer(raw.loan_offer as Record<string, unknown> | null | undefined) ?? undefined,
  };
}
