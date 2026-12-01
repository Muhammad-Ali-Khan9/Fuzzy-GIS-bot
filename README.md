# Precision agriculture prototype

Airflow loads parcels, computes NDVI, stores AgroMonitoring weather and soil in Postgres, and writes a fuzzy score. Martin serves the parcel tiles. TiTiler serves the NDVI raster. Ollama runs in Docker with `make start`. Postgres is the one you start.

Sample fields sit near 31.43 N, 73.10 E. They are synthetic polygons, not a real cadastre.

## What you connect

1. Create a database and enable PostGIS. The pipeline user needs to be able to create tables in it.

```sql
CREATE DATABASE agri;
\c agri
CREATE EXTENSION postgis;
```

2. Copy the env file and point `DATABASE_URL` at that database.

```powershell
cd "d:\Dr Khurram research\prototype"
copy .env.example .env
```

`MARTIN_DATABASE_URL` is the same database as seen from Docker. On Docker Desktop for Windows that host name is `host.docker.internal`. If Martin cannot resolve it, use `docker.for.win.localhost`. If Postgres refuses the container, allow the Docker subnet in `pg_hba.conf` and listen beyond localhost.

3. Put your AgroMonitoring key in `AGROMONITORING_API_KEY`. Leave it blank until you want weather and soil stored. The request is `fetch_agromonitoring()` in `agri/jobs/weather.py`.

That call registers each parcel at `https://api.agromonitoring.com/agro/1.0/polygons`, then reads the catalog below. Soil moisture comes back as m3/m3. It is scaled onto `moisture_index` (0 to 1, with 0.45 m3/m3 treated as saturated) and stored beside the raw JSON in `weather_observations.payload`. A polygon must be between 1 and 3000 hectares.

Each call inserts the raw JSON in `agro_products`, then copies the fields into their own tables: NDVI, soil, weather, UV, accumulated temperature, accumulated precipitation, and satellite scenes. Scene statistics and image URLs go in `satellite_stats` and `satellite_assets`. Current soil also inserts `weather_observations`. Nothing is overwritten. `GET /api/parcels/{id}/agro` on the Go API returns every stored call. The map and the fuzzy score use the newest `loaded_at`. PNG and GeoTIFF files stay as URLs, with the API key removed.

| Product | Request |
|---|---|
| Polygon | `GET /polygons/{id}` |
| Satellite imagery | `GET /image/search` for the last 60 days, plus zonal stats for every scene |
| NDVI history | `GET /ndvi/history` for the last 60 days. Every date is written to `ndvi_observations`, and every acquisition is a row in `agro_readings` |
| Weather | current `GET /weather`, forecast `GET /weather/forecast`, history `GET /weather/history` |
| Accumulated parameters | temperature above 10°C and precipitation, last 30 days |
| Soil | current `GET /soil` and `GET /soil/history` |
| UV index | current `GET /uvi`, forecast `GET /uvi/forecast`, history `GET /uvi/history` |

Historical weather and historical soil are not included on the AgroMonitoring free plan. Those rows are still written, with `ok` false and the API message in the payload.

## Install

```powershell
python -m venv .venv
.\.venv\Scripts\Activate.ps1
pip install -e .
python scripts\make_sample_ndvi.py
```

## Run the workflow

The DAG `precision_ag_pipeline` is the run. It applies the schema, loads `data/parcels.geojson`, writes zonal NDVI, stores the AgroMonitoring catalog for each parcel, writes `parcel_assessments`, then syncs the fuzzy knowledge graph (`fkg_nodes` / `fkg_edges`: `EXPERIENCED_STRESS` and `ADJACENT_TO`). `rag_index` embeds `data/corpus` with Ollama. Neither DAG has a schedule, so nothing calls the API until you trigger it. `GET /api/parcels/{id}/graph` returns that parcel’s triples. `python -m agri fkg` refreshes the graph without a full pipeline.

```powershell
$env:AIRFLOW_HOME = "d:\Dr Khurram research\prototype\.airflow"
$env:AIRFLOW__CORE__DAGS_FOLDER = "d:\Dr Khurram research\prototype\airflow\dags"
$env:AIRFLOW__CORE__LOAD_EXAMPLES = "false"
$env:AIRFLOW__CORE__EXECUTOR = "SequentialExecutor"
$env:PYTHONPATH = "d:\Dr Khurram research\prototype"
pip install "apache-airflow==2.10.5" --constraint "https://raw.githubusercontent.com/apache/airflow/constraints-2.10.5/constraints-3.12.txt"
airflow standalone
```

