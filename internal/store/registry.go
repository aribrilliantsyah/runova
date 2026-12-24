package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"

	"runova/internal/imageref"
)

// RegistryCredential is a user's login for one registry host. TokenEnc is the
// token sealed by internal/secret; it is never serialized.
type RegistryCredential struct {
	ID        int64  `json:"id"`
	UserID    int64  `json:"user_id"`
	Host      string `json:"host"`
	Username  string `json:"username"`
	TokenEnc  string `json:"-"`
	CreatedAt int64  `json:"created_at"`
}

const credCols = `id, user_id, host, username, token_enc, created_at`

func scanCredential(r scanner) (RegistryCredential, error) {
	var c RegistryCredential
	err := r.Scan(&c.ID, &c.UserID, &c.Host, &c.Username, &c.TokenEnc, &c.CreatedAt)
	return c, err
}

// CreateRegistryCredential stores c; ErrConflict when the user already has one for the host.
func (s *Store) CreateRegistryCredential(ctx context.Context, c RegistryCredential) (RegistryCredential, error) {
	res, err := s.db.ExecContext(ctx,
		`INSERT INTO registry_credentials(user_id, host, username, token_enc, created_at) VALUES(?,?,?,?,?)`,
		c.UserID, c.Host, c.Username, c.TokenEnc, c.CreatedAt)
	if isUnique(err) {
		return RegistryCredential{}, ErrConflict
	}
	if err != nil {
		return RegistryCredential{}, fmt.Errorf("create registry credential: %w", err)
	}
	if c.ID, err = res.LastInsertId(); err != nil {
		return RegistryCredential{}, fmt.Errorf("create registry credential: %w", err)
	}
	return c, nil
}

// RegistryCredentials lists the user's credentials by host.
func (s *Store) RegistryCredentials(ctx context.Context, userID int64) ([]RegistryCredential, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+credCols+` FROM registry_credentials WHERE user_id = ? ORDER BY host`, userID)
	if err != nil {
		return nil, fmt.Errorf("list registry credentials: %w", err)
	}
	defer rows.Close()
	out := []RegistryCredential{}
	for rows.Next() {
		c, err := scanCredential(rows)
		if err != nil {
			return nil, fmt.Errorf("list registry credentials: %w", err)
		}
		out = append(out, c)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list registry credentials: %w", err)
	}
	return out, nil
}

// RegistryCredential returns a credential owned by userID; another user's is ErrNotFound.
func (s *Store) RegistryCredential(ctx context.Context, id, userID int64) (RegistryCredential, error) {
	c, err := scanCredential(s.db.QueryRowContext(ctx,
		`SELECT `+credCols+` FROM registry_credentials WHERE id = ? AND user_id = ?`, id, userID))
	return c, notFound(err, "registry credential")
}

// UpdateRegistryCredential replaces the username and sealed token of the
// user's credential; another user's is ErrNotFound.
func (s *Store) UpdateRegistryCredential(ctx context.Context, id, userID int64, username, tokenEnc string) (RegistryCredential, error) {
	res, err := s.db.ExecContext(ctx, `UPDATE registry_credentials SET username = ?, token_enc = ? WHERE id = ? AND user_id = ?`, username, tokenEnc, id, userID)
	if err != nil {
		return RegistryCredential{}, fmt.Errorf("update registry credential: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return RegistryCredential{}, notFound(sql.ErrNoRows, "registry credential")
	}
	return s.RegistryCredential(ctx, id, userID)
}

// DeleteRegistryCredential removes the credential; while apps still use it the
// error names them and nothing is deleted.
func (s *Store) DeleteRegistryCredential(ctx context.Context, id, userID int64) error {
	return s.withTx(ctx, func(tx *sql.Tx) error {
		if err := notFound(tx.QueryRowContext(ctx,
			`SELECT id FROM registry_credentials WHERE id = ? AND user_id = ?`, id, userID).Scan(&id), "registry credential"); err != nil {
			return err
		}
		names, err := appsUsingCredential(ctx, tx, id)
		if err != nil {
			return err
		}
		if len(names) > 0 {
			return fmt.Errorf("Kredensial masih dipakai app: %s", strings.Join(names, ", "))
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM registry_credentials WHERE id = ?`, id); err != nil {
			return fmt.Errorf("delete registry credential: %w", err)
		}
		return nil
	})
}

// AppsUsingCredential lists the names of the apps that pull with the credential.
func (s *Store) AppsUsingCredential(ctx context.Context, id int64) ([]string, error) {
	return appsUsingCredential(ctx, s.db, id)
}

func appsUsingCredential(ctx context.Context, q interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}, id int64) ([]string, error) {
	rows, err := q.QueryContext(ctx, `SELECT name FROM apps WHERE registry_credential_id = ? ORDER BY name`, id)
	if err != nil {
		return nil, fmt.Errorf("list apps using credential: %w", err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			return nil, fmt.Errorf("list apps using credential: %w", err)
		}
		out = append(out, n)
	}
	return out, rows.Err()
}

// ImageRefsInUse returns the repo@digest of the keep newest deployments of
// every app, of each app's current deployment (it can be older after failed
// deploys), and of every image upload that is still waiting to be deployed.
func (s *Store) ImageRefsInUse(ctx context.Context, keep int) (map[string]bool, error) {
	out := map[string]bool{}
	add := func(rows *sql.Rows, err error) error {
		if err != nil {
			return fmt.Errorf("list image refs in use: %w", err)
		}
		defer rows.Close()
		for rows.Next() {
			var ref, digest string
			if err := rows.Scan(&ref, &digest); err != nil {
				return fmt.Errorf("list image refs in use: %w", err)
			}
			if r, err := imageref.Parse(ref); err == nil && digest != "" {
				out[r.Pinned(digest)] = true
			}
		}
		return rows.Err()
	}
	if err := add(s.db.QueryContext(ctx,
		`SELECT image_ref, image_digest FROM (
			SELECT id, image_ref, image_digest, row_number() OVER (PARTITION BY app_id ORDER BY number DESC) AS rn FROM deployments
		 ) WHERE (rn <= ? OR id IN (SELECT current_deployment_id FROM apps)) AND image_digest <> ''`, keep)); err != nil {
		return nil, err
	}
	if err := add(s.db.QueryContext(ctx,
		`SELECT coalesce(json_extract(report, '$.image_ref'), ''), coalesce(json_extract(report, '$.digest'), '')
		 FROM uploads WHERE json_extract(report, '$.kind') = 'image'`)); err != nil {
		return nil, err
	}
	return out, nil
}

// encodeCmd stores a start command as a JSON array; empty means the image's own.
func encodeCmd(cmd []string) string {
	if len(cmd) == 0 {
		return ""
	}
	raw, _ := json.Marshal(cmd) // plain strings: cannot fail
	return string(raw)
}

func decodeCmd(raw string) ([]string, error) {
	if raw == "" {
		return nil, nil
	}
	var cmd []string
	return cmd, json.Unmarshal([]byte(raw), &cmd)
}
