import type { ChatRole, ChatThread } from "@/lib/chat";
import type { QueryResponse } from "@/lib/types";
import { apiRequest } from "@/api/client";
import { sanitizeQueryResponse } from "@/lib/sanitizeAnswer";
import { sanitizeText, sanitizeTextSoft } from "@/lib/sanitizeText";
import { sanitizeParcelId, sanitizeThreadId, sanitizeUrlId } from "@/lib/urlIds";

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

function fromApi(row: ApiThread): ChatThread {
  const id = sanitizeThreadId(row.id) || sanitizeUrlId(row.id) || "unknown";
  return {
    id,
    title: sanitizeText(row.title, 120) || "Chat",
    parcelId: sanitizeParcelId(row.parcel_id),
    parcelLabel: row.parcel_label == null ? null : sanitizeText(row.parcel_label, 160) || null,
    createdAt: Date.parse(row.created_at) || Date.now(),
    updatedAt: Date.parse(row.updated_at) || Date.now(),
    messages: (row.messages ?? []).map((message) => ({
      id: sanitizeUrlId(message.id, 128) || sanitizeText(message.id, 64) || "msg",
      role: message.role,
      kind: message.kind as ChatThread["messages"][number]["kind"],
      text: message.text == null ? undefined : sanitizeTextSoft(message.text, 4000),
      answer: sanitizeQueryResponse(message.answer),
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

export async function fetchChatThreads(signal?: AbortSignal): Promise<ChatThread[]> {
  const body = await apiRequest<{ threads: ApiThread[] }>("/api/chats", { signal });
  return (body.threads ?? []).map(fromApi).sort((a, b) => b.updatedAt - a.updatedAt);
}

export async function persistChatThread(
  thread: ChatThread,
  options?: { create?: boolean; signal?: AbortSignal },
): Promise<ChatThread> {
  const create = Boolean(options?.create);
  return fromApi(
    await apiRequest<ApiThread>(create ? "/api/chats" : `/api/chats/${encodeURIComponent(thread.id)}`, {
      method: create ? "POST" : "PUT",
      signal: options?.signal,
      body: toApi(thread),
    }),
  );
}

export async function deleteChatThread(id: string, signal?: AbortSignal): Promise<void> {
  await apiRequest<{ ok: boolean }>(`/api/chats/${encodeURIComponent(id)}`, {
    method: "DELETE",
    signal,
  });
}
