package tools_test

import (
	"testing"
)

func saleOf(e *env, id string) map[string]any { return e.mustREST("GET", "/vendas/"+id, nil, 200) }

func hasEffect(out map[string]any, sub string) bool {
	for _, x := range out["effects"].([]any) {
		if s, _ := x.(string); len(s) > 0 && contains(s, sub) {
			return true
		}
	}
	return false
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}

func TestIntegration_EditAddSaleItem(t *testing.T) {
	e := newEnv(t)
	f := e.writeFixture()
	before := saleOf(e, f.sale)["total_venda"].(float64)

	out := e.ok("add_sale_item", map[string]any{"sale_id": f.sale, "product_id": f.product2, "product_name": "Mármore Escrita",
		"quantity": 2, "unit_price": 100, "unit_cost": 60, "origin": "MADE_TO_ORDER", "supplier_id": f.supplier})
	it, sale := obj(out["item"]), obj(out["sale"])
	if it["product_name"] != "Mármore Escrita" || it["kind"] != "PRODUCT" || it["quantity"] != float64(2) || it["unit_cost"] != float64(60) ||
		it["origin"] != "MADE_TO_ORDER" || it["supplier_id"] != f.supplier || sale["id"] != f.sale || sale["total"] != before+200 {
		t.Fatalf("add_sale_item = %v", out)
	}
	if w := out["warnings"].([]any); len(w) != 0 {
		t.Errorf("warnings = %v", w)
	}
	if n := len(saleOf(e, f.sale)["itens"].([]any)); n != 2 {
		t.Errorf("itens = %d", n)
	}

	dup := e.ok("add_sale_item", map[string]any{"sale_id": f.sale, "product_id": f.product2, "product_name": "Mármore Escrita",
		"quantity": 2, "unit_price": 100, "unit_cost": 60, "origin": "MADE_TO_ORDER", "supplier_id": f.supplier})
	if dup["deduplicated"] != true || len(saleOf(e, f.sale)["itens"].([]any)) != 2 {
		t.Errorf("deveria deduplicar: %v", dup)
	}

	stock := e.ok("add_sale_item", map[string]any{"sale_id": f.sale, "product_id": f.product, "product_name": "Granito Escrita",
		"quantity": 1, "unit_price": 50, "origin": "FROM_STOCK"})
	if w := stock["warnings"].([]any); len(w) != 1 || w[0] != "INSUFFICIENT_STOCK" {
		t.Errorf("FROM_STOCK sem saldo = %v", stock)
	}

	svc := e.mustREST("POST", "/services", map[string]any{"name": "Instalação Item", "unit": "m2"}, 201)["id"].(string)
	s := obj(e.ok("add_sale_item", map[string]any{"sale_id": f.sale, "kind": "SERVICE", "service_id": svc, "product_name": "Instalação Item",
		"quantity": 3, "unit_price": 40})["item"])
	if s["kind"] != "SERVICE" || s["service_id"] != svc || s["origin"] != nil {
		t.Errorf("serviço = %v", s)
	}

	e.fail("add_sale_item", map[string]any{"sale_id": f.sale, "product_name": "x", "quantity": 0, "unit_price": 1}, "INVALID_INPUT", "")
	e.fail("add_sale_item", map[string]any{"sale_id": f.sale, "product_name": "x", "quantity": 1.0005, "unit_price": 1}, "INVALID_INPUT", "3 casas")
	e.fail("add_sale_item", map[string]any{"sale_id": f.sale, "product_name": "x", "quantity": 1, "unit_price": 1.005}, "INVALID_INPUT", "2 casas")
	e.fail("add_sale_item", map[string]any{"sale_id": f.sale, "product_name": "x", "quantity": 1, "unit_price": 1, "origin": "FROM_STOCK"}, "INVALID_INPUT", "produto_id")
	e.fail("add_sale_item", map[string]any{"sale_id": uuidNew(), "product_name": "x", "quantity": 1, "unit_price": 1}, "NOT_FOUND", "venda não encontrada")

	e.ok("cancel_sale", map[string]any{"sale_id": f.sale})
	e.fail("add_sale_item", map[string]any{"sale_id": f.sale, "product_name": "y", "quantity": 1, "unit_price": 1}, "CONFLICT", "")
}

