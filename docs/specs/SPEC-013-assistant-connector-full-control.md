---
id: SPEC-013
type: spec
title: Assistant connector — controle quase total: cadastros pelo chat, classe Edit com prévia e confirmação, catálogo 2.0.0 (api)
status: draft
updated: 2026-11-30
parents: [AYD-012@context]
related: [AYD-006@context, SPEC-006, SPEC-007, GLO]
---

# Spec: Assistant connector — controle quase total (parte deste repo — api)

> O QUÊ e COMO este repo cumpre o **AYD-012**. Contratos (classes Create/Edit/Action, protocolo
> de prévia e confirmação, catálogo `2.0.0`, entradas/saídas, instruções do servidor, mapeamento
> EN↔PT) vêm do AYD-012 §§ 1–6 e **não são redefinidos aqui**. Tudo do AYD-006 (transporte, OAuth,
> convenções do § 3, auditoria, dedupe) continua valendo; onde o AYD-012 diverge, ele vence para as
> ferramentas que lista. **Depende de SPEC-006@api e SPEC-007@api** (plataforma `/mcp`, toolkit,
> pipeline, Gateway, dedupe, catálogo `1.0.0`, migração 009).

## Objetivo

Evoluir o catálogo do Assistant connector de `1.0.0` (41 ferramentas) para **`2.0.0` (65
ferramentas: 23 de leitura + 42 de escrita, 16 delas classe Edit)**, sem regra de negócio nova e
**sem rota REST nova**:

- **24 ferramentas novas:** 5 Create de cadastro (`create_product`, `create_product_category`,
  `create_service`, `create_supplier`, `create_partner`), 1 leitura (`list_product_categories`),
  14 Edit novas (`update_product`, `update_product_category`, `update_service`, `update_supplier`,
  `update_customer`, `update_partner`, `update_quote`, `update_quote_item`, `update_sale_charge`,
  `update_purchase`, `update_purchase_item`, `update_purchase_charge`, `update_obligation`,
  `update_financial_movement`), 3 Action `dd` (`add_quote_item`, `add_sale_item`,
  `add_purchase_item`) e `mark_payment_alerts_read` (W · I).
- **`update_sale` e `update_sale_item` viram classe Edit** (mudança de semântica ⇒ major; sem alias).
  `update_sale` ganha `referrer_id?`.
- **Protocolo de prévia e confirmação** (AYD-012 § 2) no pipeline do `/mcp`: a 1ª chamada nunca
  grava; só a 2ª, com o `confirmation_token` da prévia, grava.
- **Migração 015:** `phase`, `state_hash`, `confirmed_by_call_id` em `mcp_tool_calls`.
- **Instruções do servidor** (`initialize.instructions`) com o acréscimo do § 5 do AYD-012.
- **Golden** regenerado e `CatalogVersion` = `2.0.0`.

Fora: ferramentas de exclusão (RNF-07), gestão de Connections, notificações administrativas,
`remove_*`, anular quitação/movimentação, `get_product/supplier/partner`, *elicitation* (todos
"Evolução"/"Questões em aberto" do AYD-012), e qualquer mudança no web (nenhuma).

## Critérios de aceite

Espelham os cenários do AYD-012 (nome do cenário = nome do teste; mapa na seção Testes).

