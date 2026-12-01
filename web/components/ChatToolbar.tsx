"use client";

type Props = {
  title: string;
  onHistory: () => void;
  onNew: () => void;
};

export default function ChatToolbar({ title, onHistory, onNew }: Props) {
  return (
    <div className="chat-toolbar">
      <button type="button" className="toolbar-btn" onClick={onHistory} aria-label="Open chat history">
        History
      </button>
      <p className="toolbar-title" title={title}>
        {title}
      </p>
      <button type="button" className="toolbar-btn accent" onClick={onNew}>
        New chat
      </button>
    </div>
  );
}
