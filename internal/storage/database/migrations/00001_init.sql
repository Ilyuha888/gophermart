-- AI-log: written by an agent (Claude) from the owner's schema; the owner designed every table, column and index.

-- +goose Up
CREATE TABLE users (
  id            BIGSERIAL PRIMARY KEY,
  login         TEXT NOT NULL UNIQUE,
  password_hash TEXT NOT NULL,
  created_at    TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE TABLE orders (
  number      TEXT PRIMARY KEY,
  user_id     BIGINT NOT NULL REFERENCES users(id),
  status      TEXT NOT NULL DEFAULT 'NEW' CHECK (status IN
              ('NEW','PROCESSING','INVALID','PROCESSED')),
  accrual     BIGINT,            -- hundredths, NULL = none
  uploaded_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX ON orders (user_id, uploaded_at DESC);
CREATE INDEX ON orders (uploaded_at)
  WHERE status IN ('NEW','PROCESSING');
CREATE TABLE withdrawals (
  id           BIGSERIAL PRIMARY KEY,
  user_id      BIGINT NOT NULL REFERENCES users(id),
  order_number TEXT NOT NULL UNIQUE,
  sum          BIGINT NOT NULL CHECK (sum > 0),
  processed_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX ON withdrawals (user_id, processed_at DESC);

-- +goose Down
DROP TABLE withdrawals;
DROP TABLE orders;
DROP TABLE users;
