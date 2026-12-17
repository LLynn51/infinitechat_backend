CREATE TABLE IF NOT EXISTS outbox_quarantine (
    event_id BIGINT NOT NULL PRIMARY KEY,
    reason VARCHAR(128) NOT NULL,
    created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE IF NOT EXISTS event_dead_letter (
    topic VARCHAR(128) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    partition_id INT NOT NULL,
    offset_id BIGINT NOT NULL,
    reason VARCHAR(128) NOT NULL,
    payload MEDIUMBLOB NOT NULL,
    sha256 CHAR(64) NOT NULL,
    created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    PRIMARY KEY(topic,partition_id,offset_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE INDEX idx_outbox_stream ON event_outbox(topic,aggregate_key,published_at,created_at,event_id);
