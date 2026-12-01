"use client";

import dynamic from "next/dynamic";

const FieldWorkspace = dynamic(() => import("@/components/FieldWorkspace"), {
  ssr: false,
  loading: () => <div className="workspace-loading">Loading field workspace…</div>,
});

export default function MapShell() {
  return <FieldWorkspace />;
}
