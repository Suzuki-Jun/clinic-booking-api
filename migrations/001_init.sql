-- 001_init.sql: クリニック順番待ち予約API 初期スキーマ

CREATE TABLE IF NOT EXISTS daily_counters (
    queue_date DATE PRIMARY KEY,
    last_number INTEGER NOT NULL CHECK (last_number >= 1)
);

CREATE TABLE IF NOT EXISTS tickets (
    id UUID PRIMARY KEY,
    queue_date DATE NOT NULL,
    ticket_number INTEGER NOT NULL CHECK (ticket_number >= 1),
    patient_id VARCHAR(64) NOT NULL CHECK (char_length(btrim(patient_id)) BETWEEN 1 AND 64),
    status VARCHAR(20) NOT NULL CHECK (status IN ('waiting', 'called', 'done', 'canceled', 'no_show')),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT uq_tickets_queue_date_number UNIQUE (queue_date, ticket_number)
);

CREATE UNIQUE INDEX IF NOT EXISTS uq_tickets_active_patient_per_day
    ON tickets (queue_date, patient_id)
    WHERE status IN ('waiting', 'called');

CREATE INDEX IF NOT EXISTS idx_tickets_queue_date_status_number
    ON tickets (queue_date, status, ticket_number);
