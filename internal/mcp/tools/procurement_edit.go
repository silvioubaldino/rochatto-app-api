package tools

import (
	"context"
	"fmt"
	"slices"

	"github.com/silvioubaldino/sales-backend/internal/mcp/toolkit"
)

// purchaseEditTools: ferramentas do AYD-012 deste domínio (compras).
func purchaseEditTools() []toolkit.Tool {
	return []toolkit.Tool{updatePurchase, addPurchaseItem, updatePurchaseItem, updatePurchaseCharge}
}

func purchasePath(id UUID) string { return "/purchases/" + pathID(string(id)) }

func purchaseLabel(d restPurchaseDetail) string {
	return "compra de " + d.SupplierName + " (" + string(d.Kind) + ")"
}

// UpdatePurchaseOut é a saída das edições da compra: o recurso é a compra inteira.
type UpdatePurchaseOut struct {
	toolkit.EditResult
	Purchase *PurchaseDetail `json:"purchase,omitempty" jsonschema:"a compra depois da edição (só com applied: true)"`
}

func (o *UpdatePurchaseOut) set(d restPurchaseDetail) {
	p := d.toEN()
	o.Purchase = &p
	o.Warnings = noWarnings()
}

// ---- update_purchase ----

type UpdatePurchaseIn struct {
	PurchaseID       UUID                     `json:"purchase_id" jsonschema:"id da compra (obtenha com list_purchases)"`
	ExpectedDate     toolkit.Nullable[Date]   `json:"expected_date,omitzero" jsonschema:"data prevista de entrega pelo fornecedor; null limpa"`
	Notes            toolkit.Nullable[string] `json:"notes,omitzero" jsonschema:"observações; null limpa"`
	AllocationMethod toolkit.AllocationMethod `json:"allocation_method,omitempty" jsonschema:"rateio dos custos adicionais entre as linhas: BY_QUANTITY (por quantidade/m²) ou BY_VALUE (por valor)"`
	SupplierID       UUID                     `json:"supplier_id,omitempty" jsonschema:"novo fornecedor (search_suppliers); só compra OPEN sem itens de venda"`
	toolkit.Confirmable
}

