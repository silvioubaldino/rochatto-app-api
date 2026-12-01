package tools

import (
	"context"
	"fmt"

	"github.com/silvioubaldino/sales-backend/internal/mcp/toolkit"
)

// saleEditTools: ferramentas do AYD-012 deste domínio.
func saleEditTools() []toolkit.Tool { return []toolkit.Tool{addSaleItem, updateSaleCharge} }

type AddSaleItemIn struct {
	SaleID      UUID               `json:"sale_id" jsonschema:"id da venda (obtenha com list_sales); venda cancelada não aceita"`
	Kind        toolkit.ItemKind   `json:"kind,omitempty" jsonschema:"PRODUCT (pedra, padrão) ou SERVICE (serviço)"`
	ProductID   UUID               `json:"product_id,omitempty" jsonschema:"id do Product (search_products); só PRODUCT; obrigatório para FROM_STOCK"`
	ServiceID   UUID               `json:"service_id,omitempty" jsonschema:"id do Service (search_services); só SERVICE"`
	ProductName string             `json:"product_name" jsonschema:"nome do item como aparece na venda (de serviço: o nome do serviço)"`
	Quantity    toolkit.Qty        `json:"quantity" jsonschema:"quantidade (> 0)"`
	UnitPrice   toolkit.Money      `json:"unit_price" jsonschema:"preço de venda unitário em BRL"`
	UnitCost    *toolkit.Money     `json:"unit_cost,omitempty" jsonschema:"custo unitário em BRL; omitido em FROM_STOCK = custo da última entrada. Serviço não tem custo no item (use set_sale_costs)"`
	Origin      toolkit.ItemOrigin `json:"origin,omitempty" jsonschema:"só PRODUCT: MADE_TO_ORDER (sob encomenda, padrão) ou FROM_STOCK (de estoque)"`
	SupplierID  UUID               `json:"supplier_id,omitempty" jsonschema:"fornecedor do item (search_suppliers); só PRODUCT"`
	toolkit.Dedupable
}

type AddSaleItemOut struct {
	Item         SaleItem    `json:"item"`
	Sale         SaleSummary `json:"sale"`
	Warnings     []string    `json:"warnings"`
	Deduplicated bool        `json:"deduplicated,omitempty"`
}

var addSaleItem = toolkit.Define(toolkit.Meta{
	Name:  "add_sale_item",
	Title: "Incluir item na venda",
	Description: "Inclui um item numa Sale (venda) já existente: pedra (PRODUCT, com origem MADE_TO_ORDER sob " +
		"encomenda ou FROM_STOCK de estoque, e fornecedor) ou serviço (SERVICE, sem origem nem fornecedor). Soma " +
		"ao preço da venda e à conta a receber. Use quando o dono quiser acrescentar algo a uma venda fechada. " +
		"Pré-requisito: sale_id (list_sales) e product_id/service_id quando houver. Devolve o item e a venda " +
		"atualizada; FROM_STOCK sem saldo avisa INSUFFICIENT_STOCK. Venda cancelada é recusada. Não edita itens " +
		"existentes (update_sale_item) nem remove itens.",
	Dedupe: true,
}, func(ctx context.Context, gw toolkit.Gateway, in AddSaleItemIn) (AddSaleItemOut, error) {
	if err := checkQty("quantity", float64(in.Quantity)); err != nil {
		return AddSaleItemOut{}, err
	}
	if err := checkMoney("unit_price", float64(in.UnitPrice)); err != nil {
		return AddSaleItemOut{}, err
	}
	if in.UnitCost != nil {
		if err := checkMoney("unit_cost", float64(*in.UnitCost)); err != nil {
			return AddSaleItemOut{}, err
		}
	}
	body := map[string]any{
		"produto_nome": in.ProductName, "quantidade": float64(in.Quantity), "preco_venda_unit": float64(in.UnitPrice),
		"produto_id": optUUIDStr(in.ProductID), "service_id": optUUIDStr(in.ServiceID), "fornecedor_id": optUUIDStr(in.SupplierID),
		"origin": optStr(string(in.Origin)), "kind": optStr(string(in.Kind)),
	}
	if in.UnitCost != nil {
		body["custo_unit"] = float64(*in.UnitCost)
	}
	base := "/vendas/" + pathID(string(in.SaleID))
	r, err := send[struct {
		legacySaleItem
		Warnings []string `json:"warnings"`
	}](ctx, gw, "POST", base+"/itens", body)
	if err != nil {
		return AddSaleItemOut{}, err
	}
	d, err := get[legacySale](ctx, gw, base, nil)
	if err != nil {
		return AddSaleItemOut{}, afterWrite(err)
	}
	w := r.Warnings
	if w == nil {
		w = noWarnings()
	}
	return AddSaleItemOut{Item: r.toEN(), Sale: d.toEN(), Warnings: w}, nil
})

