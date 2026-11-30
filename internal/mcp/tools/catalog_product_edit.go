package tools

import (
	"context"
	"strings"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/silvioubaldino/sales-backend/internal/mcp/toolkit"
)

// productEditTools: ferramentas do AYD-012 deste domínio (produto e categoria de produto).
func productEditTools() []toolkit.Tool {
	return []toolkit.Tool{
		createProduct, updateProduct, listProductCategories, createProductCategory, updateProductCategory,
	}
}

type CategorySummary struct {
	ID   UUID   `json:"id"`
	Name string `json:"name"`
}

type legacyCategory struct {
	ID   UUID   `json:"id"`
	Name string `json:"name"`
}

func (c legacyCategory) toEN() CategorySummary { return CategorySummary{ID: c.ID, Name: c.Name} }

// ---- create_product ----

type CreateProductIn struct {
	Name              string         `json:"name" jsonschema:"nome do produto (1 a 200 caracteres)"`
	Description       string         `json:"description,omitempty" jsonschema:"descrição"`
	Unit              string         `json:"unit,omitempty" jsonschema:"unidade de medida em texto livre (ex.: m², peça)"`
	ReferencePrice    *toolkit.Money `json:"reference_price,omitempty" jsonschema:"preço de venda de referência em BRL (só sugestão editável)"`
	ReferenceCost     *toolkit.Money `json:"reference_cost,omitempty" jsonschema:"custo de referência em BRL (só sugestão editável)"`
	CategoryID        UUID           `json:"category_id,omitempty" jsonschema:"id da categoria de produto (list_product_categories)"`
	DefaultSupplierID UUID           `json:"default_supplier_id,omitempty" jsonschema:"fornecedor habitual do produto (search_suppliers)"`
	toolkit.Dedupable
}

type CreateProductOut struct {
	Product      ProductSummary `json:"product"`
	Warnings     []string       `json:"warnings"`
	Deduplicated bool           `json:"deduplicated,omitempty"`
}

var createProduct = toolkit.Define(toolkit.Meta{
	Name:  "create_product",
	Title: "Cadastrar produto",
	Description: "Cadastra um novo Product (produto/pedra) no catálogo, com nome e, se houver, descrição, unidade, " +
		"preço e custo de referência (só sugestões editáveis em Quotes e Sales), categoria e fornecedor habitual. " +
		"Use quando o dono pedir uma pedra que ainda não existe; antes, confira com search_products para não " +
		"duplicar. Pré-requisitos: category_id de list_product_categories e supplier_id de search_suppliers, se " +
		"informados. Devolve o produto criado, já utilizável em orçamentos. Não edita nem exclui produtos.",
	Dedupe: true,
}, func(ctx context.Context, gw toolkit.Gateway, in CreateProductIn) (CreateProductOut, error) {
	name := strings.TrimSpace(in.Name)
	if name == "" || len(name) > 200 {
		return CreateProductOut{}, invalid("campo 'name' deve ter de 1 a 200 caracteres")
	}
	body := map[string]any{
		"nome": name, "descricao": optStr(in.Description), "unidade": optStr(in.Unit),
		"category_id": optUUIDStr(in.CategoryID), "default_supplier_id": optUUIDStr(in.DefaultSupplierID),
	}
	for field, p := range map[string]*toolkit.Money{"reference_price": in.ReferencePrice, "reference_cost": in.ReferenceCost} {
		if p == nil {
			continue
		}
		if err := checkMoney(field, float64(*p)); err != nil {
			return CreateProductOut{}, err
		}
	}
	if in.ReferencePrice != nil {
		body["preco_referencia"] = float64(*in.ReferencePrice)
	}
	if in.ReferenceCost != nil {
		body["custo_referencia"] = float64(*in.ReferenceCost)
	}
	p, err := send[legacyProduct](ctx, gw, "POST", "/produtos", body)
	if err != nil {
		return CreateProductOut{}, err
	}
	return CreateProductOut{Product: p.toEN(), Warnings: noWarnings()}, nil
})

// ---- update_product ----

