package service

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"time"

	"github.com/gofiber/fiber/v2"
)

func (s *Service) HandleIndex(c *fiber.Ctx) error {
	return c.SendFile(filepath.Join(s.cfg.Root, "api", "static", "index.html"))
}

func (s *Service) HandleConfig(c *fiber.Ctx) error {
	return c.JSON(map[string]any{
		"martin":  s.cfg.MartinPublicURL,
		"titiler": s.cfg.TitilerPublicURL,
		"cog_url": s.cfg.CogInternalURL,
		"center":  []float64{73.097, 31.429},
		"zoom":    14,
	})
}

func (s *Service) HandleModels(c *fiber.Ctx) error {
	return c.JSON(s.ListChatModels(c.UserContext()))
}

func (s *Service) HandleParcels(c *fiber.Ctx) error {
	body, err := s.Parcels(c.UserContext())
	if err != nil {
		return writeDetail(c, fiber.StatusServiceUnavailable, err.Error())
	}
	return c.JSON(body)
}

func (s *Service) HandleParcelAgro(c *fiber.Ctx) error {
	body, err := s.Products(c.UserContext(), c.Params("parcel_id"))
	if errors.Is(err, ErrUnknownParcel) {
		return writeDetail(c, fiber.StatusNotFound, "Unknown parcel")
	}
	if err != nil {
		return writeDetail(c, fiber.StatusServiceUnavailable, err.Error())
	}
	return c.JSON(body)
}

func (s *Service) HandleParcelGraph(c *fiber.Ctx) error {
	body, err := s.ParcelGraph(c.UserContext(), c.Params("parcel_id"))
	if errors.Is(err, ErrUnknownParcel) {
		return writeDetail(c, fiber.StatusNotFound, "Unknown parcel")
	}
	if err != nil {
		return writeDetail(c, fiber.StatusServiceUnavailable, err.Error())
	}
	return c.JSON(body)
}

func (s *Service) HandleParcelRisk(c *fiber.Ctx) error {
	body, err := s.ParcelRisk(c.UserContext(), c.Params("parcel_id"))
	if errors.Is(err, ErrUnknownParcel) {
		return writeDetail(c, fiber.StatusNotFound, "Unknown parcel")
	}
	if err != nil {
		return writeDetail(c, fiber.StatusServiceUnavailable, err.Error())
	}
	return c.JSON(body)
}

func (s *Service) HandleListChats(c *fiber.Ctx) error {
	body, err := s.ListChats(c.UserContext())
	if err != nil {
		return writeDetail(c, fiber.StatusServiceUnavailable, err.Error())
	}
	return c.JSON(map[string]any{"threads": body})
}

func (s *Service) HandleGetChat(c *fiber.Ctx) error {
	body, err := s.GetChat(c.UserContext(), c.Params("chat_id"))
	if errors.Is(err, ErrUnknownChat) {
		return writeDetail(c, fiber.StatusNotFound, "Unknown chat")
	}
	if err != nil {
		return writeDetail(c, fiber.StatusServiceUnavailable, err.Error())
	}
	return c.JSON(body)
}

func (s *Service) HandleCreateChat(c *fiber.Ctx) error {
	raw := c.Body()
	if len(raw) == 0 {
		return writeDetail(c, fiber.StatusBadRequest, "Expected JSON chat thread")
	}
	body, err := s.SaveChat(c.UserContext(), append([]byte(nil), raw...))
	if err != nil {
		return writeDetail(c, fiber.StatusBadRequest, err.Error())
	}
	return c.Status(fiber.StatusCreated).JSON(body)
}

