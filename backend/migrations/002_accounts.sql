CREATE TABLE IF NOT EXISTS auth_session (
    session_id CHAR(32) NOT NULL PRIMARY KEY,
    user_id BIGINT NOT NULL,
    access_hash CHAR(64) NOT NULL,
    refresh_hash CHAR(64) NOT NULL,
    access_expires DATETIME(6) NOT NULL,
    refresh_expires DATETIME(6) NOT NULL,
    revoked BOOLEAN NOT NULL DEFAULT FALSE,
    created_time DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    updated_time DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    UNIQUE KEY uk_access_hash(access_hash),
    UNIQUE KEY uk_refresh_hash(refresh_hash),
    KEY idx_user_session(user_id,revoked),
    KEY idx_session_expiry(refresh_expires)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE IF NOT EXISTS auth_spent_refresh (
    token_hash CHAR(64) NOT NULL PRIMARY KEY,
    session_id CHAR(32) NOT NULL,
    expires_at DATETIME(6) NOT NULL,
    KEY idx_spent_expiry(expires_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE IF NOT EXISTS verification_code (
    account VARCHAR(128) NOT NULL,
    purpose VARCHAR(16) NOT NULL,
    code_hash CHAR(64) NOT NULL,
    expires_at DATETIME(6) NOT NULL,
    resend_after DATETIME(6) NOT NULL,
    attempts INT NOT NULL DEFAULT 0,
    consumed BOOLEAN NOT NULL DEFAULT FALSE,
    PRIMARY KEY(account,purpose)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE IF NOT EXISTS auth_rate_limit (
    limit_key CHAR(64) NOT NULL PRIMARY KEY,
    hits INT NOT NULL,
    expires_at DATETIME(6) NOT NULL,
    KEY idx_rate_expiry(expires_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;
