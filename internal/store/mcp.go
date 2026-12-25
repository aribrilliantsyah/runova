package store

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"regexp"
	"strings"
	"time"
)

const mcpPrefix = "rnv_mcp_"

var mcpName = regexp.MustCompile(`^[A-Za-z0-9_-]{1,48}$`)
var ErrMCPKeyName = errors.New("use 1–48 letters, numbers, underscores or hyphens for the connection name")

func (s *Store) CreateMCPKey(ctx context.Context, user int64, name string, now time.Time) (string, error) {
	if !mcpName.MatchString(name) {
		return "", ErrMCPKeyName
	}
	var random [32]byte
	rand.Read(random[:])
	token := mcpPrefix + hex.EncodeToString(random[:])
	digest := sha256.Sum256([]byte(token))
	res, err := s.db.ExecContext(ctx, `INSERT INTO mcp_keys(user_id,name,digest,expires_at) VALUES(?,?,?,?)
	ON CONFLICT(user_id,name) DO UPDATE SET digest=excluded.digest, expires_at=excluded.expires_at
	WHERE mcp_keys.expires_at <= ?`, user, name, digest[:], now.Add(90*24*time.Hour).Unix(), now.Unix())
	if err != nil {
		return "", err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return "", ErrConflict
	}
	return token, nil
}

func (s *Store) MCPKeyOwner(ctx context.Context, token string, now time.Time) (id int64, expires int64, err error) {
	if len(token) != len(mcpPrefix)+64 || !strings.HasPrefix(token, mcpPrefix) {
		return 0, 0, ErrNotFound
	}
	digest := sha256.Sum256([]byte(token))
	err = s.db.QueryRowContext(ctx, `SELECT user_id,expires_at FROM mcp_keys WHERE digest=? AND expires_at>?`, digest[:], now.Unix()).Scan(&id, &expires)
	return id, expires, notFound(err, "MCP key")
}

func (s *Store) RevokeMCPKey(ctx context.Context, user int64, name string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM mcp_keys WHERE user_id=? AND name=?`, user, name)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

type MCPKey struct {
	Name    string `json:"name"`
	Expires int64  `json:"expires"`
}

func (s *Store) MCPKeys(ctx context.Context, user int64, now time.Time) ([]MCPKey, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT name,expires_at FROM mcp_keys WHERE user_id=? AND expires_at>? ORDER BY name`, user, now.Unix())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []MCPKey
	for rows.Next() {
		var k MCPKey
		if err := rows.Scan(&k.Name, &k.Expires); err != nil {
			return nil, err
		}
		out = append(out, k)
	}
	return out, rows.Err()
}
