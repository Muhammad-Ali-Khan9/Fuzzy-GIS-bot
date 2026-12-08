import type { Feature, FeatureCollection, MultiPolygon, Polygon } from "geojson";

export type ParcelProps = {
  id: string;
  name: string;
  crop: string | null;
  area_ha: number | null;
  ndvi: number | null;
  moisture_index: number | null;
  stress: number | null;
  top_cause: string | null;
  cause_probability: number | null;
  actions: string[];
  temp_c: number | null;
  humidity_pct: number | null;
  weather_description: string | null;
  agro: AgroSummary | null;
};

export type AgroSummary = {
  uvi: number | null;
  soil_moisture_m3: number | null;
  soil_t10_c: number | null;
  ndvi_history_mean: number | null;
  satellite_scenes: number | null;
  accumulated_temp: number | null;
  accumulated_rain_mm: number | null;
  forecast_steps: number | null;
  products: Record<string, string>;
};

export type ParcelFeature = Feature<Polygon | MultiPolygon, ParcelProps>;
export type ParcelCollection = FeatureCollection<Polygon | MultiPolygon, ParcelProps>;

export type MapConfig = {
  martin: string;
  titiler: string;
  cog_url: string;
  center: [number, number];
  zoom: number;
};

export type Passage = {
  id: string;
  cause: string;
  text: string;
  score: number;
};

export type ParcelLoanRisk = {
  risk_label: string | null;
  risk_score: number | null;
  seasons_total: number | null;
  seasons_stressed: number | null;
  stress_streak: number | null;
  ndvi_trend: string | null;
  risk_rule: string | null;
};

export type LoanOffer = {
  available: boolean;
  currency?: string;
  area_ha?: number | null;
  usd_per_ha?: number | null;
  annual_interest_rate?: number | null;
  recommended_principal_usd?: number | null;
  season_input_need_usd?: number | null;
  recovery_seasons?: number | null;
  risk_capacity?: number | null;
  summary?: string;
  reason?: string;
  without_interest?: {
    total_repay_usd?: number | null;
    per_season_usd?: number | null;
    recovery_seasons?: number | null;
  };
  with_interest?: {
    total_repay_usd?: number | null;
    interest_usd?: number | null;
    per_season_usd?: number | null;
    recovery_seasons?: number | null;
  };
};

export type QueryResponse = {
  model?: string;
  answer: {
    diagnosis: string;
    confidence: number;
    reply?: string;
    summary?: string;
    reason?: string;
    evidence: string[];
    action: string;
    history?: string;
    note_alignment?: string;
    loan_risk_label?: string;
    loan_risk_score?: number;
    loan_offer?: LoanOffer;
  } | null;
  passages: Passage[];
  llm_error: string | null;
  loan_offer?: LoanOffer;
};

export type ModelsResponse = {
  default: string;
  embed: string;
  models: Array<{
    id: string;
    label?: string;
    available: boolean;
  }>;
};
