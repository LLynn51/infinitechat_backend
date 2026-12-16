CREATE TABLE IF NOT EXISTS media_upload (
    upload_id BIGINT NOT NULL PRIMARY KEY,
    user_id BIGINT NOT NULL,
    purpose VARCHAR(16) NOT NULL,
    session_id BIGINT NOT NULL DEFAULT 0,
    pending_key VARCHAR(255) NOT NULL,
    final_key VARCHAR(255) NOT NULL DEFAULT '',
    public_url VARCHAR(512) NOT NULL,
    content_type VARCHAR(64) NOT NULL,
    max_bytes BIGINT NOT NULL,
    size_bytes BIGINT NOT NULL DEFAULT 0,
    sha256 CHAR(64) NOT NULL DEFAULT '',
    status TINYINT NOT NULL DEFAULT 0,
    expires_at DATETIME(6) NOT NULL,
    created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    KEY idx_media_owner(user_id,status,expires_at),
    KEY idx_media_session(session_id,status)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE IF NOT EXISTS wallet_operation (
    operation_key VARCHAR(128) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    user_id BIGINT NOT NULL,
    amount BIGINT NOT NULL,
    type TINYINT NOT NULL,
    related_id BIGINT NOT NULL,
    balance_log_id BIGINT NOT NULL,
    created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    PRIMARY KEY(operation_key,user_id),
    UNIQUE KEY uk_wallet_log(balance_log_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;
