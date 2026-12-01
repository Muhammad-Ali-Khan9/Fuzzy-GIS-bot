"use client";

import type { ParcelCollection, ParcelProps } from "@/lib/types";
import { num } from "@/lib/format";

type Props = {
  parcels: ParcelCollection;
  selectedId: string | null;
  props?: ParcelProps;
  onChange: (id: string) => void;
};

export default function ParcelPicker({ parcels, selectedId, props, onChange }: Props) {
  return (
    <div className="parcel-bar">
      <label htmlFor="parcel">Field</label>
      <select
        id="parcel"
        value={selectedId ?? ""}
        onChange={(event) => onChange(event.target.value)}
        disabled={!parcels.features.length}
      >
        {parcels.features.length === 0 ? (
          <option value="">No parcels loaded</option>
        ) : (
          parcels.features.map((feature) => (
            <option key={feature.properties.id} value={feature.properties.id}>
              {feature.properties.id} · {feature.properties.name}
            </option>
          ))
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
        <i style={{ width: props?.stress == null ? "0%" : `${Math.round(props.stress * 100)}%` }} />
      </div>
    </div>
  );
}
