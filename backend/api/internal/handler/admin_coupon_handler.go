package handler

import (
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"hafiz-pintar-store/backend/api/internal/repository"
	"hafiz-pintar-store/backend/api/internal/service"

	"github.com/jackc/pgx/v5/pgconn"
)

type AdminCouponHandler struct {
	service *service.AdminCouponService
}

func NewAdminCouponHandler(
	svc *service.AdminCouponService,
) *AdminCouponHandler {
	return &AdminCouponHandler{
		service: svc,
	}
}

type adminCouponRequest struct {
	Code                  string    `json:"code"`
	Name                  string    `json:"name"`
	Description           *string   `json:"description"`
	DiscountType          string    `json:"discount_type"`
	DiscountValue         int64     `json:"discount_value"`
	MinPurchase           int64     `json:"min_purchase"`
	MaxDiscount           *int64    `json:"max_discount"`
	UsageLimit            *int64    `json:"usage_limit"`
	UsageLimitPerCustomer *int64    `json:"usage_limit_per_customer"`
	StartsAt              time.Time `json:"starts_at"`
	ExpiresAt             time.Time `json:"expires_at"`
}

type adminCouponStatusRequest struct {
	IsActive bool `json:"is_active"`
}

func writeAdminCouponJSON(
	w http.ResponseWriter,
	status int,
	data any,
) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)

	if err := json.NewEncoder(w).Encode(data); err != nil {
		log.Printf("Admin coupon JSON response error: %v", err)
	}
}

func adminCouponError(
	w http.ResponseWriter,
	status int,
	message string,
) {
	writeAdminCouponJSON(w, status, map[string]any{
		"message": message,
	})
}

func parseAdminCouponID(
	r *http.Request,
) (int64, error) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)

	if err != nil || id < 1 {
		return 0, service.ErrInvalidAdminCouponID
	}

	return id, nil
}

func decodeAdminCouponRequest(
	w http.ResponseWriter,
	r *http.Request,
	input any,
) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)

	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()

	if err := decoder.Decode(input); err != nil {
		adminCouponError(
			w,
			http.StatusBadRequest,
			"invalid JSON request body",
		)
		return false
	}

	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		adminCouponError(
			w,
			http.StatusBadRequest,
			"request body must contain only one JSON object",
		)
		return false
	}

	return true
}

func toAdminCouponInput(
	input adminCouponRequest,
) repository.AdminCouponInput {
	return repository.AdminCouponInput{
		Code:                  strings.TrimSpace(input.Code),
		Name:                  strings.TrimSpace(input.Name),
		Description:           input.Description,
		DiscountType:          input.DiscountType,
		DiscountValue:         input.DiscountValue,
		MinPurchase:           input.MinPurchase,
		MaxDiscount:           input.MaxDiscount,
		UsageLimit:            input.UsageLimit,
		UsageLimitPerCustomer: input.UsageLimitPerCustomer,
		StartsAt:              input.StartsAt,
		ExpiresAt:             input.ExpiresAt,
	}
}

func (h *AdminCouponHandler) handleError(
	w http.ResponseWriter,
	err error,
	operation string,
) {
	switch {
	case errors.Is(err, service.ErrInvalidAdminCouponID),
		errors.Is(err, service.ErrInvalidAdminCouponData),
		errors.Is(err, service.ErrInvalidAdminCouponStatus):

		adminCouponError(
			w,
			http.StatusBadRequest,
			err.Error(),
		)

	case errors.Is(err, repository.ErrAdminCouponNotFound):

		adminCouponError(
			w,
			http.StatusNotFound,
			"coupon not found",
		)

	default:
		var pgErr *pgconn.PgError

		if errors.As(err, &pgErr) {
			switch pgErr.Code {
			case "23505":
				adminCouponError(
					w,
					http.StatusConflict,
					"coupon code already exists",
				)
				return

			case "23514", "23502":
				adminCouponError(
					w,
					http.StatusBadRequest,
					"coupon data violates database constraints",
				)
				return
			}
		}

		log.Printf("Admin coupon operation failed: %v", err)

		adminCouponError(
			w,
			http.StatusInternalServerError,
			"failed to "+operation,
		)
	}
}

