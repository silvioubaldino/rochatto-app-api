package mcp

import (
	"context"
	"encoding/json"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/silvioubaldino/sales-backend/internal/mcp/toolkit"
	"github.com/silvioubaldino/sales-backend/internal/oauth"
)

// memConfirmations lê as prévias da auditoria em memória (espelha o DBConfirmations).
type memConfirmations struct {
	mu   sync.Mutex
	aud  Auditor
	used map[uuid.UUID]bool
}

func newMemConfirmations(aud Auditor) *memConfirmations {
	return &memConfirmations{aud: aud, used: map[uuid.UUID]bool{}}
}

func (m *memConfirmations) Lookup(_ context.Context, token uuid.UUID) (Preview, bool, error) {
	ma, ok := m.aud.(*memAudit)
	if !ok {
		return Preview{}, false, nil
	}
	ma.mu.Lock()
	defer ma.mu.Unlock()
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, e := range ma.entries {
		if e.CallID == token && e.Phase == "PREVIEW" && e.Outcome == "OK" {
			return Preview{ConnectionID: e.ConnectionID, Tool: e.Tool, ArgumentsHash: e.ArgumentsHash,
				StateHash: e.StateHash, CreatedAt: e.CreatedAt, Used: m.used[token]}, true, nil
		}
	}
	return Preview{}, false, nil
}

func (m *memConfirmations) Claim(_ context.Context, token, _ uuid.UUID) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.used[token] {
		return false, nil
	}
	m.used[token] = true
	return true, nil
}

type noteIn struct {
	ID   string                   `json:"id"`
	Note toolkit.Nullable[string] `json:"note,omitzero"`
	toolkit.Confirmable
}

type noteOut struct {
	toolkit.EditResult
	Record *struct {
		Note string `json:"note"`
	} `json:"record,omitempty"`
}

// noteStore simula um registro com um campo editável.
type noteStore struct {
	mu      sync.Mutex
	note    string
	applied int
	failAPI bool
}

func (s *noteStore) tool() toolkit.Tool {
	return toolkit.DefineEdit(toolkit.Meta{Name: "update_note", Title: "Editar nota", Description: "teste"},
		func(_ context.Context, _ toolkit.Gateway, in noteIn) (*toolkit.Plan[noteOut], error) {
			s.mu.Lock()
			cur := s.note
			s.mu.Unlock()
			return &toolkit.Plan[noteOut]{
				Target:  toolkit.Target{Type: "note", ID: in.ID, Label: "Nota " + in.ID},
				Fields:  []toolkit.Field{toolkit.NullableField("note", cur, in.Note)},
				Effects: []string{"efeito"},
				Apply: func(context.Context) (noteOut, error) {
					if s.failAPI {
						return noteOut{}, &toolkit.APIError{Status: 409, Message: "regra da API"}
					}
					s.mu.Lock()
					defer s.mu.Unlock()
					s.note = in.Note.Value
					s.applied++
					out := noteOut{}
					out.Record = &struct {
						Note string `json:"note"`
					}{s.note}
					return out, nil
				},
			}, nil
		})
}

type editHarness struct {
	t     *testing.T
	p     *Pipeline
	aud   *memAudit
	store *noteStore
	tool  toolkit.Tool
	pr    *oauth.Principal
	now   time.Time
}

func newEditHarness(t *testing.T) *editHarness {
	h := &editHarness{t: t, aud: &memAudit{}, store: &noteStore{note: "antes"}, pr: principal("read", "write"), now: time.Now()}
	h.tool = h.store.tool()
	gw := fakeGateway{do: func(string, string, url.Values, any, any) error { return nil }}
	p, err := NewPipeline(PipelineOptions{Gateway: gw, Audit: h.aud, Confirmations: newMemConfirmations(h.aud),
		Now: func() time.Time { return h.now }, ValidateOutput: true}, []toolkit.Tool{h.tool})
	if err != nil {
		t.Fatal(err)
	}
	h.p = p
	return h
}

