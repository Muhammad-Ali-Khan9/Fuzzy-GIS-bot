"use client";

import type { ParcelProps } from "@/lib/types";
import { label, num } from "@/lib/format";
import AgroDetails from "@/components/AgroDetails";

export default function AssessmentPanel({
  props,
  loadError,
}: {
  props?: ParcelProps;
  loadError: string | null;
}) {
  return (
    <div className="assessment-panel">
      {loadError ? <p className="error">{loadError}</p> : null}
      {!props?.top_cause ? (
        <p className="muted">
          {props
            ? "No assessment yet. Run the pipeline so NDVI and the fuzzy score are written."
            : "Select a field to see its stored fuzzy assessment."}
        </p>
      ) : (
        <>
          <h2>{label(props.top_cause)}</h2>
          {props.weather_description ? (
            <p className="muted">
              {props.weather_description}, {props.temp_c ?? "?"}°C, humidity {props.humidity_pct ?? "?"}%
            </p>
          ) : (
            <p className="muted">No AgroMonitoring weather stored for this parcel yet.</p>
          )}
          {props.actions?.[0] ? <p className="assessment-action">{props.actions[0]}</p> : null}
          <p className="muted">
            Cause probability {num(props.cause_probability)} from the stored fuzzy graph.
          </p>
        </>
      )}
      <AgroDetails agro={props?.agro} />
    </div>
  );
}
