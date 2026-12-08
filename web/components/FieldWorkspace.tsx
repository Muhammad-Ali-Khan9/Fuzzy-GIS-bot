"use client";

import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import type { ParcelCollection } from "@/lib/types";
import {
  ChatMessage,
  ChatThread,
  DEFAULT_LOAN_QUESTIONS,
  DEFAULT_QUESTION,
  createThread,
  newId,
  threadHasUserChat,
  threadTitleFromMessages,
  upsertThread,
} from "@/lib/chat";
import {
  deleteChatThread,
  fetchChatModels,
  fetchChatThreads,
  fetchParcelRisk,
  persistChatThread,
  postParcelQuery,
} from "@/api";
import MapCanvas from "@/components/MapCanvas";
import ParcelPicker from "@/components/ParcelPicker";
import AssessmentPanel from "@/components/AssessmentPanel";
import ChatThreadView from "@/components/ChatThread";
import ChatComposer from "@/components/ChatComposer";
import ChatHistory from "@/components/ChatHistory";
import ChatToolbar from "@/components/ChatToolbar";
import type { ChatModelOption } from "@/components/ModelPicker";
import type { LoanOffer, ParcelLoanRisk } from "@/lib/types";
import { parseLoanOffer, parseParcelLoanRisk } from "@/lib/loanRisk";
import { useMapStore } from "@/lib/mapStore";
import { sanitizeQueryResponse } from "@/lib/sanitizeAnswer";
import { sanitizeModelId, sanitizeText, sanitizeTextSoft } from "@/lib/sanitizeText";
import { sanitizeParcelId, sanitizeThreadId } from "@/lib/urlIds";

const EMPTY: ParcelCollection = { type: "FeatureCollection", features: [] };

const MODEL_STORAGE_KEY = "agri.chat.model";

const FALLBACK_MODELS: ChatModelOption[] = [
  { id: "llama3.2:3b", label: "Fast entity/relation style answers; light VRAM", available: true },
  { id: "qwen3:4b", label: "Strong structured JSON and instruction following", available: true },
  { id: "phi4-mini", label: "Sharper reasoning when notes or signals conflict", available: true },
  { id: "gemma4:e4b", label: "Richer extraction; keep prompts short on 4 GB GPUs", available: true },
];

function parcelLabel(collection: ParcelCollection, id: string | null): string | null {
  const safeId = sanitizeParcelId(id);
  if (!safeId) return null;
  const feature = collection.features.find((item) => item.properties.id === safeId);
  if (!feature) return safeId;
  const name = sanitizeText(feature.properties.name, 120);
  return name ? `${safeId} · ${name}` : safeId;
}

function isAbortError(error: unknown): boolean {
  return (
    (error instanceof DOMException && error.name === "AbortError") ||
    (error instanceof Error && error.name === "AbortError")
  );
}