type UpdateProductIn struct {
	ProductID         UUID                            `json:"product_id" jsonschema:"id do produto (obtenha com search_products)"`
	Name              *string                         `json:"name,omitempty" jsonschema:"novo nome (1 a 200 caracteres)"`
	Description       toolkit.Nullable[string]        `json:"description,omitzero" jsonschema:"descrição; null limpa"`
	Unit              toolkit.Nullable[string]        `json:"unit,omitzero" jsonschema:"unidade de medida; null limpa"`
	ReferencePrice    toolkit.Nullable[toolkit.Money] `json:"reference_price,omitzero" jsonschema:"preço de referência em BRL; null limpa"`
	ReferenceCost     toolkit.Nullable[toolkit.Money] `json:"reference_cost,omitzero" jsonschema:"custo de referência em BRL; null limpa"`
	CategoryID        toolkit.Nullable[UUID]          `json:"category_id,omitzero" jsonschema:"categoria de produto (list_product_categories); null limpa"`
	DefaultSupplierID toolkit.Nullable[UUID]          `json:"default_supplier_id,omitzero" jsonschema:"fornecedor habitual (search_suppliers); null limpa"`
	toolkit.Confirmable
}

type UpdateProductOut struct {
	toolkit.EditResult
	Product *ProductSummary `json:"product,omitempty" jsonschema:"o produto depois da edição (só com applied: true)"`
}

// blankToNull trata texto vazio como limpar o campo (a API grava nulo, não "").
func blankToNull(n toolkit.Nullable[string]) toolkit.Nullable[string] {
	if n.Present && !n.Null && strings.TrimSpace(n.Value) == "" {
		return toolkit.Nullable[string]{Present: true, Null: true}
	}
	return n
}

func strOrNil(s *string) any {
	if s == nil {
		return nil
	}
	return *s
}

var updateProduct = toolkit.DefineEdit(toolkit.Meta{
	Name:  "update_product",
	Title: "Editar produto",
	Description: "Edita um Product (produto/pedra): nome, descrição, unidade, preço e custo de referência, " +
		"categoria e fornecedor habitual. Só os campos enviados mudam; null limpa. Edição em duas etapas: sem " +
		"confirmation_token devolve a prévia (antes → depois) e nada grava; mostre ao dono e, só após ele " +
		"confirmar, repita com o token. Pré-requisito: product_id de search_products. Preço e custo de " +
		"referência são só sugestão: Quotes e Sales já lançados não mudam. Não exclui produtos nem mexe em estoque.",
}, func(ctx context.Context, gw toolkit.Gateway, in UpdateProductIn) (*toolkit.Plan[UpdateProductOut], error) {
	if in.Name == nil && !in.Description.Present && !in.Unit.Present && !in.ReferencePrice.Present &&
		!in.ReferenceCost.Present && !in.CategoryID.Present && !in.DefaultSupplierID.Present {
		return nil, invalid("informe ao menos um campo para editar além de product_id")
	}
	if in.Name != nil {
		n := strings.TrimSpace(*in.Name)
		if n == "" || len(n) > 200 {
			return nil, invalid("campo 'name' deve ter de 1 a 200 caracteres")
		}
		in.Name = &n
	}
	in.Description, in.Unit = blankToNull(in.Description), blankToNull(in.Unit)
	for field, m := range map[string]toolkit.Nullable[toolkit.Money]{"reference_price": in.ReferencePrice, "reference_cost": in.ReferenceCost} {
		if m.Present && !m.Null {
			if err := checkMoney(field, float64(m.Value)); err != nil {
				return nil, err
			}
		}
	}
	path := "/produtos/" + pathID(string(in.ProductID))
	cur, err := get[legacyProduct](ctx, gw, path, nil)
	if err != nil {
		return nil, err
	}
	before := cur.toEN()
	fields := []toolkit.Field{
		toolkit.PtrField("name", before.Name, in.Name),
		toolkit.NullableField("description", strOrNil(before.Description), in.Description),
		toolkit.NullableField("unit", strOrNil(before.Unit), in.Unit),
		toolkit.NullableField("reference_price", before.ReferencePrice, in.ReferencePrice),
		toolkit.NullableField("reference_cost", before.ReferenceCost, in.ReferenceCost),
		toolkit.NullableField("category_id", before.CategoryID, in.CategoryID),
		toolkit.NullableField("default_supplier_id", before.DefaultSupplierID, in.DefaultSupplierID),
	}
	// PUT legado é substituição completa: parte do estado atual e aplica o que foi enviado.
	body := map[string]any{
		"nome": cur.Nome, "descricao": cur.Descricao, "unidade": cur.Unidade,
		"preco_referencia": cur.PrecoReferencia, "custo_referencia": cur.CustoReferencia,
		"category_id": cur.CategoryID, "default_supplier_id": cur.DefaultSupplierID,
	}
	if in.Name != nil {
		body["nome"] = *in.Name
	}
	setNullable(body, "descricao", in.Description)
	setNullable(body, "unidade", in.Unit)
	setNullable(body, "preco_referencia", in.ReferencePrice)
	setNullable(body, "custo_referencia", in.ReferenceCost)
	setNullable(body, "category_id", in.CategoryID)
	setNullable(body, "default_supplier_id", in.DefaultSupplierID)

	var effects []string
	for _, c := range (&toolkit.EditPlan{Fields: fields}).Changes() {
		if c.Field == "reference_price" || c.Field == "reference_cost" {
			effects = append(effects, "Preço/custo de referência é só sugestão: Quotes e Sales já lançados não mudam; vale para os próximos lançamentos.")
			break
		}
	}
	return &toolkit.Plan[UpdateProductOut]{
		Target:  toolkit.Target{Type: "product", ID: string(cur.ID), Label: cur.Nome},
		Fields:  fields,
		Effects: effects,
		Apply: func(ctx context.Context) (UpdateProductOut, error) {
			updated, err := send[legacyProduct](ctx, gw, "PUT", path, body)
			if err != nil {
				return UpdateProductOut{}, err
			}
			sum := updated.toEN()
			return UpdateProductOut{Product: &sum}, nil
		},
	}, nil
}, nullableMoneyProps("reference_price", "reference_cost"))

