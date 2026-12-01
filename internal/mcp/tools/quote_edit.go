package tools

import (
	"context"
	"fmt"

	"github.com/silvioubaldino/sales-backend/internal/mcp/toolkit"
)

// quoteEditTools: ferramentas do AYD-012 deste domínio (orçamento e seus itens).
func quoteEditTools() []toolkit.Tool {
	return []toolkit.Tool{updateQuote, addQuoteItem, updateQuoteItem}
}

func quoteLabel(q QuoteDetail) string {
	return "Orçamento de " + q.CustomerName + " (" + string(q.QuoteDate) + ")"
}

// ---------- update_quote ----------

// quoteChargeView é a forma comparável de uma cobrança na prévia (sem id).
type quoteChargeView struct {
	Kind        toolkit.SaleChargeKind `json:"kind"`
	Amount      float64                `json:"amount"`
	Description *string                `json:"description"`
}

type UpdateQuoteIn struct {
	QuoteID    UUID                     `json:"quote_id" jsonschema:"id do orçamento OPEN (obtenha com list_quotes)"`
	CustomerID UUID                     `json:"customer_id,omitempty" jsonschema:"novo cliente do orçamento (obtenha com search_customers)"`
	QuoteDate  Date                     `json:"quote_date,omitempty" jsonschema:"nova data do orçamento YYYY-MM-DD"`
	ReferrerID toolkit.Nullable[UUID]   `json:"referrer_id,omitzero" jsonschema:"Partner indicador (obtenha com search_partners); null limpa"`
	Notes      toolkit.Nullable[string] `json:"notes,omitzero" jsonschema:"observações; null limpa"`
	Charges    []QuoteChargeIn          `json:"charges,omitzero" jsonschema:"lista COMPLETA das cobranças ao cliente: substitui as atuais (quem não está na lista é removido); [] remove todas"`
	toolkit.Confirmable
}

type UpdateQuoteOut struct {
	toolkit.EditResult
	Quote *QuoteDetail `json:"quote,omitempty" jsonschema:"o orçamento depois da edição (só com applied: true)"`
}

func chargeViews(cs []QuoteCharge) []quoteChargeView {
	out := make([]quoteChargeView, 0, len(cs))
	for _, c := range cs {
		out = append(out, quoteChargeView{Kind: c.Kind, Amount: c.Amount, Description: opt(c.Description)})
	}
	return out
}

