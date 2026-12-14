CREATE TABLE IF NOT EXISTS nexus_translation_defaults (
    id smallint PRIMARY KEY CHECK (id = 1),
    prompt text NOT NULL DEFAULT ''
);
