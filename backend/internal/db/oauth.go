package db

import (
	"context"
	"crypto/subtle"
	"database/sql"
	"encoding/json"
	"errors"
	"time"
)

const oauthSchema = `
CREATE TABLE IF NOT EXISTS oauth_clients (
	client_id TEXT PRIMARY KEY,
	client_name TEXT NOT NULL DEFAULT '',
	client_secret_hash TEXT NOT NULL DEFAULT '',
	redirect_uris TEXT NOT NULL,
	source TEXT NOT NULL DEFAULT 'dcr',
	token_endpoint_auth_method TEXT NOT NULL DEFAULT 'none',
	created_at INTEGER NOT NULL,
	last_used_at INTEGER NOT NULL DEFAULT 0,
	revoked_at INTEGER NOT NULL DEFAULT 0
);
CREATE TABLE IF NOT EXISTS oauth_codes (
	code_hash TEXT PRIMARY KEY,
	client_id TEXT NOT NULL REFERENCES oauth_clients(client_id) ON DELETE CASCADE,
	redirect_uri TEXT NOT NULL,
	code_challenge TEXT NOT NULL,
	resource TEXT NOT NULL,
	scope TEXT NOT NULL,
	expires_at INTEGER NOT NULL,
	used_at INTEGER NOT NULL DEFAULT 0,
	created_at INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS oauth_tokens (
	id TEXT PRIMARY KEY,
	connection_id TEXT NOT NULL,
	client_id TEXT NOT NULL REFERENCES oauth_clients(client_id),
	access_hash TEXT NOT NULL UNIQUE,
	refresh_hash TEXT NOT NULL UNIQUE,
	resource TEXT NOT NULL,
	scope TEXT NOT NULL,
	access_expires_at INTEGER NOT NULL,
	refresh_expires_at INTEGER NOT NULL,
	created_at INTEGER NOT NULL,
	last_used_at INTEGER NOT NULL DEFAULT 0,
	revoked_at INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS oauth_codes_expiry ON oauth_codes(expires_at);
CREATE INDEX IF NOT EXISTS oauth_codes_client ON oauth_codes(client_id);
CREATE INDEX IF NOT EXISTS oauth_tokens_client ON oauth_tokens(client_id);
CREATE INDEX IF NOT EXISTS oauth_tokens_connection ON oauth_tokens(connection_id);
CREATE UNIQUE INDEX IF NOT EXISTS oauth_tokens_current ON oauth_tokens(connection_id) WHERE revoked_at = 0;
`

const maxOAuthClients = 200

var (
	ErrOAuthClientLimit = errors.New("OAuth client limit reached")
	ErrOAuthResource    = errors.New("OAuth resource mismatch")
)

type OAuthClient struct {
	ID, Name, SecretHash, Source, AuthMethod string
	RedirectURIs                             []string
	CreatedAt, LastUsedAt, RevokedAt         int64
}

type OAuthCode struct {
	Hash, ClientID, RedirectURI, Challenge, Resource, Scope string
	CreatedAt, ExpiresAt                                    int64
}

type OAuthToken struct {
	ID               string `json:"id"`
	ClientID         string `json:"clientId"`
	ClientName       string `json:"clientName"`
	Resource         string `json:"resource"`
	Scope            string `json:"scope"`
	CreatedAt        int64  `json:"createdAt"`
	LastUsedAt       int64  `json:"lastUsedAt"`
	AccessExpiresAt  int64  `json:"accessExpiresAt"`
	RefreshExpiresAt int64  `json:"refreshExpiresAt"`
	RevokedAt        int64  `json:"revokedAt"`
	ConnectionID     string `json:"-"`
	AccessHash       string `json:"-"`
	RefreshHash      string `json:"-"`
}

