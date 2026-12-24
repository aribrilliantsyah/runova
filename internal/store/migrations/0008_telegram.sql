-- Telegram notifications: the server's one bot (token sealed by internal/secret),
-- the chat each user linked, and which notifications still have to be sent.
CREATE TABLE telegram_bot (
    id        INTEGER PRIMARY KEY CHECK (id = 1),
    bot_id    INTEGER NOT NULL,
    username  TEXT NOT NULL,
    token_enc TEXT NOT NULL
);

CREATE TABLE telegram_chats (
    user_id   INTEGER PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
    chat_id   INTEGER NOT NULL,
    name      TEXT NOT NULL,
    linked_at INTEGER NOT NULL
);

ALTER TABLE notifications ADD telegram_pending INTEGER NOT NULL DEFAULT 0;
CREATE INDEX notifications_telegram ON notifications(id) WHERE telegram_pending = 1;
