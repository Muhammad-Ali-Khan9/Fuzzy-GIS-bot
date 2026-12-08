# Precision agriculture prototype (farmland loan analysis DSS)

Local stack for **history-aware loan analysis on farm parcels**: multi-season NDVI/moisture → fuzzy cause → seasonal knowledge graph (FKG) → rule-based loan risk → deterministic USD loan offer (with / without interest) → **fact-locked** officer chat via Ollama.

Airflow loads parcels, computes NDVI, stores AgroMonitoring weather and soil in Postgres, and writes a fuzzy score. Martin serves the parcel tiles. TiTiler serves the NDVI raster. Ollama runs in Docker with `make start`. Postgres is the one you start.

This is a **grounded loan DSS**, not a GeoCredit-style default predictor: the LLM explains pinned risk and offer dollars; it must not invent new labels or amounts. Longer Sentinel-2 histories for evaluation can be pulled from the Copernicus Data Space Ecosystem (CDSE) with `scripts/cdse_openeo_ndvi_10k.py` (see below).

Sample fields sit near 31.43 N, 73.10 E. They are synthetic polygons, not a real cadastre. Farmland samples can also be built from OpenStreetMap landuse polygons across Pakistan (see Tech stack and Helper scripts below).

## Tech stack and third-party services

This prototype is a local stack: your Postgres stays on the host, Docker runs the map/tile/AI sidecars, Python owns the pipeline and fuzzy scoring, Go owns the query API, and Next.js owns the map + chat UI.

### Architecture at a glance

| Layer | Role | Primary tech |
|---|---|---|
| Map & chat UI | Parcel map, field workspace, diagnostic chat | Next.js 15, React 19, MapLibre GL, Turf.js |
| Query API | Parcels, Agro catalog, graph, chats, RAG + Ollama answers | Go 1.24, Fiber (fasthttp), `pgx` |
| Data pipeline | Schema, parcels, NDVI, weather, assessments, FKG, seasonal loan risk, RAG index | Python 3, `agri` package, Apache Airflow 2.10 |
| Database | Geometry, time series, assessments, embeddings, chat | PostgreSQL + PostGIS |
| Vector tiles | Serve `parcels` as MVT | Martin |
| Raster tiles | Preview / serve NDVI COG | TiTiler (GDAL) |
| Local LLM / embeddings | Narrative JSON answers and corpus vectors | Ollama |
| External field API | Weather, soil, NDVI history, UV, satellite scenes | AgroMonitoring (OpenWeather) |
| Multi-year NDVI (optional) | Cloud-masked Sentinel-2 L2A parcel time series for research / eval | CDSE openEO (`SENTINEL2_L2A`) |
| Basemap | Background map style and tiles | OpenFreeMap (Liberty style) |
| Parcel geometry source (optional) | OSM farmland polygons for Pakistan samples | Geofabrik / OpenStreetMap |
| Loan offer | Risk-capped USD principal + interest scenarios | Go `server/service/loan_offer.go` + `LOAN_*` env |

### Application runtimes

**Frontend (`web/`)**

- **Next.js 15** + **React 19** + **TypeScript** — app shell on port `3001`; proxies `/api/*` to the Go API
- **Tailwind CSS v4** operators in styles: `styles/theme.css` (`@import "tailwindcss"`, `@theme`, `@source`, `@layer`, `@utility`) and `styles/*.scss` (`@reference`, `@apply`, `@variant`, `@utility`) with **Nunito** (`next/font`). Note: the Tailwind entry file must stay `.css` because Sass would own `@import "tailwindcss"`.
- **MapLibre GL** — interactive map, parcel fill/outline, selection
- **Turf.js** (`@turf/bbox`, `@turf/boolean-point-in-polygon`, `@turf/helpers`) — click-in-polygon and fit-bounds; not used for topology analysis
- **OpenFreeMap** — basemap style `https://tiles.openfreemap.org/styles/liberty` (OSM-derived tiles; no Mapbox token)

**API (`server/`)**

- **Go 1.24** + **Fiber v2** (valyala/fasthttp) service on port `8000`
- **`github.com/jackc/pgx/v5`** — Postgres access
- **`github.com/joho/godotenv`** — loads `.env`
- Calls **Ollama** (`/api/chat` with a JSON `format` schema, `/api/embed` for RAG) and returns pinned/sanitized answers

**Pipeline (`agri/`, `airflow/`)**