func TestIntegration_EditUpdateSaleCharge(t *testing.T) {
	e := newEnv(t)
	f := e.writeFixture()
	ch := obj(e.ok("add_sale_charge", map[string]any{"sale_id": f.sale, "kind": "FREIGHT", "amount": 100, "description": "Frete"})["charge"])["id"].(string)
	total := saleOf(e, f.sale)["total_venda"].(float64)
	recv := saleOf(e, f.sale)["receivable"].(float64)

	args := map[string]any{"sale_id": f.sale, "charge_id": ch, "amount": 130.5}
	prev := e.ok("update_sale_charge", args)
	if prev["applied"] != false || prev["confirmation_token"] == "" || prev["charge"] != nil {
		t.Fatalf("prévia = %v", prev)
	}
	if saleOf(e, f.sale)["total_venda"] != total {
		t.Fatal("prévia gravou")
	}
	chg := prev["changes"].([]any)
	if len(chg) != 1 || obj(chg[0])["field"] != "amount" || obj(chg[0])["from"] != float64(100) || obj(chg[0])["to"] != 130.5 {
		t.Errorf("changes = %v", chg)
	}
	if !hasEffect(prev, "preço da venda") || !hasEffect(prev, "a receber") {
		t.Errorf("effects = %v", prev["effects"])
	}
	out := e.edit("update_sale_charge", args)
	c, s := obj(out["charge"]), obj(out["sale"])
	if c["amount"] != 130.5 || c["kind"] != "FREIGHT" || c["description"] != "Frete" || s["total"] != total+30.5 || s["receivable"] != recv+30.5 {
		t.Fatalf("aplicado = %v", out)
	}
	if got := saleOf(e, f.sale); got["total_venda"] != total+30.5 {
		t.Errorf("gravado = %v", got["total_venda"])
	}

	out = e.edit("update_sale_charge", map[string]any{"sale_id": f.sale, "charge_id": ch, "kind": "OTHER", "description": nil})
	if c := obj(out["charge"]); c["kind"] != "OTHER" || c["description"] != nil || c["amount"] != 130.5 {
		t.Errorf("kind/description = %v", c)
	}

	e.fail("update_sale_charge", map[string]any{"sale_id": f.sale, "charge_id": ch}, "INVALID_INPUT", "ao menos um campo")
	e.fail("update_sale_charge", map[string]any{"sale_id": f.sale, "charge_id": ch, "amount": 1.005}, "INVALID_INPUT", "2 casas")
	e.fail("update_sale_charge", map[string]any{"sale_id": f.sale, "charge_id": ch, "amount": 0}, "INVALID_INPUT", "")
	e.fail("update_sale_charge", map[string]any{"sale_id": f.sale, "charge_id": uuidNew(), "amount": 5}, "NOT_FOUND", "cobrança não encontrada")
	e.fail("update_sale_charge", map[string]any{"sale_id": uuidNew(), "charge_id": ch, "amount": 5}, "NOT_FOUND", "venda não encontrada")
	e.ok("cancel_sale", map[string]any{"sale_id": f.sale})
	e.failEdit("update_sale_charge", map[string]any{"sale_id": f.sale, "charge_id": ch, "amount": 7}, "CONFLICT", "")
}

func TestIntegration_EditUpdateObligation(t *testing.T) {
	e := newEnv(t)
	f := e.writeFixture()
	ob := e.purchaseAccount(f.supplier, f.product, 100)

	args := map[string]any{"obligation_id": ob, "due_date": "2026-12-20", "notes": "combinado por telefone"}
	prev := e.ok("update_obligation", args)
	if prev["applied"] != false || len(prev["changes"].([]any)) != 2 || prev["obligation"] != nil {
		t.Fatalf("prévia = %v", prev)
	}
	if o := e.mustREST("GET", "/obligations/"+ob, nil, 200); o["due_date"] != nil || o["notes"] != nil {
		t.Fatalf("prévia gravou: %v", o)
	}
	out := e.edit("update_obligation", args)
	o := obj(out["obligation"])
	if o["id"] != ob || o["due_date"] != "2026-12-20" || o["notes"] != "combinado por telefone" || o["amount"] != float64(100) || o["status"] != "OPEN" {
		t.Fatalf("obligation = %v", o)
	}
	if got := e.mustREST("GET", "/obligations/"+ob, nil, 200); got["due_date"] != "2026-12-20" || got["notes"] != "combinado por telefone" {
		t.Errorf("gravado = %v", got)
	}
	out = e.edit("update_obligation", map[string]any{"obligation_id": ob, "due_date": nil})
	if o := obj(out["obligation"]); o["due_date"] != nil || o["notes"] != "combinado por telefone" {
		t.Errorf("limpar prazo = %v", o)
	}
	e.edit("update_obligation", map[string]any{"obligation_id": ob, "notes": nil})
	if got := e.mustREST("GET", "/obligations/"+ob, nil, 200); got["notes"] != nil {
		t.Errorf("notes = %v", got["notes"])
	}

	e.fail("update_obligation", map[string]any{"obligation_id": ob}, "INVALID_INPUT", "ao menos um campo")
	e.fail("update_obligation", map[string]any{"obligation_id": ob, "due_date": "20/12/2026"}, "INVALID_INPUT", "")
	e.fail("update_obligation", map[string]any{"obligation_id": uuidNew(), "notes": "x"}, "NOT_FOUND", "")
}

