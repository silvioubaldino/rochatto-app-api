package tools

import (
	"context"
	"strings"

	"github.com/google/jsonschema-go/jsonschema"

	"github.com/silvioubaldino/sales-backend/internal/mcp/toolkit"
)

// supplierServiceEditTools: ferramentas do AYD-012 deste domínio.
func supplierServiceEditTools() []toolkit.Tool {
	return []toolkit.Tool{createSupplier, updateSupplier, createService, updateService}
}

// blankAsNull trata texto em branco como "limpar" (a API normaliza "" para nulo).
func blankAsNull(n toolkit.Nullable[string]) toolkit.Nullable[string] {
	if n.Present && !n.Null && strings.TrimSpace(n.Value) == "" {
		n.Null = true
		n.Value = ""
	}
	return n
}

func nullableBody[T any](cur any, n toolkit.Nullable[T]) any {
	switch {
	case !n.Present:
		return cur
	case n.Null:
		return nil
	default:
		return n.Value
	}
}

// nullableMoneyProps troca o schema das propriedades Nullable[Money] por número ≥ 0 ou null
// (o toolkit só conhece Nullable de texto, data e UUID).
func nullableMoneyProps(props ...string) toolkit.SchemaOption {
	return func(in, _ *jsonschema.Schema) {
		for _, name := range props {
			p := in.Properties[name]
			if p == nil {
				continue
			}
			min := 0.0
			in.Properties[name] = &jsonschema.Schema{Description: p.Description, AnyOf: []*jsonschema.Schema{
				{Type: "number", Minimum: &min, Description: "valor em BRL (≥ 0, até 2 casas); null limpa"}, {Type: "null"}}}
		}
	}
}

// ---- Supplier ----

type CreateSupplierIn struct {
	Name  string               `json:"name" jsonschema:"nome do fornecedor ou prestador (1 a 200 caracteres)"`
	Kind  toolkit.SupplierKind `json:"kind,omitempty" jsonschema:"tipo: STONE (pedra), TRANSPORT (transporte), LABOR (mão de obra), TAX_AUTHORITY (imposto/órgão) ou OTHER; padrão STONE"`
	Phone string               `json:"phone,omitempty" jsonschema:"telefone/contato"`
	City  string               `json:"city,omitempty" jsonschema:"cidade"`
	Notes string               `json:"notes,omitempty" jsonschema:"observações"`
	toolkit.Dedupable
}

type CreateSupplierOut struct {
	Supplier     SupplierSummary `json:"supplier"`
	Warnings     []string        `json:"warnings"`
	Deduplicated bool            `json:"deduplicated,omitempty"`
}

var createSupplier = toolkit.Define(toolkit.Meta{
	Name:  "create_supplier",
	Title: "Cadastrar fornecedor ou prestador",
	Description: "Cadastra um Supplier (fornecedor ou prestador: pedra, transporte, mão de obra, órgão de imposto) com " +
		"nome e, se houver, tipo (kind; padrão STONE), telefone, cidade e observações. Use quando o dono pedir para " +
		"cadastrar um credor que ainda não existe; antes, confira com search_suppliers para não duplicar. Devolve o " +
		"fornecedor criado. Não edita nem exclui fornecedores (para editar, update_supplier).",
	Dedupe: true,
}, func(ctx context.Context, gw toolkit.Gateway, in CreateSupplierIn) (CreateSupplierOut, error) {
	body := map[string]any{
		"nome": in.Name, "telefone": optStr(in.Phone), "cidade": optStr(in.City), "observacoes": optStr(in.Notes),
		"kind": optStr(string(in.Kind)),
	}
	s, err := send[legacySupplier](ctx, gw, "POST", "/fornecedores", body)
	if err != nil {
		return CreateSupplierOut{}, err
	}
	return CreateSupplierOut{Supplier: s.toEN(), Warnings: noWarnings()}, nil
})

type UpdateSupplierIn struct {
	SupplierID UUID                     `json:"supplier_id" jsonschema:"id do fornecedor (obtenha com search_suppliers)"`
	Name       *string                  `json:"name,omitempty" jsonschema:"novo nome (1 a 200 caracteres)"`
	Kind       toolkit.SupplierKind     `json:"kind,omitempty" jsonschema:"novo tipo: STONE, TRANSPORT, LABOR, TAX_AUTHORITY ou OTHER"`
	Phone      toolkit.Nullable[string] `json:"phone,omitzero" jsonschema:"telefone; null limpa"`
	City       toolkit.Nullable[string] `json:"city,omitzero" jsonschema:"cidade; null limpa"`
	Notes      toolkit.Nullable[string] `json:"notes,omitzero" jsonschema:"observações; null limpa"`
	toolkit.Confirmable
}

type UpdateSupplierOut struct {
	toolkit.EditResult
	Supplier *SupplierSummary `json:"supplier,omitempty" jsonschema:"o fornecedor depois da edição (só com applied: true)"`
}