```gherkin
Cenário: cadastrar produto pelo chat
  Dado que não existe Product "Quartzito Taj Mahal"
  Quando o Claude chama create_product {name:"Quartzito Taj Mahal", unit:"m²"}
  Então o Product é criado e a saída traz product.id
  E repetir a mesma chamada em 120 s devolve deduplicated: true sem criar outro

Cenário: cadastrar fornecedor e parceiro
  Quando o Claude chama create_supplier {name:"Pedras Sul"} sem kind
  Então o Supplier nasce com kind STONE
  E create_partner sem type devolve INVALID_INPUT

Cenário: prévia não grava
  Dado um Customer com phone "(11) 8888-0000"
  Quando o Claude chama update_customer {customer_id, phone:"(11) 9999-0000"} sem token
  Então a saída tem applied: false, changes [{field:"phone", from:"(11) 8888-0000", to:"(11) 9999-0000"}] e confirmation_token
  E o Customer continua com "(11) 8888-0000"
  E a auditoria registra phase PREVIEW com state_hash

Cenário: confirmação grava uma vez só
  Dado a prévia acima
  Quando o Claude repete os mesmos argumentos com o confirmation_token
  Então o Customer passa a "(11) 9999-0000" e a saída tem applied: true
  E repetir a mesma chamada com o mesmo token devolve CONFLICT "esta confirmação já foi usada"

Cenário: argumentos diferentes da prévia
  Dado uma prévia para phone "(11) 9999-0000"
  Quando o Claude confirma com phone "(11) 7777-0000" e o mesmo token
  Então devolve INVALID_INPUT e nada é gravado

Cenário: registro mudou no app entre prévia e confirmação
  Dado uma prévia de update_product para o Product P
  E o dono altera o nome de P no app web
  Quando o Claude confirma com o token
  Então devolve CONFLICT "o registro mudou desde a prévia; peça de novo" e nada é gravado

Cenário: token expirado, de outra Connection ou de outra ferramenta
  Então devolve CONFLICT (expirado) ou INVALID_INPUT (Connection/ferramenta) e nada é gravado

Cenário: sem mudança
  Quando update_supplier é chamado com os valores atuais
  Então devolve confirmation_required: false, changes [] e warnings ["NO_CHANGES"], sem token

Cenário: regra da API vale na confirmação
  Dado um Quote WON
  Quando o Claude pede prévia e confirma update_quote {quote_date}
  Então devolve CONFLICT com a mensagem literal da API, o token fica usado e nada é gravado

Cenário: update_sale virou Edit
  Quando o Claude chama update_sale {sale_id, notes:"x"} sem token
  Então nada é gravado e a saída é uma prévia (catálogo 2.0.0)

Cenário: catálogo
  Então tools/list tem 65 ferramentas, serverInfo.version = "2.0.0"
  E toda update_* tem destructiveHint: true e idempotentHint: true
  E nenhuma ferramenta chama rota DELETE
```

Critérios adicionais desta SPEC (decorrem do AYD-012 §§ 2.3, 2.5, 5 e "Arquitetura de extensão"):

```gherkin
Cenário: classe Edit no golden e nas convenções
  Então o golden registra class "EDIT" nas 16 Edit
  E o teste de catálogo falha se uma update_* não for Edit ou se uma Edit não tiver destructiveHint true
  E toda Edit tem confirmation_token? no schema de entrada, e nenhuma não-Edit tem

Cenário: auditoria da prévia e da aplicação
  Quando uma Edit é prévia e depois confirmada
  Então a prévia tem phase PREVIEW, state_hash e result; o APPLY tem phase APPLY e result
  E a prévia fica com confirmed_by_call_id = call_id do APPLY
  E ferramentas fora da classe Edit gravam phase nula

Cenário: instruções do servidor
  Então initialize.instructions contém o texto de "Cadastros" e de "Edições (update_*)" do AYD-012 § 5
  E mantém a linha "Excluir registros não é possível por aqui"

Cenário: scope read não edita
  Dada uma Connection só com read
  Então tools/list não contém nenhuma Edit e chamá-las devolve FORBIDDEN antes de qualquer prévia

Cenário: migração 015
  Então up adiciona as 3 colunas (phase com CHECK PREVIEW|APPLY) e down as remove
  E linhas anteriores permanecem válidas (colunas nulas)
```

## Contratos consumidos/expostos

Consome o AYD-012 integralmente (§ 1 classes, § 2 protocolo, § 4 catálogo — tabela 4.1, tipos 4.2,
entradas/saídas 4.3, § 5 instruções, § 6 EN↔PT) e as rotas REST existentes via Gateway. Expõe
somente `/mcp` (já existente). **Nenhuma rota, handler REST ou swagger muda.**

Mapa ferramenta → rota (AYD-012 § 4.1; `GET` + escrita = leitura do registro atual + rota de
escrita): ver a tabela do AYD, inalterada. Todas são rotas existentes; **nenhuma** `DELETE`.

