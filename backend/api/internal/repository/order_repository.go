package repository

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

var (
	ErrCouponNotFound       = errors.New("coupon not found")
	ErrCouponInactive       = errors.New("coupon is inactive")
	ErrCouponExpired        = errors.New("coupon is expired")
	ErrCouponNotStarted     = errors.New("coupon has not started")
	ErrCouponMinimum        = errors.New("minimum purchase not reached")
	ErrCouponUsageLimit     = errors.New("coupon usage limit reached")
	ErrCouponCustomerLimit  = errors.New("customer coupon usage limit reached")
	ErrCouponInvalid        = errors.New("invalid coupon code")
	ErrCheckoutCartNotFound = errors.New("cart not found")
	ErrCheckoutCartEmpty    = errors.New("cart is empty")
	ErrCheckoutAddress      = errors.New("shipping address not found")
	ErrCheckoutStock        = errors.New("insufficient product stock")
	ErrCheckoutUnavailable  = errors.New("product or variant unavailable")
)

type CheckoutResult struct {
	ID             int64     `json:"id"`
	OrderNumber    string    `json:"order_number"`
	Status         string    `json:"status"`
	Subtotal       int64     `json:"subtotal"`
	ShippingCost   int64     `json:"shipping_cost"`
	DiscountAmount int64     `json:"discount_amount"`
	GrandTotal     int64     `json:"grand_total"`
	CreatedAt      time.Time `json:"created_at"`
	CouponCode     *string   `json:"coupon_code"`
}

type OrderSummary struct {
	ID             int64     `json:"id"`
	OrderNumber    string    `json:"order_number"`
	Status         string    `json:"status"`
	Subtotal       int64     `json:"subtotal"`
	ShippingCost   int64     `json:"shipping_cost"`
	DiscountAmount int64     `json:"discount_amount"`
	GrandTotal     int64     `json:"grand_total"`
	CreatedAt      time.Time `json:"created_at"`
	CouponCode     *string   `json:"coupon_code"`
}

type OrderItemDetail struct {
	ID          int64  `json:"id"`
	ProductSKU  string `json:"product_sku"`
	ProductName string `json:"product_name"`
	Quantity    int32  `json:"quantity"`
	UnitPrice   int64  `json:"unit_price"`
	Subtotal    int64  `json:"subtotal"`
}

type OrderDetail struct {
	OrderSummary

	RecipientName      string            `json:"recipient_name"`
	RecipientPhone     string            `json:"recipient_phone"`
	ShippingAddress    string            `json:"shipping_address"`
	ShippingCity       string            `json:"shipping_city"`
	ShippingProvince   string            `json:"shipping_province"`
	ShippingPostalCode string            `json:"shipping_postal_code"`
	CourierName        *string           `json:"courier_name"`
	TrackingNumber     *string           `json:"tracking_number"`
	ShippedAt          *time.Time        `json:"shipped_at"`
	CompletedAt        *time.Time        `json:"completed_at"`
	CustomerNote       string            `json:"customer_note"`
	Items              []OrderItemDetail `json:"items"`
}

type OrderRepository struct {
	pool *pgxpool.Pool
}

func NewOrderRepository(pool *pgxpool.Pool) *OrderRepository {
	return &OrderRepository{pool: pool}
}

type checkoutItem struct {
	ProductID   int64
	VariantID   int64
	Quantity    int32
	ProductName string
	ProductSKU  string
	VariantName string
	VariantSKU  string
	Price       int64
	Stock       int32
}

func generateOrderNumber() (string, error) {
	randomBytes := make([]byte, 4)

	if _, err := rand.Read(randomBytes); err != nil {
		return "", err
	}

	return fmt.Sprintf(
		"HP-%s-%s",
		time.Now().Format("20060102"),
		strings.ToUpper(hex.EncodeToString(randomBytes)),
	), nil
}