Use the constraints file that matches your Python version. Airflow 2.10 publishes constraints through Python 3.12. This machine's pipeline venv is fine on 3.13; if `python --version` is 3.13, create a second virtualenv with Python 3.12 for Airflow only, and point `PYTHONPATH` at this folder so the DAGs import `agri`.

In the Airflow UI, trigger `precision_ag_pipeline`, then `rag_index`.

If the key is empty, the weather tasks skip and the assessment still runs, using moisture 0.5. After you add the key, trigger the pipeline again. Weather rows are inserted again on the next run. They are not replaced.

The same functions can be run without the scheduler:

```powershell
python -m agri check
python -m agri pipeline
python -m agri index
python -m agri weather
python -m agri assess
```

## Tiles and the map

`docker compose up -d` starts Martin on port 3000, TiTiler on port 8081, Airflow on port 8080, and Ollama on port 11434. Postgres stays outside Compose. Start it yourself. Start Martin and TiTiler after the `parcels` table exists. Martin reads the table list at startup, so restart it if you created the table later.

```powershell
make start
```

That starts Martin, TiTiler, Airflow, Ollama, the Go API, and the map. `make stop` stops them. Postgres stays outside Make. The same pieces can be started one at a time:

```powershell
docker compose up -d
cd server
go run ./cmd
cd ..\web
npm install
npm run dev
```

The map is the Next.js app at http://127.0.0.1:3001. Port 3000 stays with Martin. The page calls `/api/*` on itself, and Next.js proxies those calls to the Go API at http://127.0.0.1:8000. Set `API_URL` in `web` if it is not on port 8000. Airflow is the Docker service on http://127.0.0.1:8080 and does not serve this API.

- Martin: http://localhost:3000/catalog
- TiTiler preview: http://localhost:8081/cog/preview.png?rescale=0,1&colormap_name=rdylgn&url=file:///data/ndvi_sample.tif

A click is tested with Turf against the parcel polygon, then the page asks `POST /api/query`. The Go API builds one prompt block for Ollama from four sources:

1. `assessment`: the newest fuzzy result from `parcel_assessments`
2. `field_history`: stored weather and moisture snapshots in timestamp order
3. `knowledge_graph`: triples from `fkg_edges`, currently `EXPERIENCED_STRESS` and `ADJACENT_TO`
4. `notes`: retrieved agronomy notes from `agronomy_chunks`

The confidence shown is copied from `cause_probability`. The diagnosis is copied from `top_cause`. The action is pinned to the fuzzy assessment action when one exists.

The retrieval step is cause-aware. It embeds `top_cause + question`, scores every agronomy chunk, and prefers notes whose `cause` exactly matches the pinned assessment cause. If one or more matching-cause notes exist, only those notes are sent to Ollama. Contradictory notes are excluded from the prompt in that case. This keeps generic user questions such as "what's wrong with this field?" or "what should I do?" from pulling in the wrong treatment just because the wording overlaps another note.

If no note exists for the pinned cause, the API falls back to the best semantic matches from the corpus. The prompt tells Ollama to treat non-matching notes as contradictory background, not as support for the answer. In that fallback case the model should say that the notes do not support the cause, while still keeping the assessment diagnosis, confidence, and action.

In short, Ollama explains the assessment. It does not get to replace the cause or the recommended action. The API also sanitizes the returned narrative so invented past operations and fragment evidence do not reach the chat UI.

Example:

- Fuzzy assessment says `water_stress`
- The field question is generic, such as "Why does this parcel look bad?"
- Both `water_stress.md` and `waterlogging.md` may embed closely to that wording
- The API still sends only `water_stress` notes when that cause is pinned
- Ollama can use the stored NDVI, moisture, API history, and graph facts to explain the diagnosis, but should not switch the narrative to waterlogging

## Schema

Defined in `sql/001_init.sql` plus later files such as `sql/002_chat_threads.sql`. Run `python -m agri init-db` to apply every `sql/*.sql` file in order. Each write inserts a new row with its timestamp. The map and the score read the newest row. `agronomy_chunks` is not tied to a parcel. Chat history lives in `chat_threads` / `chat_messages`. Child rows cascade when a parcel or thread is deleted.

