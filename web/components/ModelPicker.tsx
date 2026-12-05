"use client";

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

export default function ModelPicker({ models, value, disabled, onChange }: Props) {
  if (!models.length) return null;
  return (
    <label className="model-picker">
      <span className="model-picker-label">Model</span>
      <select
        value={value}
        disabled={disabled}
        onChange={(event) => onChange(event.target.value)}
        aria-label="Chat model"
        title={models.find((model) => model.id === value)?.label || value}
      >
        {models.map((model) => (
          <option key={model.id} value={model.id} disabled={!model.available}>
            {model.id}
            {!model.available ? " (not pulled)" : ""}
          </option>
        ))}
      </select>
    </label>
  );
}
