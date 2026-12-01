package tools_test

import "testing"

func TestIntegration_ProductEditTools(t *testing.T) {
	e := newEnv(t)
	cat := obj(e.ok("create_product_category", map[string]any{"name": "Quartzito"})["category"])["id"].(string)
	sup := e.mustREST("POST", "/fornecedores", map[string]any{"nome": "Pedras Habituais"}, 201)["id"].(string)

	// create_product
	out := e.ok("create_product", map[string]any{"name": " Taj Mahal ", "unit": "m²", "reference_price": 1100, "reference_cost": 700,
		"category_id": cat, "default_supplier_id": sup})
	p := obj(out["product"])
	id := p["id"].(string)
	if p["name"] != "Taj Mahal" || p["default_supplier_id"] != sup || p["default_supplier_name"] != "Pedras Habituais" || p["category_name"] != "Quartzito" {
		t.Fatalf("create_product = %v", p)
	}
	// Repetição idêntica em 120 s não cria outro Product (AYD-012 §3.7).
	dup := e.ok("create_product", map[string]any{"name": " Taj Mahal ", "unit": "m²", "reference_price": 1100, "reference_cost": 700,
		"category_id": cat, "default_supplier_id": sup})
	if dup["deduplicated"] != true || obj(dup["product"])["id"] != id {
		t.Fatalf("create_product repetido = %v", dup)
	}
	var nTaj int64
	e.db.Raw(`SELECT COUNT(*) FROM produtos WHERE nome = 'Taj Mahal' AND deleted_at IS NULL`).Scan(&nTaj)
	if nTaj != 1 {
		t.Errorf("produtos 'Taj Mahal' = %d, quero 1", nTaj)
	}
	e.fail("create_product", map[string]any{"name": "  "}, "INVALID_INPUT", "name")
	e.fail("create_product", map[string]any{"name": "X", "reference_price": 10.123}, "INVALID_INPUT", "2 casas")
	e.fail("create_product", map[string]any{"name": "Y", "default_supplier_id": uuidNew()}, "INVALID_INPUT", "fornecedor habitual")

	// update_product: prévia não grava
	prev := e.ok("update_product", map[string]any{"product_id": id, "reference_price": 1200, "unit": nil})
	if prev["applied"] != false || prev["confirmation_token"] == nil || len(prev["effects"].([]any)) != 1 {
		t.Fatalf("prévia = %v", prev)
	}
	ch := prev["changes"].([]any)
	if len(ch) != 2 {
		t.Fatalf("changes = %v", ch)
	}
	if got := e.mustREST("GET", "/produtos/"+id, nil, 200); got["preco_referencia"] != float64(1100) || got["unidade"] != "m²" {
		t.Fatalf("prévia gravou: %v", got)
	}
	// confirmação
	res := e.edit("update_product", map[string]any{"product_id": id, "reference_price": 1200, "unit": nil})
	if obj(res["product"])["reference_price"] != float64(1200) {
		t.Fatalf("res = %v", res)
	}
	got := e.mustREST("GET", "/produtos/"+id, nil, 200)
	if got["preco_referencia"] != float64(1200) || got["unidade"] != nil || got["custo_referencia"] != float64(700) ||
		got["category_id"] != cat || got["default_supplier_id"] != sup || got["nome"] != "Taj Mahal" {
		t.Fatalf("substituição completa perdeu campos: %v", got)
	}
	// sem preço/custo na mudança: sem effects
	res = e.edit("update_product", map[string]any{"product_id": id, "name": "Taj Mahal Extra", "default_supplier_id": nil, "category_id": nil, "description": "claro"})
	if len(res["effects"].([]any)) != 0 {
		t.Errorf("effects = %v", res["effects"])
	}
	got = e.mustREST("GET", "/produtos/"+id, nil, 200)
	if got["nome"] != "Taj Mahal Extra" || got["default_supplier_id"] != nil || got["category_id"] != nil || got["descricao"] != "claro" {
		t.Fatalf("got = %v", got)
	}
	e.fail("update_product", map[string]any{"product_id": id}, "INVALID_INPUT", "ao menos um campo")
	e.fail("update_product", map[string]any{"product_id": id, "name": ""}, "INVALID_INPUT", "name")
	e.fail("update_product", map[string]any{"product_id": id, "reference_cost": 1.234}, "INVALID_INPUT", "2 casas")
	e.fail("update_product", map[string]any{"product_id": uuidNew(), "name": "x"}, "NOT_FOUND", "")
	e.failEdit("update_product", map[string]any{"product_id": id, "default_supplier_id": uuidNew()}, "INVALID_INPUT", "fornecedor habitual")
	e.failEdit("update_product", map[string]any{"product_id": id, "category_id": uuidNew()}, "INVALID_INPUT", "categoria")

	// categorias
	list := items(e.ok("list_product_categories", map[string]any{}))
	if len(list) != 1 || obj(list[0])["name"] != "Quartzito" {
		t.Fatalf("list = %v", list)
	}
	e.fail("create_product_category", map[string]any{"name": "quartzito"}, "CONFLICT", "já existe")
	e.fail("create_product_category", map[string]any{"name": " "}, "INVALID_INPUT", "")
	other := obj(e.ok("create_product_category", map[string]any{"name": "Mármore"})["category"])["id"].(string)

	pv := e.ok("update_product_category", map[string]any{"category_id": cat, "name": "Quartzitos"})
	if pv["applied"] != false {
		t.Fatalf("prévia = %v", pv)
	}
	if c := obj(pv["changes"].([]any)[0]); c["from"] != "Quartzito" || c["to"] != "Quartzitos" {
		t.Fatalf("changes = %v", c)
	}
	if n := len(items(e.ok("list_product_categories", map[string]any{}))); n != 2 {
		t.Fatal(n)
	}
	for _, c := range items(e.ok("list_product_categories", map[string]any{})) {
		if obj(c)["id"] == cat && obj(c)["name"] != "Quartzito" {
			t.Fatalf("prévia gravou: %v", c)
		}
	}
	res = e.edit("update_product_category", map[string]any{"category_id": cat, "name": "Quartzitos"})
	if obj(res["category"])["name"] != "Quartzitos" {
		t.Fatalf("res = %v", res)
	}
	e.fail("update_product_category", map[string]any{"category_id": cat, "name": ""}, "INVALID_INPUT", "")
	e.fail("update_product_category", map[string]any{"category_id": uuidNew(), "name": "Z"}, "NOT_FOUND", "categoria não encontrada")
	e.failEdit("update_product_category", map[string]any{"category_id": cat, "name": "mármore"}, "CONFLICT", "já existe")
	_ = other
}