var updatePurchase = toolkit.DefineEdit(toolkit.Meta{
	Name:  "update_purchase",
	Title: "Editar compra",
	Description: "Edita uma Purchase (compra): data prevista de entrega, observações, método de rateio dos custos " +
		"adicionais (allocation_method) e fornecedor. Só os campos enviados mudam; expected_date e notes aceitam " +
		"null para limpar. Edição em duas etapas: sem confirmation_token devolve a prévia (antes → depois; ao mudar " +
		"o rateio, o custo de entrada por linha) e nada grava; só após o dono confirmar, repita com o token. " +
		"Pré-requisito: purchase_id (list_purchases). Trocar o fornecedor só vale em compra OPEN (aberta) sem itens " +
		"de venda. Não muda o status (set_purchase_status) nem linhas ou custos adicionais.",
}, func(ctx context.Context, gw toolkit.Gateway, in UpdatePurchaseIn) (*toolkit.Plan[UpdatePurchaseOut], error) {
	if !in.ExpectedDate.Present && !in.Notes.Present && in.AllocationMethod == "" && in.SupplierID == "" {
		return nil, invalid("informe ao menos um campo para editar além de purchase_id")
	}
	cur, err := get[restPurchaseDetail](ctx, gw, purchasePath(in.PurchaseID), nil)
	if err != nil {
		return nil, err
	}
	curDate, curNotes := optDate(cur.ExpectedDate), opt(cur.Notes)
	body := map[string]any{"expected_date": curDate, "notes": curNotes}
	if in.ExpectedDate.Present {
		body["expected_date"] = nil
		if !in.ExpectedDate.Null {
			body["expected_date"] = in.ExpectedDate.Value
		}
	}
	if in.Notes.Present {
		body["notes"] = nil
		if !in.Notes.Null {
			body["notes"] = in.Notes.Value
		}
	}
	method := cur.AllocationMethod
	if in.AllocationMethod != "" {
		method = in.AllocationMethod
		body["allocation_method"] = in.AllocationMethod
	}
	supplierTo := cur.SupplierID
	if in.SupplierID != "" {
		supplierTo = in.SupplierID
		body["supplier_id"] = in.SupplierID
	}
	var effects []string
	if method != cur.AllocationMethod {
		effects = append(effects, fmt.Sprintf("o rateio dos custos adicionais (%s) passa de %s para %s e será recalculado; custo de entrada por linha hoje (o novo valor sai do recálculo da API):",
			brl(cur.Composition.ChargesTotal), cur.AllocationMethod, method))
		for _, l := range cur.Lines {
			effects = append(effects, fmt.Sprintf("%s: %s/un. (rateio %s) → será recalculado",
				l.ProductName, brl(l.LandedUnitCost), brl(l.AllocatedCharges)))
		}
	}
	if supplierTo != cur.SupplierID {
		effects = append(effects, "custos adicionais sem credor próprio seguem com o fornecedor anterior; confira as contas a pagar")
	}
	return &toolkit.Plan[UpdatePurchaseOut]{
		Target: toolkit.Target{Type: "purchase", ID: string(cur.ID), Label: purchaseLabel(cur)},
		Fields: []toolkit.Field{
			toolkit.NullableField("expected_date", curDate, in.ExpectedDate),
			toolkit.NullableField("notes", curNotes, in.Notes),
			{Name: "allocation_method", From: cur.AllocationMethod, To: method},
			{Name: "supplier_id", From: cur.SupplierID, To: supplierTo},
		},
		Effects: effects,
		Apply: func(ctx context.Context) (UpdatePurchaseOut, error) {
			r, err := send[restPurchaseDetail](ctx, gw, "PUT", purchasePath(in.PurchaseID), body)
			if err != nil {
				return UpdatePurchaseOut{}, err
			}
			var out UpdatePurchaseOut
			out.set(r)
			return out, nil
		},
	}, nil
})

// ---- add_purchase_item ----

type AddPurchaseItemIn struct {
	PurchaseID UUID          `json:"purchase_id" jsonschema:"id da compra STOCK_REPLENISHMENT aberta (obtenha com list_purchases)"`
	ProductID  UUID          `json:"product_id" jsonschema:"id do produto (obtenha com search_products)"`
	Quantity   toolkit.Qty   `json:"quantity" jsonschema:"quantidade comprada"`
	UnitCost   toolkit.Money `json:"unit_cost" jsonschema:"custo unitário em BRL"`
	toolkit.Dedupable
}

type AddPurchaseItemOut struct {
	Purchase     PurchaseDetail `json:"purchase"`
	Warnings     []string       `json:"warnings"`
	Deduplicated bool           `json:"deduplicated,omitempty"`
}

var addPurchaseItem = toolkit.Define(toolkit.Meta{
	Name:  "add_purchase_item",
	Title: "Incluir linha na compra de estoque",
	Description: "Inclui uma linha (produto, quantidade, custo unitário) numa Purchase (compra) de reposição de " +
		"estoque (STOCK_REPLENISHMENT) ainda OPEN (aberta). Use para acrescentar um produto à compra antes de " +
		"pedi-la. Pré-requisitos: purchase_id (list_purchases) e product_id (search_products). Devolve a compra " +
		"atualizada com o rateio. Não vale para compra sob encomenda (use add_sale_items_to_purchase) nem para " +
		"compra pedida ou recebida; não edita linhas existentes (update_purchase_item).",
	Dedupe: true,
}, func(ctx context.Context, gw toolkit.Gateway, in AddPurchaseItemIn) (AddPurchaseItemOut, error) {
	if err := checkQty("quantity", float64(in.Quantity)); err != nil {
		return AddPurchaseItemOut{}, err
	}
	if err := checkMoney("unit_cost", float64(in.UnitCost)); err != nil {
		return AddPurchaseItemOut{}, err
	}
	_, err := send[map[string]any](ctx, gw, "POST", purchasePath(in.PurchaseID)+"/items",
		map[string]any{"product_id": in.ProductID, "quantity": in.Quantity, "unit_cost": in.UnitCost})
	if err != nil {
		return AddPurchaseItemOut{}, err
	}
	pd, err := get[restPurchaseDetail](ctx, gw, purchasePath(in.PurchaseID), nil)
	if err != nil {
		return AddPurchaseItemOut{}, afterWrite(err)
	}
	return AddPurchaseItemOut{Purchase: pd.toEN(), Warnings: noWarnings()}, nil
})