## Abordagem (como)

### Toolkit: classe Edit (`internal/mcp/toolkit/edit.go`)

- `Meta` ganha `Edit bool`. `Meta.Edit` implica `Scope: write`, `ReadOnly: false`,
  `Destructive: true`, `Idempotent: true`, `Dedupe: false` — validado em `Define*` (panic no
  registro se violado). Entry exposto pelo registro ganha `class` (`"READ"`, `"CREATE"`,
  `"EDIT"`, `"ACTION"`) usado pelo golden.
- `toolkit.DefineEdit[In, Out](meta, plan func(ctx, gw, in) (*Plan, error))`. O schema de entrada
  é derivado de `In` + `confirmation_token?: string` (injetado pelo toolkit, uma única vez;
  `additionalProperties: false` mantido). A saída é um envelope: `EditPreview` na fase 1 e
  `{applied:true, target, changes, <recurso>, warnings}` na fase 2 (a chave do recurso vem do
  `Meta`/tag, conforme a coluna "Recurso" do AYD-012 § 4.1).
- `Plan` (devolvido pela ferramenta, **sem gravar**):
  ```go
  type Plan struct {
      Target  Target                 // {Type, ID, Label}
      Fields  []FieldChange          // {Field, From, To} já calculados (só os que mudam)
      Effects []string               // pt-BR, informativo (obrigatório onde o AYD § 4.3 manda)
      Warnings []string
      State   any                    // registro lido (campos editáveis) para o state_hash
      Apply   func(ctx) (resource any, err error) // chama a rota REST de escrita via Gateway
  }
  ```
  A ferramenta lê o registro (GET), aplica os campos enviados em memória (atualização parcial do
  AYD-006: ausente = não mexe; `null` limpa onde o AYD permite via `toolkit.Nullable[T]`; ≥ 1 campo
  além do(s) ID(s), senão `INVALID_INPUT`), calcula `Fields`/`Effects` e fecha `Apply` sobre o
  estado lido. `Apply` **não** é chamado na fase 1.
- O toolkit calcula `state_hash` = SHA-256 do JSON canônico de `Plan.State`.

### Pipeline: `runEdit` (`internal/mcp/edit.go`)

Ferramenta Edit segue o pipeline existente (scope → rate limit → validação de schema → …) e, no
lugar de `dedupe → handler`, entra em `runEdit`:

1. **Sem `confirmation_token` (prévia):** executa o `plan`; erro de validação/API vira erro normal
   (sem token). `Fields` vazio ⇒ `applied:false, confirmation_required:false, changes:[],
   warnings:["NO_CHANGES"]`, sem token (auditada sem `phase`: não há o que confirmar). Com mudanças ⇒
   `confirmation_token` = `call_id` desta chamada, `expires_at` = agora + 10 min (RFC 3339);
   auditoria grava `phase = PREVIEW`, `state_hash` e `result` (a prévia).
2. **Com `confirmation_token` (aplicar):** `Confirmations.Lookup(ctx, connID, token)` e depois
   valida, **nesta ordem** (mensagens literais do AYD § 2.3): (a) existe, mesma Connection, mesma
   ferramenta, `phase = PREVIEW` ⇒ senão `INVALID_INPUT` "confirmação inválida; peça a prévia de
   novo"; (b) hash dos argumentos idêntico ao da prévia ⇒ senão `INVALID_INPUT` "os dados mudaram
   desde a prévia; peça a prévia de novo"; (c) emitido há ≤ 10 min (relógio injetável) ⇒ senão
   `CONFLICT` "a prévia expirou; peça de novo"; (d) `confirmed_by_call_id` nulo ⇒ senão `CONFLICT`
   "esta confirmação já foi usada". Em seguida roda o `plan` de novo (relê o registro) e compara o
   `state_hash` com o da prévia ⇒ senão `CONFLICT` "o registro mudou desde a prévia; peça de novo".
