-- 002_sessions.sql: 午前診・午後診の区分と受付開閉テーブルの追加

CREATE TABLE IF NOT EXISTS reception_sessions (
    queue_date DATE NOT NULL,
    session_type VARCHAR(20) NOT NULL CHECK (session_type IN ('morning', 'afternoon')),
    status VARCHAR(20) NOT NULL CHECK (status IN ('open', 'closed')),
    opened_at TIMESTAMPTZ,
    closed_at TIMESTAMPTZ,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (queue_date, session_type)
);

-- 同日に open 状態の診療区分は最大1つに制限する
CREATE UNIQUE INDEX IF NOT EXISTS uq_reception_sessions_one_open_per_day
    ON reception_sessions (queue_date)
    WHERE status = 'open';

-- daily_counters: (queue_date, session_type) ごとに 1 から採番
ALTER TABLE daily_counters
    ADD COLUMN IF NOT EXISTS session_type VARCHAR(20) NOT NULL DEFAULT 'morning'
    CHECK (session_type IN ('morning', 'afternoon'));

ALTER TABLE daily_counters
    DROP CONSTRAINT IF EXISTS daily_counters_pkey;

ALTER TABLE daily_counters
    ADD PRIMARY KEY (queue_date, session_type);

ALTER TABLE daily_counters
    ALTER COLUMN session_type DROP DEFAULT;

-- tickets: session_type カラム追加と制約・インデックスの再構成
ALTER TABLE tickets
    ADD COLUMN IF NOT EXISTS session_type VARCHAR(20) NOT NULL DEFAULT 'morning'
    CHECK (session_type IN ('morning', 'afternoon'));

ALTER TABLE tickets
    ALTER COLUMN session_type DROP DEFAULT;

ALTER TABLE tickets
    DROP CONSTRAINT IF EXISTS uq_tickets_queue_date_number;

ALTER TABLE tickets
    DROP CONSTRAINT IF EXISTS uq_tickets_queue_date_session_number;

ALTER TABLE tickets
    ADD CONSTRAINT uq_tickets_queue_date_session_number UNIQUE (queue_date, session_type, ticket_number);

DROP INDEX IF EXISTS uq_tickets_active_patient_per_day;

CREATE UNIQUE INDEX IF NOT EXISTS uq_tickets_active_patient_per_session
    ON tickets (queue_date, session_type, patient_id)
    WHERE status IN ('waiting', 'called');

DROP INDEX IF EXISTS idx_tickets_queue_date_status_number;

CREATE INDEX IF NOT EXISTS idx_tickets_queue_date_session_status_number
    ON tickets (queue_date, session_type, status, ticket_number);