var updateSupplier = toolkit.DefineEdit(toolkit.Meta{
	Name:  "update_supplier",
	Title: "Editar fornecedor ou prestador",
	Description: "Edita um Supplier (fornecedor ou prestador): nome, tipo (kind), telefone, cidade e observações. Só os " +
		"campos enviados mudam; null limpa telefone, cidade e observações. Edição em duas etapas: sem " +
		"confirmation_token devolve a prévia (antes → depois) e nada grava; mostre ao dono e, só após ele " +
		"confirmar, repita com o token. Pré-requisito: supplier_id de search_suppliers. Não exclui fornecedores " +
		"nem altera compras e contas já lançadas.",
}, func(ctx context.Context, gw toolkit.Gateway, in UpdateSupplierIn) (*toolkit.Plan[UpdateSupplierOut], error) {
	if in.Name == nil && in.Kind == "" && !in.Phone.Present && !in.City.Present && !in.Notes.Present {
		return nil, invalid("informe ao menos um campo para editar além de supplier_id")
	}
	in.Phone, in.City, in.Notes = blankAsNull(in.Phone), blankAsNull(in.City), blankAsNull(in.Notes)
	path := "/fornecedores/" + pathID(string(in.SupplierID))
	raw, err := get[legacySupplier](ctx, gw, path, nil)
	if err != nil {
		return nil, err
	}
	cur := raw.toEN()
	var kindIn *toolkit.SupplierKind
	if in.Kind != "" {
		kindIn = &in.Kind
	}
	var kindStr *string
	if in.Kind != "" {
		k := string(in.Kind)
		kindStr = &k
	}
	body := map[string]any{
		"nome":        cur.Name,
		"kind":        string(cur.Kind),
		"telefone":    nullableBody(cur.Phone, in.Phone),
		"cidade":      nullableBody(cur.City, in.City),
		"observacoes": nullableBody(cur.Notes, in.Notes),
	}
	if in.Name != nil {
		body["nome"] = *in.Name
	}
	if kindIn != nil {
		body["kind"] = string(*kindIn)
	}
	return &toolkit.Plan[UpdateSupplierOut]{
		Target: toolkit.Target{Type: "supplier", ID: string(cur.ID), Label: cur.Name},
		Fields: []toolkit.Field{
			toolkit.PtrField("name", cur.Name, in.Name),
			toolkit.PtrField("kind", string(cur.Kind), kindStr),
			toolkit.NullableField("phone", cur.Phone, in.Phone),
			toolkit.NullableField("city", cur.City, in.City),
			toolkit.NullableField("notes", cur.Notes, in.Notes),
		},
		Apply: func(ctx context.Context) (UpdateSupplierOut, error) {
			updated, err := send[legacySupplier](ctx, gw, "PUT", path, body)
			if err != nil {
				return UpdateSupplierOut{}, err
			}
			sum := updated.toEN()
			return UpdateSupplierOut{Supplier: &sum}, nil
		},
	}, nil
})

// ---- Service ----

type CreateServiceIn struct {
	Name           string         `json:"name" jsonschema:"nome do serviço (1 a 200 caracteres; não pode repetir o de outro serviço)"`
	Unit           string         `json:"unit,omitempty" jsonschema:"unidade (ex.: m², hora, visita)"`
	ReferencePrice *toolkit.Money `json:"reference_price,omitempty" jsonschema:"preço de referência em BRL (só sugestão, editável no orçamento)"`
	ReferenceCost  *toolkit.Money `json:"reference_cost,omitempty" jsonschema:"custo de referência em BRL (só sugestão)"`
	Notes          string         `json:"notes,omitempty" jsonschema:"observações"`
	toolkit.Dedupable
}

type CreateServiceOut struct {
	Service      ServiceSummary `json:"service"`
	Warnings     []string       `json:"warnings"`
	Deduplicated bool           `json:"deduplicated,omitempty"`
}

func (s legacyService) toEN() ServiceSummary {
	return ServiceSummary{ID: s.ID, Name: s.Name, Unit: opt(s.Unit), ReferencePrice: s.ReferencePrice,
		ReferenceCost: s.ReferenceCost, Notes: opt(s.Notes)}
}

func moneyPtr(m *toolkit.Money) *float64 {
	if m == nil {
		return nil
	}
	v := float64(*m)
	return &v
}

var createService = toolkit.Define(toolkit.Meta{
	Name:  "create_service",
	Title: "Cadastrar serviço",
	Description: "Cadastra um Service (serviço vendido junto com as pedras ou sozinho: instalação, consultoria) com nome e, " +
		"se houver, unidade (m², hora, visita), preço e custo de referência (só sugestões) e observações. Use " +
		"quando o dono pedir para criar um serviço novo; antes, confira com search_services: nome repetido é " +
		"recusado. Devolve o serviço criado. Não edita nem exclui serviços (para editar, update_service).",
	Dedupe: true,
}, func(ctx context.Context, gw toolkit.Gateway, in CreateServiceIn) (CreateServiceOut, error) {
	if err := checkMoneyPtr("reference_price", moneyPtr(in.ReferencePrice)); err != nil {
		return CreateServiceOut{}, err
	}
	if err := checkMoneyPtr("reference_cost", moneyPtr(in.ReferenceCost)); err != nil {
		return CreateServiceOut{}, err
	}
	body := map[string]any{
		"name": in.Name, "unit": optStr(in.Unit), "reference_price": moneyPtr(in.ReferencePrice),
		"reference_cost": moneyPtr(in.ReferenceCost), "notes": optStr(in.Notes),
	}
	s, err := send[legacyService](ctx, gw, "POST", "/services", body)
	if err != nil {
		return CreateServiceOut{}, err
	}
	return CreateServiceOut{Service: s.toEN(), Warnings: noWarnings()}, nil
})

