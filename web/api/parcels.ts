import type { ParcelCollection } from "@/lib/types";
import { apiRequest } from "@/api/client";

export function fetchParcels(signal?: AbortSignal): Promise<ParcelCollection> {
  return apiRequest<ParcelCollection>("/api/parcels", { signal });
}

export type ParcelRiskResponse = {
  parcel_id: string;
  area_ha?: number | null;
  loan_risk: Record<string, unknown> | null;
  loan_offer?: Record<string, unknown> | null;
  seasonal_history: Array<Record<string, unknown>>;
};

export function fetchParcelRisk(parcelId: string, signal?: AbortSignal): Promise<ParcelRiskResponse> {
  return apiRequest<ParcelRiskResponse>(`/api/parcels/${encodeURIComponent(parcelId)}/risk`, {
    signal,
  });
}

export function fetchParcelGraph(parcelId: string, signal?: AbortSignal): Promise<Record<string, unknown>> {
  return apiRequest<Record<string, unknown>>(`/api/parcels/${encodeURIComponent(parcelId)}/graph`, {
    signal,
  });
}

export function fetchParcelAgro(parcelId: string, signal?: AbortSignal): Promise<Record<string, unknown>> {
  return apiRequest<Record<string, unknown>>(`/api/parcels/${encodeURIComponent(parcelId)}/agro`, {
    signal,
  });
}
