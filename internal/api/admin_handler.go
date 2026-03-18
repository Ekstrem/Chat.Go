package api

import (
	"encoding/json"
	"net/http"

	"github.com/Ekstrem/Chat.Go/internal/storage/readmodel"
)

// AdminHandler обрабатывает административные запросы.
type AdminHandler struct {
	rebuildService *readmodel.RebuildService
}

// NewAdminHandler создаёт обработчик администрирования.
func NewAdminHandler(rebuildService *readmodel.RebuildService) *AdminHandler {
	return &AdminHandler{rebuildService: rebuildService}
}

// RebuildProjections — POST /api/admin/rebuild-projections
func (h *AdminHandler) RebuildProjections(w http.ResponseWriter, r *http.Request) {
	if h.rebuildService == nil {
		http.Error(w, "rebuild service not available for this deployment role", http.StatusServiceUnavailable)
		return
	}

	if err := h.rebuildService.Rebuild(r.Context()); err != nil {
		http.Error(w, "rebuild failed: "+err.Error(), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]string{"status": "ok"})
}
