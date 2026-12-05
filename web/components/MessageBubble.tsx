"use client";

import type { ChatMessage } from "@/lib/chat";
import type { QueryResponse } from "@/lib/types";
import { label, num } from "@/lib/format";

export default function MessageBubble({ message }: { message: ChatMessage }) {
  if (message.role === "user") {
    return (
      <article className="msg msg-user">
        <div className="msg-avatar" aria-hidden>
          You
        </div>
        <div className="msg-body">
          <p>{message.text}</p>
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
    return message.text ? <p className="muted">{message.text}</p> : null;
  }

  if (message.answer) {
    return <DiagnosisBlock answer={message.answer} />;
  }

  return message.text ? <p>{message.text}</p> : null;
}

function DiagnosisBlock({ answer }: { answer: QueryResponse }) {
  if (!answer.answer) {
    return <p className="error">{answer.llm_error || "The model did not answer."}</p>;
  }
  const body = answer.answer;
  const evidence = Array.isArray(body.evidence) ? body.evidence.filter(Boolean) : [];
  return (
    <>
      <h3>{label(body.diagnosis)}</h3>
      {body.summary ? <p>{body.summary}</p> : null}
      {body.reason ? <p>{body.reason}</p> : null}
      <p>
        <b>Recommended action:</b> {body.action}
      </p>
      <p className="muted">
        Confidence {num(body.confidence)}, copied from the assessment
        {answer.model ? ` · ${answer.model}` : ""}.
      </p>
      {body.history ? <p>{body.history}</p> : null}
      {body.note_alignment ? <p className="muted">{body.note_alignment}</p> : null}
      {evidence.length ? (
        <ul>
          {evidence.map((line) => (
            <li key={line}>{line}</li>
          ))}
        </ul>
      ) : null}
      <p className="muted notes-label">Retrieved notes</p>
      <ul>
        {answer.passages.length === 0 ? (
          <li>None indexed yet. Run the rag_index DAG.</li>
        ) : (
          answer.passages.map((item) => (
            <li key={item.id}>
              <b>{item.cause}</b> ({item.score}): {item.text}
            </li>
          ))
        )}
      </ul>
      {answer.llm_error ? <p className="error">{answer.llm_error}</p> : null}
    </>
  );
}
