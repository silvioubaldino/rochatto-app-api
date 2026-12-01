package tools_test

import (
	"strings"
	"testing"
)

func (e *env) stockPurchase(supplier, product string) (pid, itemID string) {
	e.t.Helper()
	p := e.mustREST("POST", "/purchases", map[string]any{"kind": "STOCK_REPLENISHMENT", "supplier_id": supplier,
		"items": []map[string]any{{"product_id": product, "quantity": 10, "unit_cost": 100}}}, 201)
	return p["id"].(string), obj(p["items"].([]any)[0])["id"].(string)
}

func changeFields(out map[string]any) map[string]bool {
	m := map[string]bool{}
	for _, c := range out["changes"].([]any) {
		m[obj(c)["field"].(string)] = true
	}
	return m
}

func TestIntegration_EditPurchase(t *testing.T) {
	e := newEnv(t)
	f := e.writeFixture()
	pid, _ := e.stockPurchase(f.supplier, f.product)
	e.mustREST("POST", "/purchases/"+pid+"/charges", map[string]any{"kind": "FREIGHT", "amount": 50}, 201)
	other := e.mustREST("POST", "/fornecedores", map[string]any{"nome": "Outro Forn"}, 201)["id"].(string)

	// Prévia não grava.
	prev := e.ok("update_purchase", map[string]any{"purchase_id": pid, "expected_date": "2026-12-20", "notes": "urgente", "allocation_method": "BY_VALUE"})
	if prev["applied"] != false || prev["confirmation_token"] == nil {
		t.Fatalf("prévia = %v", prev)
	}
	if g := e.mustREST("GET", "/purchases/"+pid, nil, 200); g["expected_date"] != nil || g["allocation_method"] != "BY_QUANTITY" {
		t.Fatalf("prévia gravou: %v", g)
	}
	ch := changeFields(prev)
	if !ch["expected_date"] || !ch["notes"] || !ch["allocation_method"] || ch["supplier_id"] {
		t.Errorf("changes = %v", prev["changes"])
	}
	if len(prev["effects"].([]any)) < 2 {
		t.Errorf("effects do rateio = %v", prev["effects"])
	}

	out := e.edit("update_purchase", map[string]any{"purchase_id": pid, "expected_date": "2026-12-20", "notes": "urgente", "allocation_method": "BY_VALUE"})
	p := obj(out["purchase"])
	if p["expected_date"] != "2026-12-20" || p["notes"] != "urgente" || p["allocation_method"] != "BY_VALUE" {
		t.Fatalf("purchase = %v", p)
	}
	if g := e.mustREST("GET", "/purchases/"+pid, nil, 200); g["notes"] != "urgente" || g["allocation_method"] != "BY_VALUE" {
		t.Fatalf("REST = %v", g)
	}

	// Campo não enviado é preservado; null limpa.
	e.edit("update_purchase", map[string]any{"purchase_id": pid, "notes": nil})
	if g := e.mustREST("GET", "/purchases/"+pid, nil, 200); g["notes"] != nil || g["expected_date"] != "2026-12-20" {
		t.Fatalf("null = %v", g)
	}
	e.edit("update_purchase", map[string]any{"purchase_id": pid, "expected_date": nil, "supplier_id": other})
	if g := e.mustREST("GET", "/purchases/"+pid, nil, 200); g["expected_date"] != nil || g["supplier_id"] != other {
		t.Fatalf("fornecedor = %v", g)
	}

	e.fail("update_purchase", map[string]any{"purchase_id": pid}, "INVALID_INPUT", "ao menos um campo")
	e.fail("update_purchase", map[string]any{"purchase_id": uuidNew(), "notes": "x"}, "NOT_FOUND", "compra não encontrada")
	e.fail("update_purchase", map[string]any{"purchase_id": pid, "allocation_method": "NOPE"}, "INVALID_INPUT", "")

	// Fornecedor só em compra OPEN.
	e.ok("set_purchase_status", map[string]any{"purchase_id": pid, "status": "ORDERED"})
	e.failEdit("update_purchase", map[string]any{"purchase_id": pid, "supplier_id": f.supplier}, "CONFLICT", "")
	e.edit("update_purchase", map[string]any{"purchase_id": pid, "notes": "ainda edita"})
}

