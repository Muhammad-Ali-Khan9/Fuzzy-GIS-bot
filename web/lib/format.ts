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
  return value == null ? "–" : Number(value).toFixed(2);
}

export function label(value: string): string {
  return value.replaceAll("_", " ");
}

export function productLabel(name: string): string {
  return PRODUCT_LABELS[name] ?? label(name);
}

export function productStatus(status: string): { ok: boolean; text: string } {
  if (status === "ok") return { ok: true, text: "Stored" };
  if (/401|403|rejected the key/i.test(status)) return { ok: false, text: "Not on this plan" };
  return { ok: false, text: status };
}

export async function readError(response: Response): Promise<string> {
  try {
    const body = await response.json();
    if (typeof body?.detail === "string") return body.detail;
  } catch {
    /* response was not JSON */
  }
  return response.statusText;
}
