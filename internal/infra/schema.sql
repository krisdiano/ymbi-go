CREATE TABLE IF NOT EXISTS daily_sales (
    biz_date DATE NOT NULL,
    channel_level1 VARCHAR,
    channel_level2 VARCHAR,
    channel_level3 VARCHAR,
    category_level1 VARCHAR,
    category_level2 VARCHAR,
    category_level3 VARCHAR,
    product_id VARCHAR NOT NULL,
    product_name VARCHAR,
    net_valid_quantity BIGINT NOT NULL,
    net_valid_amount DECIMAL(18, 2) NOT NULL,
    net_delivered_quantity BIGINT NOT NULL,
    net_delivered_amount DECIMAL(18, 2) NOT NULL
);

-- Authentication sessions share the business database; expires_at is Unix seconds.
CREATE TABLE IF NOT EXISTS auth_sessions (
    token_hash VARCHAR PRIMARY KEY,
    username VARCHAR NOT NULL,
    expires_at BIGINT NOT NULL
);

CREATE TABLE IF NOT EXISTS product_groups (
    id VARCHAR PRIMARY KEY,
    name VARCHAR NOT NULL,
    members JSON NOT NULL
);

CREATE TABLE IF NOT EXISTS monthly_targets (
    biz_month_date DATE NOT NULL CHECK (day(biz_month_date) = 1),
    channel_level2 VARCHAR NOT NULL,
    product_group_id VARCHAR NOT NULL,
    product_group_name VARCHAR NOT NULL,
    net_valid_quantity BIGINT NOT NULL,
    net_valid_amount DECIMAL(18,2) NOT NULL,
    net_delivered_quantity BIGINT NOT NULL,
    net_delivered_amount DECIMAL(18,2) NOT NULL,
    PRIMARY KEY (biz_month_date, channel_level2, product_group_id)
);

CREATE TABLE IF NOT EXISTS monthly_target_catalogs (
    biz_month_date DATE PRIMARY KEY CHECK (day(biz_month_date) = 1),
    catalog JSON NOT NULL
);