func (s *Service) HandleUpdateChat(c *fiber.Ctx) error {
	raw := append([]byte(nil), c.Body()...)
	if len(raw) == 0 {
		return writeDetail(c, fiber.StatusBadRequest, "Expected JSON chat thread")
	}
	var probe map[string]any
	if err := json.Unmarshal(raw, &probe); err != nil {
		return writeDetail(c, fiber.StatusBadRequest, "Expected JSON chat thread")
	}
	chatID := c.Params("chat_id")
	if id, _ := probe["id"].(string); id != "" && id != chatID {
		return writeDetail(c, fiber.StatusBadRequest, "chat id mismatch")
	}
	if _, ok := probe["id"]; !ok {
		probe["id"] = chatID
		raw, _ = json.Marshal(probe)
	}
	body, err := s.SaveChat(c.UserContext(), raw)
	if err != nil {
		return writeDetail(c, fiber.StatusBadRequest, err.Error())
	}
	return c.JSON(body)
}

func (s *Service) HandleDeleteChat(c *fiber.Ctx) error {
	err := s.DeleteChat(c.UserContext(), c.Params("chat_id"))
	if errors.Is(err, ErrUnknownChat) {
		return writeDetail(c, fiber.StatusNotFound, "Unknown chat")
	}
	if err != nil {
		return writeDetail(c, fiber.StatusServiceUnavailable, err.Error())
	}
	return c.JSON(map[string]any{"ok": true})
}

func (s *Service) HandleQuery(c *fiber.Ctx) error {
	var body struct {
		ParcelID string `json:"parcel_id"`
		Question string `json:"question"`
		Model    string `json:"model"`
	}
	if err := c.BodyParser(&body); err != nil {
		return writeDetail(c, fiber.StatusBadRequest, "Expected JSON with parcel_id")
	}
	question := strings.TrimSpace(body.Question)
	if question == "" {
		question = "What should be done on this parcel?"
	}
	if strings.TrimSpace(body.ParcelID) == "" {
		return writeDetail(c, fiber.StatusBadRequest, "parcel_id is required")
	}
	result, err := s.Answer(c.UserContext(), body.ParcelID, question, body.Model)
	if err != nil && (errors.Is(err, context.Canceled) || errors.Is(c.UserContext().Err(), context.Canceled)) {
		return nil
	}
	if err != nil && strings.Contains(err.Error(), "OLLAMA_LLM_MODELS") {
		return writeDetail(c, fiber.StatusBadRequest, err.Error())
	}
	var missing NoAssessmentError
	if errors.As(err, &missing) {
		return writeDetail(c, fiber.StatusConflict, missing.Error())
	}
	if errors.Is(err, ErrUnknownParcel) {
		return writeDetail(c, fiber.StatusNotFound, "Unknown parcel")
	}
	if err != nil {
		return writeDetail(c, fiber.StatusServiceUnavailable, err.Error())
	}
	return c.JSON(result)
}

func (s *Service) HandleHealth(c *fiber.Ctx) error {
	database := "ok"
	pingCtx, cancel := context.WithTimeout(c.UserContext(), 3*time.Second)
	defer cancel()
	if err := s.Ping(pingCtx); err != nil {
		database = err.Error()
	}
	return c.JSON(map[string]any{
		"database":                  database,
		"agromonitoring_configured": s.cfg.AgroConfigured(),
		"ollama":                    s.cfg.OllamaBaseURL,
		"llm_model":                 s.cfg.OllamaLLM,
		"llm_models":                s.cfg.OllamaLLMs,
		"embed_model":               s.cfg.OllamaEmbed,
	})
}

func writeDetail(c *fiber.Ctx, status int, detail string) error {
	return c.Status(status).JSON(map[string]string{"detail": detail})
}

func JSONMarshalNoEscape(v any) ([]byte, error) {
	return json.Marshal(v)
}

func FiberError(c *fiber.Ctx, err error) error {
	var ferr *fiber.Error
	if errors.As(err, &ferr) {
		return c.Status(ferr.Code).JSON(map[string]string{"detail": ferr.Message})
	}
	return c.Status(fiber.StatusInternalServerError).JSON(map[string]string{"detail": err.Error()})
}
