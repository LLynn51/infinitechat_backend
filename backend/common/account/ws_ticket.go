package account

import (
	"context"
	"database/sql"
	"strings"
	"time"

	"backend/common/storage"
)

func (s *Service) CheckIdentity(ctx context.Context, id Identity) error {
	return CheckIdentityIn(ctx, s.DB, id, false)
}

// CheckIdentityIn fences a durable write against logout/rotation when called
// after acquiring its user locks and before committing the business transaction.
func CheckIdentityIn(ctx context.Context, executor storage.Executor, id Identity, lock bool) error {
	if id.UserID <= 0 || id.SessionID == "" || id.CredentialHash == "" {
		return Unauthorized
	}
	var found int
	query := `SELECT 1 FROM auth_session a JOIN user u ON u.user_id=a.user_id
		WHERE a.session_id=? AND a.user_id=? AND a.access_hash=? AND a.revoked=FALSE AND a.access_expires>UTC_TIMESTAMP(6) AND u.state=0 AND u.is_delete=0`
	if lock {
		query += " FOR SHARE"
	}
	err := executor.QueryRowContext(ctx, query, id.SessionID, id.UserID, id.CredentialHash).Scan(&found)
	if err == sql.ErrNoRows {
		return Unauthorized
	}
	return err
}
func (s *Service) IssueTicket(ctx context.Context, id Identity) (string, error) {
	ticket, err := secret("ic_w_", 32)
	if err != nil {
		return "", err
	}
	result, err := s.DB.ExecContext(ctx, `INSERT INTO ws_ticket(ticket_hash,session_id,user_id,access_hash,expires_at)
		SELECT ?,a.session_id,a.user_id,a.access_hash,? FROM auth_session a JOIN user u ON u.user_id=a.user_id
		WHERE a.session_id=? AND a.user_id=? AND a.access_hash=? AND a.revoked=FALSE AND a.access_expires>UTC_TIMESTAMP(6) AND u.state=0 AND u.is_delete=0`, digest(ticket), time.Now().UTC().Add(30*time.Second), id.SessionID, id.UserID, id.CredentialHash)
	if err != nil {
		return "", err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return "", err
	}
	if n != 1 {
		return "", Unauthorized
	}
	return ticket, nil
}
func (s *Service) ConsumeTicket(ctx context.Context, ticket string) (Identity, error) {
	if !strings.HasPrefix(ticket, "ic_w_") || len(ticket) != 69 {
		return Identity{}, Unauthorized
	}
	var identity Identity
	err := storage.WithinTx(ctx, s.DB, func(tx *sql.Tx) error {
		var expires time.Time
		var consumed bool
		err := tx.QueryRowContext(ctx, "SELECT user_id,session_id,access_hash,expires_at,consumed FROM ws_ticket WHERE ticket_hash=? FOR UPDATE", digest(ticket)).Scan(&identity.UserID, &identity.SessionID, &identity.CredentialHash, &expires, &consumed)
		if err == sql.ErrNoRows {
			return Unauthorized
		}
		if err != nil {
			return err
		}
		if consumed || !expires.After(time.Now().UTC()) {
			return Unauthorized
		}
		var found int
		err = tx.QueryRowContext(ctx, `SELECT 1 FROM auth_session a JOIN user u ON u.user_id=a.user_id WHERE a.session_id=? AND a.user_id=? AND a.access_hash=? AND a.revoked=FALSE AND a.access_expires>UTC_TIMESTAMP(6) AND u.state=0 AND u.is_delete=0`, identity.SessionID, identity.UserID, identity.CredentialHash).Scan(&found)
		if err == sql.ErrNoRows {
			return Unauthorized
		}
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, "UPDATE ws_ticket SET consumed=TRUE WHERE ticket_hash=?", digest(ticket))
		return err
	})
	return identity, err
}
