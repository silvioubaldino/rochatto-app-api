package tools_test

import "testing"

func TestIntegration_CRMEditCustomer(t *testing.T) {
	e := newEnv(t)
	partner := e.mustREST("POST", "/partners", map[string]any{"name": "Arq Edit", "type": "ARCHITECT"}, 201)["id"].(string)
	c := obj(e.ok("create_customer", map[string]any{"name": "Cli Edit", "phone": "111", "city": "Vitória", "notes": "n1"})["customer"])
	id := c["id"].(string)
	path := "/clientes/" + id

	// prévia não grava e traz só o que muda
	prev := e.ok("update_customer", map[string]any{"customer_id": id, "phone": "222"})
	if prev["applied"] != false || prev["confirmation_token"] == nil {
		t.Fatalf("prévia = %v", prev)
	}
	ch := prev["changes"].([]any)
	if len(ch) != 1 || obj(ch[0])["field"] != "phone" || obj(ch[0])["from"] != "111" || obj(ch[0])["to"] != "222" {
		t.Fatalf("changes = %v", ch)
	}
	if got := e.mustREST("GET", path, nil, 200); got["telefone"] != "111" {
		t.Fatalf("prévia gravou: %v", got)
	}

	out := e.edit("update_customer", map[string]any{"customer_id": id, "phone": "222", "name": "Cli Editado"})
	cu := obj(out["customer"])
	if cu["phone"] != "222" || cu["name"] != "Cli Editado" || cu["city"] != "Vitória" || cu["notes"] != "n1" {
		t.Fatalf("customer = %v", cu)
	}
	got := e.mustREST("GET", path, nil, 200)
	if got["nome"] != "Cli Editado" || got["telefone"] != "222" || got["cidade"] != "Vitória" || got["observacoes"] != "n1" {
		t.Fatalf("gravado = %v", got)
	}

	// null limpa; demais campos permanecem
	e.edit("update_customer", map[string]any{"customer_id": id, "phone": nil, "email": "a@b.com"})
	got = e.mustREST("GET", path, nil, 200)
	if got["telefone"] != nil || got["email"] != "a@b.com" || got["cidade"] != "Vitória" {
		t.Fatalf("null = %v", got)
	}

	// PARTNER com referrer_id
	e.edit("update_customer", map[string]any{"customer_id": id, "lead_source": "PARTNER", "referrer_id": partner})
	got = e.mustREST("GET", path, nil, 200)
	if got["lead_source"] != "PARTNER" || got["referrer_id"] != partner {
		t.Fatalf("partner = %v", got)
	}
	e.edit("update_customer", map[string]any{"customer_id": id, "lead_source": nil, "referrer_id": nil})
	if got = e.mustREST("GET", path, nil, 200); got["lead_source"] != nil || got["referrer_id"] != nil {
		t.Fatalf("limpar origem = %v", got)
	}

	// erros
	e.fail("update_customer", map[string]any{"customer_id": id}, "INVALID_INPUT", "ao menos um campo")
	e.fail("update_customer", map[string]any{"customer_id": id, "lead_source": "XYZ"}, "INVALID_INPUT", "lead_source")
	e.fail("update_customer", map[string]any{"customer_id": id, "freight": 1}, "INVALID_INPUT", "")
	e.fail("update_customer", map[string]any{"customer_id": uuidNew(), "phone": "1"}, "NOT_FOUND", "")
	e.failEdit("update_customer", map[string]any{"customer_id": id, "lead_source": "PARTNER"}, "INVALID_INPUT", "referrer_id")
	e.failEdit("update_customer", map[string]any{"customer_id": id, "name": "   "}, "INVALID_INPUT", "")
}

func TestIntegration_CRMPartner(t *testing.T) {
	e := newEnv(t)
	out := e.ok("create_partner", map[string]any{"name": "Eng Ed", "type": "ENGINEER", "phone": "999"})
	p := obj(out["partner"])
	if p["name"] != "Eng Ed" || p["type"] != "ENGINEER" || p["phone"] != "999" || p["id"] == nil {
		t.Fatalf("create_partner = %v", out)
	}
	if dup := e.ok("create_partner", map[string]any{"name": "Eng Ed", "type": "ENGINEER", "phone": "999"}); dup["deduplicated"] != true {
		t.Errorf("dedupe = %v", dup)
	}
	e.fail("create_partner", map[string]any{"name": "Sem Tipo"}, "INVALID_INPUT", "")
	e.fail("create_partner", map[string]any{"name": "X", "type": "FOO"}, "INVALID_INPUT", "")
	e.fail("create_partner", map[string]any{"name": "  ", "type": "OTHER"}, "INVALID_INPUT", "")

	id := p["id"].(string)
	path := "/partners/" + id
	prev := e.ok("update_partner", map[string]any{"partner_id": id, "type": "BUILDER"})
	if prev["applied"] != false || len(prev["changes"].([]any)) != 1 {
		t.Fatalf("prévia = %v", prev)
	}
	if got := e.mustREST("GET", path, nil, 200); got["type"] != "ENGINEER" {
		t.Fatalf("prévia gravou: %v", got)
	}
	o := e.edit("update_partner", map[string]any{"partner_id": id, "type": "BUILDER", "notes": "obs"})
	if pp := obj(o["partner"]); pp["type"] != "BUILDER" || pp["notes"] != "obs" || pp["phone"] != "999" {
		t.Fatalf("update_partner = %v", pp)
	}
	e.edit("update_partner", map[string]any{"partner_id": id, "phone": nil})
	if got := e.mustREST("GET", path, nil, 200); got["phone"] != nil || got["notes"] != "obs" || got["name"] != "Eng Ed" {
		t.Fatalf("null = %v", got)
	}
	e.fail("update_partner", map[string]any{"partner_id": id}, "INVALID_INPUT", "ao menos um campo")
	e.fail("update_partner", map[string]any{"partner_id": id, "type": "FOO"}, "INVALID_INPUT", "")
	e.fail("update_partner", map[string]any{"partner_id": uuidNew(), "name": "x"}, "NOT_FOUND", "")
	e.failEdit("update_partner", map[string]any{"partner_id": id, "name": "  "}, "INVALID_INPUT", "")
}
