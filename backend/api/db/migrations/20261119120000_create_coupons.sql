
-- +goose Up

CREATE TABLE coupons (
    id BIGSERIAL PRIMARY KEY,
    code VARCHAR(50) NOT NULL,
    name VARCHAR(150) NOT NULL,
    description TEXT,

    discount_type VARCHAR(20) NOT NULL
        CHECK (discount_type IN ('fixed', 'percentage')),

    discount_value BIGINT NOT NULL
        CHECK (discount_value > 0),

    min_purchase BIGINT NOT NULL DEFAULT 0
        CHECK (min_purchase >= 0),

    max_discount BIGINT
        CHECK (max_discount IS NULL OR max_discount > 0),

    usage_limit BIGINT
        CHECK (usage_limit IS NULL OR usage_limit > 0),

    usage_limit_per_customer BIGINT
        CHECK (
            usage_limit_per_customer IS NULL
            OR usage_limit_per_customer > 0
        ),

    used_count BIGINT NOT NULL DEFAULT 0
        CHECK (used_count >= 0),

    starts_at TIMESTAMPTZ NOT NULL,
    expires_at TIMESTAMPTZ NOT NULL,

    is_active BOOLEAN NOT NULL DEFAULT TRUE,

    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    CONSTRAINT coupons_code_unique UNIQUE (code),
    CONSTRAINT coupons_valid_period CHECK (expires_at > starts_at),
    CONSTRAINT coupons_percentage_valid CHECK (
        discount_type <> 'percentage'
        OR discount_value <= 100
    )
);

CREATE TABLE coupon_usages (
    id BIGSERIAL PRIMARY KEY,

    coupon_id BIGINT NOT NULL
        REFERENCES coupons(id) ON DELETE RESTRICT,

    customer_id BIGINT NOT NULL
        REFERENCES customers(id) ON DELETE RESTRICT,

    order_id BIGINT NOT NULL
        REFERENCES orders(id) ON DELETE RESTRICT,

    discount_amount BIGINT NOT NULL
        CHECK (discount_amount >= 0),

    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    CONSTRAINT coupon_usages_order_unique UNIQUE (order_id)
);

CREATE INDEX idx_coupon_usages_coupon_customer
    ON coupon_usages (coupon_id, customer_id);

CREATE INDEX idx_coupons_active_period
    ON coupons (is_active, starts_at, expires_at);

ALTER TABLE orders
    ADD COLUMN coupon_id BIGINT
        REFERENCES coupons(id) ON DELETE RESTRICT,
    ADD COLUMN coupon_code VARCHAR(50);

-- +goose Down

ALTER TABLE orders
    DROP COLUMN IF EXISTS coupon_code,
    DROP COLUMN IF EXISTS coupon_id;

DROP TABLE IF EXISTS coupon_usages;
DROP TABLE IF EXISTS coupons;
