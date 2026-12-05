import type { Feature, FeatureCollection, MultiPolygon, Polygon } from "geojson";

export type ParcelProps = {
  id: string;
  name: string;
  crop: string | null;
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

export type QueryResponse = {
  model?: string;
  answer: {
    diagnosis: string;
    confidence: number;
    summary?: string;
    reason?: string;
    evidence: string[];
    action: string;
    history?: string;
    note_alignment?: string;
  } | null;
  passages: Passage[];
  llm_error: string | null;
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