export default function FieldWorkspace() {
  const [parcels, setParcels] = useState<ParcelCollection>(EMPTY);
  const selectedId = useMapStore((state) => state.selectedId);
  const setSelectedId = useMapStore((state) => state.setSelectedId);
  const setThreadId = useMapStore((state) => state.setThreadId);
  const [loadError, setLoadError] = useState<string | null>(null);
  const [loanRisk, setLoanRisk] = useState<ParcelLoanRisk | null>(null);
  const [loanOffer, setLoanOffer] = useState<LoanOffer | null>(null);
  const [riskError, setRiskError] = useState<string | null>(null);
  const [riskLoading, setRiskLoading] = useState(false);
  const [tileStatus, setTileStatus] = useState("Loading map…");
  const [question, setQuestion] = useState(DEFAULT_QUESTION);
  const [asking, setAsking] = useState(false);
  const [historyOpen, setHistoryOpen] = useState(false);
  const [threads, setThreads] = useState<ChatThread[]>([]);
  const [activeThreadId, setActiveThreadId] = useState<string | null>(null);
  const [models, setModels] = useState<ChatModelOption[]>(FALLBACK_MODELS);
  const [model, setModel] = useState(() => {
    if (typeof window === "undefined") return FALLBACK_MODELS[0].id;
    return (
      sanitizeModelId(window.localStorage.getItem(MODEL_STORAGE_KEY)) || FALLBACK_MODELS[0].id
    );
  });
  const queryAbortRef = useRef<AbortController | null>(null);

  const chooseModel = useCallback((next: string) => {
    const safe = sanitizeModelId(next);
    if (!safe) return;
    setModel(safe);
    try {
      window.localStorage.setItem(MODEL_STORAGE_KEY, safe);
    } catch {
      // ignore quota / private mode
    }
  }, []);

  useEffect(() => {
    let cancelled = false;
    (async () => {
      try {
        const body = await fetchChatModels();
        if (cancelled || !body.models?.length) return;
        const cleaned: ChatModelOption[] = [];
        for (const item of body.models) {
          const id = sanitizeModelId(item.id);
          if (!id) continue;
          const label = item.label ? sanitizeText(item.label, 200) : "";
          cleaned.push({
            id,
            available: Boolean(item.available),
            ...(label ? { label } : {}),
          });
        }
        if (!cleaned.length) return;
        setModels(cleaned);
        setModel((current) => {
          const preferred = sanitizeModelId(current) || sanitizeModelId(body.default);
          const match = cleaned.find((item) => item.id === preferred && item.available);
          if (match) return match.id;
          const fallback =
            cleaned.find((item) => item.id === sanitizeModelId(body.default)) ||
            cleaned.find((item) => item.available) ||
            cleaned[0];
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
    // Drafts with only the welcome message stay local — no DB row, no ?thread=.
    if (!threadHasUserChat(thread)) return thread;
    try {
      const saved = await persistChatThread(thread);
      setThreads((prev) => upsertThread(prev, saved));
      return saved;
    } catch (error) {
      console.warn("chat persist failed", error);
      return thread;
    }
  }, []);

  useEffect(() => {
    useMapStore.getState().hydrateFromUrl();
  }, []);

  // Put ?thread= in the URL only for chats that already have a user message.
  useEffect(() => {
    const active = threads.find((thread) => thread.id === activeThreadId);
    if (active && threadHasUserChat(active)) {
      setThreadId(active.id);
      return;
    }
    setThreadId(null);
  }, [activeThreadId, threads, setThreadId]);

  useEffect(() => {
    function onPopState() {
      useMapStore.getState().hydrateFromUrl();
      const urlThread = sanitizeThreadId(useMapStore.getState().threadId);
      if (!urlThread) return;
      setThreads((prev) => {
        const match = prev.find((item) => item.id === urlThread && threadHasUserChat(item));
        if (!match) return prev;
        setActiveThreadId(match.id);
        if (match.parcelId) {
          setSelectedId(match.parcelId, { focus: true, syncUrl: false });
        }
        return prev;
      });
    }
    window.addEventListener("popstate", onPopState);
    return () => window.removeEventListener("popstate", onPopState);
  }, [setSelectedId]);

  useEffect(() => {
    let cancelled = false;
    (async () => {
      try {
        const stored = await fetchChatThreads();
        if (cancelled) return;
        const withChats = stored.filter(threadHasUserChat);
        if (withChats.length) {
          setThreads(withChats);
          const urlThread = sanitizeThreadId(
            typeof window !== "undefined"
              ? new URLSearchParams(window.location.search).get("thread")
              : null,
          );
          const fromUrl = urlThread ? withChats.find((item) => item.id === urlThread) : null;
          const chosen = fromUrl ?? withChats[0];
          setActiveThreadId(chosen.id);
          setThreadId(chosen.id);
          const parcelFromStore = useMapStore.getState().selectedId;
          if (fromUrl?.parcelId) {
            setSelectedId(fromUrl.parcelId, { syncUrl: true });
          } else if (!parcelFromStore && chosen.parcelId) {
            setSelectedId(chosen.parcelId, { syncUrl: true });
          }
          return;
        }
      } catch (error) {
        console.warn("chat load failed", error);
      }
      if (cancelled) return;
      const blank = createThread(null, null);
      setThreads([blank]);
      setActiveThreadId(blank.id);
      setThreadId(null);
    })();
    return () => {
      cancelled = true;
    };
  }, [setSelectedId, setThreadId]);

  const patchActive = useCallback(
    (updater: (thread: ChatThread) => ChatThread) => {
      setThreads((prev) => {
        const current = prev.find((thread) => thread.id === activeThreadId);
        if (!current) return prev;
        const next = updater(current);
        if (threadHasUserChat(next)) void save(next);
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

  useEffect(() => {
    const parcelId = sanitizeParcelId(selectedId);
    if (!parcelId) {
      setLoanRisk(null);
      setLoanOffer(null);
      setRiskError(null);
      setRiskLoading(false);
      return;
    }
    const controller = new AbortController();
    setRiskLoading(true);
    setRiskError(null);
    (async () => {
      try {
        const body = await fetchParcelRisk(parcelId, controller.signal);
        if (controller.signal.aborted) return;
        setLoanRisk(parseParcelLoanRisk(body.loan_risk));
        setLoanOffer(parseLoanOffer(body.loan_offer ?? null));
        setRiskError(null);
      } catch (error) {
        if (isAbortError(error) || controller.signal.aborted) return;
        setLoanRisk(null);
        setLoanOffer(null);
        setRiskError(error instanceof Error ? error.message : "Could not load loan risk.");
      } finally {
        if (!controller.signal.aborted) setRiskLoading(false);
      }
    })();
    return () => controller.abort();
  }, [selectedId]);

  const startNewChat = useCallback(() => {
    cancelAsk();
    const draft = createThread(selectedId, parcelLabel(parcels, selectedId));
    // Keep only chats that already have user messages; draft stays local until the first ask.
    setThreads((prev) => [draft, ...prev.filter(threadHasUserChat)]);
    setActiveThreadId(draft.id);
    setThreadId(null);
    setQuestion(DEFAULT_QUESTION);
    setHistoryOpen(false);
  }, [cancelAsk, parcels, selectedId, setThreadId]);

  const onParcels = useCallback(
    (collection: ParcelCollection, error: string | null) => {
      setParcels(collection);
      setLoadError(error);
      const current = useMapStore.getState().selectedId;
      if (current) {
        const exists = collection.features.some((feature) => feature.properties.id === current);
        if (exists) return;
      }
      const first = collection.features[0]?.properties.id ?? null;
      if (first) setSelectedId(first, { syncUrl: true });
    },
    [setSelectedId],
  );

  const chooseParcel = useCallback(
    (id: string) => {
      setSelectedId(id, { focus: true, syncUrl: true });
      const label = parcelLabel(parcels, id);
      patchActive((thread) => ({
        ...thread,
        parcelId: id,
        parcelLabel: label,
        updatedAt: Date.now(),
      }));
      setQuestion(DEFAULT_QUESTION);
    },
    [parcels, patchActive, setSelectedId],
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
    const safeId = sanitizeThreadId(id);
    if (!safeId) return;
    const thread = threads.find((item) => item.id === safeId);
    if (!thread || !threadHasUserChat(thread)) return;
    setThreads((prev) => [thread, ...prev.filter((item) => threadHasUserChat(item))]);
    setActiveThreadId(safeId);
    setThreadId(safeId);
    if (thread.parcelId) {
      setSelectedId(thread.parcelId, { focus: true, syncUrl: true });
    }
    setQuestion(DEFAULT_QUESTION);
    setHistoryOpen(false);
  }

  async function deleteThread(id: string) {
    const safeId = sanitizeThreadId(id);
    if (!safeId) return;
    try {
      await deleteChatThread(safeId);
    } catch (error) {
      console.warn("chat delete failed", error);
    }
    setThreads((prev) => {
      const next = prev.filter((thread) => thread.id !== safeId && threadHasUserChat(thread));
      if (safeId === activeThreadId) {
        if (next.length) {
          setActiveThreadId(next[0].id);
          setThreadId(next[0].id);
          if (next[0].parcelId) setSelectedId(next[0].parcelId, { syncUrl: true });
          return next;
        }
        const blank = createThread(selectedId, parcelLabel(parcels, selectedId));
        setActiveThreadId(blank.id);
        setThreadId(null);
        return [blank];
      }
      if (next.length) return next;
      const blank = createThread(selectedId, parcelLabel(parcels, selectedId));
      setActiveThreadId(blank.id);
      setThreadId(null);
      return [blank];
    });
  }

  async function ask() {
    const parcelId = sanitizeParcelId(selectedId);
    if (!parcelId || !question.trim() || !activeThreadId) return;
    const asked = sanitizeTextSoft(question, 2000);
    if (!asked) return;
    const safeModel = sanitizeModelId(model) || FALLBACK_MODELS[0].id;
    const fieldLabel = parcelLabel(parcels, parcelId);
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
        parcelId,
        parcelLabel: fieldLabel,
        title: threadTitleFromMessages(messagesNext),
        messages: messagesNext,
        updatedAt: Date.now(),
      };
    });

    try {
      const payload = await postParcelQuery({
        parcelId,
        question: asked,
        model: safeModel,
        signal: controller.signal,
      });
      if (controller.signal.aborted) return;
      patchActive((thread) => ({
        ...thread,
        messages: [
          ...thread.messages,
          {
            id: newId(),
            role: "assistant",
            kind: "diagnosis",
            answer: sanitizeQueryResponse(payload),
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
              llm_error: sanitizeText(
                error instanceof Error ? error.message : "The query failed.",
                500,
              ),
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
    <div className="workspace grid h-screen min-h-0 grid-rows-[auto_1fr]">
      <header className="topbar flex items-center justify-between gap-4 border-b border-field-line bg-white/80 px-5 py-3.5 backdrop-blur">
        <div className="brand flex items-baseline gap-2">
          <span className="brand-mark font-display text-[1.35rem] font-bold tracking-tight">AcreRisk</span>
          <span className="brand-sub text-[0.95rem] text-field-muted">loan screen</span>
        </div>
        <p className="topbar-status m-0 text-[0.85rem] text-field-muted">
          {sanitizeText(tileStatus, 200)}
        </p>
      </header>

      <div className="workspace-body grid min-h-0 grid-cols-1 md:grid-cols-[minmax(360px,440px)_1fr]">
        <section className="chat-pane relative min-h-0 border-r border-field-line bg-field-panel" aria-label="Loan risk explanation chat">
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
            <AssessmentPanel
              props={selected?.properties}
              loanRisk={loanRisk}
              loanOffer={loanOffer}
              riskError={riskError}
              riskLoading={riskLoading}
              loadError={loadError}
            />
          </div>

          <ChatThreadView messages={messages} asking={asking} onCancel={cancelAsk} />

          <ChatComposer
            value={question}
            asking={asking}
            disabled={!selectedId}
            models={models}
            model={model}
            suggestions={DEFAULT_LOAN_QUESTIONS}
            onChange={setQuestion}
            onModelChange={chooseModel}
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

        <section className="map-pane" aria-label="Farmer parcel map">
          <MapCanvas
            selected={selected}
            onParcels={onParcels}
            onSelect={onMapSelect}
            onStatus={setTileStatus}
          />
        </section>
      </div>
    </div>
  );
}