// ---- update_purchase_item ----

type UpdatePurchaseItemIn struct {
	PurchaseID UUID           `json:"purchase_id" jsonschema:"id da compra (obtenha com list_purchases)"`
	ItemID     UUID           `json:"item_id" jsonschema:"id da linha da compra (get_purchase, campo items)"`
	Quantity   *toolkit.Qty   `json:"quantity,omitempty" jsonschema:"nova quantidade"`
	UnitCost   *toolkit.Money `json:"unit_cost,omitempty" jsonschema:"novo custo unitário em BRL"`
	toolkit.Confirmable
}

var updatePurchaseItem = toolkit.DefineEdit(toolkit.Meta{
	Name:  "update_purchase_item",
	Title: "Editar linha da compra",
	Description: "Edita a quantidade e/ou o custo unitário de uma linha de reposição de uma Purchase (compra). Só " +
		"os campos enviados mudam. Edição em duas etapas: sem confirmation_token devolve a prévia (antes → depois, " +
		"efeito no total da compra) e nada grava; só após o dono confirmar, repita com o token. Pré-requisitos: " +
		"purchase_id (list_purchases) e item_id (get_purchase, campo items). A compra precisa estar OPEN (aberta). " +
		"Não troca o produto, não mexe em itens de venda de compra sob encomenda e não remove linhas.",
}, func(ctx context.Context, gw toolkit.Gateway, in UpdatePurchaseItemIn) (*toolkit.Plan[UpdatePurchaseOut], error) {
	if in.Quantity == nil && in.UnitCost == nil {
		return nil, invalid("informe ao menos um campo para editar além de purchase_id e item_id")
	}
	if in.Quantity != nil {
		if err := checkQty("quantity", float64(*in.Quantity)); err != nil {
			return nil, err
		}
	}
	if in.UnitCost != nil {
		if err := checkMoney("unit_cost", float64(*in.UnitCost)); err != nil {
			return nil, err
		}
	}
	cur, err := get[restPurchaseDetail](ctx, gw, purchasePath(in.PurchaseID), nil)
	if err != nil {
		return nil, err
	}
	idx := slices.IndexFunc(cur.Items, func(l PurchaseLine) bool { return l.ID == in.ItemID })
	if idx < 0 {
		return nil, toolkit.NewToolError(toolkit.CodeNotFound, "linha não encontrada")
	}
	line := cur.Items[idx]
	qty, cost := line.Quantity, line.UnitCost
	if in.Quantity != nil {
		qty = float64(*in.Quantity)
	}
	if in.UnitCost != nil {
		cost = float64(*in.UnitCost)
	}
	var effects []string
	if oldT, newT := line.Quantity*line.UnitCost, qty*cost; !sameMoney(oldT, newT) {
		effects = append(effects, fmt.Sprintf("o total da linha passa de %s para %s; o custo das pedras da compra muda na mesma diferença (de %s para %s no total da compra, sem contar o rateio dos custos adicionais)",
			brl(oldT), brl(newT), brl(cur.Composition.Total), brl(cur.Composition.Total-oldT+newT)))
	}
	body := map[string]any{"product_id": line.ProductID, "quantity": qty, "unit_cost": cost}
	return &toolkit.Plan[UpdatePurchaseOut]{
		Target: toolkit.Target{Type: "purchase_item", ID: string(line.ID), Label: line.ProductName + " — " + purchaseLabel(cur)},
		Fields: []toolkit.Field{
			{Name: "quantity", From: line.Quantity, To: qty},
			{Name: "unit_cost", From: line.UnitCost, To: cost},
		},
		Effects: effects,
		Apply: func(ctx context.Context) (UpdatePurchaseOut, error) {
			if _, err := send[map[string]any](ctx, gw, "PUT", purchasePath(in.PurchaseID)+"/items/"+pathID(string(in.ItemID)), body); err != nil {
				return UpdatePurchaseOut{}, err
			}
			pd, err := get[restPurchaseDetail](ctx, gw, purchasePath(in.PurchaseID), nil)
			if err != nil {
				return UpdatePurchaseOut{}, afterWrite(err)
			}
			var out UpdatePurchaseOut
			out.set(pd)
			return out, nil
		},
	}, nil
})