func TestIntegration_AddPurchaseItem(t *testing.T) {
	e := newEnv(t)
	f := e.writeFixture()
	pid, _ := e.stockPurchase(f.supplier, f.product)

	out := e.ok("add_purchase_item", map[string]any{"purchase_id": pid, "product_id": f.product2, "quantity": 2.5, "unit_cost": 80})
	p := obj(out["purchase"])
	if p["line_count"] != float64(2) || len(p["items"].([]any)) != 2 || p["total_cost"] != float64(1200) || len(out["warnings"].([]any)) != 0 {
		t.Fatalf("add_purchase_item = %v", out)
	}
	if dup := e.ok("add_purchase_item", map[string]any{"purchase_id": pid, "product_id": f.product2, "quantity": 2.5, "unit_cost": 80}); dup["deduplicated"] != true {
		t.Errorf("deveria deduplicar: %v", dup)
	}
	if g := e.mustREST("GET", "/purchases/"+pid, nil, 200); len(g["items"].([]any)) != 2 {
		t.Fatalf("duplicou: %v", g)
	}
	e.ok("add_purchase_item", map[string]any{"purchase_id": pid, "product_id": f.product2, "quantity": 2.5, "unit_cost": 80, "allow_duplicate": true})
	if g := e.mustREST("GET", "/purchases/"+pid, nil, 200); len(g["items"].([]any)) != 3 {
		t.Fatalf("allow_duplicate: %v", g)
	}

	e.fail("add_purchase_item", map[string]any{"purchase_id": pid, "product_id": f.product, "quantity": 1.0005, "unit_cost": 1}, "INVALID_INPUT", "3 casas")
	e.fail("add_purchase_item", map[string]any{"purchase_id": pid, "product_id": f.product, "quantity": 1, "unit_cost": 1.001}, "INVALID_INPUT", "2 casas")
	e.fail("add_purchase_item", map[string]any{"purchase_id": uuidNew(), "product_id": f.product, "quantity": 1, "unit_cost": 1}, "NOT_FOUND", "compra não encontrada")

	// MADE_TO_ORDER não aceita linhas.
	e.edit("update_sale_item", map[string]any{"sale_id": f.sale, "item_id": f.item, "origin": "MADE_TO_ORDER", "supplier_id": f.supplier})
	mto := obj(e.ok("create_purchase", map[string]any{"kind": "MADE_TO_ORDER", "supplier_id": f.supplier, "sale_item_ids": []string{f.item}})["purchase"])["id"].(string)
	e.fail("add_purchase_item", map[string]any{"purchase_id": mto, "product_id": f.product, "quantity": 1, "unit_cost": 1}, "", "")
}

func TestIntegration_EditPurchaseItem(t *testing.T) {
	e := newEnv(t)
	f := e.writeFixture()
	pid, item := e.stockPurchase(f.supplier, f.product)

	prev := e.ok("update_purchase_item", map[string]any{"purchase_id": pid, "item_id": item, "quantity": 12, "unit_cost": 90})
	if prev["applied"] != false || len(prev["effects"].([]any)) == 0 {
		t.Fatalf("prévia = %v", prev)
	}
	if ch := changeFields(prev); !ch["quantity"] || !ch["unit_cost"] {
		t.Errorf("changes = %v", prev["changes"])
	}
	if g := e.mustREST("GET", "/purchases/"+pid, nil, 200); obj(g["items"].([]any)[0])["quantity"] != float64(10) {
		t.Fatalf("prévia gravou: %v", g)
	}

	out := e.edit("update_purchase_item", map[string]any{"purchase_id": pid, "item_id": item, "quantity": 12, "unit_cost": 90})
	p := obj(out["purchase"])
	if p["total_cost"] != float64(1080) {
		t.Fatalf("purchase = %v", p)
	}
	l := obj(e.mustREST("GET", "/purchases/"+pid, nil, 200)["items"].([]any)[0])
	if l["quantity"] != float64(12) || l["unit_cost"] != float64(90) || l["product_id"] != f.product {
		t.Fatalf("linha = %v", l)
	}
	// Só um campo: o outro é preservado.
	e.edit("update_purchase_item", map[string]any{"purchase_id": pid, "item_id": item, "unit_cost": 95})
	l = obj(e.mustREST("GET", "/purchases/"+pid, nil, 200)["items"].([]any)[0])
	if l["quantity"] != float64(12) || l["unit_cost"] != float64(95) {
		t.Fatalf("linha = %v", l)
	}

	e.fail("update_purchase_item", map[string]any{"purchase_id": pid, "item_id": item}, "INVALID_INPUT", "ao menos um campo")
	e.fail("update_purchase_item", map[string]any{"purchase_id": pid, "item_id": item, "quantity": 0}, "INVALID_INPUT", "")
	e.fail("update_purchase_item", map[string]any{"purchase_id": pid, "item_id": item, "quantity": 1.0005}, "INVALID_INPUT", "3 casas")
	e.fail("update_purchase_item", map[string]any{"purchase_id": pid, "item_id": uuidNew(), "quantity": 1}, "NOT_FOUND", "linha não encontrada")

	// Compra pedida trava a edição (regra da API).
	e.ok("set_purchase_status", map[string]any{"purchase_id": pid, "status": "ORDERED"})
	e.failEdit("update_purchase_item", map[string]any{"purchase_id": pid, "item_id": item, "quantity": 1}, "CONFLICT", "")
}

