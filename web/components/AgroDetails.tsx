"use client";

import { useState } from "react";
import type { ParcelProps } from "@/lib/types";
import { PRODUCT_ORDER, num, productLabel, productStatus } from "@/lib/format";

export default function AgroDetails({ agro }: { agro?: ParcelProps["agro"] }) {
  const [open, setOpen] = useState(false);
  if (!agro) return null;

  const facts: [string, string][] = [
    ["Soil moisture", agro.soil_moisture_m3 == null ? "–" : `${num(agro.soil_moisture_m3)} m³/m³`],
    ["Soil at 10 cm", agro.soil_t10_c == null ? "–" : `${num(agro.soil_t10_c)}°C`],
    ["UV index", num(agro.uvi)],
    ["Satellite scenes", agro.satellite_scenes == null ? "–" : String(agro.satellite_scenes)],
    ["NDVI history", num(agro.ndvi_history_mean)],
    ["Accumulated rain", agro.accumulated_rain_mm == null ? "–" : `${num(agro.accumulated_rain_mm)} mm`],
    ["Accumulated temp", agro.accumulated_temp == null ? "–" : String(agro.accumulated_temp)],
    ["Forecast steps", agro.forecast_steps == null ? "–" : String(agro.forecast_steps)],
  ];
  const names = [
    ...PRODUCT_ORDER.filter((name) => name in agro.products),
    ...Object.keys(agro.products)
      .filter((name) => !PRODUCT_ORDER.includes(name))
      .sort(),
  ];

  return (
    <div className="agro-panel">
      <button type="button" className="agro-toggle" onClick={() => setOpen((value) => !value)}>
        AgroMonitoring data
        <span>{open ? "Hide" : "Show"}</span>
      </button>
      {open ? (
        <div className="agro-body">
          <dl className="facts">
            {facts.map(([name, value]) => (
              <div key={name}>
                <dt>{name}</dt>
                <dd>{value}</dd>
              </div>
            ))}
          </dl>
          <ul className="products">
            {names.map((name) => {
              const shown = productStatus(agro.products[name]);
              return (
                <li key={name}>
                  <span>{productLabel(name)}</span>
                  <b className={shown.ok ? "ok" : "miss"}>{shown.text}</b>
                </li>
              );
            })}
          </ul>
        </div>
      ) : null}
    </div>
  );
}
