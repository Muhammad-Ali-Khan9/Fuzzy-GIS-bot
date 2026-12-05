"use client";

import { useEffect, useRef } from "react";
import type { ChatMessage } from "@/lib/chat";
import MessageBubble from "@/components/MessageBubble";

type Props = {
  messages: ChatMessage[];
  asking: boolean;
  onCancel?: () => void;
};

export default function ChatThread({ messages, asking, onCancel }: Props) {
  const endRef = useRef<HTMLDivElement>(null);

  useEffect(() => {
    endRef.current?.scrollIntoView({ behavior: "smooth", block: "end" });
  }, [messages, asking]);

  return (
    <div className="thread">
      {messages.map((message) => (
        <MessageBubble key={message.id} message={message} />
      ))}
      {asking ? (
        <article className="msg msg-assistant">
          <div className="msg-avatar" aria-hidden>
            AI
          </div>
          <div className="msg-body">
            <p className="thinking">
              <span />
              <span />
              <span />
              Reading the assessment and field history…
            </p>
            {onCancel ? (
              <button type="button" className="thinking-cancel" onClick={onCancel}>
                Cancel
              </button>
            ) : null}
          </div>
        </article>
      ) : null}
      <div ref={endRef} />
    </div>
  );
}
