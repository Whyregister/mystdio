package db

import (
	"context"
)

func (s *Store) Setting(ctx context.Context, key string) (string, error) {
	var value string
	err := s.DB.QueryRowContext(ctx, "SELECT value FROM settings WHERE key=?", key).Scan(&value)
	return value, err
}

func (s *Store) InitSetting(ctx context.Context, key, value string) (string, error) {
	_, err := s.DB.ExecContext(ctx, "INSERT INTO settings(key, value) VALUES(?, ?) ON CONFLICT(key) DO NOTHING", key, value)
	if err != nil {
		return "", err
	}
	return s.Setting(ctx, key)
}

func (s *Store) SaveSetting(ctx context.Context, key, value string) error {
	_, err := s.DB.ExecContext(ctx, "INSERT INTO settings(key, value) VALUES(?, ?) ON CONFLICT(key) DO UPDATE SET value=excluded.value", key, value)
	return err
}

const deviceColumns = "id, name, key_prefix, user_agent, created_at, last_used_at, revoked_at"

type Device struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	KeyPrefix  string `json:"keyPrefix"`
	UserAgent  string `json:"userAgent"`
	CreatedAt  int64  `json:"createdAt"`
	LastUsedAt int64  `json:"lastUsedAt"`
	RevokedAt  int64  `json:"revokedAt"`
}

func scanDevice(row interface{ Scan(...any) error }) (Device, error) {
	var d Device
	err := row.Scan(&d.ID, &d.Name, &d.KeyPrefix, &d.UserAgent, &d.CreatedAt, &d.LastUsedAt, &d.RevokedAt)
	return d, err
}

func (s *Store) Devices(ctx context.Context) ([]Device, error) {
	rows, err := s.DB.QueryContext(ctx, "SELECT "+deviceColumns+" FROM device_keys ORDER BY created_at DESC, id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	devices := []Device{}
	for rows.Next() {
		d, err := scanDevice(rows)
		if err != nil {
			return nil, err
		}
		devices = append(devices, d)
	}
	return devices, rows.Err()
}

func (s *Store) DeviceByID(ctx context.Context, id string) (Device, error) {
	return scanDevice(s.DB.QueryRowContext(ctx, "SELECT "+deviceColumns+" FROM device_keys WHERE id=? AND revoked_at=0", id))
}

func (s *Store) DeviceByHash(ctx context.Context, hash string) (Device, error) {
	return scanDevice(s.DB.QueryRowContext(ctx, "SELECT "+deviceColumns+" FROM device_keys WHERE key_hash=? AND revoked_at=0", hash))
}

func (s *Store) DeviceCounts(ctx context.Context) (total, active int, err error) {
	err = s.DB.QueryRowContext(ctx, "SELECT count(*), count(CASE WHEN revoked_at=0 THEN 1 END) FROM device_keys").Scan(&total, &active)
	return
}

const BootstrapSessionVersion = "bootstrap_session_version"

func (s *Store) EnsureBootstrapDevice(ctx context.Context, d Device, hash, version string) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	result, err := tx.ExecContext(ctx, `INSERT INTO device_keys(id,name,key_hash,key_prefix,created_at) VALUES(?,?,?,?,?)
		ON CONFLICT(id) DO UPDATE SET key_hash=excluded.key_hash,key_prefix=excluded.key_prefix,revoked_at=0
		WHERE device_keys.key_hash<>excluded.key_hash OR device_keys.revoked_at<>0`, d.ID, d.Name, hash, d.KeyPrefix, d.CreatedAt)
	if err != nil {
		return err
	}
	changed, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if changed > 0 {
		if _, err := tx.ExecContext(ctx, "INSERT INTO settings(key,value) VALUES(?,?) ON CONFLICT(key) DO UPDATE SET value=excluded.value", BootstrapSessionVersion, version); err != nil {
			return err
		}
	}
	return tx.Commit()
}
func (s *Store) BootstrapDevice(ctx context.Context, d Device, hash string) (bool, error) {
	result, err := s.DB.ExecContext(ctx, `INSERT INTO device_keys(id,name,key_hash,key_prefix,created_at,user_agent,last_used_at)
		SELECT ?,?,?,?,?,?,? WHERE NOT EXISTS(SELECT 1 FROM device_keys WHERE revoked_at=0)`,
		d.ID, d.Name, hash, d.KeyPrefix, d.CreatedAt, d.UserAgent, d.LastUsedAt)
	if err != nil {
		return false, err
	}
	count, err := result.RowsAffected()
	return count == 1, err
}

func (s *Store) CreateDevicePairing(ctx context.Context, d Device, keyHash, tokenHash string, expiresAt int64) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `INSERT INTO device_keys(id,name,key_hash,key_prefix,created_at) VALUES(?,?,?,?,?)`, d.ID, d.Name, keyHash, d.KeyPrefix, d.CreatedAt); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO device_pairings(token_hash,device_id,expires_at,created_at) VALUES(?,?,?,?)`, tokenHash, d.ID, expiresAt, d.CreatedAt); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) ConsumePairing(ctx context.Context, hash string, now int64) (Device, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return Device{}, err
	}
	defer tx.Rollback()
	var id string
	err = tx.QueryRowContext(ctx, `UPDATE device_pairings SET used_at=? WHERE token_hash=? AND expires_at>? AND used_at=0
		AND EXISTS(SELECT 1 FROM device_keys WHERE id=device_id AND revoked_at=0) RETURNING device_id`, now, hash, now).Scan(&id)
	if err != nil {
		return Device{}, err
	}
	device, err := scanDevice(tx.QueryRowContext(ctx, "SELECT "+deviceColumns+" FROM device_keys WHERE id=? AND revoked_at=0", id))
	if err != nil {
		return Device{}, err
	}
	return device, tx.Commit()
}

func (s *Store) TouchDevice(ctx context.Context, id, agent string, now int64) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE device_keys SET last_used_at=?,user_agent=? WHERE id=? AND revoked_at=0 AND last_used_at<=?`, now, agent, id, now-60)
	return err
}

func (s *Store) RevokeDevice(ctx context.Context, id string, now int64) (bool, error) {
	res, err := s.DB.ExecContext(ctx, `UPDATE device_keys SET revoked_at=? WHERE id=? AND revoked_at=0
		AND EXISTS(SELECT 1 FROM device_keys WHERE id<>? AND revoked_at=0)`, now, id, id)
	if err != nil {
		return false, err
	}
	count, err := res.RowsAffected()
	return count == 1, err
}
