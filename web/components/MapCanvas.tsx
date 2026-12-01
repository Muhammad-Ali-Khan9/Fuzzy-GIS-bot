"use client";

import { useEffect, useRef } from "react";
import maplibregl, { Map } from "maplibre-gl";
import "maplibre-gl/dist/maplibre-gl.css";
import bbox from "@turf/bbox";
import booleanPointInPolygon from "@turf/boolean-point-in-polygon";
import { point } from "@turf/helpers";
import type { MapConfig, ParcelCollection, ParcelFeature } from "@/lib/types";
import { readError } from "@/lib/format";

const EMPTY: ParcelCollection = { type: "FeatureCollection", features: [] };

type Props = {
  selected: ParcelFeature | null;
  onParcels: (collection: ParcelCollection, error: string | null) => void;
  onSelect: (id: string) => void;
  onStatus: (status: string) => void;
  flyToId: string | null;
};

function fitToFeature(map: Map, feature: ParcelFeature) {
  if (!map.isStyleLoaded()) return;
  try {
    const [west, south, east, north] = bbox(feature);
    map.fitBounds(
      [
        [west, south],
        [east, north],
      ],
      { padding: 80, maxZoom: 16, duration: 600 },
    );
  } catch {
    /* ignore camera errors while the style or tiles are reloading */
  }
}

