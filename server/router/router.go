package router

import (
	"path/filepath"
	"time"

	"agri-api/config"
	"agri-api/service"

	"github.com/gofiber/fiber/v2"
)

func New(cfg config.Settings, svc *service.Service) *fiber.App {
	app := fiber.New(fiber.Config{
		AppName:      "agri-api",
		BodyLimit:    1 << 20,
		ReadTimeout:  10 * time.Second,
		JSONEncoder:  service.JSONMarshalNoEscape,
		ErrorHandler: service.FiberError,
	})

	app.Static("/static", filepath.Join(cfg.Root, "api", "static"))

	app.Get("/", svc.HandleIndex)
	app.Get("/health", svc.HandleHealth)

	app.Get("/api/config", svc.HandleConfig)
	app.Get("/api/models", svc.HandleModels)
	app.Get("/api/parcels", svc.HandleParcels)
	app.Get("/api/parcels/:parcel_id/agro", svc.HandleParcelAgro)
	app.Get("/api/parcels/:parcel_id/graph", svc.HandleParcelGraph)
	app.Get("/api/parcels/:parcel_id/risk", svc.HandleParcelRisk)

	app.Get("/api/chats", svc.HandleListChats)
	app.Get("/api/chats/:chat_id", svc.HandleGetChat)
	app.Post("/api/chats", svc.HandleCreateChat)
	app.Put("/api/chats/:chat_id", svc.HandleUpdateChat)
	app.Delete("/api/chats/:chat_id", svc.HandleDeleteChat)

	app.Post("/api/query", svc.HandleQuery)

	return app
}
