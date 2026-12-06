-- Run after selecting the application database. Existing rows retain NULL log_text.
ALTER TABLE diagnoses ADD COLUMN log_text TEXT NULL;
