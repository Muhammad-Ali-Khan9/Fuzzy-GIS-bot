"use client";

import { FormEvent, KeyboardEvent, useRef } from "react";

type Props = {
  value: string;
  asking: boolean;
  disabled: boolean;
  onChange: (value: string) => void;
  onSubmit: () => void;
};

export default function ChatComposer({ value, asking, disabled, onChange, onSubmit }: Props) {
  const areaRef = useRef<HTMLTextAreaElement>(null);

  function handleSubmit(event: FormEvent) {
    event.preventDefault();
    if (disabled || asking || !value.trim()) return;
    onSubmit();
  }

  function onKeyDown(event: KeyboardEvent<HTMLTextAreaElement>) {
    if (event.key === "Enter" && !event.shiftKey) {
      event.preventDefault();
      if (disabled || asking || !value.trim()) return;
      onSubmit();
    }
  }

  return (
    <form className="composer" onSubmit={handleSubmit}>
      <div className="composer-box">
        <textarea
          ref={areaRef}
          rows={2}
          value={value}
          placeholder={disabled ? "Select a parcel on the map to ask about it" : "Ask about this field…"}
          onChange={(event) => onChange(event.target.value)}
          onKeyDown={onKeyDown}
          disabled={asking}
        />
        <button type="submit" disabled={asking || disabled || !value.trim()} aria-label="Send">
          {asking ? "…" : "Send"}
        </button>
      </div>
      <p className="composer-hint">Enter to send · Shift+Enter for a new line · Score comes from fuzzy assessment</p>
    </form>
  );
}
