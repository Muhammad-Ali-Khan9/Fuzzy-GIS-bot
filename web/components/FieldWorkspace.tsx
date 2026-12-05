"use client";

import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import type { ModelsResponse, ParcelCollection, QueryResponse } from "@/lib/types";
import {
  ChatMessage,
  ChatThread,
  createThread,
  fetchThreads,
  newId,
  persistThread,
  removeThread,
  threadTitleFromMessages,
  upsertThread,
} from "@/lib/chat";
import { readError } from "@/lib/format";
import MapCanvas from "@/components/MapCanvas";
import ParcelPicker from "@/components/ParcelPicker";
import AssessmentPanel from "@/components/AssessmentPanel";
import ChatThreadView from "@/components/ChatThread";
import ChatComposer from "@/components/ChatComposer";
import ChatHistory from "@/components/ChatHistory";
import ChatToolbar from "@/components/ChatToolbar";
import type { ChatModelOption } from "@/components/ModelPicker";

const EMPTY: ParcelCollection = { type: "FeatureCollection", features: [] };

const DEFAULT_QUESTION =
  "Why does this parcel look the way it does, and what should be done?";

const MODEL_STORAGE_KEY = "agri.chat.model";

const FALLBACK_MODELS: ChatModelOption[] = [
  { id: "llama3.2:3b", label: "Fast entity/relation style answers; light VRAM", available: true },
  { id: "qwen3:4b", label: "Strong structured JSON and instruction following", available: true },
  { id: "phi4-mini", label: "Sharper reasoning when notes or signals conflict", available: true },
  { id: "gemma4:e4b", label: "Richer extraction; keep prompts short on 4 GB GPUs", available: true },
];

function parcelLabel(collection: ParcelCollection, id: string | null): string | null {
  if (!id) return null;
  const feature = collection.features.find((item) => item.properties.id === id);
  if (!feature) return id;
  return `${feature.properties.id} · ${feature.properties.name}`;
}

function isAbortError(error: unknown): boolean {
  return (
    (error instanceof DOMException && error.name === "AbortError") ||
    (error instanceof Error && error.name === "AbortError")
  );
}

