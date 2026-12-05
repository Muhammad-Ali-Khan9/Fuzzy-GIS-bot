package router

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"time"

	"agri-api/config"
	"agri-api/service"
)

func New(cfg config.Settings, svc *service.Service) http.Handler {
	mux := http.NewServeMux()
	staticDir := filepath.Join(cfg.Root, "api", "static")
	mux.Handle("GET /static/", http.StripPrefix("/static/", http.FileServer(http.Dir(staticDir))))
	mux.HandleFunc("GET /", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		http.ServeFile(w, r, filepath.Join(staticDir, "index.html"))
	})
	mux.HandleFunc("GET /api/config", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{
			"martin":  cfg.MartinPublicURL,
			"titiler": cfg.TitilerPublicURL,
			"cog_url": cfg.CogInternalURL,
			"center":  []float64{73.097, 31.429},
			"zoom":    14,
		})
	})
	mux.HandleFunc("GET /api/models", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, svc.ListChatModels(r.Context()))
	})
	mux.HandleFunc("GET /api/parcels", func(w http.ResponseWriter, r *http.Request) {
		body, err := svc.Parcels(r.Context())
		if err != nil {
			writeDetail(w, http.StatusServiceUnavailable, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, body)
	})
	mux.HandleFunc("GET /api/parcels/{parcel_id}/agro", func(w http.ResponseWriter, r *http.Request) {
		body, err := svc.Products(r.Context(), r.PathValue("parcel_id"))
		if errors.Is(err, service.ErrUnknownParcel) {
			writeDetail(w, http.StatusNotFound, "Unknown parcel")
			return
		}
		if err != nil {
			writeDetail(w, http.StatusServiceUnavailable, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, body)
	})
	mux.HandleFunc("GET /api/parcels/{parcel_id}/graph", func(w http.ResponseWriter, r *http.Request) {
		body, err := svc.ParcelGraph(r.Context(), r.PathValue("parcel_id"))
		if errors.Is(err, service.ErrUnknownParcel) {
			writeDetail(w, http.StatusNotFound, "Unknown parcel")
			return
		}
		if err != nil {
			writeDetail(w, http.StatusServiceUnavailable, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, body)
	})
	mux.HandleFunc("GET /api/parcels/{parcel_id}/risk", func(w http.ResponseWriter, r *http.Request) {
		body, err := svc.ParcelRisk(r.Context(), r.PathValue("parcel_id"))
		if errors.Is(err, service.ErrUnknownParcel) {
			writeDetail(w, http.StatusNotFound, "Unknown parcel")
			return
		}
		if err != nil {
			writeDetail(w, http.StatusServiceUnavailable, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, body)
	})
	mux.HandleFunc("GET /api/chats", func(w http.ResponseWriter, r *http.Request) {
		body, err := svc.ListChats(r.Context())
		if err != nil {
			writeDetail(w, http.StatusServiceUnavailable, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"threads": body})
	})
	mux.HandleFunc("GET /api/chats/{chat_id}", func(w http.ResponseWriter, r *http.Request) {
		body, err := svc.GetChat(r.Context(), r.PathValue("chat_id"))
		if errors.Is(err, service.ErrUnknownChat) {
			writeDetail(w, http.StatusNotFound, "Unknown chat")
			return
		}
		if err != nil {
			writeDetail(w, http.StatusServiceUnavailable, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, body)
	})
	mux.HandleFunc("POST /api/chats", func(w http.ResponseWriter, r *http.Request) {
		raw, err := readBody(r)
		if err != nil {
			writeDetail(w, http.StatusBadRequest, "Expected JSON chat thread")
			return
		}
		body, err := svc.SaveChat(r.Context(), raw)
		if err != nil {
			writeDetail(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusCreated, body)
	})
	mux.HandleFunc("PUT /api/chats/{chat_id}", func(w http.ResponseWriter, r *http.Request) {
		raw, err := readBody(r)
		if err != nil {
			writeDetail(w, http.StatusBadRequest, "Expected JSON chat thread")
			return
		}
		var probe map[string]any
		if err := json.Unmarshal(raw, &probe); err != nil {
			writeDetail(w, http.StatusBadRequest, "Expected JSON chat thread")
			return
		}
		if id, _ := probe["id"].(string); id != "" && id != r.PathValue("chat_id") {
			writeDetail(w, http.StatusBadRequest, "chat id mismatch")
			return
		}
		if _, ok := probe["id"]; !ok {
			probe["id"] = r.PathValue("chat_id")
			raw, _ = json.Marshal(probe)
		}
		body, err := svc.SaveChat(r.Context(), raw)
		if err != nil {
			writeDetail(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, body)
	})
	mux.HandleFunc("DELETE /api/chats/{chat_id}", func(w http.ResponseWriter, r *http.Request) {
		err := svc.DeleteChat(r.Context(), r.PathValue("chat_id"))
		if errors.Is(err, service.ErrUnknownChat) {
			writeDetail(w, http.StatusNotFound, "Unknown chat")
			return
		}
		if err != nil {
			writeDetail(w, http.StatusServiceUnavailable, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	})
	mux.HandleFunc("POST /api/query", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			ParcelID string `json:"parcel_id"`
			Question string `json:"question"`
			Model    string `json:"model"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeDetail(w, http.StatusBadRequest, "Expected JSON with parcel_id")
			return
		}
		question := strings.TrimSpace(body.Question)
		if question == "" {
			question = "What should be done on this parcel?"
		}
		if strings.TrimSpace(body.ParcelID) == "" {
			writeDetail(w, http.StatusBadRequest, "parcel_id is required")
			return
		}
		result, err := svc.Answer(r.Context(), body.ParcelID, question, body.Model)
		if err != nil && (errors.Is(err, context.Canceled) || errors.Is(r.Context().Err(), context.Canceled)) {
			// Client aborted (UI Cancel); nothing useful to write back.
			return
		}
		if err != nil && strings.Contains(err.Error(), "OLLAMA_LLM_MODELS") {
			writeDetail(w, http.StatusBadRequest, err.Error())
			return
		}
		var missing service.NoAssessmentError
		if errors.As(err, &missing) {
			writeDetail(w, http.StatusConflict, missing.Error())
			return
		}
		if errors.Is(err, service.ErrUnknownParcel) {
			writeDetail(w, http.StatusNotFound, "Unknown parcel")
			return
		}
		if err != nil {
			writeDetail(w, http.StatusServiceUnavailable, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, result)
	})
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) {
		database := "ok"
		pingCtx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
		defer cancel()
		if err := svc.Ping(pingCtx); err != nil {
			database = err.Error()
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"database":                  database,
			"agromonitoring_configured": cfg.AgroConfigured(),
			"ollama":                    cfg.OllamaBaseURL,
			"llm_model":                 cfg.OllamaLLM,
			"llm_models":                cfg.OllamaLLMs,
			"embed_model":               cfg.OllamaEmbed,
		})
	})
	return mux
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	encoder := json.NewEncoder(w)
	encoder.SetEscapeHTML(false)
	_ = encoder.Encode(body)
}

func writeDetail(w http.ResponseWriter, status int, detail string) {
	writeJSON(w, status, map[string]string{"detail": detail})
}

func readBody(r *http.Request) ([]byte, error) {
	defer r.Body.Close()
	return io.ReadAll(io.LimitReader(r.Body, 1<<20))
}
