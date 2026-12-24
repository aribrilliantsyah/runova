-- Deploying Docker images from a registry: per-deployment image reference,
-- digest and start command; the app's start command and registry credential;
-- and the credentials themselves (token sealed by internal/secret).
CREATE TABLE registry_credentials (
    id         INTEGER PRIMARY KEY,
    user_id    INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    host       TEXT NOT NULL,
    username   TEXT NOT NULL,
    token_enc  TEXT NOT NULL,
    created_at INTEGER NOT NULL,
    UNIQUE(user_id, host)
);

ALTER TABLE deployments ADD image_ref TEXT NOT NULL DEFAULT '';
ALTER TABLE deployments ADD image_digest TEXT NOT NULL DEFAULT '';
ALTER TABLE deployments ADD start_cmd TEXT NOT NULL DEFAULT '';
ALTER TABLE apps ADD start_cmd TEXT NOT NULL DEFAULT '';
ALTER TABLE apps ADD registry_credential_id INTEGER REFERENCES registry_credentials(id);
