package store

import (
	"context"
	"database/sql"
	"fmt"
)

// TelegramBot is the server's bot. TokenEnc is sealed by internal/secret.
type TelegramBot struct {
	BotID    int64
	Username string
	TokenEnc string
}

// TelegramChat is the private chat a user's notifications go to.
type TelegramChat struct {
	ChatID   int64  `json:"-"`
	Name     string `json:"name"`
	LinkedAt int64  `json:"linked_at"`
}

// TelegramMessage is a notification waiting to be sent to its owner's chat.
type TelegramMessage struct {
	Notification
	ChatID int64
}

// TelegramBot returns the server's bot, or ErrNotFound.
func (s *Store) TelegramBot(ctx context.Context) (TelegramBot, error) {
	var b TelegramBot
	err := s.db.QueryRowContext(ctx, `SELECT bot_id, username, token_enc FROM telegram_bot`).Scan(&b.BotID, &b.Username, &b.TokenEnc)
	return b, notFound(err, "telegram bot")
}

// SetTelegramBot replaces the bot. A bot can only write to people who started
// it, so another bot drops every linked chat; a new token of the same bot does not.
func (s *Store) SetTelegramBot(ctx context.Context, b TelegramBot) error {
	return s.withTx(ctx, func(tx *sql.Tx) error {
		if err := dropTelegram(ctx, tx, `bot_id <> ?`, b.BotID); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO telegram_bot(id, bot_id, username, token_enc) VALUES(1,?,?,?)
			ON CONFLICT(id) DO UPDATE SET bot_id = excluded.bot_id, username = excluded.username, token_enc = excluded.token_enc`,
			b.BotID, b.Username, b.TokenEnc); err != nil {
			return fmt.Errorf("set telegram bot: %w", err)
		}
		return nil
	})
}

// DeleteTelegramBot removes the bot and every linked chat.
func (s *Store) DeleteTelegramBot(ctx context.Context) error {
	return s.withTx(ctx, func(tx *sql.Tx) error { return dropTelegram(ctx, tx, `1 = 1`) })
}

// dropTelegram removes the bot when it matches where, with its chats and queue.
func dropTelegram(ctx context.Context, tx *sql.Tx, where string, args ...any) error {
	res, err := tx.ExecContext(ctx, `DELETE FROM telegram_bot WHERE `+where, args...)
	if err != nil {
		return fmt.Errorf("delete telegram bot: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return nil
	}
	for _, q := range []string{`DELETE FROM telegram_chats`, `UPDATE notifications SET telegram_pending = 0 WHERE telegram_pending = 1`} {
		if _, err := tx.ExecContext(ctx, q); err != nil {
			return fmt.Errorf("delete telegram chats: %w", err)
		}
	}
	return nil
}

// TelegramChat returns the user's linked chat, or ErrNotFound.
func (s *Store) TelegramChat(ctx context.Context, userID int64) (TelegramChat, error) {
	var c TelegramChat
	err := s.db.QueryRowContext(ctx, `SELECT chat_id, name, linked_at FROM telegram_chats WHERE user_id = ?`, userID).Scan(&c.ChatID, &c.Name, &c.LinkedAt)
	return c, notFound(err, "telegram chat")
}

// TelegramChatCount is how many users linked a chat.
func (s *Store) TelegramChatCount(ctx context.Context) (n int, err error) {
	if err = s.db.QueryRowContext(ctx, `SELECT count(*) FROM telegram_chats`).Scan(&n); err != nil {
		err = fmt.Errorf("count telegram chats: %w", err)
	}
	return n, err
}

// LinkTelegram stores or replaces the user's chat. Only notifications from now on are sent.
func (s *Store) LinkTelegram(ctx context.Context, userID int64, c TelegramChat) error {
	if _, err := s.db.ExecContext(ctx, `INSERT INTO telegram_chats(user_id, chat_id, name, linked_at) VALUES(?,?,?,?)
		ON CONFLICT(user_id) DO UPDATE SET chat_id = excluded.chat_id, name = excluded.name, linked_at = excluded.linked_at`,
		userID, c.ChatID, c.Name, c.LinkedAt); err != nil {
		return fmt.Errorf("link telegram: %w", err)
	}
	return nil
}

// UnlinkTelegram removes the user's chat and what still waited for it; it
// reports whether there was one.
func (s *Store) UnlinkTelegram(ctx context.Context, userID int64) (was bool, err error) {
	err = s.withTx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `DELETE FROM telegram_chats WHERE user_id = ?`, userID)
		if err != nil {
			return fmt.Errorf("unlink telegram: %w", err)
		}
		n, _ := res.RowsAffected()
		was = n > 0
		if _, err := tx.ExecContext(ctx, `UPDATE notifications SET telegram_pending = 0 WHERE user_id = ? AND telegram_pending = 1`, userID); err != nil {
			return fmt.Errorf("unlink telegram: %w", err)
		}
		return nil
	})
	return was, err
}

// PendingTelegram returns the oldest notifications still to be sent. Those
// from before since are given up: news that old would only confuse.
func (s *Store) PendingTelegram(ctx context.Context, since int64, limit int) ([]TelegramMessage, error) {
	if _, err := s.db.ExecContext(ctx, `UPDATE notifications SET telegram_pending = 0 WHERE telegram_pending = 1 AND at < ?`, since); err != nil {
		return nil, fmt.Errorf("expire telegram messages: %w", err)
	}
	rows, err := s.db.QueryContext(ctx, `SELECT n.id, n.user_id, n.at, n.level, n.title, n.body, n.app_id, c.chat_id
		FROM notifications n JOIN telegram_chats c ON c.user_id = n.user_id
		WHERE n.telegram_pending = 1 ORDER BY n.id LIMIT ?`, limit)
	if err != nil {
		return nil, fmt.Errorf("list telegram messages: %w", err)
	}
	defer rows.Close()
	var out []TelegramMessage
	for rows.Next() {
		var m TelegramMessage
		if err := rows.Scan(&m.ID, &m.UserID, &m.At, &m.Level, &m.Title, &m.Body, &m.AppID, &m.ChatID); err != nil {
			return nil, fmt.Errorf("list telegram messages: %w", err)
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// TelegramSent takes a notification off the queue.
func (s *Store) TelegramSent(ctx context.Context, id int64) error {
	if _, err := s.db.ExecContext(ctx, `UPDATE notifications SET telegram_pending = 0 WHERE id = ?`, id); err != nil {
		return fmt.Errorf("mark telegram message: %w", err)
	}
	return nil
}
