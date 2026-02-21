-- =============================================
-- ID Broker Schema
-- Managed by psqldef (declarative migration)
-- =============================================

-- tenants: テナント管理
CREATE TABLE tenants (
    tenant_id   VARCHAR(26) PRIMARY KEY,  -- ULID
    name        VARCHAR(255) NOT NULL,
    domain      VARCHAR(255) NOT NULL UNIQUE,
    auth_method VARCHAR(50) NOT NULL DEFAULT 'internal',
    idp_config  JSONB,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- users: ユーザー管理
CREATE TABLE users (
    user_id     VARCHAR(26) PRIMARY KEY,  -- ULID
    tenant_id   VARCHAR(26) NOT NULL REFERENCES tenants(tenant_id),
    email       VARCHAR(255) NOT NULL,
    status      VARCHAR(20) NOT NULL DEFAULT 'invited',
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE(tenant_id, email)
);

-- kratos_user_mapping: Kratos Identity との紐付け
CREATE TABLE kratos_user_mapping (
    user_id         VARCHAR(26) PRIMARY KEY REFERENCES users(user_id),
    kratos_user_id  VARCHAR(36) NOT NULL UNIQUE,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- external_idp_mapping: 外部 IdP との紐付け
CREATE TABLE external_idp_mapping (
    id              BIGSERIAL PRIMARY KEY,
    user_id         VARCHAR(26) NOT NULL REFERENCES users(user_id),
    provider        VARCHAR(100) NOT NULL,
    external_sub    VARCHAR(255) NOT NULL,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE(provider, external_sub)
);

-- user_roles: ユーザーロール
CREATE TABLE user_roles (
    id          BIGSERIAL PRIMARY KEY,
    user_id     VARCHAR(26) NOT NULL REFERENCES users(user_id),
    role        VARCHAR(100) NOT NULL,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE(user_id, role)
);
