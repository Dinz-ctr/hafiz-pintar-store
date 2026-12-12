package repository

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

var (
	ErrAdminCouponNotFound = errors.New("coupon not found")
)

type AdminCoupon struct {
	ID                    int64     `json:"id"`
	Code                  string    `json:"code"`
	Name                  string    `json:"name"`
	Description           *string   `json:"description"`
	DiscountType          string    `json:"discount_type"`
	DiscountValue         int64     `json:"discount_value"`
	MinPurchase           int64     `json:"min_purchase"`
	MaxDiscount           *int64    `json:"max_discount"`
	UsageLimit            *int64    `json:"usage_limit"`
	UsageLimitPerCustomer *int64    `json:"usage_limit_per_customer"`
	UsedCount             int64     `json:"used_count"`
	StartsAt              time.Time `json:"starts_at"`
	ExpiresAt             time.Time `json:"expires_at"`
	IsActive              bool      `json:"is_active"`
	CreatedAt             time.Time `json:"created_at"`
	UpdatedAt             time.Time `json:"updated_at"`
}

type AdminCouponInput struct {
	Code                  string
	Name                  string
	Description           *string
	DiscountType          string
	DiscountValue         int64
	MinPurchase           int64
	MaxDiscount           *int64
	UsageLimit            *int64
	UsageLimitPerCustomer *int64
	StartsAt              time.Time
	ExpiresAt             time.Time
}

type AdminCouponRepository struct {
	pool *pgxpool.Pool
}

func NewAdminCouponRepository(
	pool *pgxpool.Pool,
) *AdminCouponRepository {
	return &AdminCouponRepository{
		pool: pool,
	}
}

func scanAdminCoupon(row pgx.Row) (AdminCoupon, error) {
	var coupon AdminCoupon

	err := row.Scan(
		&coupon.ID,
		&coupon.Code,
		&coupon.Name,
		&coupon.Description,
		&coupon.DiscountType,
		&coupon.DiscountValue,
		&coupon.MinPurchase,
		&coupon.MaxDiscount,
		&coupon.UsageLimit,
		&coupon.UsageLimitPerCustomer,
		&coupon.UsedCount,
		&coupon.StartsAt,
		&coupon.ExpiresAt,
		&coupon.IsActive,
		&coupon.CreatedAt,
		&coupon.UpdatedAt,
	)

	return coupon, err
}

const adminCouponColumns = `
	id,
	code,
	name,
	description,
	discount_type,
	discount_value,
	min_purchase,
	max_discount,
	usage_limit,
	usage_limit_per_customer,
	used_count,
	starts_at,
	expires_at,
	is_active,
	created_at,
	updated_at
`

func (r *AdminCouponRepository) List(
	ctx context.Context,
	search string,
	status string,
	limit int64,
	offset int64,
) ([]AdminCoupon, int64, error) {
	search = strings.TrimSpace(search)

	var total int64

	err := r.pool.QueryRow(ctx, `
		SELECT COUNT(*)
		FROM coupons
		WHERE
			($1 = '' OR code ILIKE '%' || $1 || '%' OR name ILIKE '%' || $1 || '%')
			AND (
				$2 = ''
				OR ($2 = 'active' AND is_active = TRUE)
				OR ($2 = 'inactive' AND is_active = FALSE)
			)
	`, search, status).Scan(&total)

	if err != nil {
		return nil, 0, err
	}

	rows, err := r.pool.Query(ctx, `
		SELECT `+adminCouponColumns+`
		FROM coupons
		WHERE
			($1 = '' OR code ILIKE '%' || $1 || '%' OR name ILIKE '%' || $1 || '%')
			AND (
				$2 = ''
				OR ($2 = 'active' AND is_active = TRUE)
				OR ($2 = 'inactive' AND is_active = FALSE)
			)
		ORDER BY created_at DESC, id DESC
		LIMIT $3 OFFSET $4
	`, search, status, limit, offset)

	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	coupons := make([]AdminCoupon, 0)

	for rows.Next() {
		coupon, err := scanAdminCoupon(rows)
		if err != nil {
			return nil, 0, err
		}

		coupons = append(coupons, coupon)
	}

	if err := rows.Err(); err != nil {
		return nil, 0, err
	}

	return coupons, total, nil
}

func (r *AdminCouponRepository) GetByID(
	ctx context.Context,
	id int64,
) (AdminCoupon, error) {
	coupon, err := scanAdminCoupon(
		r.pool.QueryRow(ctx, `
			SELECT `+adminCouponColumns+`
			FROM coupons
			WHERE id = $1
		`, id),
	)

	if errors.Is(err, pgx.ErrNoRows) {
		return AdminCoupon{}, ErrAdminCouponNotFound
	}

	return coupon, err
}

func (r *AdminCouponRepository) Create(
	ctx context.Context,
	input AdminCouponInput,
) (AdminCoupon, error) {
	coupon, err := scanAdminCoupon(
		r.pool.QueryRow(ctx, `
			INSERT INTO coupons (
				code,
				name,
				description,
				discount_type,
				discount_value,
				min_purchase,
				max_discount,
				usage_limit,
				usage_limit_per_customer,
				starts_at,
				expires_at,
				is_active
			)
			VALUES (
				$1, $2, $3, $4, $5, $6,
				$7, $8, $9, $10, $11, TRUE
			)
			RETURNING `+adminCouponColumns,
			input.Code,
			input.Name,
			input.Description,
			input.DiscountType,
			input.DiscountValue,
			input.MinPurchase,
			input.MaxDiscount,
			input.UsageLimit,
			input.UsageLimitPerCustomer,
			input.StartsAt,
			input.ExpiresAt,
		),
	)

	return coupon, err
}

func (r *AdminCouponRepository) Update(
	ctx context.Context,
	id int64,
	input AdminCouponInput,
) (AdminCoupon, error) {
	coupon, err := scanAdminCoupon(
		r.pool.QueryRow(ctx, `
			UPDATE coupons
			SET
				code = $2,
				name = $3,
				description = $4,
				discount_type = $5,
				discount_value = $6,
				min_purchase = $7,
				max_discount = $8,
				usage_limit = $9,
				usage_limit_per_customer = $10,
				starts_at = $11,
				expires_at = $12,
				updated_at = NOW()
			WHERE id = $1
			RETURNING `+adminCouponColumns,
			id,
			input.Code,
			input.Name,
			input.Description,
			input.DiscountType,
			input.DiscountValue,
			input.MinPurchase,
			input.MaxDiscount,
			input.UsageLimit,
			input.UsageLimitPerCustomer,
			input.StartsAt,
			input.ExpiresAt,
		),
	)

	if errors.Is(err, pgx.ErrNoRows) {
		return AdminCoupon{}, ErrAdminCouponNotFound
	}

	return coupon, err
}

func (r *AdminCouponRepository) UpdateStatus(
	ctx context.Context,
	id int64,
	isActive bool,
) error {
	tag, err := r.pool.Exec(ctx, `
		UPDATE coupons
		SET
			is_active = $2,
			updated_at = NOW()
		WHERE id = $1
	`, id, isActive)

	if err != nil {
		return err
	}

	if tag.RowsAffected() == 0 {
		return ErrAdminCouponNotFound
	}

	return nil
}

func (r *AdminCouponRepository) Archive(
	ctx context.Context,
	id int64,
) error {
	return r.UpdateStatus(ctx, id, false)
}

func IsAdminCouponUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError

	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}
