"use client";

import type { ParcelCollection, ParcelProps } from "@/lib/types";
import { num } from "@/lib/format";
import { sanitizeText } from "@/lib/sanitizeText";
import { sanitizeParcelId } from "@/lib/urlIds";

type Props = {
  parcels: ParcelCollection;
  selectedId: string | null;
  props?: ParcelProps;
  onChange: (id: string) => void;
};

function stressWidthPct(stress: number | null | undefined): string {
  if (stress == null || !Number.isFinite(Number(stress))) return "0%";
  const pct = Math.max(0, Math.min(100, Math.round(Number(stress) * 100)));
  return `${pct}%`;
}

export default function ParcelPicker({ parcels, selectedId, props, onChange }: Props) {
  const safeSelected = selectedId ? sanitizeParcelId(selectedId) ?? "" : "";
  return (
    <div className="parcel-bar">
      <label htmlFor="parcel">Farmer parcel</label>
      <select
        id="parcel"
        value={safeSelected}
        onChange={(event) => {
          const id = sanitizeParcelId(event.target.value);
          if (id) onChange(id);
        }}
        disabled={!parcels.features.length}
      >
        {parcels.features.length === 0 ? (
          <option value="">No parcels loaded</option>
        ) : (
          parcels.features.map((feature) => {
            const id = sanitizeParcelId(feature.properties.id);
            if (!id) return null;
            const name = sanitizeText(feature.properties.name, 120);
            return (
              <option key={id} value={id}>
                {id}
                {name ? ` · ${name}` : ""}
              </option>
            );
          })
        )}
      </select>
      <div className="metric-row" aria-label="Field metrics">
        <span>
          NDVI <b>{num(props?.ndvi)}</b>
        </span>
        <span>
          Moisture <b>{num(props?.moisture_index)}</b>
        </span>
        <span>
          Stress <b>{num(props?.stress)}</b>
        </span>
      </div>
      <div className="stress-bar" title="Stress">
        <i style={{ width: stressWidthPct(props?.stress) }} />
      </div>
    </div>
  );
}
