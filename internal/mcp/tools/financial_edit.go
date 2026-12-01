package tools

import (
	"context"
	"fmt"
	"net/url"
	"reflect"
	"strconv"
	"strings"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/silvioubaldino/sales-backend/internal/mcp/toolkit"
)

// financialEditTools: ferramentas do AYD-012 deste domínio.
func financialEditTools() []toolkit.Tool {
	return []toolkit.Tool{updateObligation, updateFinancialMovement, markPaymentAlertsRead}
}

func strOrNil(p *string) any {
	if p = opt(p); p == nil {
		return nil
	}
	return *p
}

func dateOrNil(p *Date) any {
	if p = optDate(p); p == nil {
		return nil
	}
	return *p
}

// ---- update_obligation ----

type UpdateObligationIn struct {
	ObligationID UUID                           `json:"obligation_id" jsonschema:"id da conta (obtenha com list_obligations)"`
	DueDate      toolkit.Nullable[toolkit.Date] `json:"due_date,omitzero" jsonschema:"prazo final combinado da conta YYYY-MM-DD; null limpa"`
	Notes        toolkit.Nullable[string]       `json:"notes,omitzero" jsonschema:"observação da conta; null limpa"`
	toolkit.Confirmable
}

type UpdateObligationOut struct {
	toolkit.EditResult
	Obligation *ObligationSummary `json:"obligation,omitempty" jsonschema:"a conta depois da edição (só com applied: true)"`
}

var updateObligation = toolkit.DefineEdit(toolkit.Meta{
	Name:  "update_obligation",
	Title: "Editar prazo e observação da conta",
	Description: "Edita o prazo final (due_date) e a observação (notes) de uma Obligation (conta a pagar ou a " +
		"receber). Só os campos enviados mudam; null limpa. Edição em duas etapas: sem confirmation_token devolve " +
		"a prévia (antes → depois) e nada grava; só após o dono confirmar, repita com o token. Pré-requisito: " +
		"obligation_id de list_obligations. Não altera valor nem parcelas (set_installments) e não registra " +
		"pagamentos (settle_obligations).",
}, func(ctx context.Context, gw toolkit.Gateway, in UpdateObligationIn) (*toolkit.Plan[UpdateObligationOut], error) {
	if !in.DueDate.Present && !in.Notes.Present {
		return nil, invalid("informe ao menos um campo para editar além de obligation_id")
	}
	path := "/obligations/" + pathID(string(in.ObligationID))
	cur, err := get[ObligationDetail](ctx, gw, path, nil)
	if err != nil {
		return nil, err
	}
	body := map[string]any{}
	if d := in.DueDate; d.Present {
		body["due_date"] = nil
		if !d.Null {
			body["due_date"] = d.Value
		}
	}
	if n := in.Notes; n.Present {
		body["notes"] = nil
		if !n.Null {
			body["notes"] = n.Value
		}
	}
	label := cur.Origin.Label
	if cur.Counterparty != nil {
		label = cur.Counterparty.Name + " — " + label
	}
	return &toolkit.Plan[UpdateObligationOut]{
		Target: toolkit.Target{Type: "obligation", ID: string(cur.ID), Label: label},
		Fields: []toolkit.Field{
			toolkit.NullableField("due_date", dateOrNil(cur.DueDate), in.DueDate),
			toolkit.NullableField("notes", strOrNil(cur.Notes), in.Notes),
		},
		Apply: func(ctx context.Context) (UpdateObligationOut, error) {
			if _, err := send[ObligationDetail](ctx, gw, "PATCH", path, body); err != nil {
				return UpdateObligationOut{}, err
			}
			d, err := get[ObligationDetail](ctx, gw, path, nil)
			if err != nil {
				return UpdateObligationOut{}, afterWrite(err)
			}
			s := d.normalized().ObligationSummary
			return UpdateObligationOut{Obligation: &s}, nil
		},
	}, nil
})

// ---- update_financial_movement ----

type UpdateFinancialMovementIn struct {
	MovementID       UUID                     `json:"movement_id" jsonschema:"id da movimentação (obtenha com list_financial_movements)"`
	OccurredOn       Date                     `json:"occurred_on,omitempty" jsonschema:"data em que o dinheiro saiu ou entrou"`
	Amount           *float64                 `json:"amount,omitempty" jsonschema:"valor em BRL COM SINAL: entrada positiva, saída negativa (o sinal tem que combinar com a categoria); até 2 casas"`
	Category         toolkit.MovementCategory `json:"category,omitempty" jsonschema:"categoria da movimentação"`
	PaymentMethod    toolkit.Nullable[string] `json:"payment_method,omitzero" jsonschema:"forma de pagamento; null limpa"`
	CounterpartyName toolkit.Nullable[string] `json:"counterparty_name,omitzero" jsonschema:"quem recebeu ou pagou (texto livre); null limpa"`
	Description      toolkit.Nullable[string] `json:"description,omitzero" jsonschema:"observação; null limpa"`
	toolkit.Confirmable
}