func (r *OrderRepository) Checkout(
	ctx context.Context,
	customerID int64,
	addressID int64,
	customerNote string,
	couponCode *string,
) (CheckoutResult, error) {
	var result CheckoutResult

	if customerID <= 0 || addressID <= 0 {
		return result, ErrCheckoutAddress
	}

	tx, err := r.pool.BeginTx(ctx, pgx.TxOptions{
		IsoLevel: pgx.ReadCommitted,
	})
	if err != nil {
		return result, err
	}
	defer tx.Rollback(ctx)

	// 1. Lock cart customer.
	var cartID int64

	err = tx.QueryRow(ctx, `
		SELECT id
		FROM carts
		WHERE customer_id = $1
		FOR UPDATE
	`, customerID).Scan(&cartID)

	if errors.Is(err, pgx.ErrNoRows) {
		return result, ErrCheckoutCartNotFound
	}
	if err != nil {
		return result, err
	}

	// 2. Ambil alamat milik customer.
	var (
		recipientName  string
		recipientPhone string
		addressLine    string
		subdistrict    string
		district       string
		city           string
		province       string
		postalCode     string
	)

	err = tx.QueryRow(ctx, `
		SELECT
			recipient_name,
			recipient_phone,
			address_line,
			COALESCE(subdistrict, ''),
			COALESCE(district, ''),
			city,
			province,
			COALESCE(postal_code, '')
		FROM customer_addresses
		WHERE id = $1
		  AND customer_id = $2
		FOR SHARE
	`, addressID, customerID).Scan(
		&recipientName,
		&recipientPhone,
		&addressLine,
		&subdistrict,
		&district,
		&city,
		&province,
		&postalCode,
	)

	if errors.Is(err, pgx.ErrNoRows) {
		return result, ErrCheckoutAddress
	}
	if err != nil {
		return result, err
	}

	// 3. Ambil item cart dan lock stok variant.
	rows, err := tx.Query(ctx, `
		SELECT
			ci.product_id,
			ci.variant_id,
			ci.quantity,
			p.name,
			p.sku,
			p.status,
			pv.name,
			pv.sku,
			pv.price,
			pv.stock_qty,
			pv.is_active
		FROM cart_items ci
		JOIN products p
			ON p.id = ci.product_id
		JOIN product_variants pv
			ON pv.id = ci.variant_id
		   AND pv.product_id = ci.product_id
		WHERE ci.cart_id = $1
		ORDER BY ci.id
		FOR UPDATE OF ci, p, pv
	`, cartID)

	if err != nil {
		return result, err
	}

	items := make([]checkoutItem, 0)

	for rows.Next() {
		var item checkoutItem
		var productStatus string
		var variantActive bool

		err = rows.Scan(
			&item.ProductID,
			&item.VariantID,
			&item.Quantity,
			&item.ProductName,
			&item.ProductSKU,
			&productStatus,
			&item.VariantName,
			&item.VariantSKU,
			&item.Price,
			&item.Stock,
			&variantActive,
		)

		if err != nil {
			rows.Close()
			return result, err
		}

		if productStatus != "active" || !variantActive {
			rows.Close()
			return result, ErrCheckoutUnavailable
		}

		if item.Quantity <= 0 || item.Stock < item.Quantity {
			rows.Close()
			return result, ErrCheckoutStock
		}

		items = append(items, item)
	}

	if err = rows.Err(); err != nil {
		rows.Close()
		return result, err
	}
	rows.Close()

	if len(items) == 0 {
		return result, ErrCheckoutCartEmpty
	}

	// 4. Hitung subtotal berdasarkan harga database.
	const maxInt64 = int64(^uint64(0) >> 1)

	var subtotal int64

	for _, item := range items {
		if item.Price < 0 ||
			item.Price > maxInt64/int64(item.Quantity) {
			return result, errors.New("invalid checkout total")
		}

		lineTotal := item.Price * int64(item.Quantity)

		if subtotal > maxInt64-lineTotal {
			return result, errors.New("invalid checkout total")
		}

		subtotal += lineTotal
	}

	// Ongkir masih nol untuk MVP.
	const shippingCost int64 = 0

	var (
		discountAmount int64
		couponID       *int64
		normalizedCode *string
	)

	// 5. Validasi kupon jika customer mengirim kode.
	var code string

	if couponCode != nil {
		code = strings.ToUpper(strings.TrimSpace(*couponCode))
	}

	if code != "" {
		var (
			id                    int64
			dbCode                string
			discountType          string
			discountValue         int64
			minPurchase           int64
			maxDiscount           *int64
			usageLimit            *int64
			usageLimitPerCustomer *int64
			usedCount             int64
			startsAt              time.Time
			expiresAt             time.Time
			isActive              bool
			customerUsageCount    int64
		)

		// Lock baris kupon agar penggunaan bersamaan
		// tidak melewati batas pemakaian.
		err = tx.QueryRow(ctx, `
			SELECT
				id,
				code,
				discount_type,
				discount_value,
				min_purchase,
				max_discount,
				usage_limit,
				usage_limit_per_customer,
				used_count,
				starts_at,
				expires_at,
				is_active
			FROM coupons
			WHERE UPPER(code) = $1
			FOR UPDATE
		`, code).Scan(
			&id,
			&dbCode,
			&discountType,
			&discountValue,
			&minPurchase,
			&maxDiscount,
			&usageLimit,
			&usageLimitPerCustomer,
			&usedCount,
			&startsAt,
			&expiresAt,
			&isActive,
		)

		if errors.Is(err, pgx.ErrNoRows) {
			return result, ErrCouponNotFound
		}
		if err != nil {
			return result, err
		}

		now := time.Now()

		if !isActive {
			return result, ErrCouponInactive
		}

		if now.Before(startsAt) {
			return result, ErrCouponNotStarted
		}

		if !now.Before(expiresAt) {
			return result, ErrCouponExpired
		}

		if subtotal < minPurchase {
			return result, ErrCouponMinimum
		}

		if usageLimit != nil && usedCount >= *usageLimit {
			return result, ErrCouponUsageLimit
		}

		if usageLimitPerCustomer != nil {
			err = tx.QueryRow(ctx, `
				SELECT COUNT(*)
				FROM coupon_usages
				WHERE coupon_id = $1
				  AND customer_id = $2
			`, id, customerID).Scan(&customerUsageCount)

			if err != nil {
				return result, err
			}

			if customerUsageCount >= *usageLimitPerCustomer {
				return result, ErrCouponCustomerLimit
			}
		}

		switch discountType {
		case "fixed":
			discountAmount = discountValue

		case "percentage":
			// Persentase dibatasi 100 oleh constraint migration.
			if discountValue <= 0 || discountValue > 100 {
				return result, ErrCouponInvalid
			}

			// Cara hitung ini menghindari overflow subtotal * persen.
			discountAmount = (subtotal / 100) * discountValue
			discountAmount += (subtotal % 100) * discountValue / 100

			if maxDiscount != nil && discountAmount > *maxDiscount {
				discountAmount = *maxDiscount
			}

		default:
			return result, ErrCouponInvalid
		}

		if discountAmount < 0 {
			return result, ErrCouponInvalid
		}

		if discountAmount > subtotal {
			discountAmount = subtotal
		}

		couponID = &id
		normalizedCode = &dbCode
	}

	// 6. Hitung grand total dengan pemeriksaan overflow.
	if subtotal > maxInt64-shippingCost {
		return result, errors.New("invalid grand total")
	}

	grandTotal := subtotal + shippingCost - discountAmount

	if grandTotal < 0 {
		return result, errors.New("invalid grand total")
	}

	// 7. Generate nomor order.
	orderNumber, err := generateOrderNumber()
	if err != nil {
		return result, err
	}

	shippingAddress := strings.Join(
		filterEmpty([]string{
			addressLine,
			subdistrict,
			district,
			city,
			province,
			postalCode,
		}),
		", ",
	)

	var (
		postalCodePtr *string
		notePtr       *string
	)

	if postalCode != "" {
		postalCodePtr = &postalCode
	}

	if strings.TrimSpace(customerNote) != "" {
		note := strings.TrimSpace(customerNote)
		notePtr = &note
	}

	// 8. Buat order beserta informasi kupon.
	err = tx.QueryRow(ctx, `
		INSERT INTO orders (
			order_number,
			customer_id,
			status,
			subtotal,
			shipping_cost,
			discount_amount,
			grand_total,
			coupon_id,
			coupon_code,
			recipient_name,
			recipient_phone,
			shipping_address,
			shipping_city,
			shipping_province,
			shipping_postal_code,
			customer_note
		)
		VALUES (
			$1, $2, 'pending',
			$3, $4, $5, $6,
			$7, $8,
			$9, $10, $11, $12, $13, $14, $15
		)
		RETURNING
			id,
			order_number,
			status,
			subtotal,
			shipping_cost,
			discount_amount,
			grand_total,
			created_at,
			coupon_code
	`,
		orderNumber,
		customerID,
		subtotal,
		shippingCost,
		discountAmount,
		grandTotal,
		couponID,
		normalizedCode,
		recipientName,
		recipientPhone,
		shippingAddress,
		city,
		province,
		postalCodePtr,
		notePtr,
	).Scan(
		&result.ID,
		&result.OrderNumber,
		&result.Status,
		&result.Subtotal,
		&result.ShippingCost,
		&result.DiscountAmount,
		&result.GrandTotal,
		&result.CreatedAt,
		&result.CouponCode,
	)

	if err != nil {
		return result, err
	}

	// 9. Simpan penggunaan kupon dalam transaksi yang sama.
	if couponID != nil {
		var newUsedCount int64

		err = tx.QueryRow(ctx, `
			UPDATE coupons
			SET
				used_count = used_count + 1,
				updated_at = NOW()
			WHERE id = $1
			  AND (
				usage_limit IS NULL
				OR used_count < usage_limit
			  )
			RETURNING used_count
		`, *couponID).Scan(&newUsedCount)

		if errors.Is(err, pgx.ErrNoRows) {
			return result, ErrCouponUsageLimit
		}
		if err != nil {
			return result, err
		}

		_, err = tx.Exec(ctx, `
			INSERT INTO coupon_usages (
				coupon_id,
				customer_id,
				order_id,
				discount_amount
			)
			VALUES ($1, $2, $3, $4)
		`,
			*couponID,
			customerID,
			result.ID,
			discountAmount,
		)

		if err != nil {
			return result, err
		}
	}

	// 10. Simpan item, kurangi stok, dan catat inventory.
	for _, item := range items {
		lineTotal := item.Price * int64(item.Quantity)

		_, err = tx.Exec(ctx, `
			INSERT INTO order_items (
				order_id,
				product_id,
				variant_id,
				product_sku,
				product_name,
				quantity,
				unit_price,
				subtotal
			)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
		`,
			result.ID,
			item.ProductID,
			item.VariantID,
			item.VariantSKU,
			item.ProductName+" - "+item.VariantName,
			item.Quantity,
			item.Price,
			lineTotal,
		)

		if err != nil {
			return result, err
		}

		var stockAfter int32

		err = tx.QueryRow(ctx, `
			UPDATE product_variants
			SET
				stock_qty = stock_qty - $1,
				updated_at = NOW()
			WHERE id = $2
			  AND product_id = $3
			  AND is_active = TRUE
			  AND stock_qty >= $1
			RETURNING stock_qty
		`,
			item.Quantity,
			item.VariantID,
			item.ProductID,
		).Scan(&stockAfter)

		if errors.Is(err, pgx.ErrNoRows) {
			return result, ErrCheckoutStock
		}
		if err != nil {
			return result, err
		}

		_, err = tx.Exec(ctx, `
			INSERT INTO inventory_movements (
				product_id,
				variant_id,
				movement_type,
				quantity,
				stock_before,
				stock_after,
				reference_type,
				reference_id,
				note
			)
			VALUES ($1, $2, 'out', $3, $4, $5, $6, $7, $8)
		`,
			item.ProductID,
			item.VariantID,
			item.Quantity,
			item.Stock,
			stockAfter,
			"order",
			result.ID,
			"Stock deducted from checkout",
		)

		if err != nil {
			return result, err
		}
	}

	// 11. Kosongkan cart.
	_, err = tx.Exec(ctx, `
		DELETE FROM cart_items
		WHERE cart_id = $1
	`, cartID)

	if err != nil {
		return result, err
	}

	// 12. Commit seluruh transaksi.
	if err = tx.Commit(ctx); err != nil {
		return result, err
	}

	return result, nil
}