type UpdateSaleChargeIn struct {
	SaleID      UUID                     `json:"sale_id" jsonschema:"id da venda (obtenha com list_sales)"`
	ChargeID    UUID                     `json:"charge_id" jsonschema:"id da cobrança (obtenha com get_sale, composition.charges)"`
	Kind        toolkit.SaleChargeKind   `json:"kind,omitempty" jsonschema:"FREIGHT (frete cobrado) ou OTHER (outra cobrança)"`
	Amount      *toolkit.PosMoney        `json:"amount,omitempty" jsonschema:"novo valor cobrado do cliente em BRL (> 0)"`
	Description toolkit.Nullable[string] `json:"description,omitzero" jsonschema:"descrição curta; null limpa"`
	toolkit.Confirmable
}

type UpdateSaleChargeOut struct {
	toolkit.EditResult
	Charge *SaleCharge  `json:"charge,omitempty" jsonschema:"a cobrança depois da edição (só com applied: true)"`
	Sale   *SaleSummary `json:"sale,omitempty" jsonschema:"a venda depois da edição (só com applied: true)"`
}

var updateSaleCharge = toolkit.DefineEdit(toolkit.Meta{
	Name:  "update_sale_charge",
	Title: "Editar cobrança adicional da venda",
	Description: "Edita uma Sale charge (cobrança adicional ao cliente, ex.: frete cobrado) de uma venda: tipo, " +
		"valor e descrição. Só os campos enviados mudam; null limpa a descrição. Edição em duas etapas: sem " +
		"confirmation_token devolve a prévia (antes → depois, com o novo preço da venda e a receber) e nada grava; " +
		"só após o dono confirmar, repita com o token. Pré-requisitos: sale_id e charge_id (get_sale). Venda " +
		"cancelada é recusada. Não cria cobranças (add_sale_charge) nem remove; não mexe em custos da venda " +
		"(set_sale_costs).",
}, func(ctx context.Context, gw toolkit.Gateway, in UpdateSaleChargeIn) (*toolkit.Plan[UpdateSaleChargeOut], error) {
	if in.Kind == "" && in.Amount == nil && !in.Description.Present {
		return nil, invalid("informe ao menos um campo para editar além de sale_id e charge_id")
	}
	if in.Amount != nil {
		if err := checkMoney("amount", float64(*in.Amount)); err != nil {
			return nil, err
		}
	}
	base := "/vendas/" + pathID(string(in.SaleID))
	cur, err := get[legacySaleDetail](ctx, gw, base, nil)
	if err != nil {
		return nil, err
	}
	var charge *SaleCharge
	for i := range cur.Composition.Charges {
		if string(cur.Composition.Charges[i].ID) == string(in.ChargeID) {
			charge = &cur.Composition.Charges[i]
		}
	}
	if charge == nil {
		return nil, toolkit.NewToolError(toolkit.CodeNotFound, "cobrança não encontrada")
	}
	kind, amount := charge.Kind, charge.Amount
	if in.Kind != "" {
		kind = in.Kind
	}
	if in.Amount != nil {
		amount = float64(*in.Amount)
	}
	desc := opt(charge.Description)
	var from any
	if desc != nil {
		from = *desc
	}
	body := map[string]any{"kind": kind, "amount": amount, "description": from}
	if d := in.Description; d.Present {
		if d.Null {
			body["description"] = nil
		} else {
			body["description"] = d.Value
		}
	}
	before := cur.legacySale.toEN()
	var effects []string
	if delta := amount - charge.Amount; !sameMoney(delta, 0) {
		effects = append(effects,
			fmt.Sprintf("o preço da venda passa de %s para %s", brl(before.Total), brl(before.Total+delta)),
			fmt.Sprintf("o a receber da venda passa de %s para %s", brl(before.Receivable), brl(before.Receivable+delta)))
	} else {
		effects = append(effects, "o preço da venda e o a receber não mudam (o valor da cobrança continua o mesmo)")
	}
	return &toolkit.Plan[UpdateSaleChargeOut]{
		Target: toolkit.Target{Type: "sale_charge", ID: string(charge.ID), Label: "Cobrança " + string(charge.Kind) + " — venda de " + cur.ClienteNome},
		Fields: []toolkit.Field{
			{Name: "kind", From: charge.Kind, To: kind},
			{Name: "amount", From: charge.Amount, To: amount},
			toolkit.NullableField("description", from, in.Description),
		},
		Effects: effects,
		Apply: func(ctx context.Context) (UpdateSaleChargeOut, error) {
			r, err := send[struct {
				SaleCharge
				Warnings []string `json:"warnings"`
			}](ctx, gw, "PUT", base+"/charges/"+pathID(string(in.ChargeID)), body)
			if err != nil {
				return UpdateSaleChargeOut{}, err
			}
			s, err := get[legacySale](ctx, gw, base, nil)
			if err != nil {
				return UpdateSaleChargeOut{}, afterWrite(err)
			}
			sum := s.toEN()
			out := UpdateSaleChargeOut{Charge: &r.SaleCharge, Sale: &sum}
			out.Warnings = r.Warnings
			return out, nil
		},
	}, nil
})
