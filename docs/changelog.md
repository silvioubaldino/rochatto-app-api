---
id: CHANGELOG
type: changelog
title: This service's changelog
status: approved
updated: 2025-01-01
---

# Changelog — <serviço>

All notable changes to this service (specs, implementation, local decisions) are
documented here.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.0.0/), and this
project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

**Policy**:
- **Order:** most recent on top; new entries go **above** the previous ones.
- **Unreleased:** unreleased work accrues under `## Unreleased` (always the top block), with
  no date/version. On the releases, `## Unreleased` becomes `## [dd-MM-yyyy - vX.Y.Z]`
  (SemVer) and a new empty `## Unreleased` is opened above it.
- **One line per PR:** each PR adds a **single line** describing summarized what it delivers — general,
  no implementation or docs-framework detail; reference the PR (e.g. `[PR#02](url)`). The
  line **may omit SPEC additions** (tracked by their own files/git): if a PR only adds a
  SPEC, summarize the feature they open.

## Unreleased

- Claude connector full control (SPEC-013, AYD-012): create products, categories, suppliers, partners and services, and edit records, quotes, sales, purchases, obligations and movements by chat; every edit is a preview applied only with a one-time confirmation (catalog 2.0.0, migration 015).
- Owner journey (SPEC-012, AYD-011): human `number` on Quotes, Sales and Purchases (migration 014; obligation labels use it), Quote ↔ Sale link and editable Quote header, `items_count`/`first_item_name` and `q`/`referrer_id` filters on lists, Sale closing (`closing` on convert and quick sale, one transaction, errors with `field`), batch item fulfillment (`PATCH /vendas/{id}/itens/fulfillment`), `stock_balance` on stock items, default supplier on Products, `GET /search` and `GET /pending-actions`; all additive, connector catalog unchanged (`1.0.0`, 41 tools).
- Services on sale (SPEC-011, AYD-010): `services` catalog (`/services`, soft-delete, unique active name) and SERVICE Items (`kind`, `service_id`; no product, origin, Supplier or Purchase) on Quotes and Sales; Quote → Sale conversion turns the estimated service cost into a LABOR Sale cost linked to the Item (removing the Item removes it, 409 if settled); services stay out of the purchase queue, Stock and the Products ranking (`GET /relatorios/servicos` added); migration 013 (lossy down). Assistant connector catalog stays `1.0.0` (41 tools): + `search_services`, `get_top_services`; `kind`/`service_id` on `create_quote`, `create_quick_sale`, `get_quote`, `get_sale`, `update_sale_item`.
- Sale composition (SPEC-010, AYD-009): customer `charges` (frete cobrado, outras) on Quotes (create, quick sale, PUT) copied to the Sale and routes `/vendas/{id}/charges`; Sale costs (frete pago, instalador, comissão, outro) with an editable Payee and routes `/vendas/{id}/costs`, both feeding the Sale's Obligations; Sale `composition`, `costs_paid`/`costs_open`, `obligations` and Profit = (Items + charges) − stones − costs; migration 012 moves `frete_valor`/`comissao_valor` into `sale_costs` (self-verifying, lossy down). **Removed**: Sale/PUT `frete_valor`, `comissao_valor`, `freight_payable`, `commission_payable`, `a_pagar_frete` and the `freight_pending`/`commission_pending` filters. Assistant connector catalog stays `1.0.0` (39 tools): + `set_sale_costs`, `add_sale_charge`; `charges` on `create_quote`/`create_quick_sale`; `update_sale` loses `freight_*`/`commission_*`; `list_sales` loses `freight_pending`/`commission_pending`; `get_sale`/`list_sales` expose composition and costs.
- Purchase composition (SPEC-009, AYD-008): `purchase_charges` (frete de compra, descarga, imposto, outros) with an editable Payee per charge, feeding the Purchase's Obligations (one per Payee); `purchases.allocation_method` (`BY_QUANTITY` default | `BY_VALUE`) and `vw_purchase_line_costs` (allocation and Landed cost per line); routes `/purchases/{id}/charges` (GET/POST/PUT/DELETE soft), `PurchaseDetail` with `composition`, `obligations`, `payable/paid/open`, `lines` and `warnings`, `GET /purchases?open_only&overdue`, 422 for `BY_QUANTITY` with mixed units; Landed cost in `vw_stock_balance` (+ `stock_value`), allocated charges in the Profit of MADE_TO_ORDER Items (`vw_vendas_resumo`), FROM_STOCK Item cost snapshot from the landed last inflow; migration 011 (no backfill, lossy down). Assistant connector catalog stays `1.0.0` (37 tools): + `add_purchase_charge`; `get_purchase` (composition, obligations, lines; no `payment_status`/`paid_amount`/`paid_at`/`to_pay`) and `get_stock_balance` (`stock_value`, `total_stock_value`).
- Obligations and movements (SPEC-008, AYD-007): `fornecedores.kind` (STONE default); Obligations (payable/receivable per origin and Payee) kept by triggers from the components, with Installments (plan, covered by the settled amount in due-date order), Settlements and Financial movements; routes `/obligations`, `/settlements`, `/financial-movements`; migration 010 converts Receipts, `purchases.paid_*` and `frete_pago`/`comissao_paga` (self-verifying, best-effort down). **Removed**: `/vendas/{id}/pagamentos` (all), `PATCH /purchases/{id}/payment`, Sale `frete_pago`/`comissao_paga`/`pagamentos`, Purchase `paid_amount`/`paid_at`/`to_pay` (now `paid`/`payable`, derived). `/finance/summary` returns cash, expenses, result and balances; alerts are generated from uncovered installments and account deadlines (`conta_pagar_vencendo`/`conta_pagar_vencida` added, `pagamento_id` replaced by `obligation_id`/`installment_id`). Assistant connector catalog stays `1.0.0` (36 tools): + `list_obligations`, `list_financial_movements`, `settle_obligations`, `record_expense`, `set_installments`; `record_receipt`, `confirm_receipt`, `record_supplier_payment` removed (catalog never released); `kind` on Suppliers.
- Assistant connector write tools (SPEC-007): the 16 write tools (customers, Quotes, Sales, Receipts, Purchases, Supplier payments, Stock adjustments) with risk annotations, 120 s creation deduplication (`allow_duplicate`), `write` scope enforcement and the complete 34-tool catalog `1.0.0`.
- Assistant connector (SPEC-006): OAuth 2.1 server (discovery, DCR, PKCE, rotating refresh tokens with reuse detection, revocation, consent and Connections APIs) and a stateless MCP endpoint `/mcp` with audit, rate limit and the 18 read-only tools; off by default (`MCP_ENABLED`); `GET /dashboard/notificacoes` also returns `pagamento_id` and accepts `only_unread=false`.
- Dashboard (SPEC-005): `GET /dashboard/kpis` (period KPIs with average ticket, Quote → Sale conversion and open balances shared with `/finance/summary`), `quick_sale` flag on Quotes (quick sales excluded from conversion), monthly report with exactly N zero-filled months and `sales_count`, products ranking with `from`/`to` and `unit`; `/dashboard/resumo` deprecated.
- Finance (SPEC-004): payment method on Receipts (required when received) with soft-delete and a lock on canceled Sales, `receivable`/`freight_payable` and new filters (`freight_pending`, `commission_pending`, `from`/`to`) on Sales, `GET /finance/summary` (sales by period, cash movement, open balances) and payment alerts generated by the API (no `pg_cron`, read alerts stay read).
- Sale fulfillment (SPEC-002): item origin (made-to-order / from stock), consolidated Purchases per Supplier with a to-buy queue and one supplier payment, Stock balance with statement and adjustments (replaces `/estoque`), Sale delivery status with cancellation and computed payment status; Sales are only created from Quotes; canceled Sales leave every total.
- Fase 0 — base confiável: corrected Sale summary and dashboard numbers (no more totals multiplied by items × receipts; quantity-weighted average price/cost per Product; monthly Profit with Freight/Commission once per Sale), owner-only access (`ALLOWED_EMAILS`), embedded migrations with `cmd/migrate`, CI, Go 1.26 Docker image, ops/backup notes.
- Commercial registries (SPEC-003): `/partners` with type replaces `/vendedores-externos`; Customer lead source (+ referring Partner); Product categories (`/product-categories`) and `category_id` on Products.
- Quote → Sale hardening: quote without supplier, quick sale, Sale exposes its origin Quote, safer delete/convert, PATCH allowed by CORS, business-timezone dates, integration tests.
- Implement SPEC-001: Quote entity (CRUD + items), status transitions (OPEN/WON/LOST) and transactional `POST /quotes/{id}/convert` into Sale; wire `cmd/server/main.go` bootstrap.
- Add SPEC-001: Quote entity (CRUD + items), status transitions and `/quotes/{id}/convert` into Sale. [PR#2](https://github.com/silvioubaldino/rochatto-app-api/pull/2)
- Repo initialized from the scaffold.
