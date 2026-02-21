-- 開発用テナント (ULID は Crockford Base32 の 26 文字)
INSERT INTO tenants (tenant_id, name, domain, auth_method)
VALUES
    ('01JMQA0000DEVTENANT00001', 'Internal Corp', 'internal.example.com', 'internal'),
    ('01JMQA0000DEVTENANT00002', 'External Corp', 'external.example.com', 'external')
ON CONFLICT (tenant_id) DO NOTHING;
