CREATE TABLE IF NOT EXISTS direct_session (
    user_low BIGINT NOT NULL,
    user_high BIGINT NOT NULL,
    session_id BIGINT NOT NULL,
    PRIMARY KEY(user_low,user_high),
    UNIQUE KEY uk_direct_session(session_id),
    CONSTRAINT chk_direct_pair CHECK(user_low < user_high)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE IF NOT EXISTS friend_application_read (
    user_id BIGINT NOT NULL,
    application_id BIGINT NOT NULL,
    read_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    PRIMARY KEY(user_id,application_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE IF NOT EXISTS event_outbox (
    event_id BIGINT NOT NULL PRIMARY KEY,
    aggregate_key VARCHAR(128) NOT NULL,
    topic VARCHAR(128) NOT NULL,
    payload JSON NOT NULL,
    created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    published_at DATETIME(6) NULL,
    attempts INT NOT NULL DEFAULT 0,
    next_attempt DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    KEY idx_outbox_pending(published_at,next_attempt,created_at,event_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;