func TestIntegration_EditUpdateFinancialMovement(t *testing.T) {
	e := newEnv(t)
	f := e.writeFixture()

	exp := obj(e.ok("record_expense", map[string]any{"category": "VEHICLE", "amount": 80, "occurred_on": "2026-11-05", "payment_method": "CASH", "counterparty_name": "Posto"})["movement"])
	id := exp["id"].(string)
	args := map[string]any{"movement_id": id, "amount": -95.5, "payment_method": nil, "description": "Diesel", "occurred_on": "2026-11-06"}
	prev := e.ok("update_financial_movement", args)
	if prev["applied"] != false || len(prev["changes"].([]any)) != 4 || prev["movement"] != nil {
		t.Fatalf("prévia = %v", prev)
	}
	if !hasEffect(prev, "entradas − saídas") {
		t.Errorf("effects = %v", prev["effects"])
	}
	if e.movementCount("VEHICLE") != 1 {
		t.Fatal("contagem")
	}
	out := e.edit("update_financial_movement", args)
	m := obj(out["movement"])
	if m["amount"] != -95.5 || m["payment_method"] != nil || m["description"] != "Diesel" || m["occurred_on"] != "2026-11-06" || m["counterparty_name"] != "Posto" || m["category"] != "VEHICLE" {
		t.Fatalf("movement = %v", m)
	}
	out = e.edit("update_financial_movement", map[string]any{"movement_id": id, "category": "TAXES", "counterparty_name": nil, "payment_method": "PIX"})
	if m := obj(out["movement"]); m["category"] != "TAXES" || m["counterparty_name"] != nil || m["payment_method"] != "PIX" || m["amount"] != -95.5 {
		t.Errorf("categoria = %v", m)
	}

	// movimentação que quita conta
	ob := e.purchaseAccount(f.supplier, f.product, 100)
	st := e.ok("settle_obligations", map[string]any{"allocations": []map[string]any{{"obligation_id": ob, "amount": 60}}, "occurred_on": "2026-11-10"})
	mid := obj(st["movement"])["id"].(string)
	prev = e.ok("update_financial_movement", map[string]any{"movement_id": mid, "amount": -80})
	if !hasEffect(prev, "quita 1 conta") {
		t.Errorf("effects com quitação = %v", prev["effects"])
	}
	e.edit("update_financial_movement", map[string]any{"movement_id": mid, "amount": -80})
	if o := e.mustREST("GET", "/obligations/"+ob, nil, 200); o["settled"] != float64(60) {
		t.Errorf("quitação = %v", o)
	}
	e.failEdit("update_financial_movement", map[string]any{"movement_id": mid, "amount": -40}, "CONFLICT", "menor que o total já quitado")
	e.failEdit("update_financial_movement", map[string]any{"movement_id": mid, "amount": 80, "category": "OTHER_INCOME"}, "", "")

	e.fail("update_financial_movement", map[string]any{"movement_id": id}, "INVALID_INPUT", "ao menos um campo")
	e.fail("update_financial_movement", map[string]any{"movement_id": id, "amount": -1.005}, "INVALID_INPUT", "2 casas")
	e.fail("update_financial_movement", map[string]any{"movement_id": id, "payment_method": "FIADO"}, "INVALID_INPUT", "payment_method")
	e.fail("update_financial_movement", map[string]any{"movement_id": uuidNew(), "amount": -1}, "NOT_FOUND", "movimentação não encontrada")
	e.failEdit("update_financial_movement", map[string]any{"movement_id": id, "amount": 50}, "INVALID_INPUT", "")
}

func TestIntegration_EditMarkPaymentAlertsRead(t *testing.T) {
	e := newEnv(t)
	s := e.seed()
	_ = s
	alerts := items(e.ok("list_payment_alerts", map[string]any{}))
	if len(alerts) != 1 {
		t.Fatalf("alertas = %v", alerts)
	}
	id := obj(alerts[0])["id"].(string)

	e.fail("mark_payment_alerts_read", map[string]any{"alert_ids": []string{}}, "INVALID_INPUT", "")
	e.fail("mark_payment_alerts_read", map[string]any{"alert_ids": []string{uuidNew()}}, "NOT_FOUND", "")
	if len(items(e.ok("list_payment_alerts", map[string]any{}))) != 1 {
		t.Fatal("não deveria ter marcado")
	}
	out := e.ok("mark_payment_alerts_read", map[string]any{"alert_ids": []string{id, id}})
	if out["marked"] != float64(1) || len(out["warnings"].([]any)) != 0 {
		t.Errorf("marcar = %v", out)
	}
	if len(items(e.ok("list_payment_alerts", map[string]any{}))) != 0 {
		t.Error("deveria estar lido")
	}
	// idempotente
	if out := e.ok("mark_payment_alerts_read", map[string]any{"alert_ids": []string{id}}); out["marked"] != float64(1) {
		t.Errorf("repetir = %v", out)
	}

	if out := e.ok("mark_payment_alerts_read", map[string]any{}); out["marked"] != float64(0) {
		t.Errorf("todos sem pendentes = %v", out)
	}
	e.mustREST("POST", "/dashboard/gerar-notificacoes", nil, 204)
	e.db.Exec(`UPDATE notificacoes SET lida = FALSE`)
	n := len(items(e.ok("list_payment_alerts", map[string]any{})))
	if n == 0 {
		t.Fatal("sem alertas para marcar")
	}
	if out := e.ok("mark_payment_alerts_read", map[string]any{}); out["marked"] != float64(n) {
		t.Errorf("todos = %v (esperado %d)", out, n)
	}
	if len(items(e.ok("list_payment_alerts", map[string]any{}))) != 0 {
		t.Error("todos deveriam estar lidos")
	}
}
