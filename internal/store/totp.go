package store

import (
	"context"
	"database/sql"
	"errors"
)

type TOTP struct {
	Secret    string
	ExpiresAt int64
	LastStep  int64
}

func (t TOTP) Enabled() bool { return t.ExpiresAt == 0 }

func (s *Store) TOTP(ctx context.Context, id int64) (TOTP, error) {
	var t TOTP
	err := s.db.QueryRowContext(ctx, "SELECT secret,expires_at,last_step FROM user_totp WHERE user_id=?", id).Scan(&t.Secret, &t.ExpiresAt, &t.LastStep)
	return t, notFound(err, "authenticator")
}

func changed(result sql.Result, err error) error {
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return ErrConflict
	}
	return nil
}

func (s *Store) BeginTOTP(ctx context.Context, id int64, secret string, expires int64) error {
	return changed(s.db.ExecContext(ctx, `INSERT INTO user_totp(user_id,secret,expires_at) VALUES(?,?,?)
		ON CONFLICT(user_id) DO UPDATE SET secret=excluded.secret,expires_at=excluded.expires_at WHERE user_totp.expires_at<>0`, id, secret, expires))
}

func (s *Store) EnableTOTP(ctx context.Context, id int64, secret string, now, step int64) error {
	return s.withTx(ctx, func(tx *sql.Tx) error {
		if err := changed(tx.ExecContext(ctx, `UPDATE user_totp SET expires_at=0,last_step=? WHERE user_id=? AND secret=? AND expires_at>?`, step, id, secret, now)); err != nil {
			return err
		}
		return revokeCredentials(ctx, tx, id)
	})
}

func (s *Store) UseTOTP(ctx context.Context, id int64, secret string, step int64) error {
	return changed(s.db.ExecContext(ctx, `UPDATE user_totp SET last_step=? WHERE user_id=? AND secret=? AND expires_at=0 AND last_step<?`, step, id, secret, step))
}

func (s *Store) DisableTOTP(ctx context.Context, id int64, secret string, step int64) error {
	return s.withTx(ctx, func(tx *sql.Tx) error {
		if err := changed(tx.ExecContext(ctx, `DELETE FROM user_totp WHERE user_id=? AND secret=? AND expires_at=0 AND last_step<?`, id, secret, step)); err != nil {
			return err
		}
		return revokeCredentials(ctx, tx, id)
	})
}

func (s *Store) ResetTOTP(ctx context.Context, id int64) error {
	return s.withTx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `DELETE FROM user_totp WHERE user_id=?`, id); err != nil {
			return err
		}
		return revokeCredentials(ctx, tx, id)
	})
}

func revokeCredentials(ctx context.Context, tx *sql.Tx, id int64) error {
	_, sessions := tx.ExecContext(ctx, `DELETE FROM sessions WHERE user_id=?`, id)
	_, keys := tx.ExecContext(ctx, `DELETE FROM mcp_keys WHERE user_id=?`, id)
	return errors.Join(sessions, keys)
}