type UpdateFinancialMovementOut struct {
	toolkit.EditResult
	Movement *FinancialMovement `json:"movement,omitempty" jsonschema:"a movimentação depois da edição (só com applied: true)"`
}

func paymentMethodEnum(in, _ *jsonschema.Schema) {
	p := in.Properties["payment_method"]
	if p == nil {
		return
	}
	enum := []any{}
	for _, v := range toolkit.Enums[reflect.TypeFor[toolkit.PaymentMethod]()] {
		enum = append(enum, v)
	}
	*p = jsonschema.Schema{Description: "forma de pagamento; null limpa", AnyOf: []*jsonschema.Schema{
		{Type: "string", Enum: enum}, {Type: "null"}}}
}

// findMovement lê a movimentação: a API não tem GET por id, então percorre a listagem.
func findMovement(ctx context.Context, gw toolkit.Gateway, id UUID) (*FinancialMovement, error) {
	want := strings.ToLower(strings.TrimSpace(string(id)))
	for offset := 0; ; {
		page, err := get[MovementList](ctx, gw, "/financial-movements", url.Values{"limit": {"200"}, "offset": {strconv.Itoa(offset)}})
		if err != nil {
			return nil, err
		}
		for i := range page.Items {
			if strings.ToLower(string(page.Items[i].ID)) == want {
				return &page.Items[i], nil
			}
		}
		if !page.HasMore || len(page.Items) == 0 {
			return nil, toolkit.NewToolError(toolkit.CodeNotFound, "movimentação não encontrada")
		}
		offset += len(page.Items)
	}
}

var updateFinancialMovement = toolkit.DefineEdit(toolkit.Meta{
	Name:  "update_financial_movement",
	Title: "Corrigir movimentação financeira",
	Description: "Corrige uma Financial movement (dinheiro que entrou ou saiu): data, valor (com sinal: entrada +, " +
		"saída −), categoria, forma de pagamento, credor em texto e observação. Só os campos enviados mudam; null " +
		"limpa os anuláveis. Edição em duas etapas: sem confirmation_token devolve a prévia (antes → depois e as " +
		"contas quitadas afetadas) e nada grava; só após o dono confirmar, repita com o token. Pré-requisito: " +
		"movement_id de list_financial_movements. A API recusa valor menor que o já quitado em contas e inversão " +
		"de sinal. Não cria nem apaga movimentações nem muda quitações (settle_obligations, record_expense).",
}, func(ctx context.Context, gw toolkit.Gateway, in UpdateFinancialMovementIn) (*toolkit.Plan[UpdateFinancialMovementOut], error) {
	if in.OccurredOn == "" && in.Amount == nil && in.Category == "" && !in.PaymentMethod.Present &&
		!in.CounterpartyName.Present && !in.Description.Present {
		return nil, invalid("informe ao menos um campo para corrigir além de movement_id")
	}
	if in.Amount != nil {
		if err := checkMoney("amount", *in.Amount); err != nil {
			return nil, err
		}
		if *in.Amount == 0 {
			return nil, invalid("campo 'amount' não pode ser zero")
		}
	}
	if pm := in.PaymentMethod; pm.Present && !pm.Null {
		ok := false
		for _, v := range toolkit.Enums[reflect.TypeFor[toolkit.PaymentMethod]()] {
			ok = ok || v == pm.Value
		}
		if !ok {
			return nil, invalid("payment_method inválido (PIX | CASH | CARD | BOLETO | TRANSFER)")
		}
	}
	cur, err := findMovement(ctx, gw, in.MovementID)
	if err != nil {
		return nil, err
	}
	on, amount, category := cur.OccurredOn, cur.Amount, cur.Category
	if in.OccurredOn != "" {
		on = in.OccurredOn
	}
	if in.Amount != nil {
		amount = *in.Amount
	}
	if in.Category != "" {
		category = in.Category
	}
	pick := func(n toolkit.Nullable[string], cur *string) any {
		if !n.Present {
			return strOrNil(cur)
		}
		if n.Null {
			return nil
		}
		return n.Value
	}
	var curMethod *string
	if cur.PaymentMethod != nil {
		m := string(*cur.PaymentMethod)
		curMethod = &m
	}
	body := map[string]any{
		"occurred_on": on, "amount": amount, "category": category,
		"payment_method":    pick(in.PaymentMethod, curMethod),
		"counterparty_name": pick(in.CounterpartyName, cur.CounterpartyName),
		"description":       pick(in.Description, cur.Description),
	}
	var effects []string
	if len(cur.Settlements) > 0 {
		var parts []string
		for _, s := range cur.Settlements {
			label := string(s.ObligationID)
			if o, err := get[ObligationDetail](ctx, gw, "/obligations/"+pathID(string(s.ObligationID)), nil); err == nil {
				label = o.Origin.Label
				if o.Counterparty != nil {
					label = o.Counterparty.Name + " — " + label
				}
			}
			parts = append(parts, fmt.Sprintf("%s (%s quitados)", label, brl(s.Amount)))
		}
		effects = append(effects, "esta movimentação quita "+strconv.Itoa(len(cur.Settlements))+" conta(s): "+strings.Join(parts, "; ")+
			"; o valor não pode ficar menor que o total já quitado nem inverter o sinal")
	}
	if !sameMoney(amount, cur.Amount) {
		effects = append(effects, fmt.Sprintf("o valor passa de %s para %s e o dinheiro do período (entradas − saídas) muda em %s",
			brl(cur.Amount), brl(amount), brl(amount-cur.Amount)))
	}
	label := string(cur.Category) + " " + brl(cur.Amount) + " em " + string(cur.OccurredOn)
	return &toolkit.Plan[UpdateFinancialMovementOut]{
		Target: toolkit.Target{Type: "financial_movement", ID: string(cur.ID), Label: label},
		Fields: []toolkit.Field{
			{Name: "occurred_on", From: cur.OccurredOn, To: on},
			{Name: "amount", From: cur.Amount, To: amount},
			{Name: "category", From: cur.Category, To: category},
			toolkit.NullableField("payment_method", strOrNil(curMethod), in.PaymentMethod),
			toolkit.NullableField("counterparty_name", strOrNil(cur.CounterpartyName), in.CounterpartyName),
			toolkit.NullableField("description", strOrNil(cur.Description), in.Description),
		},
		Effects: effects,
		Apply: func(ctx context.Context) (UpdateFinancialMovementOut, error) {
			mv, err := send[FinancialMovement](ctx, gw, "PUT", "/financial-movements/"+pathID(string(in.MovementID)), body)
			if err != nil {
				return UpdateFinancialMovementOut{}, err
			}
			if mv.Settlements == nil {
				mv.Settlements = []MovementSettlement{}
			}
			return UpdateFinancialMovementOut{Movement: &mv}, nil
		},
	}, nil
}, paymentMethodEnum)