var updateQuote = toolkit.DefineEdit(toolkit.Meta{
	Name:  "update_quote",
	Title: "Editar orçamento",
	Description: "Edita o cabeçalho de um Quote (orçamento) OPEN: cliente, data, Partner indicador, observações e as " +
		"cobranças ao cliente (ex.: frete cobrado). Só os campos enviados mudam; null limpa referrer_id e notes. " +
		"charges é a lista completa nova e substitui as cobranças atuais ([] remove todas). Edição em duas etapas: " +
		"sem confirmation_token devolve a prévia (antes → depois, efeito no total) e nada grava; só após o dono " +
		"confirmar, repita com o token. Pré-requisito: quote_id de list_quotes. Orçamento ganho ou perdido não é " +
		"editável. Não mexe nos itens (add_quote_item, update_quote_item), status nem converte em venda.",
}, func(ctx context.Context, gw toolkit.Gateway, in UpdateQuoteIn) (*toolkit.Plan[UpdateQuoteOut], error) {
	if in.CustomerID == "" && in.QuoteDate == "" && !in.ReferrerID.Present && !in.Notes.Present && in.Charges == nil {
		return nil, invalid("informe ao menos um campo para editar além de quote_id")
	}
	charges := make([]map[string]any, 0, len(in.Charges))
	newCharges := make([]quoteChargeView, 0, len(in.Charges))
	var newSum float64
	for i, c := range in.Charges {
		if err := checkMoney(fmt.Sprintf("charges[%d].amount", i), float64(c.Amount)); err != nil {
			return nil, err
		}
		if c.Amount <= 0 {
			return nil, invalid("charges[%d].amount deve ser maior que zero", i)
		}
		charges = append(charges, map[string]any{"kind": c.Kind, "amount": c.Amount, "description": optStr(c.Description)})
		newCharges = append(newCharges, quoteChargeView{Kind: c.Kind, Amount: float64(c.Amount), Description: optStr(c.Description)})
		newSum += float64(c.Amount)
	}
	path := "/quotes/" + pathID(string(in.QuoteID))
	cur, err := get[QuoteDetail](ctx, gw, path, nil)
	if err != nil {
		return nil, err
	}
	cur = cur.normalized()
	if cur.Charges == nil {
		cur.Charges = []QuoteCharge{}
	}

	body := map[string]any{
		"customer_id": cur.CustomerID, "quote_date": cur.QuoteDate,
		"referrer_id": cur.ReferrerID, "notes": cur.Notes,
	}
	if in.CustomerID != "" {
		body["customer_id"] = in.CustomerID
	}
	if in.QuoteDate != "" {
		body["quote_date"] = in.QuoteDate
	}
	if r := in.ReferrerID; r.Present {
		if r.Null {
			body["referrer_id"] = nil
		} else {
			body["referrer_id"] = r.Value
		}
	}
	if n := in.Notes; n.Present {
		if n.Null {
			body["notes"] = nil
		} else {
			body["notes"] = n.Value
		}
	}
	if in.Charges != nil {
		body["charges"] = charges
	}

	toCustomer, toDate := any(cur.CustomerID), any(cur.QuoteDate)
	if in.CustomerID != "" {
		toCustomer = in.CustomerID
	}
	if in.QuoteDate != "" {
		toDate = in.QuoteDate
	}
	oldCharges := chargeViews(cur.Charges)
	var oldSum float64
	for _, c := range cur.Charges {
		oldSum += c.Amount
	}
	toChargesField := toolkit.Field{Name: "charges", From: oldCharges, To: oldCharges}
	var effects []string
	if in.Charges != nil {
		toChargesField.To = newCharges
		effects = append(effects, fmt.Sprintf("o total do orçamento passa de %s para %s (cobranças: %s → %s)",
			brl(cur.TotalQuote), brl(cur.TotalQuote-oldSum+newSum), brl(oldSum), brl(newSum)))
	}
	return &toolkit.Plan[UpdateQuoteOut]{
		Target: toolkit.Target{Type: "quote", ID: string(cur.ID), Label: quoteLabel(cur)},
		Fields: []toolkit.Field{
			{Name: "customer_id", From: cur.CustomerID, To: toCustomer},
			{Name: "quote_date", From: cur.QuoteDate, To: toDate},
			toolkit.NullableField("referrer_id", cur.ReferrerID, in.ReferrerID),
			toolkit.NullableField("notes", cur.Notes, in.Notes),
			toChargesField,
		},
		Effects: effects,
		Apply: func(ctx context.Context) (UpdateQuoteOut, error) {
			q, err := send[QuoteDetail](ctx, gw, "PUT", path, body)
			if err != nil {
				return UpdateQuoteOut{}, err
			}
			q = q.normalized()
			if q.Charges == nil {
				q.Charges = []QuoteCharge{}
			}
			return UpdateQuoteOut{Quote: &q}, nil
		},
	}, nil
})

// ---------- add_quote_item ----------

type AddQuoteItemIn struct {
	QuoteID UUID `json:"quote_id" jsonschema:"id do orçamento OPEN (obtenha com list_quotes)"`
	QuoteItemIn
	toolkit.Dedupable
}

type AddQuoteItemOut struct {
	Quote        QuoteDetail `json:"quote"`
	Warnings     []string    `json:"warnings"`
	Deduplicated bool        `json:"deduplicated,omitempty"`
}

