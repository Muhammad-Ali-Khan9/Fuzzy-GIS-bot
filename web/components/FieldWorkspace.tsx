"use client";

import { useCallback, useEffect, useMemo, useState } from "react";
import type { ParcelCollection, QueryResponse } from "@/lib/types";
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

const EMPTY: ParcelCollection = { type: "FeatureCollection", features: [] };

const DEFAULT_QUESTION =
  "Why does this parcel look the way it does, and what should be done?";

function parcelLabel(collection: ParcelCollection, id: string | null): string | null {
  if (!id) return null;
  const feature = collection.features.find((item) => item.properties.id === id);
  if (!feature) return id;
  return `${feature.properties.id} · ${feature.properties.name}`;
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

  const startNewChat = useCallback(() => {
    const thread = createThread(selectedId, parcelLabel(parcels, selectedId));
    setActiveThreadId(thread.id);
    setQuestion(DEFAULT_QUESTION);
    setHistoryOpen(false);
    void save(thread);
  }, [parcels, save, selectedId]);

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
        body: JSON.stringify({ parcel_id: selectedId, question: asked }),
      });
      if (!response.ok) throw new Error(await readError(response));
      const payload = (await response.json()) as QueryResponse;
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

          <ChatThreadView messages={messages} asking={asking} />

          <ChatComposer
            value={question}
            asking={asking}
            disabled={!selectedId}
            onChange={setQuestion}
            onSubmit={ask}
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
