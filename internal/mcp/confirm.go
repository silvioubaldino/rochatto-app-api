package mcp

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// ConfirmationTTL é a validade do token de uma prévia Edit (AYD-012 §2.3).
const ConfirmationTTL = 10 * time.Minute

// Preview é o registro de auditoria de uma prévia Edit (o token é o call_id dela).
type Preview struct {
	ConnectionID  uuid.UUID
	Tool          string
	ArgumentsHash string
	StateHash     string
	CreatedAt     time.Time
	Used          bool
}

// Confirmations é o ponto de extensão do protocolo de prévia e confirmação (AYD-012 §2), usado só por ferramentas Edit.
type Confirmations interface {
	Lookup(ctx context.Context, token uuid.UUID) (Preview, bool, error)
	// Claim marca o token como usado pelo APPLY; false = já usado (uso único).
	Claim(ctx context.Context, token, applyCallID uuid.UUID) (bool, error)
}

type DBConfirmations struct{ db *gorm.DB }

func NewDBConfirmations(db *gorm.DB) *DBConfirmations { return &DBConfirmations{db: db} }

func (c *DBConfirmations) Lookup(ctx context.Context, token uuid.UUID) (Preview, bool, error) {
	var (
		p         Preview
		conn      uuid.NullUUID
		state     sql.NullString
		confirmed uuid.NullUUID
	)
	row := c.db.WithContext(ctx).Raw(`
		SELECT connection_id, tool, arguments_hash, state_hash, created_at, confirmed_by_call_id
		FROM mcp_tool_calls WHERE call_id = ? AND phase = 'PREVIEW' AND outcome = 'OK'`, token).Row()
	if err := row.Scan(&conn, &p.Tool, &p.ArgumentsHash, &state, &p.CreatedAt, &confirmed); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return Preview{}, false, nil
		}
		return Preview{}, false, err
	}
	p.ConnectionID, p.StateHash, p.Used = conn.UUID, state.String, confirmed.Valid
	return p, true, nil
}

func (c *DBConfirmations) Claim(ctx context.Context, token, applyCallID uuid.UUID) (bool, error) {
	res := c.db.WithContext(ctx).Exec(`
		UPDATE mcp_tool_calls SET confirmed_by_call_id = ?
		WHERE call_id = ? AND phase = 'PREVIEW' AND confirmed_by_call_id IS NULL`, applyCallID, token)
	return res.RowsAffected == 1, res.Error
}
