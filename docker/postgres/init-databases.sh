#!/usr/bin/env bash
set -euo pipefail

# Kratos DB
psql -v ON_ERROR_STOP=1 --username "$POSTGRES_USER" <<-EOSQL
    CREATE USER kratos WITH PASSWORD 'kratos';
    CREATE DATABASE kratos_db OWNER kratos;
EOSQL

# Hydra DB
psql -v ON_ERROR_STOP=1 --username "$POSTGRES_USER" <<-EOSQL
    CREATE USER hydra WITH PASSWORD 'hydra';
    CREATE DATABASE hydra_db OWNER hydra;
EOSQL

# Broker DB
psql -v ON_ERROR_STOP=1 --username "$POSTGRES_USER" <<-EOSQL
    CREATE USER broker WITH PASSWORD 'broker';
    CREATE DATABASE broker_db OWNER broker;
EOSQL

# Broker DB schema + seed (broker ユーザーで broker_db に対して実行)
psql -v ON_ERROR_STOP=1 --username broker --dbname broker_db -f /docker-entrypoint-initdb.d/schema.sql
psql -v ON_ERROR_STOP=1 --username broker --dbname broker_db -f /docker-entrypoint-initdb.d/seed.sql