func (r *OrderRepository) GetCustomerOrders(
	ctx context.Context,
	customerID int64,
	limit int32,
	offset int32,
) ([]OrderSummary, error) {
	orders := make([]OrderSummary, 0)

	rows, err := r.pool.Query(ctx, `
		SELECT
			id,
			order_number,
			status,
			subtotal,
			shipping_cost,
			discount_amount,
			grand_total,
			created_at,
			coupon_code
		FROM orders
		WHERE customer_id = $1
		ORDER BY created_at DESC, id DESC
		LIMIT $2 OFFSET $3
	`,
		customerID,
		limit,
		offset,
	)

	if err != nil {
		return nil, err
	}
	defer rows.Close()

	for rows.Next() {
		var order OrderSummary

		err := rows.Scan(
			&order.ID,
			&order.OrderNumber,
			&order.Status,
			&order.Subtotal,
			&order.ShippingCost,
			&order.DiscountAmount,
			&order.GrandTotal,
			&order.CreatedAt,
			&order.CouponCode,
		)

		if err != nil {
			return nil, err
		}

		orders = append(orders, order)
	}

	if err := rows.Err(); err != nil {
		return nil, err
	}

	return orders, nil
}

func (r *OrderRepository) GetCustomerOrderDetail(
	ctx context.Context,
	customerID int64,
	orderID int64,
) (OrderDetail, error) {
	var order OrderDetail

	err := r.pool.QueryRow(ctx, `
		SELECT
			id,
			order_number,
			status,
			subtotal,
			shipping_cost,
			discount_amount,
			grand_total,
			created_at,
			coupon_code,
			recipient_name,
			recipient_phone,
			shipping_address,
			shipping_city,
			shipping_province,
			COALESCE(shipping_postal_code, ''),
			courier_name,
			tracking_number,
			shipped_at,
			completed_at,
			COALESCE(customer_note, '')
		FROM orders
		WHERE id = $1
		  AND customer_id = $2
	`,
		orderID,
		customerID,
	).Scan(
		&order.ID,
		&order.OrderNumber,
		&order.Status,
		&order.Subtotal,
		&order.ShippingCost,
		&order.DiscountAmount,
		&order.GrandTotal,
		&order.CreatedAt,
		&order.CouponCode,
		&order.RecipientName,
		&order.RecipientPhone,
		&order.ShippingAddress,
		&order.ShippingCity,
		&order.ShippingProvince,
		&order.ShippingPostalCode,
		&order.CourierName,
		&order.TrackingNumber,
		&order.ShippedAt,
		&order.CompletedAt,
		&order.CustomerNote,
	)

	if err != nil {
		return OrderDetail{}, err
	}

	order.Items = make([]OrderItemDetail, 0)

	rows, err := r.pool.Query(ctx, `
		SELECT
			id,
			product_sku,
			product_name,
			quantity,
			unit_price,
			subtotal
		FROM order_items
		WHERE order_id = $1
		ORDER BY id ASC
	`, order.ID)

	if err != nil {
		return OrderDetail{}, err
	}
	defer rows.Close()

	for rows.Next() {
		var item OrderItemDetail

		err := rows.Scan(
			&item.ID,
			&item.ProductSKU,
			&item.ProductName,
			&item.Quantity,
			&item.UnitPrice,
			&item.Subtotal,
		)

		if err != nil {
			return OrderDetail{}, err
		}

		order.Items = append(order.Items, item)
	}

	if err := rows.Err(); err != nil {
		return OrderDetail{}, err
	}

	return order, nil
}

func filterEmpty(values []string) []string {
	result := make([]string, 0, len(values))

	for _, value := range values {
		value = strings.TrimSpace(value)

		if value != "" {
			result = append(result, value)
		}
	}

	return result
}
