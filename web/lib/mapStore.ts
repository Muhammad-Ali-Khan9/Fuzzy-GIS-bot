"use client";

import { create } from "zustand";
import { parseMapHash, writeMapUrl, type MapCamera } from "@/lib/mapUrl";
import { sanitizeParcelId, sanitizeThreadId } from "@/lib/urlIds";

const DEFAULT_CAMERA: MapCamera = {
  zoom: 12,
  lat: 31.429,
  lng: 73.097,
};

type MapStore = MapCamera & {
  selectedId: string | null;
  threadId: string | null;
  focusNonce: number;
  hydratedFromUrl: boolean;
  setCamera: (camera: Partial<MapCamera>, options?: { syncUrl?: boolean }) => void;
  setSelectedId: (id: string | null, options?: { focus?: boolean; syncUrl?: boolean }) => void;
  setThreadId: (id: string | null, options?: { syncUrl?: boolean }) => void;
  requestFocus: () => void;
  hydrateFromUrl: () => void;
  syncUrl: () => void;
};

function applyUrl(get: () => MapStore) {
  const state = get();
  writeMapUrl({
    zoom: state.zoom,
    lat: state.lat,
    lng: state.lng,
    parcelId: state.selectedId,
    threadId: state.threadId,
  });
}

export const useMapStore = create<MapStore>((set, get) => ({
  ...DEFAULT_CAMERA,
  selectedId: null,
  threadId: null,
  focusNonce: 0,
  hydratedFromUrl: false,

  setCamera: (camera, options) => {
    set((state) => ({
      zoom: camera.zoom ?? state.zoom,
      lat: camera.lat ?? state.lat,
      lng: camera.lng ?? state.lng,
    }));
    if (options?.syncUrl !== false) applyUrl(get);
  },

  setSelectedId: (id, options) => {
    const safe = id == null ? null : sanitizeParcelId(id);
    set((state) => ({
      selectedId: safe,
      focusNonce: options?.focus ? state.focusNonce + 1 : state.focusNonce,
    }));
    if (options?.syncUrl !== false) applyUrl(get);
  },

  setThreadId: (id, options) => {
    const safe = id == null ? null : sanitizeThreadId(id);
    if (safe === get().threadId) {
      if (options?.syncUrl) applyUrl(get);
      return;
    }
    set({ threadId: safe });
    if (options?.syncUrl !== false) applyUrl(get);
  },

  requestFocus: () => {
    set((state) => ({ focusNonce: state.focusNonce + 1 }));
  },

  hydrateFromUrl: () => {
    if (typeof window === "undefined") return;
    const camera = parseMapHash(window.location.hash);
    const params = new URLSearchParams(window.location.search);
    const hasParcel = params.has("parcel");
    const hasThread = params.has("thread");
    const parcel = sanitizeParcelId(params.get("parcel"));
    const thread = sanitizeThreadId(params.get("thread"));
    set({
      ...(camera ?? {}),
      // Invalid or empty query values clear the slot instead of keeping a forged prior id.
      ...(hasParcel ? { selectedId: parcel } : {}),
      ...(hasThread ? { threadId: thread } : {}),
      hydratedFromUrl: Boolean(camera) || hasParcel || hasThread,
    });
  },

  syncUrl: () => applyUrl(get),
}));