3. **Claim antes de aplicar:** `Confirmations.Claim(ctx, token, applyCallID)` executa
   `UPDATE mcp_tool_calls SET confirmed_by_call_id = $apply WHERE call_id = $token AND
   confirmed_by_call_id IS NULL`; **0 linhas ⇒ `CONFLICT` "esta confirmação já foi usada"** (trava
   de uso único também sob concorrência entre instâncias). O token fica usado **mesmo se a API
   recusar** (o AYD manda: nova tentativa exige nova prévia). Só depois chama `Plan.Apply`;
   erro da API sai pelo mapeamento de erros existente (mensagem literal).
4. **Auditoria:** `phase = APPLY` e `result` gravados também no `APPLY` (o "antes → depois" fica
   auditado). `mcp_tool_calls.arguments_hash` da prévia e do APPLY usa `canonicalArgs`, que exclui
   `confirmation_token` e `allow_duplicate` (reaproveita o JSON canônico de `dedupe.go`).

`confirm.go`: interface `Confirmations { Lookup; Claim }` e `DBConfirmations` sobre
`mcp_tool_calls` (consulta por PK `call_id` + `connection_id`; sem estado em memória — servidor
*stateless*, várias instâncias). Injetada em `PipelineOptions.Confirmations` e ligada em
`cmd/server/main.go`. Edit não participa da dedupe (`Dedupe:false`); `result` passa a ser gravado
para PREVIEW/APPLY e continua só nas `dd` para as demais.

### Ferramentas por domínio (`internal/mcp/tools/*_edit.go`)

Um arquivo por domínio (`catalog_edit.go`, `crm_edit.go`, `sales_edit.go`, `procurement_edit.go`,
`financial_edit.go`), cada um expondo suas ferramentas novas a `CatalogTools()`, `CRMTools()`, …
(registro central só concatena). Criações (`create_*`) e `add_*` ficam nos arquivos de domínio
existentes, com `Dedupe: true` e `allow_duplicate?`. Pontos por domínio:

- **Catalog:** `create_product` (validações da rota; `default_supplier_id` → fornecedor habitual,
  AYD-011), `update_product` (`effects` obrigatório: referência é só sugestão, RN-02),
  `list_product_categories` (R, sem paginação), `create/update_product_category` (nome duplicado ⇒
  mensagem literal da API), `create/update_service`, `create/update_supplier` (`kind` default
  `STONE`; enum igual ao AYD-007).
- **CRM:** `update_customer` (regra `lead_source PARTNER` exige `referrer_id` fica na API),
  `create/update_partner` (`type` obrigatório; sem `type` ⇒ `INVALID_INPUT` pelo schema),
  `update_quote` (cabeçalho + `charges` como **lista completa nova**; `effects` obrigatório quando
  muda `charges`: total antes → depois; Quote não OPEN ⇒ 409 da API na confirmação),
  `add_quote_item` (`dd`; `kind` default PRODUCT), `update_quote_item` (`effects`: total do Quote).
- **Sales:** `update_sale` (+ `referrer_id` ↔ `vendedor_externo_id`) e `update_sale_item` migrados
  para `DefineEdit` **reaproveitando os adaptadores `toLegacySalePut`/`fromLegacySale`** do SPEC-007
  (a lógica de GET + PUT completo vira `Plan`); `effects` obrigatório quando muda `origin` ou
  `quantity` de Item FROM_STOCK (Balance) e para preço/quantidade (total e Profit);
  `INSUFFICIENT_STOCK` em `warnings`. `add_sale_item` (`dd`; Sale CANCELED ⇒ 409 da API),
  `update_sale_charge` (`effects`: preço e a receber antes → depois).
- **Procurement:** `update_purchase` (`effects` quando muda `allocation_method`: custo de entrada
  por linha; `supplier_id` só em Purchase OPEN, regra da API), `add_purchase_item` (`dd`; só
  `STOCK_REPLENISHMENT`, regra da API), `update_purchase_item`, `update_purchase_charge`
  (`effects`: total da compra e contas por credor).
- **Financial:** `update_obligation` (`PATCH`; parcelas seguem em `set_installments`),
  `update_financial_movement` (`effects`: contas quitadas afetadas; valor menor que o alocado ⇒ erro
  literal da API), `mark_payment_alerts_read` (W · I; `alert_ids` ausente ⇒
  `marcar-todas-lidas`; senão uma chamada por id; `out {marked, warnings}`).
