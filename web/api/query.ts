import type { QueryResponse } from "@/lib/types";
import { apiRequest } from "@/api/client";

export type QueryRequest = {
  parcelId: string;
  question: string;
  model?: string;
  signal?: AbortSignal;
};

export function postParcelQuery(input: QueryRequest): Promise<QueryResponse> {
  return apiRequest<QueryResponse>("/api/query", {
    method: "POST",
    signal: input.signal,
    body: {
      parcel_id: input.parcelId,
      question: input.question,
      model: input.model,
    },
  });
}