var addQuoteItem = toolkit.Define(toolkit.Meta{
	Name:  "add_quote_item",
	Title: "Incluir item no orçamento",
	Description: "Inclui um item em um Quote (orçamento) OPEN: produto (PRODUCT, padrão) ou serviço (SERVICE), com " +
		"nome, quantidade, preço unitário e custo unitário estimado. Use para acrescentar uma linha a uma proposta " +
		"já criada; para trocar o produto ou serviço de um item, inclua o novo e peça ao dono que remova o antigo no " +
		"app. Pré-requisito: quote_id (list_quotes) e product_id (search_products) ou service_id (search_services). " +
		"Devolve o orçamento atualizado. Orçamento ganho ou perdido não aceita itens. Não remove nem edita itens " +
		"existentes (update_quote_item).",
	Dedupe: true,
}, func(ctx context.Context, gw toolkit.Gateway, in AddQuoteItemIn) (AddQuoteItemOut, error) {
	it := in.QuoteItemIn
	for field, v := range map[string]float64{"unit_price": float64(it.UnitPrice), "unit_cost": float64(it.UnitCost)} {
		if err := checkMoney(field, v); err != nil {
			return AddQuoteItemOut{}, err
		}
	}
	if err := checkQty("quantity", float64(it.Quantity)); err != nil {
		return AddQuoteItemOut{}, err
	}
	if it.Kind == "SERVICE" && it.ProductID != "" {
		return AddQuoteItemOut{}, invalid("item SERVICE não aceita product_id")
	}
	if it.Kind != "SERVICE" && it.ServiceID != "" {
		return AddQuoteItemOut{}, invalid("service_id só vale em item SERVICE")
	}
	path := "/quotes/" + pathID(string(in.QuoteID))
	body := map[string]any{
		"kind": optStr(string(it.Kind)), "service_id": optUUIDStr(it.ServiceID), "product_id": optUUIDStr(it.ProductID),
		"product_name": it.ProductName, "quantity": it.Quantity, "unit_price": it.UnitPrice, "unit_cost": it.UnitCost,
	}
	if _, err := send[map[string]any](ctx, gw, "POST", path+"/items", body); err != nil {
		return AddQuoteItemOut{}, err
	}
	q, err := get[QuoteDetail](ctx, gw, path, nil)
	if err != nil {
		return AddQuoteItemOut{}, afterWrite(err)
	}
	q = q.normalized()
	if q.Charges == nil {
		q.Charges = []QuoteCharge{}
	}
	return AddQuoteItemOut{Quote: q, Warnings: noWarnings()}, nil
})

// ---------- update_quote_item ----------

type UpdateQuoteItemIn struct {
	QuoteID     UUID           `json:"quote_id" jsonschema:"id do orçamento OPEN (obtenha com list_quotes)"`
	ItemID      UUID           `json:"item_id" jsonschema:"id do item (obtenha com get_quote)"`
	ProductName *string        `json:"product_name,omitempty" jsonschema:"novo nome do item como aparece no orçamento"`
	Quantity    *toolkit.Qty   `json:"quantity,omitempty" jsonschema:"nova quantidade"`
	UnitPrice   *toolkit.Money `json:"unit_price,omitempty" jsonschema:"novo preço de venda unitário em BRL"`
	UnitCost    *toolkit.Money `json:"unit_cost,omitempty" jsonschema:"novo custo unitário estimado em BRL"`
	toolkit.Confirmable
}

type UpdateQuoteItemOut struct {
	toolkit.EditResult
	Quote *QuoteDetail `json:"quote,omitempty" jsonschema:"o orçamento depois da edição (só com applied: true)"`
}