func (s *Store) RegisterOAuthClient(ctx context.Context, client OAuthClient) error {
	redirects, err := json.Marshal(client.RedirectURIs)
	if err != nil {
		return err
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `DELETE FROM oauth_codes WHERE expires_at <= ?`, client.CreatedAt); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `
		DELETE FROM oauth_clients
		WHERE source IN ('dcr', 'cimd') AND created_at < ?
		  AND NOT EXISTS (SELECT 1 FROM oauth_tokens t WHERE t.client_id = oauth_clients.client_id)
		  AND NOT EXISTS (SELECT 1 FROM oauth_codes c WHERE c.client_id = oauth_clients.client_id)
	`, client.CreatedAt-int64((24*time.Hour)/time.Second)); err != nil {
		return err
	}
	res, err := tx.ExecContext(ctx, `
		INSERT INTO oauth_clients (client_id, client_name, client_secret_hash, redirect_uris, source, token_endpoint_auth_method, created_at)
		SELECT ?, ?, ?, ?, ?, ?, ?
		WHERE (SELECT COUNT(*) FROM oauth_clients WHERE revoked_at = 0) < ?
		ON CONFLICT(client_id) DO NOTHING
	`, client.ID, client.Name, client.SecretHash, string(redirects), client.Source, client.AuthMethod, client.CreatedAt, maxOAuthClients)
	if err := checkMutation(res, err); errors.Is(err, sql.ErrNoRows) {
		// Parallel requests may have cached the same CIMD while it was being fetched.
		var source string
		err = tx.QueryRowContext(ctx, `SELECT source FROM oauth_clients WHERE client_id = ?`, client.ID).Scan(&source)
		switch {
		case err == nil && client.Source == "cimd" && source == "cimd":
			return tx.Commit()
		case errors.Is(err, sql.ErrNoRows):
			if err := tx.Commit(); err != nil {
				return err
			}
			return ErrOAuthClientLimit
		case err != nil:
			return err
		default:
			return errors.New("OAuth client already exists")
		}
	} else if err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) OAuthClientByID(ctx context.Context, id string) (OAuthClient, error) {
	var client OAuthClient
	var redirects string
	err := s.DB.QueryRowContext(ctx, `
		SELECT client_id, client_name, client_secret_hash, redirect_uris, source, token_endpoint_auth_method,
		       created_at, last_used_at, revoked_at
		FROM oauth_clients WHERE client_id = ?
	`, id).Scan(&client.ID, &client.Name, &client.SecretHash, &redirects, &client.Source, &client.AuthMethod,
		&client.CreatedAt, &client.LastUsedAt, &client.RevokedAt)
	if err != nil {
		return client, err
	}
	return client, json.Unmarshal([]byte(redirects), &client.RedirectURIs)
}

func (s *Store) CreateOAuthCode(ctx context.Context, code OAuthCode) error {
	return checkMutation(s.DB.ExecContext(ctx, `
		INSERT INTO oauth_codes (code_hash, client_id, redirect_uri, code_challenge, resource, scope, expires_at, created_at)
		SELECT ?, client_id, ?, ?, ?, ?, ?, ? FROM oauth_clients WHERE client_id = ? AND revoked_at = 0
	`, code.Hash, code.RedirectURI, code.Challenge, code.Resource, code.Scope, code.ExpiresAt, code.CreatedAt, code.ClientID))
}

// ConsumeOAuthCode claims the code and inserts its token pair in one transaction.
// A failed proof or insert rolls the claim back.
func (s *Store) ConsumeOAuthCode(ctx context.Context, proof OAuthCode, token *OAuthToken) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var challenge string
	now := token.CreatedAt
	err = tx.QueryRowContext(ctx, `
		UPDATE oauth_codes SET used_at = ?
		WHERE code_hash = ? AND used_at = 0 AND expires_at > ? AND client_id = ? AND redirect_uri = ?
		  AND EXISTS (SELECT 1 FROM oauth_clients c WHERE c.client_id = oauth_codes.client_id AND c.revoked_at = 0)
		RETURNING code_challenge, resource, scope
	`, now, proof.Hash, now, proof.ClientID, proof.RedirectURI).Scan(&challenge, &token.Resource, &token.Scope)
	if err != nil {
		return err
	}
	if subtle.ConstantTimeCompare([]byte(proof.Challenge), []byte(challenge)) != 1 {
		return sql.ErrNoRows
	}
	if proof.Resource != "" && proof.Resource != token.Resource {
		return ErrOAuthResource
	}
	if err := createOAuthToken(ctx, tx, *token); err != nil {
		return err
	}
	return tx.Commit()
}

type oauthExecer interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}

func (s *Store) CreateOAuthToken(ctx context.Context, token OAuthToken) error {
	return createOAuthToken(ctx, s.DB, token)
}

func createOAuthToken(ctx context.Context, exec oauthExecer, token OAuthToken) error {
	if token.ConnectionID == "" {
		token.ConnectionID = token.ID
	}
	return checkMutation(exec.ExecContext(ctx, `
		INSERT INTO oauth_tokens (id, connection_id, client_id, access_hash, refresh_hash, resource, scope,
		                          access_expires_at, refresh_expires_at, created_at, last_used_at)
		SELECT ?, ?, client_id, ?, ?, ?, ?, ?, ?, ?, ?
		FROM oauth_clients WHERE client_id = ? AND revoked_at = 0
	`, token.ID, token.ConnectionID, token.AccessHash, token.RefreshHash, token.Resource, token.Scope,
		token.AccessExpiresAt, token.RefreshExpiresAt, token.CreatedAt, token.LastUsedAt, token.ClientID))
}

