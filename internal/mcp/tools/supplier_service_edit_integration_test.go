package tools_test

import "testing"

func TestIntegration_SupplierEditTools(t *testing.T) {
	e := newEnv(t)

	t.Run("create_supplier", func(t *testing.T) {
		out := e.ok("create_supplier", map[string]any{"name": "Pedras Sul"})
		s := obj(out["supplier"])
		if s["name"] != "Pedras Sul" || s["kind"] != "STONE" {
			t.Fatalf("supplier = %v", s)
		}
		got := e.mustREST("GET", "/fornecedores/"+s["id"].(string), nil, 200)
		if got["kind"] != "STONE" {
			t.Errorf("gravado = %v", got)
		}
		out = e.ok("create_supplier", map[string]any{"name": "Fretes Já", "kind": "TRANSPORT", "phone": "11 5555", "city": "Jundiaí", "notes": "rápido"})
		s = obj(out["supplier"])
		if s["kind"] != "TRANSPORT" || s["phone"] != "11 5555" || s["city"] != "Jundiaí" || s["notes"] != "rápido" {
			t.Errorf("supplier = %v", s)
		}
		again := e.ok("create_supplier", map[string]any{"name": "Fretes Já", "kind": "TRANSPORT", "phone": "11 5555", "city": "Jundiaí", "notes": "rápido"})
		if again["deduplicated"] != true {
			t.Errorf("esperava deduplicated: %v", again)
		}
		e.fail("create_supplier", map[string]any{"name": "  "}, "", "")
		e.fail("create_supplier", map[string]any{"name": "X", "kind": "FOO"}, "INVALID_INPUT", "")
	})

	t.Run("update_supplier", func(t *testing.T) {
		id := e.mustREST("POST", "/fornecedores", map[string]any{"nome": "Granitos Norte", "telefone": "11 1", "cidade": "Santos", "observacoes": "obs", "kind": "STONE"}, 201)["id"].(string)

		prev := e.ok("update_supplier", map[string]any{"supplier_id": id, "name": "Granitos do Norte", "kind": "OTHER", "phone": nil})
		if prev["applied"] != false || prev["confirmation_token"] == "" {
			t.Fatalf("prévia = %v", prev)
		}
		if got := e.mustREST("GET", "/fornecedores/"+id, nil, 200); got["nome"] != "Granitos Norte" || got["telefone"] != "11 1" {
			t.Fatalf("prévia gravou: %v", got)
		}
		ch := prev["changes"].([]any)
		if len(ch) != 3 {
			t.Fatalf("changes = %v", ch)
		}
		byField := map[string]map[string]any{}
		for _, c := range ch {
			byField[obj(c)["field"].(string)] = obj(c)
		}
		if byField["phone"]["from"] != "11 1" || byField["phone"]["to"] != nil || byField["kind"]["to"] != "OTHER" || byField["name"]["from"] != "Granitos Norte" {
			t.Errorf("changes = %v", byField)
		}

		out := e.edit("update_supplier", map[string]any{"supplier_id": id, "name": "Granitos do Norte", "kind": "OTHER", "phone": nil})
		if obj(out["supplier"])["name"] != "Granitos do Norte" {
			t.Errorf("saída = %v", out)
		}
		got := e.mustREST("GET", "/fornecedores/"+id, nil, 200)
		if got["nome"] != "Granitos do Norte" || got["kind"] != "OTHER" || got["telefone"] != nil || got["cidade"] != "Santos" || got["observacoes"] != "obs" {
			t.Errorf("gravado = %v", got)
		}

		same := e.ok("update_supplier", map[string]any{"supplier_id": id, "city": "Santos"})
		if same["confirmation_required"] != false || len(same["changes"].([]any)) != 0 || same["confirmation_token"] != nil {
			t.Errorf("sem mudança = %v", same)
		}

		e.fail("update_supplier", map[string]any{"supplier_id": id}, "INVALID_INPUT", "ao menos um campo")
		e.fail("update_supplier", map[string]any{"supplier_id": "00000000-0000-0000-0000-000000000000", "city": "x"}, "NOT_FOUND", "")
		e.failEdit("update_supplier", map[string]any{"supplier_id": id, "name": "   "}, "INVALID_INPUT", "")
	})
}

