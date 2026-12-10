CREATE TABLE diagnosis_queue_capacity (
    id INT PRIMARY KEY
) ENGINE=InnoDB;
INSERT INTO diagnosis_queue_capacity VALUES (1);

CREATE TABLE diagnosis_outbox (
    diagnosis_id VARCHAR(64) COLLATE utf8mb4_0900_bin PRIMARY KEY,
    publish_at DATETIME(6) NOT NULL,
    dispatch_version BIGINT NOT NULL DEFAULT 0,
    attempt INT NOT NULL DEFAULT 0,
    execution_version BIGINT NOT NULL DEFAULT 0,
    available_at DATETIME(6) NOT NULL,
    lease_until DATETIME(6) NULL,
    INDEX due (publish_at, diagnosis_id),
    FOREIGN KEY (diagnosis_id) REFERENCES diagnoses(id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
ALTER TABLE diagnoses ADD COLUMN last_error VARCHAR(128) NULL;
