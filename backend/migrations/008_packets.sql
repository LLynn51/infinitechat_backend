CREATE TABLE IF NOT EXISTS packet_state (
    packet_id BIGINT NOT NULL PRIMARY KEY,
    receiver_id BIGINT NOT NULL DEFAULT 0,
    message_id BIGINT NOT NULL,
    expires_at DATETIME(6) NOT NULL,
    remaining_amount BIGINT NOT NULL,
    remaining_count INT NOT NULL,
    refunded_amount BIGINT NOT NULL DEFAULT 0,
    UNIQUE KEY uk_packet_message(message_id),
    KEY idx_packet_due(expires_at,remaining_count,packet_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE IF NOT EXISTS packet_request (
    sender_id BIGINT NOT NULL,
    client_id VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    packet_id BIGINT NOT NULL,
    fingerprint CHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    PRIMARY KEY(sender_id,client_id),
    UNIQUE KEY uk_packet_request(packet_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE IF NOT EXISTS packet_share (
    packet_id BIGINT NOT NULL,
    ordinal INT NOT NULL,
    amount BIGINT NOT NULL,
    receiver_id BIGINT NULL,
    claimed_at DATETIME(6) NULL,
    PRIMARY KEY(packet_id,ordinal),
    UNIQUE KEY uk_packet_share_receiver(packet_id,receiver_id),
    CONSTRAINT chk_packet_share_positive CHECK(amount>0 AND amount<=20000)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE IF NOT EXISTS packet_eligible (
    packet_id BIGINT NOT NULL,
    user_id BIGINT NOT NULL,
    PRIMARY KEY(packet_id,user_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;