// ---- update_purchase_charge ----

type UpdatePurchaseChargeIn struct {
	PurchaseID      UUID                       `json:"purchase_id" jsonschema:"id da compra (obtenha com list_purchases)"`
	ChargeID        UUID                       `json:"charge_id" jsonschema:"id do custo adicional (get_purchase, composition.charges)"`
	Kind            toolkit.PurchaseChargeKind `json:"kind,omitempty" jsonschema:"FREIGHT (frete de compra), UNLOADING (descarga), TAX (imposto) ou OTHER (outros)"`
	Amount          *toolkit.PosMoney          `json:"amount,omitempty" jsonschema:"novo valor em BRL (> 0)"`
	Description     toolkit.Nullable[string]   `json:"description,omitzero" jsonschema:"descrição curta; null limpa"`
	PayeeSupplierID toolkit.Nullable[UUID]     `json:"payee_supplier_id,omitzero" jsonschema:"credor: id do fornecedor ou prestador (search_suppliers); null deixa sem credor"`
	toolkit.Confirmable
}

var updatePurchaseCharge = toolkit.DefineEdit(toolkit.Meta{
	Name:  "update_purchase_charge",
	Title: "Editar custo adicional da compra",
	Description: "Edita um Purchase charge (custo adicional da compra, como frete de compra, descarga ou imposto): " +
		"tipo, valor, descrição e credor. Só os campos enviados mudam; description e payee_supplier_id aceitam null " +
		"para limpar. Edição em duas etapas: sem confirmation_token devolve a prévia (antes → depois, total da " +
		"compra e contas por credor) e nada grava; só após o dono confirmar, repita com o token. Pré-requisitos: " +
		"purchase_id (list_purchases) e charge_id (get_purchase, composition.charges). Vale em qualquer status da " +
		"compra. Não cria nem remove custos (add_purchase_charge) e não paga nada.",
}, func(ctx context.Context, gw toolkit.Gateway, in UpdatePurchaseChargeIn) (*toolkit.Plan[UpdatePurchaseOut], error) {
	if in.Kind == "" && in.Amount == nil && !in.Description.Present && !in.PayeeSupplierID.Present {
		return nil, invalid("informe ao menos um campo para editar além de purchase_id e charge_id")
	}
	if in.Amount != nil {
		if err := checkMoney("amount", float64(*in.Amount)); err != nil {
			return nil, err
		}
	}
	cur, err := get[restPurchaseDetail](ctx, gw, purchasePath(in.PurchaseID), nil)
	if err != nil {
		return nil, err
	}
	idx := slices.IndexFunc(cur.Composition.Charges, func(c PurchaseCharge) bool { return c.ID == in.ChargeID })
	if idx < 0 {
		return nil, toolkit.NewToolError(toolkit.CodeNotFound, "custo adicional não encontrado")
	}
	ch := cur.Composition.Charges[idx]
	kind, amount := ch.Kind, ch.Amount
	if in.Kind != "" {
		kind = in.Kind
	}
	if in.Amount != nil {
		amount = float64(*in.Amount)
	}
	curDesc := opt(ch.Description)
	curPayee := optUUID(ch.PayeeSupplierID)
	desc := any(curDesc)
	if in.Description.Present {
		desc = nil
		if !in.Description.Null {
			desc = in.Description.Value
		}
	}
	// A API trata PUT como substituição: payee ausente = fornecedor da compra; por isso sempre enviamos explícito.
	payee := any(curPayee)
	if in.PayeeSupplierID.Present {
		payee = nil
		if !in.PayeeSupplierID.Null {
			payee = in.PayeeSupplierID.Value
		}
	}
	body := map[string]any{"kind": kind, "amount": amount, "description": desc, "payee_supplier_id": payee}

	var effects []string
	if !sameMoney(ch.Amount, amount) {
		newTotal := cur.Composition.Total - ch.Amount + amount
		effects = append(effects, fmt.Sprintf("o total da compra passa de %s para %s", brl(cur.Composition.Total), brl(newTotal)))
	}
	oldPayee, newPayee := payeeKey(curPayee), payeeKey(payee)
	if oldPayee != newPayee {
		newName := "sem credor"
		if s, ok := payee.(UUID); ok {
			newName = "outro credor"
			if sup, err := get[legacySupplier](ctx, gw, "/fornecedores/"+pathID(string(s)), nil); err == nil {
				newName = sup.Nome
			}
		}
		oldName := "sem credor"
		if ch.PayeeName != nil {
			oldName = *ch.PayeeName
		}
		effects = append(effects, fmt.Sprintf("a conta de %s diminui %s e a de %s aumenta %s (valores já com a edição de valor)",
			oldName, brl(ch.Amount), newName, brl(amount)))
	} else if !sameMoney(ch.Amount, amount) {
		name := "sem credor"
		if ch.PayeeName != nil {
			name = *ch.PayeeName
		}
		effects = append(effects, fmt.Sprintf("a conta a pagar de %s muda de %s para %s no componente deste custo", name, brl(ch.Amount), brl(amount)))
	}
	if kind != ch.Kind || !sameMoney(ch.Amount, amount) {
		effects = append(effects, "o rateio e o custo de entrada das linhas serão recalculados")
	}
	return &toolkit.Plan[UpdatePurchaseOut]{
		Target: toolkit.Target{Type: "purchase_charge", ID: string(ch.ID), Label: string(ch.Kind) + " — " + purchaseLabel(cur)},
		Fields: []toolkit.Field{
			{Name: "kind", From: ch.Kind, To: kind},
			{Name: "amount", From: ch.Amount, To: amount},
			toolkit.NullableField("description", curDesc, in.Description),
			toolkit.NullableField("payee_supplier_id", curPayee, in.PayeeSupplierID),
		},
		Effects: effects,
		Apply: func(ctx context.Context) (UpdatePurchaseOut, error) {
			if _, err := send[map[string]any](ctx, gw, "PUT", purchasePath(in.PurchaseID)+"/charges/"+pathID(string(in.ChargeID)), body); err != nil {
				return UpdatePurchaseOut{}, err
			}
			pd, err := get[restPurchaseDetail](ctx, gw, purchasePath(in.PurchaseID), nil)
			if err != nil {
				return UpdatePurchaseOut{}, afterWrite(err)
			}
			var out UpdatePurchaseOut
			out.set(pd)
			return out, nil
		},
	}, nil
})

func payeeKey(v any) string {
	switch x := v.(type) {
	case *UUID:
		if x != nil {
			return string(*x)
		}
	case UUID:
		return string(x)
	}
	return ""
}