- Descrições em pt-BR (§ 3.1 do AYD-006). Descrição de `add_quote_item` e `update_quote_item`
  informa: "trocar o Product/Service de um Item = incluir o novo; remover o antigo só no app".
  Toda Edit informa que a 1ª chamada só mostra a prévia.

### Migração 015

`migrations/015_mcp_edit_confirmation.{up,down}.sql` (embutida; só tabela técnica):
`phase text NULL CHECK (phase IN ('PREVIEW','APPLY'))`, `state_hash text NULL`,
`confirmed_by_call_id uuid NULL` (up); down remove as três colunas. Sem backfill. Consulta do token
usa a PK (`call_id`) + `connection_id`; nenhum índice novo. Retenção de 90 dias inalterada.

### Instruções do servidor

Acrescentar ao texto canônico (hoje em `internal/mcp`, bloco `instructions`) os dois parágrafos do
AYD-012 § 5 ("Cadastros: …" e "Edições (update_*) …") **literais**, mantendo a linha "Excluir
registros não é possível por aqui". Teste compara o trecho acrescentado.

### Catálogo e golden

`CatalogVersion = "2.0.0"` (`internal/mcp/registry.go`). Regenerar
`internal/mcp/testdata/catalog.golden.json` (`go test ./internal/mcp -run TestCatalogGolden
-update`) com 65 ferramentas e o campo `class`. `catalog_test.go` passa a: contar exatamente 65
(23 R + 42 W; 16 Edit); exigir `update_*` ⇔ Edit; Edit ⇒ `destructiveHint` e `idempotentHint` true;
`confirmation_token` só nas Edit; `allow_duplicate` só nas `dd` (as 6 antigas + `create_product`,
`create_product_category`, `create_service`, `create_supplier`, `create_partner`, `add_quote_item`,
`add_sale_item`, `add_purchase_item`); `null` permitido apenas nos campos `|null` do AYD § 4.3;
nenhuma ferramenta mapeia rota `DELETE` (varre os paths declarados por ferramenta/teste de
Gateway); verbo × `readOnlyHint`. Atualizar o AYD-006 no contexto **não** é desta SPEC (é do
orquestrador).

## Passos de implementação

1. Migração 015 (up/down) + teste de migração; estender o modelo/auditoria de `mcp_tool_calls`
   (`phase`, `state_hash`, `confirmed_by_call_id`).
2. `toolkit/edit.go`: `Meta.Edit`, `Plan`, `DefineEdit`, `confirmation_token` no schema, envelope
   `EditPreview`/`applied`, `state_hash`; validação de invariantes da classe; `Entry.class`.
3. `internal/mcp/confirm.go` (`Confirmations`, `DBConfirmations`) e `internal/mcp/edit.go`
   (`runEdit`); integrar ao pipeline, a `canonicalArgs` e à auditoria (`phase`, `state_hash`,
   `result`); ligar em `cmd/server/main.go`.
4. Migrar `update_sale` e `update_sale_item` para `DefineEdit`; `update_sale` ganha `referrer_id`.
5. Catalog: criações + `list_product_categories` + Edits de Product, categoria, Service, Supplier.
6. CRM: `update_customer`, `create/update_partner`, `update_quote`, `add_quote_item`,
   `update_quote_item`.
7. Sales: `add_sale_item`, `update_sale_charge`. Procurement: `update_purchase`, `add_purchase_item`,
   `update_purchase_item`, `update_purchase_charge`. Financial: `update_obligation`,
   `update_financial_movement`, `mark_payment_alerts_read`.
8. Instruções do servidor; descrições pt-BR revisadas (§ 3.1, sem instruções ocultas).
9. `CatalogVersion 2.0.0`, ampliar `catalog_test.go`, regenerar o golden.
10. Testes unitários e de integração (seção Testes); `go vet ./... && go test ./...` com
    `TEST_DATABASE_URL`.
