import type { ModelsResponse } from "@/lib/types";
import { apiRequest } from "@/api/client";

export function fetchChatModels(signal?: AbortSignal): Promise<ModelsResponse> {
  return apiRequest<ModelsResponse>("/api/models", { signal });
}