```mermaid
erDiagram
    parcels ||--o{ ndvi_observations : has
    parcels ||--o{ weather_observations : has
    parcels ||--o{ agro_products : has
    parcels ||--o{ ndvi_readings : has
    parcels ||--o{ soil_readings : has
    parcels ||--o{ weather_readings : has
    parcels ||--o{ uvi_readings : has
    parcels ||--o{ accumulated_temperature : has
    parcels ||--o{ accumulated_precipitation : has
    parcels ||--o{ satellite_scenes : has
    satellite_scenes ||--o{ satellite_stats : has
    satellite_scenes ||--o{ satellite_assets : has
    parcels ||--o| parcel_assessments : has

    parcels {
        text id PK
        text name
        text crop
        geometry geom
        text agro_polygon_id
        float area_ha
        float center_lon
        float center_lat
    }
    ndvi_observations {
        text parcel_id PK,FK
        date obs_date PK
        text source PK
        timestamptz loaded_at PK
        float ndvi_mean
        text cog_path
    }
    weather_observations {
        text parcel_id PK,FK
        timestamptz observed_at PK
        text source PK
        timestamptz loaded_at PK
        float latitude
        float longitude
        float temp_c
        float humidity_pct
        float wind_speed_ms
        float clouds_pct
        float rain_1h_mm
        text weather_main
        text weather_description
        float moisture_index
        jsonb payload
    }
    agro_products {
        text parcel_id PK,FK
        text product PK
        timestamptz loaded_at PK
        timestamptz observed_at
        boolean ok
        jsonb payload
    }
    ndvi_readings {
        bigint id PK
        text parcel_id FK
        timestamptz observed_at
        text satellite
        float mean
        float min_value
        float max_value
        float std
    }
    soil_readings {
        bigint id PK
        text parcel_id FK
        timestamptz observed_at
        text kind
        float moisture_m3
        float t0_c
        float t10_c
    }
    weather_readings {
        bigint id PK
        text parcel_id FK
        timestamptz observed_at
        text kind
        float temp_c
        float humidity_pct
        float rain_1h_mm
        float rain_3h_mm
    }
    uvi_readings {
        bigint id PK
        text parcel_id FK
        timestamptz observed_at
        text kind
        float uvi
    }
    accumulated_temperature {
        bigint id PK
        text parcel_id FK
        timestamptz observed_at
        float temp
        int sample_count
    }
    accumulated_precipitation {
        bigint id PK
        text parcel_id FK
        timestamptz observed_at
        float rain_mm
        int sample_count
    }
    satellite_scenes {
        bigint id PK
        text parcel_id FK
        timestamptz observed_at
        text satellite
        float clouds
        float coverage
    }
    satellite_stats {
        bigint id PK
        bigint scene_id FK
        text index_name
        float mean
        float min_value
        float max_value
        float std
    }
    satellite_assets {
        bigint id PK
        bigint scene_id FK
        text group_name
        text name
        text url
    }
    parcel_assessments {
        text parcel_id PK,FK
        timestamptz assessed_at PK
        float ndvi
        float moisture
        float stress
        text top_cause
        float cause_probability
        jsonb actions
        jsonb explanation
    }
    agronomy_chunks {
        text id PK
        timestamptz indexed_at PK
        text cause
        text source_file
        text body
        float8_array embedding
    }
```

| Table | Written by |
|---|---|
| `parcels` | geospatial load |
| `ndvi_observations` | zonal mean of `data/ndvi_sample.tif`, or the latest AgroMonitoring NDVI mean |
| `weather_observations` | one full current weather and soil body per API call |
| `agro_products` | one full body per product per API call: polygon, satellite, NDVI history, weather, accumulated temperature and precipitation, soil, and UV |
| `ndvi_readings` | each NDVI acquisition: mean, min, max, median, std, quartiles, clouds |
| `soil_readings` | each soil reading: moisture and temperature at the surface and at 10 cm |
| `weather_readings` | each current, history, and forecast hour |
| `uvi_readings` | each current, history, and forecast UV index |
| `accumulated_temperature` | daily accumulated temperature |
| `accumulated_precipitation` | daily accumulated rain |
| `satellite_scenes` | each satellite scene |
| `satellite_stats` | zonal statistics for each index on a scene |
| `satellite_assets` | image, tile, and GeoTIFF URLs for a scene |
| `parcel_assessments` | scikit-fuzzy score and the cause graph |
| `agronomy_chunks` | Ollama embeddings of `data/corpus`; each chunk has a `cause` tag used to keep retrieval aligned with the fuzzy diagnosis |
| `chat_threads` | Field diagnostic chat sessions |
| `chat_messages` | Messages inside each chat thread |
| `fkg_nodes` | Knowledge-graph nodes (Parcel, CropSeason, …) |
| `fkg_edges` | Triples: EXPERIENCED_STRESS, ADJACENT_TO, … |

