// Package tools reúne os módulos de ferramentas do Assistant connector, um arquivo por domínio do produto.
package tools

import (
	"context"
	"fmt"
	"math"
	"net/url"
	"strings"
	"time"
	"unicode"

	"github.com/silvioubaldino/sales-backend/internal/mcp/toolkit"
	"golang.org/x/text/unicode/norm"
)

type (
	UUID = toolkit.UUID
	Date = toolkit.Date
)

func get[T any](ctx context.Context, gw toolkit.Gateway, path string, q url.Values) (T, error) {
	var out T
	err := gw.Do(ctx, "GET", path, q, nil, &out)
	return out, err
}

func fold(s string) string {
	var b strings.Builder
	for _, r := range norm.NFD.String(s) {
		if unicode.Is(unicode.Mn, r) {
			continue
		}
		b.WriteRune(unicode.ToLower(r))
	}
	return b.String()
}

func nameMatches(query, name string) bool {
	q := strings.TrimSpace(query)
	return q == "" || strings.Contains(fold(name), fold(q))
}

func opt(s *string) *string {
	if s == nil || strings.TrimSpace(*s) == "" {
		return nil
	}
	return s
}

func optUUID(s *UUID) *UUID {
	if s == nil || *s == "" {
		return nil
	}
	return s
}

func setIf(q url.Values, key, val string) {
	if val != "" {
		q.Set(key, val)
	}
}

func joinEnum[T ~string](vals []T) string {
	parts := make([]string, len(vals))
	for i, v := range vals {
		parts[i] = string(v)
	}
	return strings.Join(parts, ",")
}

func send[T any](ctx context.Context, gw toolkit.Gateway, method, path string, body any) (T, error) {
	var out T
	if body == nil {
		body = struct{}{}
	}
	err := gw.Do(ctx, method, path, nil, body, &out)
	return out, err
}

func afterWrite(err error) error {
	if err == nil {
		return nil
	}
	return fmt.Errorf("leitura posterior à escrita falhou: %v", err)
}

func invalid(format string, a ...any) error {
	return toolkit.NewToolError(toolkit.CodeInvalidInput, fmt.Sprintf(format, a...))
}

func hasDecimals(v float64, places int) bool {
	scale := math.Pow10(places)
	return math.Abs(v*scale-math.Round(v*scale)) > 1e-6
}

func checkMoney(field string, v float64) error {
	if hasDecimals(v, 2) {
		return invalid("campo '%s' aceita no máximo 2 casas decimais", field)
	}
	return nil
}

func checkMoneyPtr(field string, v *float64) error {
	if v == nil {
		return nil
	}
	return checkMoney(field, *v)
}

func checkQty(field string, v float64) error {
	if hasDecimals(v, 3) {
		return invalid("campo '%s' aceita no máximo 3 casas decimais", field)
	}
	return nil
}

func noWarnings() []string { return []string{} }

func optStr(s string) *string {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	return &s
}

func optUUIDStr(s UUID) *UUID {
	if s == "" {
		return nil
	}
	return &s
}

func todaySP() string {
	loc, err := time.LoadLocation("America/Sao_Paulo")
	if err != nil {
		loc = time.FixedZone("BRT", -3*60*60)
	}
	return time.Now().In(loc).Format("2006-01-02")
}

func sameMoney(a, b float64) bool { return math.Abs(a-b) < 0.005 }

// brl formata dinheiro para os effects da prévia: R$ 1.234,56.
func brl(v float64) string {
	neg := v < 0
	if neg {
		v = -v
	}
	cents := int64(math.Round(v * 100))
	intPart, frac := cents/100, cents%100
	s := fmt.Sprintf("%d", intPart)
	var b strings.Builder
	for i, r := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			b.WriteByte('.')
		}
		b.WriteRune(r)
	}
	out := fmt.Sprintf("R$ %s,%02d", b.String(), frac)
	if neg {
		out = "-" + out
	}
	return out
}

// nullableValue aplica um campo anulável da entrada sobre o valor atual: ausente mantém, null limpa.
func nullableValue[T any](cur any, n toolkit.Nullable[T]) any {
	switch {
	case !n.Present:
		return cur
	case n.Null:
		return nil
	default:
		return n.Value
	}
}

// setNullableKey grava no corpo do PUT o campo anulável enviado (ausente = mantém o que está no corpo).
func setNullableKey[T any](body map[string]any, key string, n toolkit.Nullable[T]) {
	body[key] = nullableValue(body[key], n)
}

// blankToNull trata texto em branco como null (limpa), como a API normaliza.
func blankToNull(n toolkit.Nullable[string]) toolkit.Nullable[string] {
	if n.Present && !n.Null && strings.TrimSpace(n.Value) == "" {
		return toolkit.Nullable[string]{Present: true, Null: true}
	}
	return n
}