func TestIntegration_EditPurchaseCharge(t *testing.T) {
	e := newEnv(t)
	f := e.writeFixture()
	pid, _ := e.stockPurchase(f.supplier, f.product)
	carrier := e.mustREST("POST", "/fornecedores", map[string]any{"nome": "Transportadora X", "kind": "TRANSPORT"}, 201)["id"].(string)
	c := obj(e.ok("add_purchase_charge", map[string]any{"purchase_id": pid, "kind": "FREIGHT", "amount": 50, "description": "frete MS"})["charge"])
	cid := c["id"].(string)

	prev := e.ok("update_purchase_charge", map[string]any{"purchase_id": pid, "charge_id": cid, "amount": 70, "payee_supplier_id": carrier})
	if prev["applied"] != false {
		t.Fatalf("prévia = %v", prev)
	}
	effects := strings.Join(toStrings(prev["effects"].([]any)), " | ")
	if !strings.Contains(effects, "1.050,00") || !strings.Contains(effects, "1.070,00") || !strings.Contains(effects, "Transportadora X") {
		t.Errorf("effects = %s", effects)
	}
	if ch := changeFields(prev); !ch["amount"] || !ch["payee_supplier_id"] || ch["kind"] || ch["description"] {
		t.Errorf("changes = %v", prev["changes"])
	}
	charge := func() map[string]any {
		g := e.mustREST("GET", "/purchases/"+pid, nil, 200)
		return obj(obj(g["composition"])["charges"].([]any)[0])
	}
	if g := charge(); g["amount"] != float64(50) || g["payee_supplier_id"] != f.supplier {
		t.Fatalf("prévia gravou: %v", g)
	}

	out := e.edit("update_purchase_charge", map[string]any{"purchase_id": pid, "charge_id": cid, "amount": 70, "payee_supplier_id": carrier})
	if comp := obj(obj(out["purchase"])["composition"]); comp["total"] != float64(1070) || comp["charges_total"] != float64(70) {
		t.Fatalf("purchase = %v", out["purchase"])
	}
	if g := charge(); g["amount"] != float64(70) || g["payee_supplier_id"] != carrier || g["kind"] != "FREIGHT" || g["description"] != "frete MS" {
		t.Fatalf("charge = %v", g)
	}
	// Só kind: credor e descrição preservados (PUT da API é substituição completa).
	e.edit("update_purchase_charge", map[string]any{"purchase_id": pid, "charge_id": cid, "kind": "UNLOADING"})
	if g := charge(); g["kind"] != "UNLOADING" || g["payee_supplier_id"] != carrier || g["amount"] != float64(70) || g["description"] != "frete MS" {
		t.Fatalf("charge = %v", g)
	}
	// null limpa descrição e credor.
	e.edit("update_purchase_charge", map[string]any{"purchase_id": pid, "charge_id": cid, "description": nil, "payee_supplier_id": nil})
	if g := charge(); g["description"] != nil || g["payee_supplier_id"] != nil {
		t.Fatalf("null = %v", g)
	}

	e.fail("update_purchase_charge", map[string]any{"purchase_id": pid, "charge_id": cid}, "INVALID_INPUT", "ao menos um campo")
	e.fail("update_purchase_charge", map[string]any{"purchase_id": pid, "charge_id": cid, "amount": 0}, "INVALID_INPUT", "")
	e.fail("update_purchase_charge", map[string]any{"purchase_id": pid, "charge_id": cid, "amount": 1.005}, "INVALID_INPUT", "2 casas")
	e.fail("update_purchase_charge", map[string]any{"purchase_id": pid, "charge_id": cid, "kind": "NOPE"}, "INVALID_INPUT", "")
	e.fail("update_purchase_charge", map[string]any{"purchase_id": pid, "charge_id": uuidNew(), "amount": 1}, "NOT_FOUND", "custo adicional não encontrado")
	e.failEdit("update_purchase_charge", map[string]any{"purchase_id": pid, "charge_id": cid, "payee_supplier_id": uuidNew()}, "", "fornecedor não encontrado")
	e.ok("set_purchase_status", map[string]any{"purchase_id": pid, "status": "ORDERED"})
	e.edit("update_purchase_charge", map[string]any{"purchase_id": pid, "charge_id": cid, "amount": 80})
}

func toStrings(in []any) []string {
	out := make([]string, len(in))
	for i, v := range in {
		out[i] = v.(string)
	}
	return out
}
