import type { IControl, Map } from "maplibre-gl";
import focusIcon from "@/assets/focus-parcel.svg";
import { useMapStore } from "@/lib/mapStore";

/** MapLibre control stacked under NavigationControl (same corner). */
export class FocusControl implements IControl {
  private container: HTMLDivElement | null = null;
  private button: HTMLButtonElement | null = null;
  private unsubscribe: (() => void) | null = null;

  onAdd(_map: Map): HTMLElement {
    const container = document.createElement("div");
    container.className = "maplibregl-ctrl maplibregl-ctrl-group map-focus-ctrl";

    const button = document.createElement("button");
    button.type = "button";
    button.className = "map-focus-btn";
    button.title = "Focus selected parcel";
    button.setAttribute("aria-label", "Focus selected parcel");

    const icon = document.createElement("img");
    icon.src = focusIcon;
    icon.alt = "";
    icon.width = 18;
    icon.height = 18;
    icon.setAttribute("aria-hidden", "true");
    button.appendChild(icon);

    button.addEventListener("click", (event) => {
      event.preventDefault();
      event.stopPropagation();
      const { selectedId, requestFocus } = useMapStore.getState();
      if (!selectedId) return;
      requestFocus();
    });

    container.appendChild(button);
    this.container = container;
    this.button = button;

    this.unsubscribe = useMapStore.subscribe((state) => {
      this.syncEnabled(state.selectedId);
    });
    this.syncEnabled(useMapStore.getState().selectedId);

    return container;
  }

  onRemove(): void {
    this.unsubscribe?.();
    this.unsubscribe = null;
    this.container?.remove();
    this.container = null;
    this.button = null;
  }

  private syncEnabled(selectedId: string | null) {
    if (!this.button) return;
    const enabled = Boolean(selectedId);
    this.button.disabled = !enabled;
    this.button.title = enabled ? "Focus selected parcel" : "Select a parcel to focus";
  }
}