func (h *editHarness) call(pr *oauth.Principal, tool toolkit.Tool, args string) (map[string]any, bool) {
	h.t.Helper()
	res := h.p.Call(context.Background(), tool, pr, json.RawMessage(args))
	b, _ := json.Marshal(res.StructuredContent)
	var out map[string]any
	if err := json.Unmarshal(b, &out); err != nil {
		h.t.Fatalf("structuredContent: %s", b)
	}
	return out, res.IsError
}

func (h *editHarness) preview(args string) string {
	h.t.Helper()
	out, isErr := h.call(h.pr, h.tool, args)
	if isErr || out["applied"] != false || out["confirmation_required"] != true {
		h.t.Fatalf("prévia = %v", out)
	}
	return out["confirmation_token"].(string)
}

func withTok(args, tok string) string {
	return strings.TrimSuffix(args, "}") + `,"confirmation_token":"` + tok + `"}`
}

func errCode(out map[string]any) (string, string) {
	e, _ := out["error"].(map[string]any)
	c, _ := e["code"].(string)
	m, _ := e["message"].(string)
	return c, m
}

func TestEdit_PreviewDoesNotWrite(t *testing.T) {
	h := newEditHarness(t)
	out, isErr := h.call(h.pr, h.tool, `{"id":"1","note":"depois"}`)
	if isErr || out["applied"] != false || out["confirmation_required"] != true || out["confirmation_token"] == nil || out["expires_at"] == nil {
		t.Fatalf("prévia = %v", out)
	}
	ch := out["changes"].([]any)
	if len(ch) != 1 || ch[0].(map[string]any)["from"] != "antes" || ch[0].(map[string]any)["to"] != "depois" {
		t.Errorf("changes = %v", ch)
	}
	if h.store.applied != 0 || h.store.note != "antes" {
		t.Errorf("a prévia gravou")
	}
	if e := h.aud.last(t); e.Phase != "PREVIEW" || e.StateHash == "" || e.Result == nil {
		t.Errorf("auditoria da prévia = %+v", e)
	}
}

func TestEdit_ConfirmAppliesOnce(t *testing.T) {
	h := newEditHarness(t)
	args := `{"id":"1","note":"depois"}`
	tok := h.preview(args)
	out, isErr := h.call(h.pr, h.tool, withTok(args, tok))
	if isErr || out["applied"] != true || out["record"].(map[string]any)["note"] != "depois" || out["confirmation_token"] != nil {
		t.Fatalf("aplicar = %v", out)
	}
	if h.store.applied != 1 {
		t.Fatalf("applied = %d", h.store.applied)
	}
	if e := h.aud.last(t); e.Phase != "APPLY" {
		t.Errorf("auditoria = %+v", e)
	}
	// Reuso: o estado mudou E o token foi usado; o uso único vem antes do estado.
	out, _ = h.call(h.pr, h.tool, withTok(args, tok))
	if c, m := errCode(out); c != "CONFLICT" || m != msgConfirmUsed {
		t.Errorf("reuso = %v", out)
	}
	if h.store.applied != 1 {
		t.Errorf("reuso gravou")
	}
}

