package rest

import (
	"context"
	"log/slog"
	"net/http"

	"github.com/AndreiDarashkou/firm-payments/internal/domain"
	"github.com/AndreiDarashkou/firm-payments/internal/service"
)

// FirmService is what the firm handlers need from the service layer.
type FirmService interface {
	Create(ctx context.Context, in service.CreateFirmInput) (domain.Firm, error)
	Get(ctx context.Context, uuid string) (domain.Firm, error)
}

type createFirmRequest struct {
	Name         string `json:"name"`
	BalanceCents int64  `json:"balance_cents"`
}

type firmResponse struct {
	UUID         string `json:"uuid"`
	Name         string `json:"name"`
	BalanceCents int64  `json:"balance_cents"`
}

func toFirmResponse(f domain.Firm) firmResponse {
	return firmResponse{UUID: f.UUID, Name: f.Name, BalanceCents: f.BalanceCents}
}

type firmHandlers struct {
	svc    FirmService
	logger *slog.Logger
}

// create handles POST /firms.
func (h *firmHandlers) create(w http.ResponseWriter, r *http.Request) {
	var req createFirmRequest
	if !decodeJSON(w, r, &req) {
		return
	}

	f, err := h.svc.Create(r.Context(), service.CreateFirmInput{Name: req.Name, BalanceCents: req.BalanceCents})
	if err != nil {
		writeError(w, r, h.logger, err)
		return
	}

	w.Header().Set("Location", "/firms/"+f.UUID)
	writeJSON(w, http.StatusCreated, toFirmResponse(f))
}

// get handles GET /firms/{uuid}.
func (h *firmHandlers) get(w http.ResponseWriter, r *http.Request) {
	f, err := h.svc.Get(r.Context(), r.PathValue("uuid"))
	if err != nil {
		writeError(w, r, h.logger, err)
		return
	}
	writeJSON(w, http.StatusOK, toFirmResponse(f))
}
