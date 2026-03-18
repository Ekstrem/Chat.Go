package api

import (
	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
)

// NewRouter создаёт HTTP-роутер.
func NewRouter(chatHandler *ChatHandler, adminHandler *AdminHandler) *chi.Mux {
	r := chi.NewRouter()
	r.Use(middleware.Logger)
	r.Use(middleware.Recoverer)
	r.Use(middleware.SetHeader("Content-Type", "application/json"))

	r.Route("/api", func(r chi.Router) {
		r.Route("/chat", func(r chi.Router) {
			r.Post("/", chatHandler.SubscriberRequestQuestion)
			r.Get("/{id}", chatHandler.GetChatById)
			r.Post("/{id}/dequeue", chatHandler.OperatorDequeueRequest)
			r.Post("/{id}/reply", chatHandler.OperatorRepliedToMessage)
			r.Post("/{id}/end", chatHandler.SessionEndingByTrigger)
		})

		r.Route("/admin", func(r chi.Router) {
			r.Post("/rebuild-projections", adminHandler.RebuildProjections)
		})
	})

	return r
}
