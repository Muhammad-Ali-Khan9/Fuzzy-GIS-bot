import type { ParcelProps, QueryResponse } from "@/lib/types";
import { sanitizeText } from "@/lib/sanitizeText";

export type ChatRole = "user" | "assistant" | "system";

export type ChatMessage = {
  id: string;
  role: ChatRole;
  text?: string;
  answer?: QueryResponse;
  assessment?: ParcelProps;
  kind?: "welcome" | "error" | "diagnosis" | "assessment";
};

export type ChatThread = {
  id: string;
  title: string;
  parcelId: string | null;
  parcelLabel: string | null;
  messages: ChatMessage[];
  createdAt: number;
  updatedAt: number;
};

export const WELCOME_MESSAGE: ChatMessage = {
  id: "welcome",
  role: "assistant",
  kind: "welcome",
  text: "This screen suggests a safe loan size from a farmer’s past seasons. The panel shows risk and a USD amount with and without interest. Chat explains the offer and how the crop looks now. Pick a question below or type your own.",
};

/** Suggested underwriting prompts — first item is the default composer text. */
export const DEFAULT_LOAN_QUESTIONS: Array<{ label: string; question: string }> = [
  {
    label: "Safe loan size",
    question:
      "How much minimum safe loan in USD should this farmer get from the land history, with and without interest, to recover in record time?",
  },
  {
    label: "With vs without interest",
    question:
      "Compare the safe USD loan for this parcel with and without interest, and say how much to repay each season.",
  },
  {
    label: "Why this risk?",
    question:
      "Why is this parcel’s loan risk rated this way from land history, and how does that change the safe loan size?",
  },
  {
    label: "Recovery time",
    question:
      "In how many seasons can this farmer safely repay the recommended loan, with and without interest?",
  },
  {
    label: "High-risk cap",
    question:
      "If land history looks stressed, what is the maximum safe USD advance for this farmer and why is it capped?",
  },
  {
    label: "Field reading impact",
    question:
      "What does the latest field reading add to the loan decision, and should the safe USD offer change because of it?",
  },
  {
    label: "Lend or wait?",
    question:
      "Based on land-history risk and the safe loan offer, should a loan officer lend now, lend a smaller amount, or wait?",
  },
  {
    label: "Neighbor / season story",
    question:
      "Summarize the multi-season land history that supports this loan risk and the dollar offer for this farmer.",
  },
];

export const DEFAULT_QUESTION = DEFAULT_LOAN_QUESTIONS[0].question;

export function newId(): string {
  return `${Date.now()}-${Math.random().toString(36).slice(2, 8)}`;
}

export function createThread(parcelId: string | null, parcelLabel: string | null): ChatThread {
  const now = Date.now();
  return {
    id: newId(),
    title: "New chat",
    parcelId,
    parcelLabel,
    messages: [{ ...WELCOME_MESSAGE, id: newId() }],
    createdAt: now,
    updatedAt: now,
  };
}

export function threadTitleFromMessages(messages: ChatMessage[]): string {
  const firstUser = messages.find((message) => message.role === "user" && message.text?.trim());
  if (!firstUser?.text) return "New chat";
  const text = sanitizeText(firstUser.text, 56);
  return text || "New chat";
}

export function threadHasUserChat(thread: ChatThread | null | undefined): boolean {
  return Boolean(thread?.messages.some((message) => message.role === "user"));
}

export function upsertThread(threads: ChatThread[], thread: ChatThread): ChatThread[] {
  const next = [thread, ...threads.filter((item) => item.id !== thread.id)];
  return next.sort((a, b) => b.updatedAt - a.updatedAt);
}

// Back-compat wrappers for older imports.
export {
  fetchChatThreads as fetchThreads,
  persistChatThread as persistThread,
  deleteChatThread as removeThread,
} from "@/api/chats";
