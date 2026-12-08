"use client";

import { useEffect, useId, useRef, useState } from "react";
import chevronDown from "@/assets/chevron-down.svg";
import { sanitizeModelId, sanitizeText } from "@/lib/sanitizeText";

export type ChatModelOption = {
  id: string;
  label?: string;
  available: boolean;
};

type Props = {
  models: ChatModelOption[];
  value: string;
  disabled?: boolean;
  onChange: (model: string) => void;
};

function shortName(id: string): string {
  return sanitizeText(id.replace(/:latest$/, ""), 64);
}

export default function ModelPicker({ models, value, disabled, onChange }: Props) {
  const [open, setOpen] = useState(false);
  const rootRef = useRef<HTMLDivElement>(null);
  const listId = useId();
  const safeValue = sanitizeModelId(value);
  const selected =
    models.find((model) => model.id === safeValue) ||
    models.find((model) => sanitizeModelId(model.id)) ||
    models[0];

  useEffect(() => {
    if (!open) return;
    function onPointerDown(event: MouseEvent) {
      if (!rootRef.current?.contains(event.target as Node)) {
        setOpen(false);
      }
    }
    function onKey(event: KeyboardEvent) {
      if (event.key === "Escape") setOpen(false);
    }
    document.addEventListener("mousedown", onPointerDown);
    document.addEventListener("keydown", onKey);
    return () => {
      document.removeEventListener("mousedown", onPointerDown);
      document.removeEventListener("keydown", onKey);
    };
  }, [open]);

  useEffect(() => {
    if (disabled) setOpen(false);
  }, [disabled]);

  if (!models.length || !selected) return null;

  return (
    <div className={`model-picker${open ? " open" : ""}`} ref={rootRef}>
      <button
        type="button"
        className="model-picker-trigger"
        disabled={disabled}
        aria-haspopup="listbox"
        aria-expanded={open}
        aria-controls={listId}
        title={sanitizeText(selected.label || selected.id, 200)}
        onClick={() => setOpen((current) => !current)}
      >
        <span className="model-picker-name">{shortName(selected.id)}</span>
        <img className="model-picker-chevron" src={chevronDown} alt="" width={10} height={10} aria-hidden />
      </button>
      {open ? (
        <ul id={listId} className="model-picker-menu" role="listbox" aria-label="Chat model">
          {models.map((model) => {
            const id = sanitizeModelId(model.id);
            if (!id) return null;
            const active = id === selected.id;
            const label = model.label ? sanitizeText(model.label, 200) : "";
            return (
              <li key={id} role="option" aria-selected={active}>
                <button
                  type="button"
                  className={`model-picker-option${active ? " active" : ""}`}
                  disabled={!model.available}
                  onClick={() => {
                    if (!model.available) return;
                    onChange(id);
                    setOpen(false);
                  }}
                >
                  <span className="model-picker-option-id">
                    {shortName(id)}
                    {active ? <span className="model-picker-check">✓</span> : null}
                  </span>
                  {label ? <span className="model-picker-option-label">{label}</span> : null}
                  {!model.available ? (
                    <span className="model-picker-option-meta">Not pulled in Ollama</span>
                  ) : null}
                </button>
              </li>
            );
          })}
        </ul>
      ) : null}
    </div>
  );
}
