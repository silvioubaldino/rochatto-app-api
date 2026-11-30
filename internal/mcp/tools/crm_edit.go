package tools

import (
	"context"
	"slices"

	"github.com/silvioubaldino/sales-backend/internal/mcp/toolkit"
)

// crmEditTools: ferramentas do AYD-012 deste domínio.
func crmEditTools() []toolkit.Tool {
	return []toolkit.Tool{updateCustomer, createPartner, updatePartner}
}

// nullBody devolve o valor a enviar ao PUT legado: o atual, ou o enviado (null limpa).
func nullBody[T any](cur any, in toolkit.Nullable[T]) any {
	switch {
	case !in.Present:
		return cur
	case in.Null:
		return nil
	default:
		return in.Value
	}
}

type UpdateCustomerIn struct {
	CustomerID UUID                                 `json:"customer_id" jsonschema:"id do cliente (obtenha com search_customers)"`
	Name       *string                              `json:"name,omitempty" jsonschema:"novo nome (1 a 200 caracteres)"`
	Phone      toolkit.Nullable[string]             `json:"phone,omitzero" jsonschema:"telefone; null limpa"`
	Email      toolkit.Nullable[string]             `json:"email,omitzero" jsonschema:"e-mail; null limpa"`
	City       toolkit.Nullable[string]             `json:"city,omitzero" jsonschema:"cidade da obra; null limpa"`
	Address    toolkit.Nullable[string]             `json:"address,omitzero" jsonschema:"endereço da obra; null limpa"`
	Notes      toolkit.Nullable[string]             `json:"notes,omitzero" jsonschema:"observações; null limpa"`
	LeadSource toolkit.Nullable[toolkit.LeadSource] `json:"lead_source,omitzero" jsonschema:"origem do cliente: REFERRAL, INSTAGRAM, PARTNER ou OTHER; null limpa. Com PARTNER, referrer_id é obrigatório (e só vale com PARTNER)"`
	ReferrerID toolkit.Nullable[UUID]               `json:"referrer_id,omitzero" jsonschema:"id do Partner indicador (obtenha com search_partners); null limpa"`
	toolkit.Confirmable
}

type UpdateCustomerOut struct {
	toolkit.EditResult
	Customer *CustomerSummary `json:"customer,omitempty" jsonschema:"o cliente depois da edição (só com applied: true)"`
}

var updateCustomer = toolkit.DefineEdit(toolkit.Meta{
	Name:  "update_customer",
	Title: "Editar cliente",
	Description: "Edita dados de um Customer (cliente): nome, telefone, e-mail, cidade e endereço da obra, " +
		"observações, origem (lead_source) e Partner indicador (referrer_id). Só os campos enviados mudam; " +
		"null limpa. Edição em duas etapas: sem confirmation_token devolve a prévia (antes → depois) e nada " +
		"grava; mostre ao dono e, só após ele confirmar, repita com o token. Pré-requisito: customer_id de " +
		"search_customers. Com lead_source PARTNER informe também o referrer_id (search_partners). Vendas e " +
		"orçamentos já lançados não mudam. Não exclui clientes.",
}, func(ctx context.Context, gw toolkit.Gateway, in UpdateCustomerIn) (*toolkit.Plan[UpdateCustomerOut], error) {
	if in.Name == nil && !in.Phone.Present && !in.Email.Present && !in.City.Present && !in.Address.Present &&
		!in.Notes.Present && !in.LeadSource.Present && !in.ReferrerID.Present {
		return nil, invalid("informe ao menos um campo para editar além de customer_id")
	}
	if in.LeadSource.Present && !in.LeadSource.Null &&
		!slices.Contains([]string{"REFERRAL", "INSTAGRAM", "PARTNER", "OTHER"}, string(in.LeadSource.Value)) {
		return nil, invalid("lead_source inválido (REFERRAL, INSTAGRAM, PARTNER ou OTHER)")
	}
	path := "/clientes/" + pathID(string(in.CustomerID))
	cur, err := get[legacyCustomer](ctx, gw, path, nil)
	if err != nil {
		return nil, err
	}
	before := cur.toEN()
	body := map[string]any{
		"nome": cur.Nome, "telefone": cur.Telefone, "email": cur.Email, "cidade": cur.Cidade,
		"endereco": cur.Endereco, "observacoes": cur.Observacoes, "lead_source": cur.LeadSource,
		"referrer_id": cur.ReferrerID,
	}
	if in.Name != nil {
		body["nome"] = *in.Name
	}
	body["telefone"] = nullBody(body["telefone"], in.Phone)
	body["email"] = nullBody(body["email"], in.Email)
	body["cidade"] = nullBody(body["cidade"], in.City)
	body["endereco"] = nullBody(body["endereco"], in.Address)
	body["observacoes"] = nullBody(body["observacoes"], in.Notes)
	body["lead_source"] = nullBody(body["lead_source"], in.LeadSource)
	body["referrer_id"] = nullBody(body["referrer_id"], in.ReferrerID)
	return &toolkit.Plan[UpdateCustomerOut]{
		Target: toolkit.Target{Type: "customer", ID: string(cur.ID), Label: cur.Nome},
		Fields: []toolkit.Field{
			toolkit.PtrField("name", before.Name, in.Name),
			toolkit.NullableField("phone", before.Phone, in.Phone),
			toolkit.NullableField("email", before.Email, in.Email),
			toolkit.NullableField("city", before.City, in.City),
			toolkit.NullableField("address", before.Address, in.Address),
			toolkit.NullableField("notes", before.Notes, in.Notes),
			toolkit.NullableField("lead_source", before.LeadSource, in.LeadSource),
			toolkit.NullableField("referrer_id", before.ReferrerID, in.ReferrerID),
		},
		Apply: func(ctx context.Context) (UpdateCustomerOut, error) {
			updated, err := send[legacyCustomer](ctx, gw, "PUT", path, body)
			if err != nil {
				return UpdateCustomerOut{}, err
			}
			sum := updated.toEN()
			return UpdateCustomerOut{Customer: &sum}, nil
		},
	}, nil
})

