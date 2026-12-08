import type { MapConfig } from "@/lib/types";
import { apiRequest } from "@/api/client";

export function fetchMapConfig(signal?: AbortSignal): Promise<MapConfig> {
  return apiRequest<MapConfig>("/api/config", { signal });
}
