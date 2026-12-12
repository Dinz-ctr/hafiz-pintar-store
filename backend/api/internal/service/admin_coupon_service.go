package service

import (
	"context"
	"errors"
	"strings"
	"time"

	"hafiz-pintar-store/backend/api/internal/repository"
)

var (
	ErrInvalidAdminCouponID     = errors.New("invalid coupon ID")
	ErrInvalidAdminCouponData   = errors.New("invalid coupon data")
	ErrInvalidAdminCouponStatus = errors.New("invalid coupon status")
)

type AdminCouponService struct {
	repository *repository.AdminCouponRepository
}

func NewAdminCouponService(
	repo *repository.AdminCouponRepository,
) *AdminCouponService {
	return &AdminCouponService{
		repository: repo,
	}
}

func (s *AdminCouponService) List(
	ctx context.Context,
	search string,
	status string,
	limit int64,
	offset int64,
) ([]repository.AdminCoupon, int64, error) {
	search = strings.TrimSpace(search)
	status = strings.ToLower(strings.TrimSpace(status))

	if status != "" && status != "active" && status != "inactive" {
		return nil, 0, ErrInvalidAdminCouponStatus
	}

	if limit <= 0 {
		limit = 20
	}

	if limit > 100 {
		limit = 100
	}

	if offset < 0 {
		offset = 0
	}

	return s.repository.List(
		ctx,
		search,
		status,
		limit,
		offset,
	)
}

func (s *AdminCouponService) GetByID(
	ctx context.Context,
	id int64,
) (repository.AdminCoupon, error) {
	if id < 1 {
		return repository.AdminCoupon{}, ErrInvalidAdminCouponID
	}

	return s.repository.GetByID(ctx, id)
}

func validateAdminCouponInput(
	input *repository.AdminCouponInput,
) error {
	input.Code = strings.ToUpper(strings.TrimSpace(input.Code))
	input.Name = strings.TrimSpace(input.Name)
	input.DiscountType = strings.ToLower(strings.TrimSpace(input.DiscountType))

	if input.Description != nil {
		description := strings.TrimSpace(*input.Description)

		if description == "" {
			input.Description = nil
		} else {
			input.Description = &description
		}
	}

	if input.Code == "" || len(input.Code) > 50 {
		return ErrInvalidAdminCouponData
	}

	if input.Name == "" || len(input.Name) > 150 {
		return ErrInvalidAdminCouponData
	}

	if input.DiscountType != "fixed" &&
		input.DiscountType != "percentage" {
		return ErrInvalidAdminCouponData
	}

	if input.DiscountValue <= 0 {
		return ErrInvalidAdminCouponData
	}

	if input.DiscountType == "percentage" &&
		input.DiscountValue > 100 {
		return ErrInvalidAdminCouponData
	}

	if input.MinPurchase < 0 {
		return ErrInvalidAdminCouponData
	}

	if input.MaxDiscount != nil && *input.MaxDiscount <= 0 {
		return ErrInvalidAdminCouponData
	}

	if input.UsageLimit != nil && *input.UsageLimit <= 0 {
		return ErrInvalidAdminCouponData
	}

	if input.UsageLimitPerCustomer != nil &&
		*input.UsageLimitPerCustomer <= 0 {
		return ErrInvalidAdminCouponData
	}

	if input.StartsAt.IsZero() || input.ExpiresAt.IsZero() {
		return ErrInvalidAdminCouponData
	}

	if !input.ExpiresAt.After(input.StartsAt) {
		return ErrInvalidAdminCouponData
	}

	input.StartsAt = input.StartsAt.UTC()
	input.ExpiresAt = input.ExpiresAt.UTC()

	return nil
}

func (s *AdminCouponService) Create(
	ctx context.Context,
	input repository.AdminCouponInput,
) (repository.AdminCoupon, error) {
	if err := validateAdminCouponInput(&input); err != nil {
		return repository.AdminCoupon{}, err
	}

	return s.repository.Create(ctx, input)
}

func (s *AdminCouponService) Update(
	ctx context.Context,
	id int64,
	input repository.AdminCouponInput,
) (repository.AdminCoupon, error) {
	if id < 1 {
		return repository.AdminCoupon{}, ErrInvalidAdminCouponID
	}

	if err := validateAdminCouponInput(&input); err != nil {
		return repository.AdminCoupon{}, err
	}

	return s.repository.Update(ctx, id, input)
}

func (s *AdminCouponService) UpdateStatus(
	ctx context.Context,
	id int64,
	isActive bool,
) error {
	if id < 1 {
		return ErrInvalidAdminCouponID
	}

	return s.repository.UpdateStatus(ctx, id, isActive)
}

func (s *AdminCouponService) Archive(
	ctx context.Context,
	id int64,
) error {
	if id < 1 {
		return ErrInvalidAdminCouponID
	}

	return s.repository.Archive(ctx, id)
}

// Keep time imported for explicit timestamp validation consistency.
var _ = time.Time{}
