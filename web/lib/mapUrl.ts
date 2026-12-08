/** MapLibre / Mapbox GL standard hash: `#zoom/lat/lng`. */

import { sanitizeParcelId, sanitizeThreadId } from "@/lib/urlIds";

export type MapCamera = {
  zoom: number;
  lat: number;
  lng: number;
};

export type MapUrlState = MapCamera & {
  parcelId: string | null;
  threadId: string | null;
};

const CAMERA_RE = /^#([\d.]+)\/(-?[\d.]+)\/(-?[\d.]+)(?:\/|$)/;

export function parseMapHash(hash: string): MapCamera | null {
  const match = CAMERA_RE.exec(hash || "");
  if (!match) return null;
  const zoom = Number(match[1]);
  const lat = Number(match[2]);
  const lng = Number(match[3]);
  if (![zoom, lat, lng].every((value) => Number.isFinite(value))) return null;
  if (zoom < 0 || zoom > 24 || Math.abs(lat) > 90 || Math.abs(lng) > 180) return null;
  return { zoom, lat, lng };
}

export function formatMapHash(camera: MapCamera): string {
  return `#${camera.zoom.toFixed(2)}/${camera.lat.toFixed(5)}/${camera.lng.toFixed(5)}`;
}

export function readMapUrl(location: Location = window.location): MapUrlState | null {
  const camera = parseMapHash(location.hash);
  const params = new URLSearchParams(location.search);
  const parcelId = sanitizeParcelId(params.get("parcel"));
  const threadId = sanitizeThreadId(params.get("thread"));
  if (!camera && !parcelId && !threadId) return null;
  return {
    zoom: camera?.zoom ?? 12,
    lat: camera?.lat ?? 31.429,
    lng: camera?.lng ?? 73.097,
    parcelId,
    threadId,
  };
}

export function writeMapUrl(state: MapUrlState, historyMode: "replace" | "push" = "replace"): void {
  if (typeof window === "undefined") return;
  const url = new URL(window.location.href);
  const parcelId = sanitizeParcelId(state.parcelId);
  const threadId = sanitizeThreadId(state.threadId);
  // URLSearchParams.set encodes; never concatenate raw ids into the URL string.
  if (parcelId) url.searchParams.set("parcel", parcelId);
  else url.searchParams.delete("parcel");
  if (threadId) url.searchParams.set("thread", threadId);
  else url.searchParams.delete("thread");
  // Drop any unexpected duplicate injection attempts by rebuilding from sanitized values only.
  const hash = formatMapHash(state);
  const next = `${url.pathname}${url.search}${hash}`;
  if (historyMode === "push") window.history.pushState(null, "", next);
  else window.history.replaceState(null, "", next);
}
