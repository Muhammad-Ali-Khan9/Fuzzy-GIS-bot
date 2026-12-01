"""Scikit-fuzzy stress score and a small cause graph.

The score is computed here and stored on parcel_assessments. The language
model is only allowed to repeat it.
"""

from __future__ import annotations

from functools import lru_cache


@lru_cache(maxsize=1)
def _system():
    import numpy as np
    import skfuzzy as fuzz
    from skfuzzy import control as ctrl

    ndvi = ctrl.Antecedent(np.linspace(0, 1, 101), "ndvi")
    moist = ctrl.Antecedent(np.linspace(0, 1, 101), "moist")
    stress = ctrl.Consequent(np.linspace(0, 1, 101), "stress", defuzzify_method="centroid")

    ndvi["low"] = fuzz.trapmf(ndvi.universe, [0.0, 0.0, 0.25, 0.45])
    ndvi["mid"] = fuzz.trimf(ndvi.universe, [0.30, 0.50, 0.70])
    ndvi["high"] = fuzz.trapmf(ndvi.universe, [0.55, 0.75, 1.0, 1.0])

    moist["dry"] = fuzz.trapmf(moist.universe, [0.0, 0.0, 0.25, 0.45])
    moist["ok"] = fuzz.trimf(moist.universe, [0.30, 0.50, 0.75])
    moist["wet"] = fuzz.trapmf(moist.universe, [0.60, 0.80, 1.0, 1.0])

    stress["healthy"] = fuzz.trapmf(stress.universe, [0.0, 0.0, 0.20, 0.45])
    stress["watch"] = fuzz.trimf(stress.universe, [0.35, 0.55, 0.75])
    stress["stressed"] = fuzz.trapmf(stress.universe, [0.60, 0.80, 1.0, 1.0])

    def rule(ndvi_label: str, moist_label: str, stress_label: str):
        return ctrl.Rule(ndvi[ndvi_label] & moist[moist_label], stress[stress_label])

    return ctrl.ControlSystem(
        [
            rule("low", "dry", "stressed"),
            rule("low", "ok", "watch"),
            rule("low", "wet", "watch"),
            rule("mid", "dry", "watch"),
            rule("mid", "ok", "healthy"),
            rule("mid", "wet", "watch"),
            rule("high", "dry", "watch"),
            rule("high", "ok", "healthy"),
            rule("high", "wet", "healthy"),
        ]
    )


def stress_score(ndvi: float, moisture: float) -> float:
    """Map NDVI and moisture, each in 0..1, to a stress membership in 0..1."""
    import numpy as np
    from skfuzzy import control as ctrl

    simulation = ctrl.ControlSystemSimulation(_system())
    simulation.input["ndvi"] = float(np.clip(ndvi, 0.0, 1.0))
    simulation.input["moist"] = float(np.clip(moisture, 0.0, 1.0))
    simulation.compute()
    return round(float(simulation.output["stress"]), 4)


CAUSES: dict[str, dict] = {
    "water_stress": {
        "action": "Irrigate within 48 hours and recheck NDVI in five days.",
        "edges": (("low_ndvi", 0.55), ("dry_surface", 0.85)),
    },
    "nitrogen_deficiency": {
        "action": "Confirm with a leaf check before applying nitrogen. Do not fertilize while the surface is dry.",
        "edges": (("low_ndvi", 0.70), ("adequate_moisture", 0.45)),
    },
    "waterlogging": {
        "action": "Pause irrigation and check drainage on this parcel.",
        "edges": (("low_ndvi", 0.40), ("wet_surface", 0.90)),
    },
    "heat_stress": {
        "action": "Irrigate in the evening and avoid midday foliar work.",
        "edges": (("high_temperature", 0.80), ("low_ndvi", 0.30)),
    },
    "pest_damage": {
        "action": "Inspect the underside of leaves before spraying. Do not add irrigation if moisture is already adequate.",
        "edges": (("moderate_ndvi", 0.35), ("adequate_moisture", 0.30)),
    },
    "healthy": {
        "action": "No intervention. Keep the current irrigation interval.",
        "edges": (("high_ndvi", 0.90), ("adequate_moisture", 0.40)),
    },
}


def _signals(ndvi: float, moisture: float, temp_c: float | None) -> set[str]:
    signals: set[str] = set()
    if ndvi < 0.40:
        signals.add("low_ndvi")
    elif ndvi > 0.60:
        signals.add("high_ndvi")
    else:
        signals.add("moderate_ndvi")
    if moisture < 0.35:
        signals.add("dry_surface")
    elif moisture > 0.75:
        signals.add("wet_surface")
    else:
        signals.add("adequate_moisture")
    if temp_c is not None and temp_c >= 36:
        signals.add("high_temperature")
    return signals


def infer_cause(
    ndvi: float,
    moisture: float,
    stress: float,
    temp_c: float | None = None,
) -> dict:
    """Pick one cause from the fired graph edges and return an explanation."""
    signals = _signals(ndvi, moisture, temp_c)
    scored: list[tuple[float, str, list[dict]]] = []
    for cause, meta in CAUSES.items():
        fired = [
            {"from": name, "to": cause, "weight": weight}
            for name, weight in meta["edges"]
            if name in signals
        ]
        if not fired:
            continue
        weight = max(edge["weight"] for edge in fired)
        factor = (1.0 - stress) if cause == "healthy" else stress
        probability = round(weight * factor, 4)
        scored.append((probability, cause, fired))

    if not scored:
        cause = "healthy"
        probability = round(1.0 - stress, 4)
        fired = []
        action = CAUSES[cause]["action"]
    else:
        probability, cause, fired = max(scored, key=lambda item: item[0])
        action = CAUSES[cause]["action"]

    return {
        "top_cause": cause,
        "cause_probability": probability,
        "actions": [action],
        "explanation": {
            "signals": sorted(signals),
            "edges": fired,
            "stress": stress,
            "candidates": [
                {"cause": name, "probability": score} for score, name, _edges in sorted(scored, reverse=True)
            ],
        },
    }
