USE aiops_copilot;
SET SESSION time_zone = '+00:00';

START TRANSACTION;

INSERT INTO services (id, name)
VALUES ('svc-001', 'order-api');

INSERT INTO incidents (id, service_id, title)
VALUES ('inc-002', 'svc-001', 'database timeout');

INSERT INTO diagnoses (id, incident_id, status, result)
VALUES
    ('diag-001', 'inc-002', 'completed',
     'database connection timeout'),
    ('diag-002', 'inc-002', 'pending', NULL);

COMMIT;