func setNullable[T any](body map[string]any, key string, n toolkit.Nullable[T]) {
	if !n.Present {
		return
	}
	if n.Null {
		body[key] = nil
	} else {
		body[key] = n.Value
	}
}

// ---- categorias ----

type ListProductCategoriesIn struct{}

type ListProductCategoriesOut struct {
	Items []CategorySummary `json:"items"`
}

var listProductCategories = toolkit.Define(toolkit.Meta{
	Name:  "list_product_categories",
	Title: "Listar categorias de produto",
	Description: "Lista todas as Product categories (categorias de produto, ex.: granito, mármore, quartzito), em " +
		"ordem alfabética e sem paginação (lista curta). Use para obter o category_id ao cadastrar ou editar um " +
		"produto, ou para filtrar search_products por categoria. Não cria, renomeia nem exclui categorias.",
	ReadOnly: true, Idempotent: true,
}, func(ctx context.Context, gw toolkit.Gateway, _ ListProductCategoriesIn) (ListProductCategoriesOut, error) {
	rows, err := get[[]legacyCategory](ctx, gw, "/product-categories", nil)
	if err != nil {
		return ListProductCategoriesOut{}, err
	}
	items := make([]CategorySummary, 0, len(rows))
	for _, r := range rows {
		items = append(items, r.toEN())
	}
	return ListProductCategoriesOut{Items: items}, nil
})

type CreateProductCategoryIn struct {
	Name string `json:"name" jsonschema:"nome da categoria (1 a 100 caracteres, único sem diferenciar maiúsculas)"`
	toolkit.Dedupable
}

type CreateProductCategoryOut struct {
	Category     CategorySummary `json:"category"`
	Warnings     []string        `json:"warnings"`
	Deduplicated bool            `json:"deduplicated,omitempty"`
}

