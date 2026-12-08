import { sanitizeText } from "@/lib/sanitizeText";

const PRODUCT_LABELS: Record<string, string> = {
  polygon: "Polygon",
  satellite: "Satellite",
  ndvi_history: "NDVI history",
  weather: "Weather",
  weather_forecast: "Weather forecast",
  weather_history: "Weather history",
  accumulated_temperature: "Accumulated temperature",
  accumulated_precipitation: "Accumulated rain",
  soil: "Soil",
  soil_history: "Soil history",
  uvi: "UV index",
  uvi_forecast: "UV forecast",
  uvi_history: "UV history",
};

export const PRODUCT_ORDER = Object.keys(PRODUCT_LABELS);

export function num(value: number | null | undefined): string {
  if (value == null || !Number.isFinite(Number(value))) return "–";
  return Number(value).toFixed(2);
}

export function label(value: string): string {
  return sanitizeText(value, 160).replaceAll("_", " ");
}

export function productLabel(name: string): string {
  const key = sanitizeText(name, 64);
  return PRODUCT_LABELS[key] ?? label(key);
}

export function productStatus(status: string): { ok: boolean; text: string } {
  const clean = sanitizeText(status, 200);
  if (clean === "ok") return { ok: true, text: "Stored" };
  if (/401|403|rejected the key/i.test(clean)) return { ok: false, text: "Not on this plan" };
  return { ok: false, text: clean || "Unavailable" };
}

export async function readError(response: Response): Promise<string> {
  try {
    const body = await response.json();
    if (typeof body?.detail === "string") return sanitizeText(body.detail, 500);
  } catch {
    /* response was not JSON */
  }
  return sanitizeText(response.statusText, 200) || "Request failed";
}
