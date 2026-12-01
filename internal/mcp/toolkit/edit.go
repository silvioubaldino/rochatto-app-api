package toolkit

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"reflect"
)

// Classe Edit (AYD-012 §1–§2): ferramenta update_* que sobrescreve dado gravado. Nunca grava na
// primeira chamada; o pipeline faz a prévia, emite o token e só aplica com o token válido.

// Confirmable entra (embutido) na entrada de toda ferramenta Edit.
type Confirmable struct {
	ConfirmationToken string `json:"confirmation_token,omitempty" jsonschema:"token devolvido pela prévia; ausente = só mostra a prévia (nada é gravado). Envie apenas depois de o dono confirmar explicitamente o antes → depois, com os MESMOS argumentos da prévia"`
}

type Target struct {
	Type  string `json:"type" jsonschema:"tipo do registro editado (ex.: customer, product, quote_item)"`
	ID    string `json:"id" jsonschema:"id do registro editado"`
	Label string `json:"label" jsonschema:"nome legível do registro"`
}

type Change struct {
	Field string `json:"field" jsonschema:"campo que muda"`
	From  any    `json:"from" jsonschema:"valor atual"`
	To    any    `json:"to" jsonschema:"valor novo"`
}

// EditResult é embutido na saída de toda ferramenta Edit; o pipeline preenche os campos.
type EditResult struct {
	Applied              bool     `json:"applied" jsonschema:"true = a edição foi gravada; false = é só a prévia"`
	ConfirmationRequired bool     `json:"confirmation_required" jsonschema:"true = mostre o antes → depois ao dono e, se ele confirmar, chame de novo com confirmation_token"`
	Target               Target   `json:"target"`
	Changes              []Change `json:"changes" jsonschema:"campos que mudam (antes → depois)"`
	Effects              []string `json:"effects" jsonschema:"consequências conhecidas da edição, em pt-BR"`
	ConfirmationToken    string   `json:"confirmation_token,omitempty" jsonschema:"token de uso único para aplicar esta prévia (vale 10 min)"`
	ExpiresAt            string   `json:"expires_at,omitempty" jsonschema:"validade do token (RFC 3339)"`
	Warnings             []string `json:"warnings"`
}

// Field é um campo editável do alvo: valor atual (From) e desejado (To). Campos não enviados têm To = From.
// Todos os campos editáveis pela ferramenta entram, para o state_hash detectar edição concorrente.
type Field struct {
	Name     string
	From, To any
}

// NullableField monta o Field de um campo anulável da entrada: não enviado = sem mudança; null = limpa.
func NullableField[T any](name string, from any, in Nullable[T]) Field {
	switch {
	case !in.Present:
		return Field{Name: name, From: from, To: from}
	case in.Null:
		return Field{Name: name, From: from, To: nil}
	default:
		return Field{Name: name, From: from, To: in.Value}
	}
}

// PtrField monta o Field de um campo opcional (ponteiro) da entrada: nil = sem mudança.
func PtrField[T any](name string, from any, in *T) Field {
	if in == nil {
		return Field{Name: name, From: from, To: from}
	}
	return Field{Name: name, From: from, To: *in}
}

// Plan é o que a ferramenta Edit devolve: o alvo lido, os campos e como aplicar.
type Plan[Out any] struct {
	Target   Target
	Fields   []Field
	Effects  []string
	Warnings []string
	Apply    func(ctx context.Context) (Out, error)
}

// EditPlan é o Plan sem o tipo da saída, consumido pelo pipeline.
type EditPlan struct {
	Target   Target
	Fields   []Field
	Effects  []string
	Warnings []string
	Apply    func(ctx context.Context) (any, error)
}

// Changes devolve só os campos que de fato mudam (comparação pelo JSON).
func (p *EditPlan) Changes() []Change {
	out := []Change{}
	for _, f := range p.Fields {
		if !sameJSON(f.From, f.To) {
			out = append(out, Change{Field: f.Name, From: f.From, To: f.To})
		}
	}
	return out
}

// State é o JSON canônico do estado atual dos campos editáveis (base do state_hash).
func (p *EditPlan) State() []byte {
	type kv struct {
		F string `json:"f"`
		V any    `json:"v"`
	}
	s := make([]kv, len(p.Fields))
	for i, f := range p.Fields {
		s[i] = kv{f.Name, f.From}
	}
	b, _ := json.Marshal(s)
	return b
}

func sameJSON(a, b any) bool {
	x, _ := json.Marshal(a)
	y, _ := json.Marshal(b)
	return bytes.Equal(x, y)
}

type EditHandler[In, Out any] func(ctx context.Context, gw Gateway, in In) (*Plan[Out], error)

// DefineEdit declara uma ferramenta da classe Edit: destructiveHint e idempotentHint true,
// confirmation_token na entrada (In deve embutir Confirmable) e EditResult na saída (Out deve embutir EditResult).
func DefineEdit[In, Out any](meta Meta, h EditHandler[In, Out], opts ...SchemaOption) Tool {
	if !embeds(reflect.TypeFor[In](), reflect.TypeFor[Confirmable]()) {
		panic(fmt.Sprintf("tool %s: entrada deve embutir toolkit.Confirmable", meta.Name))
	}
	if !embeds(reflect.TypeFor[Out](), reflect.TypeFor[EditResult]()) {
		panic(fmt.Sprintf("tool %s: saída deve embutir toolkit.EditResult", meta.Name))
	}
	meta.Edit, meta.Destructive, meta.Idempotent, meta.ReadOnly, meta.Dedupe = true, true, true, false, false
	t := Define[In, Out](meta, func(context.Context, Gateway, In) (Out, error) {
		var zero Out
		return zero, fmt.Errorf("ferramenta Edit %s só roda pelo pipeline (Plan)", meta.Name)
	}, opts...)
	t.plan = func(ctx context.Context, gw Gateway, args json.RawMessage) (*EditPlan, error) {
		var v In
		if len(bytes.TrimSpace(args)) > 0 {
			if err := json.Unmarshal(args, &v); err != nil {
				return nil, NewToolError(CodeInvalidInput, "argumentos inválidos: "+err.Error())
			}
		}
		p, err := h(ctx, gw, v)
		if err != nil {
			return nil, err
		}
		apply := p.Apply
		return &EditPlan{Target: p.Target, Fields: p.Fields, Effects: p.Effects, Warnings: p.Warnings,
			Apply: func(ctx context.Context) (any, error) { return apply(ctx) }}, nil
	}
	return t
}

// Plan monta a prévia de uma ferramenta Edit (lê o estado atual; não grava).
func (t Tool) Plan(ctx context.Context, gw Gateway, args json.RawMessage) (*EditPlan, error) {
	if t.plan == nil {
		return nil, fmt.Errorf("ferramenta %s não é da classe Edit", t.Meta.Name)
	}
	return t.plan(ctx, gw, args)
}

func embeds(t, want reflect.Type) bool {
	if t.Kind() != reflect.Struct {
		return false
	}
	for i := 0; i < t.NumField(); i++ {
		if f := t.Field(i); f.Anonymous && f.Type == want {
			return true
		}
	}
	return false
}
