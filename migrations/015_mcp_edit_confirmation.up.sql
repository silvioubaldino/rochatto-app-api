-- AYD-012 §2.5: prévia e confirmação das ferramentas Edit do Assistant connector.
ALTER TABLE mcp_tool_calls ADD COLUMN phase TEXT NULL CHECK (phase IN ('PREVIEW', 'APPLY'));
ALTER TABLE mcp_tool_calls ADD COLUMN state_hash TEXT NULL;
-- Em PREVIEW: o call_id do APPLY que usou o token (uso único).
ALTER TABLE mcp_tool_calls ADD COLUMN confirmed_by_call_id UUID NULL;