// ---- mark_payment_alerts_read ----

type MarkPaymentAlertsReadIn struct {
	AlertIDs []UUID `json:"alert_ids,omitempty" jsonschema:"ids dos alertas a marcar (list_payment_alerts); ausente = todos os não lidos"`
}

type MarkPaymentAlertsReadOut struct {
	Marked   int      `json:"marked" jsonschema:"quantos alertas foram marcados como lidos"`
	Warnings []string `json:"warnings"`
}

var markPaymentAlertsRead = toolkit.Define(toolkit.Meta{
	Name:  "mark_payment_alerts_read",
	Title: "Marcar alertas como lidos",
	Description: "Marca alertas de pagamento como lidos: os informados em alert_ids ou, sem alert_ids, todos os não " +
		"lidos. Use depois de o dono ver os alertas (list_payment_alerts) e dizer que já tratou ou quer " +
		"limpar a lista. Pré-requisito: alert_ids de list_payment_alerts quando não for marcar todos. Devolve " +
		"quantos foram marcados. Não paga nem cobra nada e não apaga alertas.",
	Idempotent: true,
}, func(ctx context.Context, gw toolkit.Gateway, in MarkPaymentAlertsReadIn) (MarkPaymentAlertsReadOut, error) {
	if in.AlertIDs != nil && len(in.AlertIDs) == 0 {
		return MarkPaymentAlertsReadOut{}, invalid("alert_ids vazio: omita o campo para marcar todos")
	}
	if in.AlertIDs == nil {
		unread, err := get[struct {
			Notificacoes []struct {
				ID UUID `json:"id"`
			} `json:"notificacoes"`
		}](ctx, gw, "/dashboard/notificacoes", nil)
		if err != nil {
			return MarkPaymentAlertsReadOut{}, err
		}
		if _, err := send[struct{}](ctx, gw, "POST", "/dashboard/notificacoes/marcar-todas-lidas", nil); err != nil {
			return MarkPaymentAlertsReadOut{}, err
		}
		return MarkPaymentAlertsReadOut{Marked: len(unread.Notificacoes), Warnings: noWarnings()}, nil
	}
	seen := map[string]bool{}
	marked := 0
	for _, id := range in.AlertIDs {
		if seen[string(id)] {
			continue
		}
		seen[string(id)] = true
		if _, err := send[struct{}](ctx, gw, "POST", "/dashboard/notificacoes/"+pathID(string(id))+"/lida", nil); err != nil {
			return MarkPaymentAlertsReadOut{}, err
		}
		marked++
	}
	return MarkPaymentAlertsReadOut{Marked: marked, Warnings: noWarnings()}, nil
})