func TestIntegration_ServiceEditTools(t *testing.T) {
	e := newEnv(t)

	t.Run("create_service", func(t *testing.T) {
		out := e.ok("create_service", map[string]any{"name": "Instalação", "unit": "m²", "reference_price": 300, "reference_cost": 240, "notes": "n"})
		s := obj(out["service"])
		if s["name"] != "Instalação" || s["unit"] != "m²" || s["reference_price"] != float64(300) || s["reference_cost"] != float64(240) || s["notes"] != "n" {
			t.Fatalf("service = %v", s)
		}
		got := e.mustREST("GET", "/services/"+s["id"].(string), nil, 200)
		if got["reference_price"] != float64(300) {
			t.Errorf("gravado = %v", got)
		}
		if again := e.ok("create_service", map[string]any{"name": "Instalação", "unit": "m²", "reference_price": 300, "reference_cost": 240, "notes": "n"}); again["deduplicated"] != true {
			t.Errorf("esperava deduplicated: %v", again)
		}
		// mesmo nome com argumentos diferentes (fora da dedupe): a API recusa o duplicado
		e.fail("create_service", map[string]any{"name": "instalação"}, "", "já existe um serviço")
		e.fail("create_service", map[string]any{"name": "Outro", "reference_price": 10.123}, "INVALID_INPUT", "2 casas")
		e.fail("create_service", map[string]any{"name": "Outro", "reference_price": -1}, "INVALID_INPUT", "")
		e.fail("create_service", map[string]any{"name": " "}, "", "")
	})

	t.Run("update_service", func(t *testing.T) {
		id := e.mustREST("POST", "/services", map[string]any{"name": "Consultoria", "unit": "visita", "reference_price": 100, "reference_cost": 20, "notes": "o"}, 201)["id"].(string)
		e.mustREST("POST", "/services", map[string]any{"name": "Frete especial"}, 201)

		args := map[string]any{"service_id": id, "name": "Consultoria técnica", "reference_price": 150, "unit": nil, "reference_cost": nil}
		prev := e.ok("update_service", args)
		if prev["applied"] != false || prev["confirmation_token"] == "" {
			t.Fatalf("prévia = %v", prev)
		}
		if got := e.mustREST("GET", "/services/"+id, nil, 200); got["name"] != "Consultoria" || got["unit"] != "visita" {
			t.Fatalf("prévia gravou: %v", got)
		}
		if len(prev["changes"].([]any)) != 4 || len(prev["effects"].([]any)) == 0 {
			t.Errorf("changes/effects = %v", prev)
		}
		e.edit("update_service", args)
		got := e.mustREST("GET", "/services/"+id, nil, 200)
		if got["name"] != "Consultoria técnica" || got["unit"] != nil || got["reference_price"] != float64(150) || got["reference_cost"] != nil || got["notes"] != "o" {
			t.Errorf("gravado = %v", got)
		}

		same := e.ok("update_service", map[string]any{"service_id": id, "reference_price": 150})
		if same["confirmation_required"] != false || len(same["changes"].([]any)) != 0 {
			t.Errorf("sem mudança = %v", same)
		}

		e.fail("update_service", map[string]any{"service_id": id}, "INVALID_INPUT", "ao menos um campo")
		e.fail("update_service", map[string]any{"service_id": id, "reference_price": 1.234}, "INVALID_INPUT", "2 casas")
		e.fail("update_service", map[string]any{"service_id": "00000000-0000-0000-0000-000000000000", "notes": "x"}, "NOT_FOUND", "")
		e.failEdit("update_service", map[string]any{"service_id": id, "name": "frete ESPECIAL"}, "CONFLICT", "já existe um serviço")
	})
}