## Diagnosis and answer flow

The parcel card and chat answer are assembled in two stages:

1. Deterministic scoring in Python
2. Constrained explanation in Go with Ollama

### 1. Deterministic scoring

`agri/fuzzy_engine.py` converts the latest parcel signals into one pinned cause and one pinned action.

- NDVI below `0.40` sets the `low_ndvi` signal
- Moisture below `0.35` sets `dry_surface`
- Moisture above `0.75` sets `wet_surface`
- Temperature at or above `36 C` sets `high_temperature`

Those signals fire weighted cause edges such as:

- `low_ndvi` + `dry_surface` -> `water_stress`
- `low_ndvi` + `wet_surface` -> `waterlogging`
- `low_ndvi` + `adequate_moisture` -> `nitrogen_deficiency`

The winning cause becomes:

- `top_cause`
- `cause_probability`
- `actions[0]`

Those fields are stored in `parcel_assessments` and treated as authoritative by the API.

### 2. Constrained explanation

`POST /api/query` does not ask Ollama to diagnose from scratch. It asks Ollama to explain the stored assessment using:

- the pinned assessment
- the parcel's dated API history
- the parcel knowledge graph
- cause-aligned agronomy notes

The API then pins key fields again after the model returns:

- `answer.diagnosis = assessment.top_cause`
- `answer.confidence = assessment.cause_probability`
- `answer.action = assessment.actions[0]` when available

This double pinning matters because users ask in generic language. A farmer or loan officer may type "What is wrong?" or "What should be done?" rather than "Does the moisture index support water stress?" The backend therefore has to keep the explanation aligned even when the wording is vague.

The Ollama JSON schema also asks for display fields:

- `summary`: plain-language answer to the question, such as stressed versus okay
- `reason`: why the pinned cause fits the numbers
- `history`: what changed across stored timestamps
- `evidence`: complete sentences, not fragments
- `note_alignment`: whether the retrieved notes support the pinned cause

### Why the retrieval guard exists

Without cause-aware filtering, generic text can retrieve the wrong agronomy note. For example:

- `water_stress.md` says low NDVI with a dry surface means the canopy is short of water
- `waterlogging.md` says low NDVI with a wet surface means the roots are short of air

Both notes talk about yellowing, poor growth, and low NDVI, so a plain vector search can rank them very closely. If the wrong note enters the prompt, the model can produce a contradictory answer such as:

- header says irrigate
- body says pause irrigation

The retrieval guard prevents that by keeping the note set aligned with the fuzzy cause whenever a matching note exists.

### Narrative hardening

Cause-aligned notes still leave room for wording failures. Small local models can twist a recommendation such as "Irrigate within 48 hours" into a fake past event such as "Irrigated 48 hours ago", or promote a side warning like salt stress into the main diagnosis.

The API therefore hardens the narrative in two layers:

1. The system prompt is structured into Role, Context, Output fields, Tone, Guardrails, and Examples. It tells the model to explain the pinned assessment, keep advice only in `action`, and write `reason` from NDVI and moisture only. Short good/bad examples show the expected shape for stressed and healthy parcels.
2. After Ollama returns, Go sanitizes the answer:
   - drops evidence fragments such as `low NDVI` or `surface dry`, clarifying questions such as "please provide more information", and ungrounded evidence lines; falls back to NDVI/moisture sentences when needed
   - removes claims that irrigation, fertilizer, spraying, or inspection already happened unless that event is in `field_history`
   - rewrites `reason` when it drifts to a different cause name, contains action verbs such as irrigate/immediately, quotes note symptoms instead of numbers, or adds extra diseases such as root rot or salt stress; a valid reason must cite both NDVI and moisture
   - rewrites `summary` unless it answers stressed versus okay in plain language; action-style summaries such as "water today" are replaced
   - rewrites bare `history` labels such as `Kharif_2026`, and invented history claims such as "machine learning model…", into a grounded sentence using the graph season when available
   - rewrites fragment `note_alignment` values such as `parcel:PK02` into a clear support sentence
   - drops bare labels from `evidence`
   - fills missing `summary`, `reason`, `history`, `note_alignment`, or `evidence` from the pinned assessment and graph when needed

This keeps the chat answer readable for generic questions while preserving the fuzzy diagnosis and action as the source of truth. Better prompt structure improves the first draft; Go pinning and sanitizing keep the final answer safe when the local model still drifts.
