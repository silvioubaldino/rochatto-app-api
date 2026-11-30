package tools_test

import (
	"testing"
)

func (e *env) quoteFixture() (quoteID, itemID, customer, product string) {
	customer = obj(e.ok("create_customer", map[string]any{"name": "Cliente Orç", "city": "Vitória"})["customer"])["id"].(string)
	product = e.mustREST("POST", "/produtos", map[string]any{"nome": "Granito Orç", "unidade": "m2"}, 201)["id"].(string)
	q := obj(e.ok("create_quote", map[string]any{"customer_id": customer, "quote_date": "2026-03-01", "notes": "inicial",
		"items":   []map[string]any{{"product_id": product, "product_name": "Granito Orç", "quantity": 4, "unit_price": 500, "unit_cost": 300}},
		"charges": []map[string]any{{"kind": "FREIGHT", "amount": 100, "description": "frete"}},
	})["quote"])
	return q["id"].(string), obj(q["items"].([]any)[0])["id"].(string), customer, product
}

func changeFields(out map[string]any) map[string]bool {
	m := map[string]bool{}
	for _, c := range out["changes"].([]any) {
		m[obj(c)["field"].(string)] = true
	}
	return m
}

func TestIntegration_UpdateQuote(t *testing.T) {
	e := newEnv(t)
	qid, _, _, _ := e.quoteFixture()
	cust2 := obj(e.ok("create_customer", map[string]any{"name": "Outro Cliente"})["customer"])["id"].(string)

	// prévia não grava
	prev := e.ok("update_quote", map[string]any{"quote_id": qid, "quote_date": "2026-04-10", "notes": nil,
		"charges": []map[string]any{{"kind": "OTHER", "amount": 30}}})
	if prev["applied"] != false || prev["confirmation_token"] == "" {
		t.Fatalf("prévia = %v", prev)
	}
	if g := e.mustREST("GET", "/quotes/"+qid, nil, 200); g["quote_date"] != "2026-03-01" || g["notes"] != "inicial" || len(g["charges"].([]any)) != 1 {
		t.Fatalf("prévia gravou: %v", g)
	}
	fs := changeFields(prev)
	if !fs["quote_date"] || !fs["notes"] || !fs["charges"] || fs["customer_id"] || len(fs) != 3 {
		t.Fatalf("changes = %v", prev["changes"])
	}
	if eff := prev["effects"].([]any); len(eff) != 1 {
		t.Fatalf("effects = %v", eff)
	}

	out := e.edit("update_quote", map[string]any{"quote_id": qid, "quote_date": "2026-04-10", "notes": nil,
		"customer_id": cust2, "charges": []map[string]any{{"kind": "OTHER", "amount": 30}}})
	if out["applied"] != true || obj(out["quote"])["customer_id"] != cust2 {
		t.Fatalf("out = %v", out)
	}
	g := e.mustREST("GET", "/quotes/"+qid, nil, 200)
	ch := g["charges"].([]any)
	if g["quote_date"] != "2026-04-10" || g["notes"] != nil || g["customer_id"] != cust2 || len(ch) != 1 ||
		obj(ch[0])["kind"] != "OTHER" || g["total_quote"].(float64) != 2030 {
		t.Fatalf("gravado = %v", g)
	}

	// [] remove todas as cobranças
	e.edit("update_quote", map[string]any{"quote_id": qid, "charges": []map[string]any{}})
	if g := e.mustREST("GET", "/quotes/"+qid, nil, 200); len(g["charges"].([]any)) != 0 || g["total_quote"].(float64) != 2000 {
		t.Fatalf("charges não removidas: %v", g)
	}

	// validação
	e.fail("update_quote", map[string]any{"quote_id": qid}, "INVALID_INPUT", "ao menos um campo")
	e.fail("update_quote", map[string]any{"quote_id": qid, "charges": []map[string]any{{"kind": "OTHER", "amount": 0}}}, "", "")

	// regra da API: só OPEN
	e.mustREST("PATCH", "/quotes/"+qid+"/status", map[string]any{"status": "LOST"}, 200)
	e.failEdit("update_quote", map[string]any{"quote_id": qid, "notes": "tarde"}, "", "OPEN")
}

