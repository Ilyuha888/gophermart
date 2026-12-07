// AI-log: written by an agent (Claude) from the owner's design; the owner chose the status codes, the response fields and the conversion from hundredths.

package handler

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/Ilyuha888/gophermart/internal/service"
)

type orderResponse struct {
	Number     string   `json:"number"`
	Status     string   `json:"status"`
	Accrual    *float64 `json:"accrual,omitempty"`
	UploadedAt string   `json:"uploaded_at"`
}

func (h *handlers) uploadOrder(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		http.Error(w, fmt.Sprintf("read body: %v", err), http.StatusBadRequest)
		return
	}
	if len(body) == 0 {
		http.Error(w, "empty order number", http.StatusBadRequest)
		return
	}
	// RequireAuth guards this route, so the id is always there.
	userID, _ := UserID(r.Context())
	err = h.orders.Upload(r.Context(), userID, string(body))
	switch {
	case errors.Is(err, service.ErrBadNumber):
		http.Error(w, "order number must be digits that pass the Luhn check", http.StatusUnprocessableEntity)
		return
	case errors.Is(err, service.ErrOrderExists):
		w.WriteHeader(http.StatusOK)
		return
	case errors.Is(err, service.ErrOrderTaken):
		http.Error(w, "order uploaded by another user", http.StatusConflict)
		return
	case errors.Is(err, service.ErrNoUser):
		http.Error(w, "user does not exist", http.StatusUnauthorized)
		return
	case err != nil:
		h.log.Error("upload order", "err", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusAccepted)
}

func (h *handlers) listOrders(w http.ResponseWriter, r *http.Request) {
	userID, _ := UserID(r.Context())
	orders, err := h.orders.List(r.Context(), userID)
	if err != nil {
		h.log.Error("list orders", "err", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	if len(orders) == 0 {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	resp := make([]orderResponse, 0, len(orders))
	for _, o := range orders {
		item := orderResponse{
			Number:     o.Number,
			Status:     o.Status,
			UploadedAt: o.UploadedAt.Format(time.RFC3339),
		}
		if o.Accrual != nil {
			points := float64(*o.Accrual) / 100
			item.Accrual = &points
		}
		resp = append(resp, item)
	}
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(resp); err != nil {
		h.log.Error("write orders", "err", err)
	}
}