func TestEdit_Rejections(t *testing.T) {
	args := `{"id":"1","note":"depois"}`
	cases := []struct {
		name, code, msg string
		run             func(h *editHarness, tok string) (map[string]any, bool)
	}{
		{"argumentos diferentes", "INVALID_INPUT", msgConfirmArgs, func(h *editHarness, tok string) (map[string]any, bool) {
			return h.call(h.pr, h.tool, withTok(`{"id":"1","note":"outra"}`, tok))
		}},
		{"outra Connection", "INVALID_INPUT", msgConfirmInvalid, func(h *editHarness, tok string) (map[string]any, bool) {
			return h.call(principal("read", "write"), h.tool, withTok(args, tok))
		}},
		{"token inexistente", "INVALID_INPUT", msgConfirmInvalid, func(h *editHarness, _ string) (map[string]any, bool) {
			return h.call(h.pr, h.tool, withTok(args, uuid.NewString()))
		}},
		{"token malformado", "INVALID_INPUT", msgConfirmInvalid, func(h *editHarness, _ string) (map[string]any, bool) {
			return h.call(h.pr, h.tool, withTok(args, "x"))
		}},
		{"expirado", "CONFLICT", msgConfirmExpired, func(h *editHarness, tok string) (map[string]any, bool) {
			h.now = h.now.Add(ConfirmationTTL + time.Second)
			return h.call(h.pr, h.tool, withTok(args, tok))
		}},
		{"registro mudou", "CONFLICT", msgConfirmState, func(h *editHarness, tok string) (map[string]any, bool) {
			h.store.note = "mudou no app"
			return h.call(h.pr, h.tool, withTok(args, tok))
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			h := newEditHarness(t)
			tok := h.preview(args)
			out, isErr := c.run(h, tok)
			if code, msg := errCode(out); !isErr || code != c.code || msg != c.msg {
				t.Fatalf("= %v, quero %s %q", out, c.code, c.msg)
			}
			if h.store.applied != 0 || h.store.note == "depois" {
				t.Errorf("gravou")
			}
		})
	}
}

func TestEdit_OtherToolToken(t *testing.T) {
	h := newEditHarness(t)
	tok := h.preview(`{"id":"1","note":"depois"}`)
	other := (&noteStore{note: "antes"}).tool()
	other.Meta.Name = "update_other"
	p, _ := NewPipeline(PipelineOptions{Gateway: fakeGateway{}, Audit: h.aud, Confirmations: newMemConfirmations(h.aud)}, []toolkit.Tool{other})
	res := p.Call(context.Background(), other, h.pr, json.RawMessage(withTok(`{"id":"1","note":"depois"}`, tok)))
	b, _ := json.Marshal(res.StructuredContent)
	if !res.IsError || !strings.Contains(string(b), msgConfirmInvalid) {
		t.Errorf("token de outra ferramenta = %s", b)
	}
}

func TestEdit_APIErrorConsumesToken(t *testing.T) {
	h := newEditHarness(t)
	args := `{"id":"1","note":"depois"}`
	tok := h.preview(args)
	h.store.failAPI = true
	out, _ := h.call(h.pr, h.tool, withTok(args, tok))
	if c, m := errCode(out); c != "CONFLICT" || m != "regra da API" {
		t.Fatalf("erro da API = %v", out)
	}
	h.store.failAPI = false
	out, _ = h.call(h.pr, h.tool, withTok(args, tok))
	if c, _ := errCode(out); c != "CONFLICT" || h.store.applied != 0 {
		t.Errorf("token reaproveitado após erro da API = %v", out)
	}
}

func TestEdit_NoChanges(t *testing.T) {
	h := newEditHarness(t)
	out, isErr := h.call(h.pr, h.tool, `{"id":"1","note":"antes"}`)
	if isErr || out["confirmation_required"] != false || out["confirmation_token"] != nil || len(out["changes"].([]any)) != 0 {
		t.Fatalf("sem mudança = %v", out)
	}
	if w := out["warnings"].([]any); len(w) != 1 || w[0] != WarningNoChanges {
		t.Errorf("warnings = %v", w)
	}
	if e := h.aud.last(t); e.Phase != "" {
		t.Errorf("sem mudança não é prévia confirmável: %+v", e)
	}
}

func TestDefineEdit_Annotations(t *testing.T) {
	e := (&noteStore{}).tool().Entry()
	if e.Class != toolkit.ClassEdit || e.Annotations.DestructiveHint == nil || !*e.Annotations.DestructiveHint || !e.Annotations.IdempotentHint || e.Dedupe {
		t.Errorf("entry = %+v", e)
	}
	if e.InputSchema.Properties["confirmation_token"] == nil {
		t.Error("confirmation_token ausente")
	}
}