export default function MapCanvas({ selected, onParcels, onSelect, onStatus, flyToId }: Props) {
  const mapNode = useRef<HTMLDivElement>(null);
  const mapRef = useRef<Map | null>(null);
  const parcelsRef = useRef<ParcelCollection>(EMPTY);
  const onParcelsRef = useRef(onParcels);
  const onSelectRef = useRef(onSelect);
  const onStatusRef = useRef(onStatus);
  const lastFlyRef = useRef<string | null>(null);

  useEffect(() => {
    onParcelsRef.current = onParcels;
    onSelectRef.current = onSelect;
    onStatusRef.current = onStatus;
  }, [onParcels, onSelect, onStatus]);

  useEffect(() => {
    const node = mapNode.current;
    if (!node) return;
    let map: Map | null = null;
    let cancelled = false;
    const abort = new AbortController();

    const fallback: MapConfig = {
      martin: "http://localhost:3000",
      titiler: "http://localhost:8081",
      cog_url: "file:///data/ndvi_sample.tif",
      center: [73.097, 31.429],
      zoom: 12,
    };

    map = new maplibregl.Map({
      container: node,
      style: "https://tiles.openfreemap.org/styles/liberty",
      center: fallback.center,
      zoom: fallback.zoom,
    });
    mapRef.current = map;
    map.addControl(new maplibregl.NavigationControl({ showCompass: false }), "top-right");
    map.on("error", (event) => {
      // Tile 404s / offline basemap tiles should not break parcel selection.
      console.warn("maplibre:", event.error?.message ?? event.error);
    });

    map.on("load", async () => {
      if (!map || cancelled) return;
      map.resize();

      let config = fallback;
      try {
        const configResponse = await fetch("/api/config", { signal: abort.signal });
        if (configResponse.ok) config = (await configResponse.json()) as MapConfig;
      } catch {
        if (cancelled) return;
        config = fallback;
      }

      let collection: ParcelCollection = EMPTY;
      let loadError: string | null = null;
      try {
        const parcelResponse = await fetch("/api/parcels", { signal: abort.signal });
        if (!parcelResponse.ok) throw new Error(await readError(parcelResponse));
        collection = (await parcelResponse.json()) as ParcelCollection;
      } catch (error) {
        if (cancelled || (error instanceof DOMException && error.name === "AbortError")) return;
        collection = EMPTY;
        loadError = error instanceof Error ? error.message : "Parcels are unavailable.";
      }
      if (!map || cancelled) return;

      parcelsRef.current = collection;
      onParcelsRef.current(collection, loadError);

      try {
        const tileUrl = `${config.titiler}/cog/tiles/WebMercatorQuad/{z}/{x}/{y}.png?rescale=0,1&colormap_name=rdylgn&url=${encodeURIComponent(config.cog_url)}`;
        let bounds: [number, number, number, number] | undefined;
        const infoResponse = await fetch(
          `${config.titiler}/cog/info?url=${encodeURIComponent(config.cog_url)}`,
          { signal: abort.signal },
        );
        if (infoResponse.ok) {
          const info = (await infoResponse.json()) as { bounds?: number[] };
          const box = info.bounds;
          if (box && box.length === 4) bounds = [box[0], box[1], box[2], box[3]];
        }
        if (cancelled || !map) return;
        if (!map.getSource("ndvi")) {
          map.addSource("ndvi", {
            type: "raster",
            tiles: [tileUrl],
            tileSize: 256,
            ...(bounds ? { bounds } : {}),
          });
          map.addLayer({ id: "ndvi", type: "raster", source: "ndvi", paint: { "raster-opacity": 0.72 } });
        }
      } catch {
        /* NDVI tiles are optional; the base map stays. */
      }

      if (cancelled || !map) return;

      let martinLayer: string | null = null;
      try {
        const catalogResponse = await fetch(`${config.martin}/catalog`, { signal: abort.signal });
        if (!catalogResponse.ok) throw new Error(String(catalogResponse.status));
        const catalog = await catalogResponse.json();
        const tileMap = catalog.tiles || catalog;
        martinLayer = Object.keys(tileMap).find((key) => key !== "sprites" && key !== "fonts") ?? null;
      } catch {
        if (cancelled) return;
        martinLayer = null;
      }

      if (cancelled || !map) return;

      if (martinLayer) {
        map.addSource("parcels", {
          type: "vector",
          tiles: [`${config.martin}/${martinLayer}/{z}/{x}/{y}`],
        });
        map.addLayer({
          id: "parcel-fill",
          type: "fill",
          source: "parcels",
          "source-layer": martinLayer,
          paint: { "fill-color": "#1f6b45", "fill-opacity": 0.25 },
        });
        map.addLayer({
          id: "parcel-line",
          type: "line",
          source: "parcels",
          "source-layer": martinLayer,
          paint: { "line-color": "#1a3d2b", "line-width": 1.6 },
        });
        onStatusRef.current(`OpenFreeMap · Martin ${martinLayer}`);
      } else if (collection.features.length) {
        map.addSource("parcels", { type: "geojson", data: collection });
        map.addLayer({
          id: "parcel-fill",
          type: "fill",
          source: "parcels",
          paint: { "fill-color": "#1f6b45", "fill-opacity": 0.35 },
        });
        map.addLayer({
          id: "parcel-line",
          type: "line",
          source: "parcels",
          paint: { "line-color": "#1a3d2b", "line-width": 1.6 },
        });
        onStatusRef.current("OpenFreeMap · parcels from database");
      } else {
        onStatusRef.current("OpenFreeMap · waiting for parcels");
      }

      map.addSource("selected", {
        type: "geojson",
        data: { type: "FeatureCollection", features: [] },
      });
      map.addLayer({
        id: "selected-line",
        type: "line",
        source: "selected",
        paint: { "line-color": "#c4a35a", "line-width": 3 },
      });

      if (collection.features.length) {
        const [west, south, east, north] = bbox(collection);
        try {
          map.fitBounds(
            [
              [west, south],
              [east, north],
            ],
            { padding: 48, maxZoom: 15 },
          );
        } catch {
          /* ignore */
        }
        const initial = collection.features[0];
        (map.getSource("selected") as maplibregl.GeoJSONSource).setData({
          type: "FeatureCollection",
          features: [initial],
        });
      }

      map.on("click", (event) => {
        const cursor = point([event.lngLat.lng, event.lngLat.lat]);
        const hit = parcelsRef.current.features.find((feature) => booleanPointInPolygon(cursor, feature));
        if (hit) onSelectRef.current(hit.properties.id);
      });
    });

    return () => {
      cancelled = true;
      abort.abort();
      map?.remove();
      mapRef.current = null;
    };
  }, []);

  useEffect(() => {
    const map = mapRef.current;
    const source = map?.getSource("selected") as maplibregl.GeoJSONSource | undefined;
    if (!source) return;
    source.setData({
      type: "FeatureCollection",
      features: selected ? [selected] : [],
    });
  }, [selected]);

  useEffect(() => {
    if (!flyToId || flyToId === lastFlyRef.current) return;
    const map = mapRef.current;
    const feature = parcelsRef.current.features.find((item) => item.properties.id === flyToId);
    if (!map || !feature) return;
    lastFlyRef.current = flyToId;
    if (!map.isStyleLoaded()) {
      map.once("idle", () => fitToFeature(map, feature));
      return;
    }
    fitToFeature(map, feature);
  }, [flyToId]);

  return <div ref={mapNode} className="map-canvas" />;
}