func TestIntegration_AddQuoteItem(t *testing.T) {
	e := newEnv(t)
	qid, _, _, product := e.quoteFixture()
	args := map[string]any{"quote_id": qid, "product_id": product, "product_name": "Mármore Orç", "quantity": 2, "unit_price": 250, "unit_cost": 100}
	out := e.ok("add_quote_item", args)
	q := obj(out["quote"])
	if len(q["items"].([]any)) != 2 || q["total_quote"].(float64) != 2600 {
		t.Fatalf("quote = %v", q)
	}
	if out["warnings"] == nil {
		t.Fatalf("sem warnings: %v", out)
	}
	// dedupe
	if again := e.ok("add_quote_item", args); again["deduplicated"] != true {
		t.Fatalf("esperava deduplicated: %v", again)
	}
	if g := e.mustREST("GET", "/quotes/"+qid, nil, 200); len(g["items"].([]any)) != 2 {
		t.Fatalf("duplicou: %v", g)
	}
	// serviço
	s := e.ok("add_quote_item", map[string]any{"quote_id": qid, "kind": "SERVICE", "product_name": "Instalação", "quantity": 1, "unit_price": 400, "unit_cost": 150})
	if len(obj(s["quote"])["items"].([]any)) != 3 {
		t.Fatalf("serviço: %v", s)
	}
	// validação
	e.fail("add_quote_item", map[string]any{"quote_id": qid, "kind": "SERVICE", "product_id": product, "product_name": "x", "quantity": 1, "unit_price": 1, "unit_cost": 0}, "INVALID_INPUT", "product_id")
	e.fail("add_quote_item", map[string]any{"quote_id": qid, "product_name": "x", "quantity": 1.0005, "unit_price": 1, "unit_cost": 0}, "INVALID_INPUT", "quantity")
	// regra da API
	e.mustREST("PATCH", "/quotes/"+qid+"/status", map[string]any{"status": "LOST"}, 200)
	e.fail("add_quote_item", map[string]any{"quote_id": qid, "product_name": "y", "quantity": 1, "unit_price": 1, "unit_cost": 0}, "", "OPEN")
}

func TestIntegration_UpdateQuoteItem(t *testing.T) {
	e := newEnv(t)
	qid, item, _, _ := e.quoteFixture()
	args := map[string]any{"quote_id": qid, "item_id": item, "quantity": 5, "unit_price": 520}
	prev := e.ok("update_quote_item", args)
	if prev["applied"] != false || len(prev["effects"].([]any)) == 0 {
		t.Fatalf("prévia = %v", prev)
	}
	fs := changeFields(prev)
	if !fs["quantity"] || !fs["unit_price"] || len(fs) != 2 {
		t.Fatalf("changes = %v", prev["changes"])
	}
	if g := e.mustREST("GET", "/quotes/"+qid, nil, 200); g["total_quote"].(float64) != 2100 {
		t.Fatalf("prévia gravou: %v", g)
	}
	out := e.edit("update_quote_item", args)
	if out["applied"] != true || obj(out["quote"])["total_quote"].(float64) != 2700 {
		t.Fatalf("out = %v", out)
	}
	it := obj(e.mustREST("GET", "/quotes/"+qid, nil, 200)["items"].([]any)[0])
	if it["quantity"].(float64) != 5 || it["unit_price"].(float64) != 520 || it["unit_cost"].(float64) != 300 || it["product_name"] != "Granito Orç" {
		t.Fatalf("item = %v", it)
	}
	e.edit("update_quote_item", map[string]any{"quote_id": qid, "item_id": item, "product_name": "Granito Renomeado", "unit_cost": 310})
	it = obj(e.mustREST("GET", "/quotes/"+qid, nil, 200)["items"].([]any)[0])
	if it["product_name"] != "Granito Renomeado" || it["unit_cost"].(float64) != 310 || it["product_id"] == nil {
		t.Fatalf("item = %v", it)
	}
	// validação
	e.fail("update_quote_item", map[string]any{"quote_id": qid, "item_id": item}, "INVALID_INPUT", "ao menos um campo")
	e.fail("update_quote_item", map[string]any{"quote_id": qid, "item_id": "00000000-0000-0000-0000-000000000001", "quantity": 1}, "NOT_FOUND", "")
	// regra da API
	e.mustREST("PATCH", "/quotes/"+qid+"/status", map[string]any{"status": "LOST"}, 200)
	e.failEdit("update_quote_item", map[string]any{"quote_id": qid, "item_id": item, "quantity": 9}, "", "OPEN")
}
