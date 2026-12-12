CREATE TABLE IF NOT EXISTS session_sequence (
    session_id BIGINT NOT NULL PRIMARY KEY,
    last_seq BIGINT NOT NULL DEFAULT 0
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE IF NOT EXISTS message_index (
    message_id BIGINT NOT NULL PRIMARY KEY,
    session_id BIGINT NOT NULL,
    seq BIGINT NOT NULL,
    sender_id BIGINT NOT NULL,
    client_message_id VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    fingerprint CHAR(64) NOT NULL,
    body JSON NOT NULL,
    created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    UNIQUE KEY uk_session_seq(session_id,seq),
    UNIQUE KEY uk_sender_client(sender_id,client_message_id),
    KEY idx_session_unread(session_id,seq,sender_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE IF NOT EXISTS session_read_state (
    user_id BIGINT NOT NULL,
    session_id BIGINT NOT NULL,
    joined_seq BIGINT NOT NULL DEFAULT 0,
    read_seq BIGINT NOT NULL DEFAULT 0,
    updated_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    PRIMARY KEY(user_id,session_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE IF NOT EXISTS ws_ticket (
    ticket_hash CHAR(64) NOT NULL PRIMARY KEY,
    session_id CHAR(32) NOT NULL,
    user_id BIGINT NOT NULL,
    access_hash CHAR(64) NOT NULL,
    expires_at DATETIME(6) NOT NULL,
    consumed BOOLEAN NOT NULL DEFAULT FALSE,
    KEY idx_ticket_expiry(expires_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;
