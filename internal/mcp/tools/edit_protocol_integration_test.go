package tools_test

import (
	"strings"
	"testing"
	"time"
)

// Protocolo de prévia e confirmação contra o banco real (AYD-012 §2), via update_sale.
func TestIntegration_EditProtocol(t *testing.T) {
	e := newEnv(t)
	f := e.writeFixture()
	notes := func() any { return e.mustREST("GET", "/vendas/"+f.sale, nil, 200)["observacoes"] }
	args := map[string]any{"sale_id": f.sale, "notes": "entregar pela manhã"}

	errOf := func(out map[string]any) (string, string) {
		er, _ := out["error"].(map[string]any)
		c, _ := er["code"].(string)
		m, _ := er["message"].(string)
		return c, m
	}
	expect := func(name string, out map[string]any, code, msg string) {
		t.Helper()
		if c, m := errOf(out); c != code || !strings.Contains(m, msg) {
			t.Errorf("%s = %v, quero %s %q", name, out, code, msg)
		}
	}

	t.Run("prévia não grava e é auditada", func(t *testing.T) {
		prev := e.ok("update_sale", args)
		ch := prev["changes"].([]any)
		if prev["applied"] != false || prev["confirmation_required"] != true || len(ch) != 1 ||
			obj(ch[0])["field"] != "notes" || obj(ch[0])["to"] != "entregar pela manhã" || obj(prev["target"])["type"] != "sale" {
			t.Fatalf("prévia = %v", prev)
		}
		if notes() == "entregar pela manhã" {
			t.Fatal("a prévia gravou")
		}
		var phase, hash string
		e.db.Raw(`SELECT phase, state_hash FROM mcp_tool_calls WHERE call_id = ?`, prev["confirmation_token"]).Row().Scan(&phase, &hash)
		if phase != "PREVIEW" || hash == "" {
			t.Errorf("auditoria da prévia: phase=%q state_hash=%q", phase, hash)
		}
	})

	t.Run("confirma uma vez só", func(t *testing.T) {
		tok := e.ok("update_sale", args)["confirmation_token"].(string)
		out := e.ok("update_sale", withToken(args, tok))
		if out["applied"] != true || obj(out["sale"])["notes"] != "entregar pela manhã" || notes() != "entregar pela manhã" {
			t.Fatalf("aplicar = %v", out)
		}
		var used *string
		e.db.Raw(`SELECT confirmed_by_call_id::text FROM mcp_tool_calls WHERE call_id = ?`, tok).Row().Scan(&used)
		if used == nil {
			t.Error("token não marcado como usado")
		}
		out, _ = e.call("update_sale", withToken(args, tok))
		expect("reuso", out, "CONFLICT", "já foi usada")
	})

	t.Run("argumentos diferentes da prévia", func(t *testing.T) {
		tok := e.ok("update_sale", map[string]any{"sale_id": f.sale, "notes": "A"})["confirmation_token"].(string)
		out, _ := e.call("update_sale", withToken(map[string]any{"sale_id": f.sale, "notes": "B"}, tok))
		expect("args", out, "INVALID_INPUT", "os dados mudaram")
	})

	t.Run("registro mudou no app entre prévia e confirmação", func(t *testing.T) {
		a := map[string]any{"sale_id": f.sale, "notes": "C"}
		tok := e.ok("update_sale", a)["confirmation_token"].(string)
		e.mustREST("PUT", "/vendas/"+f.sale, map[string]any{"observacoes": "mudado no app"}, 200)
		out, _ := e.call("update_sale", withToken(a, tok))
		expect("estado", out, "CONFLICT", "o registro mudou")
		if notes() != "mudado no app" {
			t.Error("gravou apesar do conflito")
		}
	})

	t.Run("outra Connection", func(t *testing.T) {
		a := map[string]any{"sale_id": f.sale, "notes": "D"}
		tok := e.ok("update_sale", a)["confirmation_token"].(string)
		saved := e.pr
		e.pr = e.newConnection("read", "write")
		out, _ := e.call("update_sale", withToken(a, tok))
		e.pr = saved
		expect("connection", out, "INVALID_INPUT", "confirmação inválida")
	})

	t.Run("token de outra ferramenta", func(t *testing.T) {
		tok := e.ok("update_sale", map[string]any{"sale_id": f.sale, "notes": "E"})["confirmation_token"].(string)
		out, _ := e.call("update_sale_item", withToken(map[string]any{"sale_id": f.sale, "item_id": f.item, "quantity": 5}, tok))
		expect("ferramenta", out, "INVALID_INPUT", "confirmação inválida")
	})

	t.Run("expirado", func(t *testing.T) {
		a := map[string]any{"sale_id": f.sale, "notes": "F"}
		tok := e.ok("update_sale", a)["confirmation_token"].(string)
		e.skew = 11 * time.Minute
		defer func() { e.skew = 0 }()
		out, _ := e.call("update_sale", withToken(a, tok))
		expect("expirado", out, "CONFLICT", "expirou")
	})

	t.Run("sem mudança não emite token", func(t *testing.T) {
		out := e.ok("update_sale", map[string]any{"sale_id": f.sale, "notes": "mudado no app"})
		if out["confirmation_required"] != false || out["confirmation_token"] != nil || len(out["changes"].([]any)) != 0 ||
			out["warnings"].([]any)[0] != "NO_CHANGES" {
			t.Errorf("sem mudança = %v", out)
		}
	})
}