11. `docs/changelog.md` (uma linha em inglês) e `CLAUDE.md` do repo (fase 16, estrutura
    `internal/mcp`: `edit.go`, `confirm.go`, `toolkit/edit.go`, catálogo `2.0.0`, 65 ferramentas;
    variável/coluna nova nenhuma). Swagger sem mudança.

## Arquivos / módulos afetados

- `migrations/015_mcp_edit_confirmation.{up,down}.sql` (novos)
- `internal/mcp/toolkit/edit.go` (novo), `toolkit/` (`Meta.Edit`, schema, `Entry.class`)
- `internal/mcp/edit.go`, `internal/mcp/confirm.go` (novos), `internal/mcp/pipeline.go`
  (desvio para `runEdit`, auditoria), `internal/mcp/audit*.go` (novas colunas),
  `internal/mcp/registry.go` (`CatalogVersion`), instruções do servidor
- `internal/mcp/tools/{catalog,crm,sales,procurement,financial}.go` (criações/`add_*`/
  `mark_payment_alerts_read`; `update_sale*` removidos daqui) e
  `internal/mcp/tools/{catalog,crm,sales,procurement,financial}_edit.go` (novos)
- `cmd/server/main.go` (`Confirmations`)
- `internal/mcp/catalog_test.go`, `internal/mcp/edit_test.go` (novo), testes de integração,
  `internal/mcp/testdata/catalog.golden.json`
- `docs/changelog.md`, `CLAUDE.md`
- **Sem** rota REST nova, **sem** alteração de handlers REST, views ou domínio.

## Testes (ver docs/conventions.md)

Estrutura AAA; mock só na fronteira (Gateway, relógio). Integração com banco descartável
(`TEST_DATABASE_URL`, `CREATE DATABASE` por teste como os demais do conector), helpers
`e.edit(tool, args)` (executa prévia e devolve o token) e `e.failEdit(...)` (espera erro).

- **Aceite (mapeia os critérios):**

| Cenário | Teste |
|---|---|
| cadastrar produto pelo chat | integração `TestCreateProduct_Dedupe` (cria; repetição em 120 s ⇒ `deduplicated:true`, 1 registro) |
| cadastrar fornecedor e parceiro | integração `TestCreateSupplierDefaultKind`, `TestCreatePartnerRequiresType` |
| prévia não grava | integração `TestEditPreviewDoesNotWrite` (`update_customer`; confere `changes`, token, registro intacto, auditoria `PREVIEW` + `state_hash`) |
| confirmação grava uma vez só | integração `TestEditConfirmAppliesOnce` (`e.edit`; reuso ⇒ `CONFLICT` "esta confirmação já foi usada") |
| argumentos diferentes da prévia | integração `TestEditConfirmArgsMismatch` (`INVALID_INPUT`, nada gravado) |
| registro mudou no app | integração `TestEditStateHashConflict` (`update_product`; altera via REST entre as fases ⇒ `CONFLICT`) |
| token expirado / outra Connection / outra ferramenta | integração `TestEditTokenExpired` (relógio injetado +10 min 1 s), `TestEditTokenOtherConnection`, `TestEditTokenOtherTool` |
| sem mudança | integração `TestEditNoChanges` (`update_supplier`; sem token, `NO_CHANGES`) |
| regra da API vale na confirmação | integração `TestEditAPIRuleOnConfirm` (`update_quote` em Quote WON ⇒ `CONFLICT` literal; token usado; segundo apply ⇒ "já foi usada") |
| update_sale virou Edit | integração `TestUpdateSaleIsEdit` (sem token nada grava; com token grava) |
| catálogo | `TestCatalogGolden` (65, `2.0.0`), `TestCatalogEditConventions` (`update_*` ⇔ Edit, hints), `TestNoDeleteRoutes`; integração `tools/list` read+write |

- **Critérios adicionais:** `TestCatalogGolden` (campo `class`); integração `TestEditAudit`
  (PREVIEW com `confirmed_by_call_id` = APPLY; `phase` nula nas não-Edit); `TestInstructions`;
  `TestEditScopeRead` (Gateway não invocado); `TestMigration015` (up/down, linhas antigas).