- **Python 3** package installed with `pip install -e .`
- **Apache Airflow 2.10.5** — DAGs `precision_ag_pipeline` and `rag_index` (Compose image or a host venv)
- Key libraries: **psycopg**, **Shapely**, **rasterio**, **NumPy**, **SciPy**, **scikit-fuzzy**, **NetworkX**, **httpx**, **pyshp**, **python-dotenv**
- Optional for CDSE history pulls: **openeo** (install in the CDSE OpenEO kernel or locally; not required for the day-to-day Agro pipeline)
- Optional FastAPI/Uvicorn appear in `requirements.txt` for local helpers; the production-facing API for the map is the Go service

### Data stores and geospatial services

| Service | How it runs | Port / access | What it does here |
|---|---|---|---|
| **PostgreSQL + PostGIS** | Host-managed (not in Compose) | `DATABASE_URL` | Parcels, Agro time series, assessments, FKG nodes/edges, agronomy embeddings, chat threads |
| **Martin** | Docker `ghcr.io/maplibre/martin:2.0.0-beta.4` | `3000` | Vector tiles from PostGIS `parcels`; catalog at `/catalog` |
| **TiTiler** | Docker `ghcr.io/developmentseed/titiler` | `8081` → container `8080` | Cloud-Optimized GeoTIFF endpoints for NDVI preview/tiles (`./data` mounted read-only at `/data`) |
| **Ollama** | Docker `ollama/ollama` (GPU via `gpus: all` when NVIDIA/WSL2 is set up) | `11434` | Local chat models (`OLLAMA_LLM_MODELS` picker + `OLLAMA_LLM_MODEL` default) and embed model (`OLLAMA_EMBED_MODEL`, default `nomic-embed-text`) |
| **Airflow** | Docker `apache/airflow:2.10.5-python3.12` | `8080` | Triggers the same Python jobs as `python -m agri …` |

Postgres is intentionally outside Compose so Docker Desktop networking stays simple on Windows (`host.docker.internal` / `docker.for.win.localhost` for Martin and Airflow).

### Third-party APIs and data providers

