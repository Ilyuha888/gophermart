// AI-log: written by an agent (Claude) from the owner's design; the owner chose the status codes, the JSON fields, the rounding and the order of the checks.

package handler

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"time"

	"github.com/Ilyuha888/gophermart/internal/service"
)

type balanceResponse struct {
	Current   float64 `json:"current"`
	Withdrawn float64 `json:"withdrawn"`
}

type withdrawRequest struct {
	Order string  `json:"order"`
	Sum   float64 `json:"sum"`
}

type withdrawalResponse struct {
	Order       string  `json:"order"`
	Sum         float64 `json:"sum"`
	ProcessedAt string  `json:"processed_at"`
}

func (h *handlers) getBalance(w http.ResponseWriter, r *http.Request) {
	// RequireAuth guards this route, so the id is always there.
	userID, _ := UserID(r.Context())
	b, err := h.balance.Get(r.Context(), userID)
	if err != nil {
		h.log.Error("get balance", "err", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	resp := balanceResponse{Current: float64(b.Current) / 100, Withdrawn: float64(b.Withdrawn) / 100}
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(resp); err != nil {
		h.log.Error("write balance", "err", err)
	}
}

func (h *handlers) withdraw(w http.ResponseWriter, r *http.Request) {
	var req withdrawRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, fmt.Sprintf("bad JSON: %v", err), http.StatusBadRequest)
		return
	}
	// Rounded, not truncated: 0.29*100 is 28.999999999999996 in float64.
	hundredths := math.Round(req.Sum * 100)
	if hundredths <= 0 {
		http.Error(w, "sum must be at least 0.01", http.StatusBadRequest)
		return
	}
	// The result of converting a float64 that int64 cannot hold depends on the platform.
	if hundredths >= 1<<63 {
		http.Error(w, "sum too large", http.StatusBadRequest)
		return
	}
	userID, _ := UserID(r.Context())
	err := h.balance.Withdraw(r.Context(), userID, req.Order, int64(hundredths))
	switch {
	case errors.Is(err, service.ErrBadNumber):
		http.Error(w, "order number must be digits that pass the Luhn check", http.StatusUnprocessableEntity)
	case errors.Is(err, service.ErrNotEnoughPoints):
		http.Error(w, "not enough points", http.StatusPaymentRequired)
	case errors.Is(err, service.ErrWithdrawalExists):
		http.Error(w, "points already withdrawn to this order", http.StatusUnprocessableEntity)
	case err != nil:
		h.log.Error("withdraw", "err", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
	}
}

func (h *handlers) listWithdrawals(w http.ResponseWriter, r *http.Request) {
	userID, _ := UserID(r.Context())
	withdrawals, err := h.balance.Withdrawals(r.Context(), userID)
	if err != nil {
		h.log.Error("list withdrawals", "err", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	if len(withdrawals) == 0 {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	resp := make([]withdrawalResponse, 0, len(withdrawals))
	for _, wd := range withdrawals {
		resp = append(resp, withdrawalResponse{
			Order:       wd.Order,
			Sum:         float64(wd.Sum) / 100,
			ProcessedAt: wd.ProcessedAt.Format(time.RFC3339),
		})
	}
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(resp); err != nil {
		h.log.Error("write withdrawals", "err", err)
	}
}