export default function FieldWorkspace() {
  const [parcels, setParcels] = useState<ParcelCollection>(EMPTY);
  const [selectedId, setSelectedId] = useState<string | null>(null);
  const [flyToId, setFlyToId] = useState<string | null>(null);
  const [loadError, setLoadError] = useState<string | null>(null);
  const [tileStatus, setTileStatus] = useState("Loading map…");
  const [question, setQuestion] = useState(DEFAULT_QUESTION);
  const [asking, setAsking] = useState(false);
  const [historyOpen, setHistoryOpen] = useState(false);
  const [threads, setThreads] = useState<ChatThread[]>([]);
  const [activeThreadId, setActiveThreadId] = useState<string | null>(null);
  const [models, setModels] = useState<ChatModelOption[]>(FALLBACK_MODELS);
  const [model, setModel] = useState(() => {
    if (typeof window === "undefined") return FALLBACK_MODELS[0].id;
    return window.localStorage.getItem(MODEL_STORAGE_KEY) || FALLBACK_MODELS[0].id;
  });
  const queryAbortRef = useRef<AbortController | null>(null);

  const chooseModel = useCallback((next: string) => {
    setModel(next);
    try {
      window.localStorage.setItem(MODEL_STORAGE_KEY, next);
    } catch {
      // ignore quota / private mode
    }
  }, []);

  useEffect(() => {
    let cancelled = false;
    (async () => {
      try {
        const response = await fetch("/api/models");
        if (!response.ok) return;
        const body = (await response.json()) as ModelsResponse;
        if (cancelled || !body.models?.length) return;
        setModels(body.models);
        setModel((current) => {
          const preferred = current || body.default;
          const match = body.models.find((item) => item.id === preferred && item.available);
          if (match) return match.id;
          const fallback =
            body.models.find((item) => item.id === body.default) ||
            body.models.find((item) => item.available) ||
            body.models[0];
          try {
            window.localStorage.setItem(MODEL_STORAGE_KEY, fallback.id);
          } catch {
            // ignore
          }
          return fallback.id;
        });
      } catch {
        // keep local fallback list
      }
    })();
    return () => {
      cancelled = true;
    };
  }, []);

  const selected = useMemo(
    () => parcels.features.find((feature) => feature.properties.id === selectedId) ?? null,
    [parcels, selectedId],
  );

  const activeThread = useMemo(
    () => threads.find((thread) => thread.id === activeThreadId) ?? null,
    [threads, activeThreadId],
  );

  const messages = activeThread?.messages ?? [];

  const save = useCallback(async (thread: ChatThread) => {
    setThreads((prev) => upsertThread(prev, thread));
    try {
      const saved = await persistThread(thread);
      setThreads((prev) => upsertThread(prev, saved));
      return saved;
    } catch (error) {
      console.warn("chat persist failed", error);
      return thread;
    }
  }, []);

  useEffect(() => {
    let cancelled = false;
    (async () => {
      try {
        const stored = await fetchThreads();
        if (cancelled) return;
        if (stored.length) {
          setThreads(stored);
          setActiveThreadId(stored[0].id);
          if (stored[0].parcelId) setSelectedId(stored[0].parcelId);
          return;
        }
      } catch (error) {
        console.warn("chat load failed", error);
      }
      if (cancelled) return;
      const blank = createThread(null, null);
      setThreads([blank]);
      setActiveThreadId(blank.id);
      void save(blank);
    })();
    return () => {
      cancelled = true;
    };
  }, [save]);

  const patchActive = useCallback(
    (updater: (thread: ChatThread) => ChatThread) => {
      setThreads((prev) => {
        const current = prev.find((thread) => thread.id === activeThreadId);
        if (!current) return prev;
        const next = updater(current);
        void save(next);
        return upsertThread(prev, next);
      });
    },
    [activeThreadId, save],
  );

  const cancelAsk = useCallback(() => {
    queryAbortRef.current?.abort();
  }, []);

  useEffect(() => {
    return () => {
      queryAbortRef.current?.abort();
    };
  }, []);

  const startNewChat = useCallback(() => {
    cancelAsk();
    const thread = createThread(selectedId, parcelLabel(parcels, selectedId));
    setActiveThreadId(thread.id);
    setQuestion(DEFAULT_QUESTION);
    setHistoryOpen(false);
    void save(thread);
  }, [cancelAsk, parcels, save, selectedId]);

  const onParcels = useCallback((collection: ParcelCollection, error: string | null) => {
    setParcels(collection);
    setLoadError(error);
    const first = collection.features[0]?.properties.id ?? null;
    setSelectedId((current) => current ?? first);
  }, []);

  const chooseParcel = useCallback(
    (id: string) => {
      setSelectedId(id);
      setFlyToId(id);
      const label = parcelLabel(parcels, id);
      patchActive((thread) => ({
        ...thread,
        parcelId: id,
        parcelLabel: label,
        updatedAt: Date.now(),
      }));
      setQuestion(DEFAULT_QUESTION);
    },
    [parcels, patchActive],
  );

  const onMapSelect = useCallback(
    (id: string) => {
      if (id === selectedId) return;
      chooseParcel(id);
    },
    [chooseParcel, selectedId],
  );

  function openThread(id: string) {
    cancelAsk();
    const thread = threads.find((item) => item.id === id);
    if (!thread) return;
    setActiveThreadId(id);
    if (thread.parcelId) {
      setSelectedId(thread.parcelId);
      setFlyToId(thread.parcelId);
    }
    setQuestion(DEFAULT_QUESTION);
    setHistoryOpen(false);
  }

  async function deleteThread(id: string) {
    try {
      await removeThread(id);
    } catch (error) {
      console.warn("chat delete failed", error);
    }
    setThreads((prev) => {
      const next = prev.filter((thread) => thread.id !== id);
      if (id === activeThreadId) {
        if (next.length) {
          setActiveThreadId(next[0].id);
          if (next[0].parcelId) setSelectedId(next[0].parcelId);
          return next;
        }
        const blank = createThread(selectedId, parcelLabel(parcels, selectedId));
        setActiveThreadId(blank.id);
        void save(blank);
        return [blank];
      }
      if (next.length) return next;
      const blank = createThread(selectedId, parcelLabel(parcels, selectedId));
      setActiveThreadId(blank.id);
      void save(blank);
      return [blank];
    });
  }

  async function ask() {
    if (!selectedId || !question.trim() || !activeThreadId) return;
    const asked = question.trim();
    const label = parcelLabel(parcels, selectedId);
    setQuestion(DEFAULT_QUESTION);

    queryAbortRef.current?.abort();
    const controller = new AbortController();
    queryAbortRef.current = controller;
    setAsking(true);

    const userMessage: ChatMessage = { id: newId(), role: "user", text: asked };
    patchActive((thread) => {
      const base = thread.messages[0]?.kind === "welcome" ? [] : thread.messages;
      const messagesNext = [...base, userMessage];
      return {
        ...thread,
        parcelId: selectedId,
        parcelLabel: label,
        title: threadTitleFromMessages(messagesNext),
        messages: messagesNext,
        updatedAt: Date.now(),
      };
    });

    try {
      const response = await fetch("/api/query", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ parcel_id: selectedId, question: asked, model }),
        signal: controller.signal,
      });
      if (!response.ok) throw new Error(await readError(response));
      const payload = (await response.json()) as QueryResponse;
      if (controller.signal.aborted) return;
      patchActive((thread) => ({
        ...thread,
        messages: [
          ...thread.messages,
          {
            id: newId(),
            role: "assistant",
            kind: "diagnosis",
            answer: payload,
          },
        ],
        updatedAt: Date.now(),
      }));
    } catch (error) {
      if (isAbortError(error)) {
        patchActive((thread) => ({
          ...thread,
          messages: [
            ...thread.messages,
            {
              id: newId(),
              role: "assistant",
              kind: "error",
              text: "Request cancelled.",
            },
          ],
          updatedAt: Date.now(),
        }));
        return;
      }
      patchActive((thread) => ({
        ...thread,
        messages: [
          ...thread.messages,
          {
            id: newId(),
            role: "assistant",
            kind: "diagnosis",
            answer: {
              answer: null,
              passages: [],
              llm_error: error instanceof Error ? error.message : "The query failed.",
            },
          },
        ],
        updatedAt: Date.now(),
      }));
    } finally {
      if (queryAbortRef.current === controller) {
        queryAbortRef.current = null;
      }
      setAsking(false);
    }
  }

  return (
    <div className="workspace">
      <header className="topbar">
        <div className="brand">
          <span className="brand-mark">Field</span>
          <span className="brand-sub">diagnostic</span>
        </div>
        <p className="topbar-status">{tileStatus}</p>
      </header>

      <div className="workspace-body">
        <section className="chat-pane" aria-label="Field chat">
          <ChatToolbar
            title={activeThread?.title ?? "New chat"}
            models={models}
            model={model}
            asking={asking}
            onModelChange={chooseModel}
            onHistory={() => setHistoryOpen(true)}
            onNew={startNewChat}
          />
          <div className="chat-top">
            <ParcelPicker
              parcels={parcels}
              selectedId={selectedId}
              props={selected?.properties}
              onChange={chooseParcel}
            />
            <AssessmentPanel props={selected?.properties} loadError={loadError} />
          </div>

          <ChatThreadView messages={messages} asking={asking} onCancel={cancelAsk} />

          <ChatComposer
            value={question}
            asking={asking}
            disabled={!selectedId}
            onChange={setQuestion}
            onSubmit={ask}
            onCancel={cancelAsk}
          />

          <ChatHistory
            open={historyOpen}
            threads={threads}
            activeId={activeThreadId}
            onClose={() => setHistoryOpen(false)}
            onSelect={openThread}
            onDelete={deleteThread}
            onNew={startNewChat}
          />
        </section>

        <section className="map-pane" aria-label="Field map">
          <MapCanvas
            selected={selected}
            onParcels={onParcels}
            onSelect={onMapSelect}
            onStatus={setTileStatus}
            flyToId={flyToId}
          />
        </section>
      </div>
    </div>
  );
}
