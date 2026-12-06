-- Removes stored input logs; use only when intentionally rolling back Day 4.
ALTER TABLE diagnoses DROP COLUMN log_text;
