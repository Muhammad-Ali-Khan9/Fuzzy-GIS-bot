"use client";

import type { ChatThread } from "@/lib/chat";
import { sanitizeText } from "@/lib/sanitizeText";

type Props = {
  open: boolean;
  threads: ChatThread[];
  activeId: string | null;
  onClose: () => void;
  onSelect: (id: string) => void;
  onDelete: (id: string) => void;
  onNew: () => void;
};

function formatWhen(ts: number): string {
  const diff = Date.now() - ts;
  const minute = 60_000;
  const hour = 60 * minute;
  const day = 24 * hour;
  if (diff < minute) return "Just now";
  if (diff < hour) return `${Math.floor(diff / minute)}m ago`;
  if (diff < day) return `${Math.floor(diff / hour)}h ago`;
  return new Date(ts).toLocaleDateString(undefined, { month: "short", day: "numeric" });
}

export default function ChatHistory({
  open,
  threads,
  activeId,
  onClose,
  onSelect,
  onDelete,
  onNew,
}: Props) {
  if (!open) return null;

  const withChats = threads.filter((thread) =>
    thread.messages.some((message) => message.role === "user"),
  );

  return (
    <div className="history-scrim" onClick={onClose} role="presentation">
      <aside
        className="history-drawer"
        aria-label="Chat history"
        onClick={(event) => event.stopPropagation()}
      >
        <div className="history-head">
          <h2>History</h2>
          <button type="button" className="history-icon-btn" onClick={onClose} aria-label="Close history">
            ✕
          </button>
        </div>
        <button type="button" className="history-new" onClick={onNew}>
          New chat
        </button>
        <div className="history-list">
          {withChats.length === 0 ? (
            <p className="history-empty">No chats yet. Ask a question to start one.</p>
          ) : (
            withChats.map((thread) => (
              <div
                key={thread.id}
                className={`history-item${thread.id === activeId ? " active" : ""}`}
              >
                <button type="button" className="history-item-main" onClick={() => onSelect(thread.id)}>
                  <span className="history-item-title">
                    {sanitizeText(thread.title, 120) || "Chat"}
                  </span>
                  <span className="history-item-meta">
                    {sanitizeText(thread.parcelLabel || thread.parcelId || "No field", 160)} ·{" "}
                    {formatWhen(thread.updatedAt)}
                  </span>
                </button>
                <button
                  type="button"
                  className="history-item-delete"
                  aria-label="Delete chat"
                  onClick={() => onDelete(thread.id)}
                >
                  Delete
                </button>
              </div>
            ))
          )}
        </div>
      </aside>
    </div>
  );
}