**AgroMonitoring** ([api.agromonitoring.com](https://agromonitoring.com/) / OpenWeather Agro API)

- Auth: `AGROMONITORING_API_KEY` in `.env`
- Used by `agri/jobs/weather.py` to register parcel polygons and pull the catalog: current/forecast/history weather, soil, NDVI history, UV, accumulated temperature/precipitation, and satellite scene search + zonal stats
- Free-plan limits apply (some history endpoints may return errors; rows are still stored with `ok` false)
- Imagery PNG/GeoTIFF links remain remote URLs; the key is stripped before the Go API returns them to the UI

**OpenStreetMap / Geofabrik**

- Optional farmland sample build: Geofabrik Pakistan landuse shapefile → `scripts/build_farmland_sample.py` → `data/pakistan_farmland_sample.geojson` (`PARCELS_PATH`)
- Overpass pull for Punjab boxes: `scripts/fetch_pakistan_fields.py` → `data/pakistan_fields.geojson`
- OSM data is © OpenStreetMap contributors (ODbL). Geofabrik redistributes country extracts for offline use

**Copernicus Data Space Ecosystem (CDSE) / Sentinel-2**

- Optional multi-year **Sentinel-2 Level-2A** NDVI for parcel history and paper-scale evaluation
- Prefer **openEO** (`openeo.dataspace.copernicus.eu`) over bulk SAFE downloads or Creodias requester-pays S3
- Collection: `SENTINEL2_L2A` (BOA reflectance + SCL cloud/scene classes)
- Bands used: **B04** (red), **B08** (NIR), **SCL** → cloud-masked NDVI = `(B08 − B04) / (B08 + B04)`, zonal mean per polygon
- Script: `scripts/cdse_openeo_ndvi_10k.py` (targets ~10k parcel-date rows by default)
- Requires a CDSE account; JupyterLab may need a one-time access request ([JupyterHub](https://jupyterhub.dataspace.copernicus.eu/))
- CDSE S3 (`eodata.dataspace.copernicus.eu`, provider-pays) is an alternate file-access path; not required if openEO jobs succeed

**OpenFreeMap**

- Public basemap styles/tiles for MapLibre; no API key in this repo
- Used only as the visual basemap under Martin parcel layers and TiTiler overlays

### Local AI models (via Ollama)

| Model env | Default | Purpose |
|---|---|---|
| `OLLAMA_LLM_MODEL` | `llama3.2:3b` | Default chat model when the UI does not send `model` |
| `OLLAMA_LLM_MODELS` | `llama3.2:3b,qwen3:4b,phi4-mini,gemma4:e4b` | Allowlist for the chat model picker (`GET /api/models`, `POST /api/query` body field `model`) |
| `OLLAMA_EMBED_MODEL` | `nomic-embed-text` | Embeds `data/corpus` into `agronomy_chunks` and embeds query text for cause-aware RAG (not in the chat picker) |

| Chat model | Typical use on ~4 GB GPUs |
|---|---|
| `llama3.2:3b` | Fast answers; light VRAM |
| `qwen3:4b` | Strong structured JSON / instruction following |
| `phi4-mini` | Sharper reasoning when notes conflict |
| `gemma4:e4b` | Richer extraction; keep prompts short |

`make start` / `make ollama` starts the Ollama container and pulls every model in `OLLAMA_LLM_MODELS` plus `OLLAMA_EMBED_MODEL` (already-pulled models are skipped quickly). Use `make models` to pull without restarting the rest of the stack. Models still marked unavailable in the UI are allowlisted but not installed yet. The Go API sets a JSON `format` schema and caps generation (`num_ctx` 2048 / `num_predict` 256) so small local models stay structured.

**Ollama GPU (Docker Desktop on Windows):** the `ollama` service requests `gpus: all`. You need an NVIDIA GPU, current Game Ready/Studio drivers with WSL support, and Docker Desktop using the **WSL 2** engine. After `docker compose up -d --force-recreate ollama`, logs should show a non-zero `total_vram` (not `library=cpu` only). If VRAM stays `0 B`, fix Docker GPU passthrough or run Ollama on the Windows host instead.

### Geospatial and scoring libraries (Python)

| Library | Use |
|---|---|
| **Shapely** | Geometry load/validate when ingesting GeoJSON parcels |
| **rasterio** + **NumPy** | Zonal NDVI from sample / COG rasters |
| **pyshp** | Read Geofabrik `.shp` when building the Pakistan farmland sample |
| **scikit-fuzzy** + **SciPy** | Membership functions and cause scoring in `agri/fuzzy_engine.py` |
| **NetworkX** | Cause-graph style relationships feeding assessments / FKG sync |
| **httpx** | AgroMonitoring and Ollama HTTP clients from the pipeline |

### What is *not* a third-party cloud dependency

- No hosted LLM API (OpenAI, Anthropic, etc.) — narrative and embeddings are local Ollama
- No Mapbox / Google Maps token — MapLibre + OpenFreeMap
- No managed vector DB — embeddings live in Postgres (`agronomy_chunks.embedding`)
- No cloud warehouse — all operational state is in your local PostGIS database

### Default local ports

| Port | Service |
|---|---|
| `3001` | Next.js map / chat |
| `8000` | Go API |
| `3000` | Martin vector tiles |
| `8081` | TiTiler |
| `8080` | Airflow UI |
| `11434` | Ollama |
| `5432` | PostgreSQL (host) |

`make start` brings up Compose services, the Go API, Next.js, and Ollama (including a pull of all configured chat/embed models). The Makefile picks the host helper by OS: PowerShell (`scripts/services.ps1`) on Windows, `zsh scripts/services.sh` on macOS, and `bash scripts/services.sh` on Linux. Postgres remains a separate process you start yourself.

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

## Helper scripts

| Script | Purpose |
|---|---|
| `scripts/make_sample_ndvi.py` | Build a local sample NDVI GeoTIFF from `data/parcels.geojson` for TiTiler / zonal demos |
| `scripts/build_farmland_sample.py` | Sample OSM farmland polygons from a Geofabrik Pakistan landuse shapefile into `data/pakistan_farmland_sample.geojson` |
| `scripts/fetch_pakistan_fields.py` | Overpass API pull of farmland/orchard ways in fixed Punjab bboxes → `data/pakistan_fields.geojson` |
| `scripts/cdse_openeo_ndvi_10k.py` | CDSE openEO batch: Sentinel-2 L2A cloud-masked NDVI time series for many parcels (~10k rows default) |
| `scripts/services.ps1` / `scripts/services.sh` | Host helpers used by `make start` / `make stop` |
| `scripts/start_airflow.sh` | Convenience Airflow host bootstrap on Unix |

Point `PARCELS_PATH` in `.env` at whichever GeoJSON you want the pipeline to load (for example `data/pakistan_farmland_sample.geojson`).

## Multi-year Sentinel-2 NDVI via CDSE openEO

Use this when AgroMonitoring’s short NDVI history is not enough for **seasonal loan-risk / FKG evaluation**. The goal is a table of parcel-date NDVI means, not terabytes of SAFE archives.

### What “~10k rows” means

Default sizing in `scripts/cdse_openeo_ndvi_10k.py`:

| Dimension | Default | Role |
|---|---|---|
| Fields | first **100** polygons in the GeoJSON | `--max-fields` |
| Years | **2019-01-01 → 2023-12-31** (5 years) | `--start` / `--end` |
| Usable dates / year | **~20** after SCL cloud mask (estimate) | `--dates-per-year` (dry-run only) |
| Expected rows | **~100 × 5 × 20 ≈ 10,000** | actual count varies with clouds and AOI |

Output CSV default: `data/ndvi_s2_l2a_10k.csv`. Map into `ndvi_observations` with `source = 'sentinel2_l2a'` (parcel ids must match `parcels.id`).

### Prerequisites

1. CDSE account at [dataspace.copernicus.eu](https://dataspace.copernicus.eu/)
2. JupyterLab access if you run on CDSE ([request once](https://documentation.dataspace.copernicus.eu/Applications/JupyterHub.html); often ~2 business days) → [jupyterhub.dataspace.copernicus.eu](https://jupyterhub.dataspace.copernicus.eu/)
3. A GeoJSON **FeatureCollection** in EPSG:4326 with polygon/multipolygon geometries and `id` or `parcel_id` properties
4. Python with `openeo` (preinstalled on the CDSE **OpenEO** kernel; locally `pip install openeo`)

### Recommended collection

Use **Sentinel-2 Level-2A** only for this path (`SENTINEL2_L2A` in openEO):

- Orthorectified **BOA** surface reflectance
- **SCL** scene classification for clouds / shadows
- Compute NDVI from B04 + B08; keep SCL classes 4/5/6/7 (veg / bare / water / unclassified) by default

Skip for this workflow: Sentinel-1, Sentinel-3/5P, European CLC products. Optional later: S2 Global Mosaics or coarse CLMS 300 m NDVI as a cross-check only.

### Prefer openEO over S3

| Access | When to use |
|---|---|
| **openEO** (this script) | Zonal NDVI for many parcels / years — CDSE computes, you download CSV |
| **CDSE S3** `eodata.dataspace.copernicus.eu` | DIY band/COG reads; provider-pays; more ops work |
| **Creodias S3** `eodata.cloudferro.com` | Avoid for this prototype (requester-pays) |

### Commands

Dry-run sizing (no login):

```powershell
python scripts\cdse_openeo_ndvi_10k.py --geojson data\pakistan_farmland_sample.geojson --dry-run
```

Smoke test (OIDC browser login, one seasonal GeoTIFF for the parcel bbox):

```powershell
python scripts\cdse_openeo_ndvi_10k.py --geojson data\pakistan_farmland_sample.geojson --smoke
```

Full ~10k batch job (OIDC login, then `create_job` / `start_and_wait`, CSV download):

```powershell
python scripts\cdse_openeo_ndvi_10k.py --geojson data\pakistan_farmland_sample.geojson
```

Tune toward ~10k if your estimate drifts:

```powershell
python scripts\cdse_openeo_ndvi_10k.py --geojson data\pakistan_fields.geojson --max-fields 80 --start 2020-01-01 --end 2024-12-31 --out data\ndvi_s2_l2a_10k.csv
```

On CDSE Jupyter: upload the script + GeoJSON, pick the **OpenEO** kernel (or Small server + `openeo`), run the same commands. The first `authenticate_oidc()` prints a URL — open it, sign in with your CDSE account, then return to the notebook/terminal.

### After the CSV lands

1. Ensure parcel ids in the CSV match rows in `parcels`
2. Insert into `ndvi_observations` (`parcel_id`, `obs_date`, `ndvi_mean`, `source = 'sentinel2_l2a'`)
3. Refresh seasons and risk: `python -m agri risk` (then `python -m agri fkg` if graph edges should follow)
4. Use `sql/005_loan_risk_queries.sql` and history ablation (full history vs current-only) for evaluation

Scale later (not the default script): ~500 fields × ~8 years × ~20–25 dates ≈ **~100k** rows — run year or tile batches with the same script flags.

### Loan offer (USD)

After risk is available, the Go API attaches a deterministic **loan offer** from parcel `area_ha` × configured USD/ha × risk capacity (`server/service/loan_offer.go`). Configure via env (see `server/config/config.go`): `LOAN_USD_PER_HA` (default 650), `LOAN_ANNUAL_INTEREST` (default 0.12), `LOAN_SEASON_YEAR_FRACTION` (default 0.5). Chat and the assessment panel show safe principal and with-interest totals; the LLM is instructed to copy those numbers, not invent new ones.

## Run the workflow

The DAG `precision_ag_pipeline` is the run. It applies the schema, loads `data/parcels.geojson`, writes zonal NDVI, stores the AgroMonitoring catalog for each parcel, writes `parcel_assessments`, syncs the fuzzy knowledge graph (`fkg_nodes` / `fkg_edges`: seasonal `EXPERIENCED_STRESS`, `HAS_CAUSE`, `HAS_RISK`, `HAS_NDVI_TREND`, `GROWS`, widened `ADJACENT_TO`, and `NEAR_STRESS`), then rebuilds seasonal history and rule-based loan-risk scores (`parcel_season_history` / `parcel_loan_risk`). `rag_index` embeds `data/corpus` with Ollama. Neither DAG has a schedule, so nothing calls the API until you trigger it. `GET /api/parcels/{id}/graph` returns that parcel’s triples. `GET /api/parcels/{id}/risk` returns seasonal history plus the history-based risk label. `python -m agri fkg` and `python -m agri risk` refresh those pieces without a full pipeline. Run `risk` before `fkg` when loan-risk tables changed so `HAS_RISK` / `HAS_NDVI_TREND` stay current.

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
python -m agri risk
```

Example evaluation SQL (all commented) lives in `sql/005_loan_risk_queries.sql`. After `python -m agri risk`, uncomment and run those queries in pgAdmin or `psql` for portfolio counts, NDVI trends, expert-vs-rule correlation, and case studies.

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
3. `knowledge_graph`: triples from `fkg_edges` (`EXPERIENCED_STRESS`, `HAS_CAUSE`, `HAS_RISK`, `HAS_NDVI_TREND`, `GROWS`, `ADJACENT_TO`, `NEAR_STRESS`); the chat prompt keeps up to 14 prioritized triples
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

Defined in `sql/001_init.sql` plus later files such as `sql/002_chat_threads.sql`, `sql/003_fkg.sql`, and `sql/004_loan_risk.sql`. Run `python -m agri init-db` to apply every `sql/*.sql` file in order. Each write inserts a new row with its timestamp. The map and the score read the newest row. `agronomy_chunks` is not tied to a parcel. Chat history lives in `chat_threads` / `chat_messages`. Seasonal aggregates and rule-based loan risk live in `parcel_season_history` / `parcel_loan_risk` (optional `expert_risk` 1–5 for paper labels). Child rows cascade when a parcel or thread is deleted.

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
    parcels ||--o{ parcel_season_history : has
    parcels ||--o| parcel_loan_risk : has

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
| `ndvi_observations` | zonal mean of `data/ndvi_sample.tif`, AgroMonitoring NDVI history/means, and optional CDSE Sentinel-2 L2A series (`source = 'sentinel2_l2a'`) from `scripts/cdse_openeo_ndvi_10k.py` |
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
| `fkg_edges` | Triples: EXPERIENCED_STRESS, HAS_CAUSE, HAS_RISK, HAS_NDVI_TREND, GROWS, ADJACENT_TO, NEAR_STRESS, … |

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

`POST /api/query` does not ask Ollama to diagnose from scratch. It asks Ollama to explain the stored assessment and the history-based loan risk using:

- the pinned assessment
- the pinned `loan_risk` row (label, score, rule, stressed seasons, streak, NDVI trend)
- the deterministic `loan_offer` (USD principal, with/without interest, recovery seasons) when area and risk are available
- seasonal history aggregates
- the parcel's dated API history
- the parcel knowledge graph
- cause-aligned agronomy notes

The API then pins key fields again after the model returns:

- `answer.diagnosis = assessment.top_cause`
- `answer.confidence = assessment.cause_probability`
- `answer.action = assessment.actions[0]` when available
- `answer.loan_risk_label` / `answer.loan_risk_score` from `parcel_loan_risk`
- loan dollar amounts stay tied to `loan_offer` (grounded officer brief; no invented principals)

This double pinning matters because users ask in generic language. A farmer or loan officer may type "What is wrong?" or "What should be done?" rather than "Does the moisture index support water stress?" The backend therefore has to keep the explanation aligned even when the wording is vague. Risk narrative stays pinned to the rule score the same way diagnosis stays pinned to fuzzy assessment.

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