- **Unit (`internal/mcp/edit_test.go`):** `canonicalArgs` (ordem de chaves, sem
  `confirmation_token`/`allow_duplicate`); `state_hash` estável e sensível a campo editável; token
  = `call_id`; TTL 10 min na borda (exato e +1 s); `Claim` com 0 linhas; token consumido mesmo com
  erro de `Apply`; ordem das validações; `DefineEdit` rejeita Meta inconsistente (`Dedupe` com
  `Edit`, sem `Destructive`); schema injeta `confirmation_token` uma vez; atualização parcial
  (≥ 1 campo, `null` só onde permitido); adaptadores EN↔PT novos (`referrer_id` ↔
  `vendedor_externo_id`).
- **Por ferramenta (integração):** caminho feliz (prévia + apply) e 1 erro literal da API
  (`INVALID_INPUT`/`NOT_FOUND`/`CONFLICT`); `effects` obrigatórios presentes onde o AYD § 4.3
  manda; fluxo encadeado `create_supplier` → `create_product` → `create_quote` (AYD-012, "cadastro
  na hora"); `mark_payment_alerts_read` (ids e todos).

## Casos de borda & fora de escopo

- Borda: duas confirmações simultâneas do mesmo token (só uma passa o `Claim`); API recusa depois
  do claim (token consumido, nova prévia); `update_quote.charges: []` remove todas as cobranças;
  `NO_CHANGES` não emite token; prévia de `update_*` em registro soft-deleted ⇒ `NOT_FOUND`;
  falha na releitura pós-escrita ⇒ `INTERNAL` com `call_id` (como no SPEC-007; o token já está
  usado); `result` da prévia contém o token (não é segredo, AYD § 2.4); `mark_payment_alerts_read`
  parcial (um id inexistente) reporta `marked` real.
- Fora: exclusão de qualquer coisa (RNF-07), Connections, `gerar-notificacoes`, `remove_*`, anular
  quitação/movimentação, `get_product/supplier/partner`, *elicitation*, prévia em `create_*`,
  troca de Product/Service num Item; qualquer alteração no web.

## Desvios / decisões

- **Forma da extensão (decisão de implementação, dentro do contrato):** o AYD-012 ("Arquitetura de
  extensão") descreve a ferramenta Edit como três funções `Load/Diff/Apply`. Esta SPEC adota o
  equivalente `DefineEdit` + `Plan{Target, Fields, Effects, Apply}` (a ferramenta lê e calcula o
  diff num único passo e devolve `Apply`). O **comportamento** (prévia, token, `state_hash`, trava,
  auditoria, "o pipeline faz, a ferramenta só fornece o plano") é idêntico; se o orquestrador quiser
  a assinatura literal do AYD, é ajuste de nome. Registrar no AYD se virar contrato.
- `confirmation_token` = `call_id` da prévia e uso único por `UPDATE … WHERE confirmed_by_call_id
  IS NULL` (AYD § 2.4 e Modelo de domínio).

## Checklist de entrega

- [ ] SPEC-006@api e SPEC-007@api entregues (dependência)
- [ ] Migração 015 (up/down) aplicada e testada
- [ ] `toolkit.DefineEdit`, `Plan`, `Meta.Edit`, `Entry.class "EDIT"`
- [ ] `runEdit` + `DBConfirmations` (Lookup/Claim), validações e mensagens literais do AYD § 2.3
- [ ] Auditoria com `phase`, `state_hash`, `confirmed_by_call_id`, `result` em PREVIEW/APPLY
- [ ] 24 ferramentas novas registradas; `update_sale`/`update_sale_item` como Edit; `update_sale` com `referrer_id`
- [ ] Nenhuma ferramenta usa rota `DELETE`; nenhuma rota REST nova
- [ ] Instruções do servidor com o acréscimo do AYD § 5
- [ ] `CatalogVersion 2.0.0`; golden regenerado (65 ferramentas, `class`); convenções validadas
- [ ] Um teste por critério de aceite (tabela acima); `go vet` + `go test ./...` verdes
- [ ] Changelog (uma linha) e `CLAUDE.md` do repo atualizados (fase 16, catálogo `2.0.0`, 65 ferramentas)