type CreatePartnerIn struct {
	Name  string              `json:"name" jsonschema:"nome do parceiro (1 a 200 caracteres)"`
	Type  toolkit.PartnerType `json:"type" jsonschema:"tipo do parceiro"`
	Phone string              `json:"phone,omitempty" jsonschema:"telefone"`
	Notes string              `json:"notes,omitempty" jsonschema:"observações"`
	toolkit.Dedupable
}

type CreatePartnerOut struct {
	Partner      PartnerSummary `json:"partner"`
	Warnings     []string       `json:"warnings"`
	Deduplicated bool           `json:"deduplicated,omitempty"`
}

var createPartner = toolkit.Define(toolkit.Meta{
	Name:  "create_partner",
	Title: "Cadastrar parceiro",
	Description: "Cadastra um novo Partner (parceiro/indicador) com nome, tipo (ARCHITECT arquiteto, ENGINEER " +
		"engenheiro, BUILDER construtora, OTHER outro) e, se houver, telefone e observações. Use quando o dono " +
		"pedir para cadastrar um parceiro que ainda não existe; antes, confira com search_partners para não " +
		"duplicar. Devolve o parceiro criado, cujo id serve de referrer_id em clientes, orçamentos e vendas. " +
		"Não edita nem exclui parceiros e não calcula comissão.",
	Dedupe: true,
}, func(ctx context.Context, gw toolkit.Gateway, in CreatePartnerIn) (CreatePartnerOut, error) {
	body := map[string]any{"name": in.Name, "type": in.Type, "phone": optStr(in.Phone), "notes": optStr(in.Notes)}
	p, err := send[PartnerSummary](ctx, gw, "POST", "/partners", body)
	if err != nil {
		return CreatePartnerOut{}, err
	}
	p.Phone, p.Notes = opt(p.Phone), opt(p.Notes)
	return CreatePartnerOut{Partner: p, Warnings: noWarnings()}, nil
})

type UpdatePartnerIn struct {
	PartnerID UUID                     `json:"partner_id" jsonschema:"id do parceiro (obtenha com search_partners)"`
	Name      *string                  `json:"name,omitempty" jsonschema:"novo nome (1 a 200 caracteres)"`
	Type      *toolkit.PartnerType     `json:"type,omitempty" jsonschema:"novo tipo do parceiro"`
	Phone     toolkit.Nullable[string] `json:"phone,omitzero" jsonschema:"telefone; null limpa"`
	Notes     toolkit.Nullable[string] `json:"notes,omitzero" jsonschema:"observações; null limpa"`
	toolkit.Confirmable
}

type UpdatePartnerOut struct {
	toolkit.EditResult
	Partner *PartnerSummary `json:"partner,omitempty" jsonschema:"o parceiro depois da edição (só com applied: true)"`
}

var updatePartner = toolkit.DefineEdit(toolkit.Meta{
	Name:  "update_partner",
	Title: "Editar parceiro",
	Description: "Edita dados de um Partner (parceiro/indicador): nome, tipo, telefone e observações. Só os " +
		"campos enviados mudam; null limpa telefone ou observações. Edição em duas etapas: sem " +
		"confirmation_token devolve a prévia (antes → depois) e nada grava; mostre ao dono e, só após ele " +
		"confirmar, repita com o token. Pré-requisito: partner_id de search_partners. Clientes, orçamentos e " +
		"vendas que referenciam o parceiro continuam ligados a ele. Não exclui parceiros.",
}, func(ctx context.Context, gw toolkit.Gateway, in UpdatePartnerIn) (*toolkit.Plan[UpdatePartnerOut], error) {
	if in.Name == nil && in.Type == nil && !in.Phone.Present && !in.Notes.Present {
		return nil, invalid("informe ao menos um campo para editar além de partner_id")
	}
	path := "/partners/" + pathID(string(in.PartnerID))
	cur, err := get[PartnerSummary](ctx, gw, path, nil)
	if err != nil {
		return nil, err
	}
	cur.Phone, cur.Notes = opt(cur.Phone), opt(cur.Notes)
	body := map[string]any{"name": cur.Name, "type": cur.Type, "phone": cur.Phone, "notes": cur.Notes}
	if in.Name != nil {
		body["name"] = *in.Name
	}
	if in.Type != nil {
		body["type"] = *in.Type
	}
	body["phone"] = nullBody(body["phone"], in.Phone)
	body["notes"] = nullBody(body["notes"], in.Notes)
	return &toolkit.Plan[UpdatePartnerOut]{
		Target: toolkit.Target{Type: "partner", ID: string(cur.ID), Label: cur.Name},
		Fields: []toolkit.Field{
			toolkit.PtrField("name", cur.Name, in.Name),
			toolkit.PtrField("type", cur.Type, in.Type),
			toolkit.NullableField("phone", cur.Phone, in.Phone),
			toolkit.NullableField("notes", cur.Notes, in.Notes),
		},
		Apply: func(ctx context.Context) (UpdatePartnerOut, error) {
			p, err := send[PartnerSummary](ctx, gw, "PUT", path, body)
			if err != nil {
				return UpdatePartnerOut{}, err
			}
			p.Phone, p.Notes = opt(p.Phone), opt(p.Notes)
			return UpdatePartnerOut{Partner: &p}, nil
		},
	}, nil
})
