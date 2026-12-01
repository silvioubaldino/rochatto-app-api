package mcp

import (
	"context"
	"encoding/json"
	"log"
	"time"

	"github.com/google/uuid"
	"github.com/silvioubaldino/sales-backend/internal/mcp/toolkit"
	"github.com/silvioubaldino/sales-backend/internal/oauth"
)

// Mensagens do protocolo de prévia e confirmação (AYD-012 §2.3).
const (
	msgConfirmInvalid = "confirmação inválida; peça a prévia de novo"
	msgConfirmArgs    = "os dados mudaram desde a prévia; peça a prévia de novo"
	msgConfirmExpired = "a prévia expirou; peça de novo"
	msgConfirmUsed    = "esta confirmação já foi usada"
	msgConfirmState   = "o registro mudou desde a prévia; peça de novo"
	WarningNoChanges  = "NO_CHANGES"
)

// runEdit executa uma ferramenta da classe Edit: sem token devolve a prévia (nada é gravado);
// com token válido aplica. Toda regra de negócio continua na API.
func (p *Pipeline) runEdit(ctx context.Context, tool toolkit.Tool, pr *oauth.Principal, args json.RawMessage,
	callID uuid.UUID, start time.Time, entry *AuditEntry) (any, *toolkit.ToolError) {
	ctx, cancel := context.WithTimeout(ctx, p.o.Timeout)
	defer cancel()

	token := confirmationToken(args)
	if token == "" {
		entry.Phase = "PREVIEW"
	} else {
		entry.Phase = "APPLY"
	}
	plan, terr := p.plan(ctx, tool, args, callID)
	if terr != nil {
		return nil, terr
	}
	changes := plan.Changes()
	stateHash := hashOf(plan.State())
	res := toolkit.EditResult{Target: plan.Target, Changes: changes, Effects: nonNil(plan.Effects), Warnings: nonNil(plan.Warnings)}

	if token == "" {
		if len(changes) == 0 {
			entry.Phase = "" // sem token: nada a confirmar
			res.Warnings = append(res.Warnings, WarningNoChanges)
			return res, nil
		}
		entry.StateHash = stateHash
		res.ConfirmationRequired = true
		res.ConfirmationToken = callID.String()
		res.ExpiresAt = start.Add(ConfirmationTTL).UTC().Format(time.RFC3339)
		return res, nil
	}

	tok, err := uuid.Parse(token)
	if err != nil {
		return nil, toolkit.NewToolError(toolkit.CodeInvalidInput, msgConfirmInvalid)
	}
	prev, found, err := p.o.Confirmations.Lookup(ctx, tok)
	if err != nil {
		log.Printf("ERROR mcp confirmation lookup (call_id=%s tool=%s): %v", callID, tool.Meta.Name, err)
		return nil, internalError(callID)
	}
	switch {
	case !found || prev.ConnectionID != pr.ConnectionID || prev.Tool != tool.Meta.Name:
		return nil, toolkit.NewToolError(toolkit.CodeInvalidInput, msgConfirmInvalid)
	case prev.ArgumentsHash != entry.ArgumentsHash:
		return nil, toolkit.NewToolError(toolkit.CodeInvalidInput, msgConfirmArgs)
	case start.Sub(prev.CreatedAt) > ConfirmationTTL:
		return nil, toolkit.NewToolError(toolkit.CodeConflict, msgConfirmExpired)
	case prev.Used:
		return nil, toolkit.NewToolError(toolkit.CodeConflict, msgConfirmUsed)
	case prev.StateHash != stateHash:
		return nil, toolkit.NewToolError(toolkit.CodeConflict, msgConfirmState)
	}
	// Uso único, também se a API recusar: nova tentativa exige nova prévia.
	ok, err := p.o.Confirmations.Claim(ctx, tok, callID)
	if err != nil {
		log.Printf("ERROR mcp confirmation claim (call_id=%s tool=%s): %v", callID, tool.Meta.Name, err)
		return nil, internalError(callID)
	}
	if !ok {
		return nil, toolkit.NewToolError(toolkit.CodeConflict, msgConfirmUsed)
	}
	out, terr := p.apply(ctx, tool, plan, callID)
	if terr != nil {
		return nil, terr
	}
	m := map[string]any{}
	if b, err := json.Marshal(out); err != nil || json.Unmarshal(b, &m) != nil {
		log.Printf("ERROR mcp edit result (call_id=%s tool=%s): %v", callID, tool.Meta.Name, err)
		return nil, internalError(callID)
	}
	m["applied"] = true
	m["confirmation_required"] = false
	m["target"] = res.Target
	m["changes"] = res.Changes
	m["effects"] = res.Effects
	delete(m, "confirmation_token")
	delete(m, "expires_at")
	if w, _ := m["warnings"].([]any); len(w) == 0 {
		m["warnings"] = res.Warnings
	}
	return m, nil
}

func (p *Pipeline) plan(ctx context.Context, tool toolkit.Tool, args json.RawMessage, callID uuid.UUID) (plan *toolkit.EditPlan, terr *toolkit.ToolError) {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("ERROR mcp edit plan panic (call_id=%s tool=%s): %v", callID, tool.Meta.Name, r)
			plan, terr = nil, internalError(callID)
		}
	}()
	pl, err := tool.Plan(ctx, p.o.Gateway, args)
	if err != nil {
		return nil, mapError(tool, err, callID)
	}
	return pl, nil
}

func (p *Pipeline) apply(ctx context.Context, tool toolkit.Tool, plan *toolkit.EditPlan, callID uuid.UUID) (out any, terr *toolkit.ToolError) {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("ERROR mcp edit apply panic (call_id=%s tool=%s): %v", callID, tool.Meta.Name, r)
			out, terr = nil, internalError(callID)
		}
	}()
	v, err := plan.Apply(ctx)
	if err != nil {
		return nil, mapError(tool, err, callID)
	}
	return v, nil
}

func confirmationToken(args json.RawMessage) string {
	var a struct {
		ConfirmationToken string `json:"confirmation_token"`
	}
	_ = json.Unmarshal(args, &a)
	return a.ConfirmationToken
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}
