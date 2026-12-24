package database

import (
	"database/sql"
	"errors"
	"fmt"
)

func (d *DB) SetUserTimezone(userID, timezone string) error {
	if userID == "" {
		return errors.New("userID cannot be empty")
	}
	if timezone == "" {
		return errors.New("timezone cannot be empty")
	}

	ctx, cancel := newCtx()
	defer cancel()

	query := `
	INSERT INTO user_timezones (user_id, timezone, updated_at) VALUES (?, ?, CURRENT_TIMESTAMP)
	ON CONFLICT(user_id) DO UPDATE SET timezone = excluded.timezone, updated_at = CURRENT_TIMESTAMP;`
	if _, err := d.conn.ExecContext(ctx, query, userID, timezone); err != nil {
		return fmt.Errorf("failed to set timezone for user %s: %w", userID, err)
	}
	return nil
}

func (d *DB) GetUserTimezone(userID string) (string, error) {
	if userID == "" {
		return "", errors.New("userID cannot be empty")
	}

	ctx, cancel := newCtx()
	defer cancel()

	query := `SELECT timezone FROM user_timezones WHERE user_id = ? LIMIT 1`
	var timezone string
	err := d.conn.QueryRowContext(ctx, query, userID).Scan(&timezone)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	if err != nil {
		return "", fmt.Errorf("failed to get timezone for user %s: %w", userID, err)
	}
	return timezone, nil
}