// GET /api/v1/admin/coupons
func (h *AdminCouponHandler) List(
	w http.ResponseWriter,
	r *http.Request,
) {
	query := r.URL.Query()

	limit := int64(20)
	offset := int64(0)

	if value := query.Get("limit"); value != "" {
		parsed, err := strconv.ParseInt(value, 10, 64)

		if err != nil || parsed <= 0 {
			adminCouponError(
				w,
				http.StatusBadRequest,
				"limit must be a positive integer",
			)
			return
		}

		limit = parsed
	}

	if value := query.Get("offset"); value != "" {
		parsed, err := strconv.ParseInt(value, 10, 64)

		if err != nil || parsed < 0 {
			adminCouponError(
				w,
				http.StatusBadRequest,
				"offset must be a non-negative integer",
			)
			return
		}

		offset = parsed
	}

	coupons, total, err := h.service.List(
		r.Context(),
		query.Get("search"),
		query.Get("status"),
		limit,
		offset,
	)

	if err != nil {
		h.handleError(w, err, "retrieve coupons")
		return
	}

	writeAdminCouponJSON(w, http.StatusOK, map[string]any{
		"message": "coupons retrieved successfully",
		"data":    coupons,
		"pagination": map[string]any{
			"total":  total,
			"limit":  limit,
			"offset": offset,
		},
	})
}

// GET /api/v1/admin/coupons/{id}
func (h *AdminCouponHandler) GetByID(
	w http.ResponseWriter,
	r *http.Request,
) {
	id, err := parseAdminCouponID(r)
	if err != nil {
		h.handleError(w, err, "retrieve coupon")
		return
	}

	coupon, err := h.service.GetByID(r.Context(), id)
	if err != nil {
		h.handleError(w, err, "retrieve coupon")
		return
	}

	writeAdminCouponJSON(w, http.StatusOK, map[string]any{
		"message": "coupon retrieved successfully",
		"data":    coupon,
	})
}

// POST /api/v1/admin/coupons
func (h *AdminCouponHandler) Create(
	w http.ResponseWriter,
	r *http.Request,
) {
	var input adminCouponRequest

	if !decodeAdminCouponRequest(w, r, &input) {
		return
	}

	coupon, err := h.service.Create(
		r.Context(),
		toAdminCouponInput(input),
	)

	if err != nil {
		h.handleError(w, err, "create coupon")
		return
	}

	writeAdminCouponJSON(w, http.StatusCreated, map[string]any{
		"message": "coupon created successfully",
		"data":    coupon,
	})
}

// PUT /api/v1/admin/coupons/{id}
func (h *AdminCouponHandler) Update(
	w http.ResponseWriter,
	r *http.Request,
) {
	id, err := parseAdminCouponID(r)
	if err != nil {
		h.handleError(w, err, "update coupon")
		return
	}

	var input adminCouponRequest

	if !decodeAdminCouponRequest(w, r, &input) {
		return
	}

	coupon, err := h.service.Update(
		r.Context(),
		id,
		toAdminCouponInput(input),
	)

	if err != nil {
		h.handleError(w, err, "update coupon")
		return
	}

	writeAdminCouponJSON(w, http.StatusOK, map[string]any{
		"message": "coupon updated successfully",
		"data":    coupon,
	})
}

// PATCH /api/v1/admin/coupons/{id}/status
func (h *AdminCouponHandler) UpdateStatus(
	w http.ResponseWriter,
	r *http.Request,
) {
	id, err := parseAdminCouponID(r)
	if err != nil {
		h.handleError(w, err, "update coupon status")
		return
	}

	var input adminCouponStatusRequest

	if !decodeAdminCouponRequest(w, r, &input) {
		return
	}

	err = h.service.UpdateStatus(
		r.Context(),
		id,
		input.IsActive,
	)

	if err != nil {
		h.handleError(w, err, "update coupon status")
		return
	}

	writeAdminCouponJSON(w, http.StatusOK, map[string]any{
		"message": "coupon status updated successfully",
		"data": map[string]any{
			"id":        id,
			"is_active": input.IsActive,
		},
	})
}

// DELETE /api/v1/admin/coupons/{id}
// Soft archive: is_active = FALSE.
func (h *AdminCouponHandler) Archive(
	w http.ResponseWriter,
	r *http.Request,
) {
	id, err := parseAdminCouponID(r)
	if err != nil {
		h.handleError(w, err, "archive coupon")
		return
	}

	err = h.service.Archive(r.Context(), id)

	if err != nil {
		h.handleError(w, err, "archive coupon")
		return
	}

	writeAdminCouponJSON(w, http.StatusOK, map[string]any{
		"message": "coupon archived successfully",
	})
}