var createProductCategory = toolkit.Define(toolkit.Meta{
	Name:  "create_product_category",
	Title: "Cadastrar categoria de produto",
	Description: "Cadastra uma nova Product category (categoria de produto, ex.: quartzito) para agrupar o " +
		"catálogo. Use quando o dono pedir uma categoria que não existe; antes, confira com " +
		"list_product_categories (o nome é único, sem diferenciar maiúsculas). Devolve a categoria criada, cujo " +
		"id serve em create_product e update_product. Não renomeia nem exclui categorias.",
	Dedupe: true,
}, func(ctx context.Context, gw toolkit.Gateway, in CreateProductCategoryIn) (CreateProductCategoryOut, error) {
	name := strings.TrimSpace(in.Name)
	if name == "" || len(name) > 100 {
		return CreateProductCategoryOut{}, invalid("campo 'name' deve ter de 1 a 100 caracteres")
	}
	c, err := send[legacyCategory](ctx, gw, "POST", "/product-categories", map[string]any{"name": name})
	if err != nil {
		return CreateProductCategoryOut{}, err
	}
	return CreateProductCategoryOut{Category: c.toEN(), Warnings: noWarnings()}, nil
})

type UpdateProductCategoryIn struct {
	CategoryID UUID   `json:"category_id" jsonschema:"id da categoria (obtenha com list_product_categories)"`
	Name       string `json:"name" jsonschema:"novo nome (1 a 100 caracteres, único sem diferenciar maiúsculas)"`
	toolkit.Confirmable
}

type UpdateProductCategoryOut struct {
	toolkit.EditResult
	Category *CategorySummary `json:"category,omitempty" jsonschema:"a categoria depois da edição (só com applied: true)"`
}

var updateProductCategory = toolkit.DefineEdit(toolkit.Meta{
	Name:  "update_product_category",
	Title: "Renomear categoria de produto",
	Description: "Renomeia uma Product category (categoria de produto); os produtos vinculados passam a exibir o " +
		"novo nome. Edição em duas etapas: sem confirmation_token devolve a prévia (antes → depois) e nada grava; " +
		"mostre ao dono e, só após ele confirmar, repita com o token. Pré-requisito: category_id de " +
		"list_product_categories. O nome deve ser único. Não cria nem exclui categorias nem move produtos.",
}, func(ctx context.Context, gw toolkit.Gateway, in UpdateProductCategoryIn) (*toolkit.Plan[UpdateProductCategoryOut], error) {
	name := strings.TrimSpace(in.Name)
	if name == "" || len(name) > 100 {
		return nil, invalid("campo 'name' deve ter de 1 a 100 caracteres")
	}
	rows, err := get[[]legacyCategory](ctx, gw, "/product-categories", nil)
	if err != nil {
		return nil, err
	}
	var cur *legacyCategory
	for i := range rows {
		if strings.EqualFold(string(rows[i].ID), strings.TrimSpace(string(in.CategoryID))) {
			cur = &rows[i]
			break
		}
	}
	if cur == nil {
		return nil, toolkit.NewToolError(toolkit.CodeNotFound, "categoria não encontrada")
	}
	path := "/product-categories/" + pathID(string(cur.ID))
	return &toolkit.Plan[UpdateProductCategoryOut]{
		Target: toolkit.Target{Type: "product_category", ID: string(cur.ID), Label: cur.Name},
		Fields: []toolkit.Field{{Name: "name", From: cur.Name, To: name}},
		Apply: func(ctx context.Context) (UpdateProductCategoryOut, error) {
			updated, err := send[legacyCategory](ctx, gw, "PUT", path, map[string]any{"name": name})
			if err != nil {
				return UpdateProductCategoryOut{}, err
			}
			sum := updated.toEN()
			return UpdateProductCategoryOut{Category: &sum}, nil
		},
	}, nil
})

// nullableMoneyProps ajusta o schema de entrada de Nullable[Money] (o toolkit só mapeia Date, string e UUID).
func nullableMoneyProps(props ...string) toolkit.SchemaOption {
	return func(in, _ *jsonschema.Schema) {
		for _, name := range props {
			p := in.Properties[name]
			if p == nil {
				continue
			}
			zero := 0.0
			*p = jsonschema.Schema{Description: "valor em BRL (≥ 0, até 2 casas); null limpa", AnyOf: []*jsonschema.Schema{
				{Type: "number", Minimum: &zero}, {Type: "null"}}}
		}
	}
}