func (s *Store) OAuthTokenByAccessHash(ctx context.Context, hash string, now int64) (OAuthToken, error) {
	var token OAuthToken
	err := s.DB.QueryRowContext(ctx, `
		SELECT t.id, t.client_id, t.resource, t.scope, t.last_used_at
		FROM oauth_tokens t JOIN oauth_clients c ON c.client_id = t.client_id
		WHERE t.access_hash = ? AND t.revoked_at = 0 AND c.revoked_at = 0 AND t.access_expires_at > ?
	`, hash, now).Scan(&token.ID, &token.ClientID, &token.Resource, &token.Scope, &token.LastUsedAt)
	return token, err
}

func (s *Store) TouchOAuthToken(ctx context.Context, token OAuthToken, now int64) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, `
		UPDATE oauth_tokens SET last_used_at = ?
		WHERE id = ? AND revoked_at = 0 AND last_used_at <= ?
	`, now, token.ID, now-60)
	if err := checkMutation(res, err); errors.Is(err, sql.ErrNoRows) {
		return nil
	} else if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE oauth_clients SET last_used_at = ? WHERE client_id = ? AND last_used_at <= ?
	`, now, token.ClientID, now-60); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) RotateOAuthRefreshToken(ctx context.Context, oldHash, resource string, next *OAuthToken) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	now := next.CreatedAt
	err = tx.QueryRowContext(ctx, `
		UPDATE oauth_tokens SET revoked_at = ?
		WHERE refresh_hash = ? AND client_id = ? AND revoked_at = 0 AND refresh_expires_at > ?
		  AND EXISTS (SELECT 1 FROM oauth_clients c WHERE c.client_id = oauth_tokens.client_id AND c.revoked_at = 0)
		RETURNING connection_id, resource, scope, last_used_at
	`, now, oldHash, next.ClientID, now).Scan(&next.ConnectionID, &next.Resource, &next.Scope, &next.LastUsedAt)
	if err != nil {
		return err
	}
	if resource != "" && resource != next.Resource {
		return ErrOAuthResource
	}
	if err := createOAuthToken(ctx, tx, *next); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) RevokeOAuthTokenByHash(ctx context.Context, hash, clientID string, now int64) error {
	_, err := s.DB.ExecContext(ctx, `
		UPDATE oauth_tokens SET revoked_at = ?
		WHERE (access_hash = ? OR refresh_hash = ?) AND revoked_at = 0 AND EXISTS (
			SELECT 1 FROM oauth_clients c WHERE c.client_id = oauth_tokens.client_id
			  AND (c.client_id = ? OR (? = '' AND c.client_secret_hash = ''))
		)
	`, now, hash, hash, clientID, clientID)
	return err
}

func (s *Store) ListOAuthTokens(ctx context.Context) ([]OAuthToken, error) {
	rows, err := s.DB.QueryContext(ctx, `
		SELECT t.id, t.client_id, c.client_name, t.resource, t.scope, t.created_at, t.last_used_at,
		       t.access_expires_at, t.refresh_expires_at, MAX(t.revoked_at, c.revoked_at)
		FROM oauth_tokens t JOIN oauth_clients c ON c.client_id = t.client_id
		ORDER BY t.created_at DESC, t.id
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	tokens := []OAuthToken{}
	for rows.Next() {
		var t OAuthToken
		if err := rows.Scan(&t.ID, &t.ClientID, &t.ClientName, &t.Resource, &t.Scope, &t.CreatedAt,
			&t.LastUsedAt, &t.AccessExpiresAt, &t.RefreshExpiresAt, &t.RevokedAt); err != nil {
			return nil, err
		}
		tokens = append(tokens, t)
	}
	return tokens, rows.Err()
}

func (s *Store) RevokeOAuthTokenByID(ctx context.Context, id string, now int64) error {
	// The settings panel may still show a token that rotated after it loaded.
	return checkMutation(s.DB.ExecContext(ctx, `
		UPDATE oauth_tokens SET revoked_at = CASE WHEN revoked_at = 0 THEN ? ELSE revoked_at END
		WHERE connection_id = (SELECT connection_id FROM oauth_tokens WHERE id = ?)
		  AND (revoked_at = 0 OR id = ?)
	`, now, id, id))
}
