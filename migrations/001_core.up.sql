CREATE DATABASE IF NOT EXISTS aiops_copilot
    CHARACTER SET utf8mb4;

USE aiops_copilot;

SET SESSION time_zone = '+00:00';

CREATE TABLE services (
    id VARCHAR(64) NOT NULL,
    name VARCHAR(128) NOT NULL,
    created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),

    PRIMARY KEY (id)
) ENGINE = InnoDB
  DEFAULT CHARSET = utf8mb4
  COLLATE = utf8mb4_0900_bin;

CREATE TABLE incidents (
    id VARCHAR(64) NOT NULL,
    service_id VARCHAR(64) NOT NULL,
    title VARCHAR(255) NOT NULL,
    created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),

    PRIMARY KEY (id),

    CONSTRAINT fk_incidents_service
        FOREIGN KEY (service_id) REFERENCES services(id)
        ON DELETE RESTRICT
) ENGINE = InnoDB
  DEFAULT CHARSET = utf8mb4
  COLLATE = utf8mb4_0900_bin;

CREATE TABLE diagnoses (
    id VARCHAR(64) NOT NULL,
    incident_id VARCHAR(64) NOT NULL,
    status VARCHAR(16) NOT NULL DEFAULT 'pending',
    result TEXT NULL,
    created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    updated_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3)
        ON UPDATE CURRENT_TIMESTAMP(3),

    PRIMARY KEY (id),

    CONSTRAINT fk_diagnoses_incident
        FOREIGN KEY (incident_id) REFERENCES incidents(id)
        ON DELETE RESTRICT,

    CONSTRAINT chk_diagnoses_status
        CHECK (status IN ('pending', 'running', 'completed', 'failed')),

    CONSTRAINT chk_completed_result
        CHECK (
            status <> 'completed'
            OR (result IS NOT NULL AND CHAR_LENGTH(result) > 0)
        )
) ENGINE = InnoDB
  DEFAULT CHARSET = utf8mb4
  COLLATE = utf8mb4_0900_bin;
