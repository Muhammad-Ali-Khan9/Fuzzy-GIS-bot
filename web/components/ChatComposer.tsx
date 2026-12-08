"use client";

import { FormEvent, KeyboardEvent, useRef } from "react";
import ModelPicker, { type ChatModelOption } from "@/components/ModelPicker";
import { sanitizeText } from "@/lib/sanitizeText";

export type LoanQuestionSuggestion = {
  label: string;
  question: string;
};

type Props = {
  value: string;
  asking: boolean;
  disabled: boolean;
  models: ChatModelOption[];
  model: string;
  suggestions?: LoanQuestionSuggestion[];
  onChange: (value: string) => void;
  onModelChange: (model: string) => void;
  onSubmit: () => void;
  onCancel: () => void;
};

export default function ChatComposer({
  value,
  asking,
  disabled,
  models,
  model,
  suggestions = [],
  onChange,
  onModelChange,
  onSubmit,
  onCancel,
}: Props) {
  const areaRef = useRef<HTMLTextAreaElement>(null);

  function handleSubmit(event: FormEvent) {
    event.preventDefault();
    if (disabled || asking || !value.trim()) return;
    onSubmit();
  }

  function onKeyDown(event: KeyboardEvent<HTMLTextAreaElement>) {
    if (event.key === "Escape" && asking) {
      event.preventDefault();
      onCancel();
      return;
    }
    if (event.key === "Enter" && !event.shiftKey) {
      event.preventDefault();
      if (disabled || asking || !value.trim()) return;
      onSubmit();
    }
  }

  function pickSuggestion(question: string) {
    if (asking || disabled) return;
    onChange(question);
    areaRef.current?.focus();
  }

  return (
    <form className="composer" onSubmit={handleSubmit}>
      {suggestions.length ? (
        <div className="composer-suggestions" aria-label="Suggested loan questions">
          {suggestions.map((item) => {
            const label = sanitizeText(item.label, 48);
            const question = sanitizeText(item.question, 400);
            if (!label || !question) return null;
            const active = value.trim() === item.question.trim();
            return (
              <button
                key={label}
                type="button"
                className={active ? "composer-chip is-active" : "composer-chip"}
                disabled={disabled || asking}
                title={question}
                onClick={() => pickSuggestion(item.question)}
              >
                {label}
              </button>
            );
          })}
        </div>
      ) : null}
      <div className="composer-box">
        <textarea
          ref={areaRef}
          rows={2}
          value={value}
          placeholder={
            disabled
              ? "Select a parcel on the map to size its safe loan"
              : "Ask for the safe USD loan size with and without interest…"
          }
          onChange={(event) => onChange(event.target.value)}
          onKeyDown={onKeyDown}
          disabled={asking}
        />
        <div className="composer-footer">
          <ModelPicker models={models} value={model} disabled={asking} onChange={onModelChange} />
          {asking ? (
            <button type="button" className="composer-cancel" onClick={onCancel} aria-label="Cancel request">
              Cancel
            </button>
          ) : (
            <button type="submit" disabled={disabled || !value.trim()} aria-label="Send">
              Send
            </button>
          )}
        </div>
      </div>
      <p className="composer-hint">
        {asking
          ? "Generating… Escape or Cancel stops the request"
          : "Pick a loan question · Enter to send · Shift+Enter for a new line"}
      </p>
    </form>
  );
}
