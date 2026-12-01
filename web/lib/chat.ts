import type { ParcelProps, QueryResponse } from "@/lib/types";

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

type ApiThread = {
  id: string;
  title: string;
  parcel_id: string | null;
  parcel_label: string | null;
  messages: Array<{
    id: string;
    role: ChatRole;
    kind?: string;
    text?: string;
    answer?: QueryResponse;
  }>;
  created_at: string;
  updated_at: string;
};

export const WELCOME_MESSAGE: ChatMessage = {
  id: "welcome",
  role: "assistant",
  kind: "welcome",
  text: "Ask a question about this field. Replies appear here. The score above is from the fuzzy assessment.",
};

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
  const text = firstUser.text.trim().replace(/\s+/g, " ");
  return text.length > 56 ? `${text.slice(0, 53)}…` : text;
}

export function upsertThread(threads: ChatThread[], thread: ChatThread): ChatThread[] {
  const next = [thread, ...threads.filter((item) => item.id !== thread.id)];
  return next.sort((a, b) => b.updatedAt - a.updatedAt);
}

function fromApi(row: ApiThread): ChatThread {
  return {
    id: row.id,
    title: row.title,
    parcelId: row.parcel_id,
    parcelLabel: row.parcel_label,
    createdAt: Date.parse(row.created_at) || Date.now(),
    updatedAt: Date.parse(row.updated_at) || Date.now(),
    messages: (row.messages ?? []).map((message) => ({
      id: message.id,
      role: message.role,
      kind: message.kind as ChatMessage["kind"],
      text: message.text,
      answer: message.answer,
    })),
  };
}

function toApi(thread: ChatThread): ApiThread {
  return {
    id: thread.id,
    title: thread.title,
    parcel_id: thread.parcelId,
    parcel_label: thread.parcelLabel,
    created_at: new Date(thread.createdAt).toISOString(),
    updated_at: new Date(thread.updatedAt).toISOString(),
    messages: thread.messages.map((message) => ({
      id: message.id,
      role: message.role,
      kind: message.kind,
      text: message.text,
      answer: message.answer,
    })),
  };
}

export async function fetchThreads(): Promise<ChatThread[]> {
  const response = await fetch("/api/chats");
  if (!response.ok) throw new Error(await response.text());
  const body = (await response.json()) as { threads: ApiThread[] };
  return (body.threads ?? []).map(fromApi).sort((a, b) => b.updatedAt - a.updatedAt);
}

export async function persistThread(thread: ChatThread, create = false): Promise<ChatThread> {
  const response = await fetch(create ? "/api/chats" : `/api/chats/${thread.id}`, {
    method: create ? "POST" : "PUT",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(toApi(thread)),
  });
  if (!response.ok) throw new Error(await response.text());
  return fromApi((await response.json()) as ApiThread);
}

export async function removeThread(id: string): Promise<void> {
  const response = await fetch(`/api/chats/${id}`, { method: "DELETE" });
  if (!response.ok) throw new Error(await response.text());
}
