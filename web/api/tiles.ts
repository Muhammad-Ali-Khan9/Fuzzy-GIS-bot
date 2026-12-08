import { apiRequest } from "@/api/client";

export type CogInfo = {
  bounds?: number[];
};

export type MartinCatalog = {
  tiles?: Record<string, unknown>;
  [key: string]: unknown;
};

export function fetchCogInfo(titilerBase: string, cogUrl: string, signal?: AbortSignal): Promise<CogInfo> {
  const url = `${titilerBase.replace(/\/$/, "")}/cog/info?url=${encodeURIComponent(cogUrl)}`;
  return apiRequest<CogInfo>(url, { signal });
}

export function fetchMartinCatalog(martinBase: string, signal?: AbortSignal): Promise<MartinCatalog> {
  const url = `${martinBase.replace(/\/$/, "")}/catalog`;
  return apiRequest<MartinCatalog>(url, { signal });
}
