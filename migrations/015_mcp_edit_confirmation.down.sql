-- Reverte a 015. LOSSY: o histórico de prévia/confirmação da auditoria se perde.
ALTER TABLE mcp_tool_calls DROP COLUMN confirmed_by_call_id;
ALTER TABLE mcp_tool_calls DROP COLUMN state_hash;
ALTER TABLE mcp_tool_calls DROP COLUMN phase;
