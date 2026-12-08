"use client";

import { sanitizeText } from "@/lib/sanitizeText";

type Props = {
  title: string;
  onHistory: () => void;
  onNew: () => void;
};

export default function ChatToolbar({ title, onHistory, onNew }: Props) {
  const safeTitle = sanitizeText(title, 120) || "Chat";
  return (
    <div className="chat-toolbar">
      <button type="button" className="toolbar-btn" onClick={onHistory} aria-label="Open chat history">
        History
      </button>
      <div className="toolbar-center">
        <p className="toolbar-title" title={safeTitle}>
          {safeTitle}
        </p>
      </div>
      <button type="button" className="toolbar-btn accent" onClick={onNew}>
        New chat
      </button>
    </div>
  );
}