type UpdateServiceIn struct {
	ServiceID      UUID                            `json:"service_id" jsonschema:"id do serviço (obtenha com search_services)"`
	Name           *string                         `json:"name,omitempty" jsonschema:"novo nome (1 a 200 caracteres; não pode repetir o de outro serviço)"`
	Unit           toolkit.Nullable[string]        `json:"unit,omitzero" jsonschema:"unidade (ex.: m², hora, visita); null limpa"`
	ReferencePrice toolkit.Nullable[toolkit.Money] `json:"reference_price,omitzero" jsonschema:"preço de referência em BRL (≥ 0, até 2 casas); null limpa"`
	ReferenceCost  toolkit.Nullable[toolkit.Money] `json:"reference_cost,omitzero" jsonschema:"custo de referência em BRL (≥ 0, até 2 casas); null limpa"`
	Notes          toolkit.Nullable[string]        `json:"notes,omitzero" jsonschema:"observações; null limpa"`
	toolkit.Confirmable
}

type UpdateServiceOut struct {
	toolkit.EditResult
	Service *ServiceSummary `json:"service,omitempty" jsonschema:"o serviço depois da edição (só com applied: true)"`
}

var updateService = toolkit.DefineEdit(toolkit.Meta{
	Name:  "update_service",
	Title: "Editar serviço",
	Description: "Edita um Service (serviço): nome, unidade, preço e custo de referência e observações. Só os campos " +
		"enviados mudam; null limpa unidade, preços e observações. Edição em duas etapas: sem confirmation_token " +
		"devolve a prévia (antes → depois) e nada grava; mostre ao dono e, só após ele confirmar, repita com o " +
		"token. Pré-requisito: service_id de search_services. Preço e custo de referência são só sugestão: " +
		"orçamentos e vendas já lançados não mudam. Não exclui serviços.",
}, func(ctx context.Context, gw toolkit.Gateway, in UpdateServiceIn) (*toolkit.Plan[UpdateServiceOut], error) {
	if in.Name == nil && !in.Unit.Present && !in.ReferencePrice.Present && !in.ReferenceCost.Present && !in.Notes.Present {
		return nil, invalid("informe ao menos um campo para editar além de service_id")
	}
	for f, n := range map[string]toolkit.Nullable[toolkit.Money]{"reference_price": in.ReferencePrice, "reference_cost": in.ReferenceCost} {
		if n.Present && !n.Null {
			if err := checkMoney(f, float64(n.Value)); err != nil {
				return nil, err
			}
		}
	}
	in.Unit, in.Notes = blankAsNull(in.Unit), blankAsNull(in.Notes)
	path := "/services/" + pathID(string(in.ServiceID))
	raw, err := get[legacyService](ctx, gw, path, nil)
	if err != nil {
		return nil, err
	}
	cur := raw.toEN()
	body := map[string]any{
		"name":            cur.Name,
		"unit":            nullableBody(cur.Unit, in.Unit),
		"reference_price": nullableBody(cur.ReferencePrice, in.ReferencePrice),
		"reference_cost":  nullableBody(cur.ReferenceCost, in.ReferenceCost),
		"notes":           nullableBody(cur.Notes, in.Notes),
	}
	if in.Name != nil {
		body["name"] = *in.Name
	}
	return &toolkit.Plan[UpdateServiceOut]{
		Target: toolkit.Target{Type: "service", ID: string(cur.ID), Label: cur.Name},
		Fields: []toolkit.Field{
			toolkit.PtrField("name", cur.Name, in.Name),
			toolkit.NullableField("unit", cur.Unit, in.Unit),
			toolkit.NullableField("reference_price", cur.ReferencePrice, in.ReferencePrice),
			toolkit.NullableField("reference_cost", cur.ReferenceCost, in.ReferenceCost),
			toolkit.NullableField("notes", cur.Notes, in.Notes),
		},
		Effects: []string{"preço e custo de referência são só sugestão; orçamentos e vendas já lançados não mudam"},
		Apply: func(ctx context.Context) (UpdateServiceOut, error) {
			updated, err := send[legacyService](ctx, gw, "PUT", path, body)
			if err != nil {
				return UpdateServiceOut{}, err
			}
			sum := updated.toEN()
			return UpdateServiceOut{Service: &sum}, nil
		},
	}, nil
}, nullableMoneyProps("reference_price", "reference_cost"))
