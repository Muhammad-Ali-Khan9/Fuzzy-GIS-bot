"use client";

import ModelPicker, { type ChatModelOption } from "@/components/ModelPicker";

type Props = {
  title: string;
  models: ChatModelOption[];
  model: string;
  asking?: boolean;
  onModelChange: (model: string) => void;
  onHistory: () => void;
  onNew: () => void;
};

export default function ChatToolbar({
  title,
  models,
  model,
  asking,
  onModelChange,
  onHistory,
  onNew,
}: Props) {
  return (
    <div className="chat-toolbar">
      <button type="button" className="toolbar-btn" onClick={onHistory} aria-label="Open chat history">
        History
      </button>
      <div className="toolbar-center">
        <p className="toolbar-title" title={title}>
          {title}
        </p>
        <ModelPicker models={models} value={model} disabled={asking} onChange={onModelChange} />
      </div>
      <button type="button" className="toolbar-btn accent" onClick={onNew}>
        New chat
      </button>
    </div>
  );
}