var updateQuoteItem = toolkit.DefineEdit(toolkit.Meta{
	Name:  "update_quote_item",
	Title: "Editar item do orçamento",
	Description: "Edita um item de um Quote (orçamento) OPEN: nome, quantidade, preço e custo unitários. Só os campos " +
		"enviados mudam. Edição em duas etapas: sem confirmation_token devolve a prévia (antes → depois, efeito no " +
		"total do orçamento) e nada grava; só após o dono confirmar, repita com o token. Pré-requisitos: quote_id e " +
		"item_id (get_quote). Não troca o produto ou serviço do item (inclua o novo com add_quote_item e o dono remove " +
		"o antigo no app), não remove itens e não altera orçamento ganho ou perdido.",
}, func(ctx context.Context, gw toolkit.Gateway, in UpdateQuoteItemIn) (*toolkit.Plan[UpdateQuoteItemOut], error) {
	if in.ProductName == nil && in.Quantity == nil && in.UnitPrice == nil && in.UnitCost == nil {
		return nil, invalid("informe ao menos um campo para editar além de quote_id e item_id")
	}
	if in.Quantity != nil {
		if err := checkQty("quantity", float64(*in.Quantity)); err != nil {
			return nil, err
		}
	}
	for f, v := range map[string]*toolkit.Money{"unit_price": in.UnitPrice, "unit_cost": in.UnitCost} {
		if v != nil {
			if err := checkMoney(f, float64(*v)); err != nil {
				return nil, err
			}
		}
	}
	path := "/quotes/" + pathID(string(in.QuoteID))
	cur, err := get[QuoteDetail](ctx, gw, path, nil)
	if err != nil {
		return nil, err
	}
	var item *QuoteItem
	for i := range cur.Items {
		if string(cur.Items[i].ID) == string(in.ItemID) {
			item = &cur.Items[i]
		}
	}
	if item == nil {
		return nil, toolkit.NewToolError(toolkit.CodeNotFound, "item não encontrado")
	}
	body := map[string]any{
		"kind": item.Kind, "product_id": item.ProductID, "service_id": item.ServiceID,
		"product_name": item.ProductName, "quantity": item.Quantity, "unit_price": item.UnitPrice, "unit_cost": item.UnitCost,
	}
	if in.ProductName != nil {
		body["product_name"] = *in.ProductName
	}
	if in.Quantity != nil {
		body["quantity"] = float64(*in.Quantity)
	}
	if in.UnitPrice != nil {
		body["unit_price"] = float64(*in.UnitPrice)
	}
	if in.UnitCost != nil {
		body["unit_cost"] = float64(*in.UnitCost)
	}
	newQty, _ := body["quantity"].(float64)
	newPrice, _ := body["unit_price"].(float64)
	oldT, newT := item.Quantity*item.UnitPrice, newQty*newPrice
	newTotal := cur.TotalQuote - oldT + newT
	effects := []string{fmt.Sprintf("o total do orçamento passa de %s para %s", brl(cur.TotalQuote), brl(newTotal))}
	if !sameMoney(oldT, newT) {
		effects = append(effects, fmt.Sprintf("o total do item passa de %s para %s", brl(oldT), brl(newT)))
	}
	return &toolkit.Plan[UpdateQuoteItemOut]{
		Target: toolkit.Target{Type: "quote_item", ID: string(item.ID), Label: item.ProductName + " — " + quoteLabel(cur)},
		Fields: []toolkit.Field{
			toolkit.PtrField("product_name", item.ProductName, in.ProductName),
			{Name: "quantity", From: item.Quantity, To: body["quantity"]},
			{Name: "unit_price", From: item.UnitPrice, To: body["unit_price"]},
			{Name: "unit_cost", From: item.UnitCost, To: body["unit_cost"]},
		},
		Effects: effects,
		Apply: func(ctx context.Context) (UpdateQuoteItemOut, error) {
			if _, err := send[map[string]any](ctx, gw, "PUT", path+"/items/"+pathID(string(in.ItemID)), body); err != nil {
				return UpdateQuoteItemOut{}, err
			}
			q, err := get[QuoteDetail](ctx, gw, path, nil)
			if err != nil {
				return UpdateQuoteItemOut{}, afterWrite(err)
			}
			q = q.normalized()
			if q.Charges == nil {
				q.Charges = []QuoteCharge{}
			}
			return UpdateQuoteItemOut{Quote: &q}, nil
		},
	}, nil
})
