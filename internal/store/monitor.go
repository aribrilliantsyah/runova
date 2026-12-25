package store

import (
	"context"
	"time"
)

const MonitorLoginMinutes = 15

type MonitorCounts struct {
	Users          int `json:"users"`
	Apps           int `json:"apps"`
	Running        int `json:"running"`
	Failed         int `json:"failed"`
	Stopped        int `json:"stopped"`
	Starting       int `json:"starting"`
	Databases      int `json:"databases"`
	FailedLogins   int `json:"failed_logins"`
	FailedLoginIPs int `json:"failed_login_ips"`
}

func (s *Store) MonitorCounts(ctx context.Context, now time.Time) (c MonitorCounts, err error) {
	err = s.db.QueryRowContext(ctx, `SELECT
		(SELECT count(*) FROM users),
		inventory.total, inventory.running, inventory.failed, inventory.stopped, inventory.starting,
		(SELECT count(*) FROM databases),
		logins.total, logins.ips
		FROM (SELECT count(*) AS total, coalesce(sum(status = ?1), 0) AS running,
			coalesce(sum(status = ?2), 0) AS failed, coalesce(sum(status = ?3), 0) AS stopped,
			coalesce(sum(status IN (?4, ?5)), 0) AS starting FROM apps) AS inventory
		CROSS JOIN (SELECT count(*) AS total, count(DISTINCT nullif(ip, '')) AS ips
			FROM activity WHERE at > ?6 AND at <= ?7 AND action = ?8) AS logins`,
		AppRunning, AppFailed, AppStopped, AppStarting, AppDeploying,
		now.Add(-MonitorLoginMinutes*time.Minute).UnixMilli(), now.UnixMilli(), ActLoginFailed).
		Scan(&c.Users, &c.Apps, &c.Running, &c.Failed, &c.Stopped, &c.Starting, &c.Databases, &c.FailedLogins, &c.FailedLoginIPs)
	return c, err
}

// MonitorLoginHistory returns one count per minute, oldest first, ending at now.
func (s *Store) MonitorLoginHistory(ctx context.Context, now time.Time) ([MonitorLoginMinutes]int, error) {
	var counts [MonitorLoginMinutes]int
	end := now.UnixMilli() + 1
	width := time.Minute.Milliseconds()
	start := end - MonitorLoginMinutes*width
	rows, err := s.db.QueryContext(ctx, `SELECT (at - ?1) / ?2 AS minute, count(*)
		FROM activity WHERE at >= ?1 AND at < ?3 AND action = ?4 GROUP BY minute`,
		start, width, end, ActLoginFailed)
	if err != nil {
		return counts, err
	}
	defer rows.Close()
	for rows.Next() {
		var minute, count int
		if err := rows.Scan(&minute, &count); err != nil {
			return counts, err
		}
		counts[minute] = count
	}
	return counts, rows.Err()
}
