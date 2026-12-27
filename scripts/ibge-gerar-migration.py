#!/usr/bin/env python3 -I
"""Gera api/migrations/0245_municipios_ibge.sql a partir de api/internal/ibge/municipios.tsv.

Uso: python3 -I scripts/ibge-gerar-migration.py
Para atualizar a tabela depois, não edite a 0245: crie uma migration nova que troque os dados.
"""
import pathlib

raiz = pathlib.Path(__file__).resolve().parent.parent
linhas = [l.split("\t") for l in (raiz / "api/internal/ibge/municipios.tsv").read_text(encoding="utf-8").splitlines() if l]
assert all(len(l) == 3 for l in linhas)

def q(s):
    return "'" + s.replace("'", "''") + "'"

out = ["""-- +goose Up
-- IBGE-01 · tabela de municípios do IBGE (código de 7 dígitos, UF e nome), para o preenchimento do código do município nos endereços.
-- Dado público do IBGE (API de Localidades, 29/11/2026; origem e sha256 em api/internal/ibge/ORIGEM.md). Gerado por scripts/ibge-gerar-migration.py; não edite à mão.
-- Tabela global de referência (sem tenant_id, sem RLS, como as rtc_* da migration 0119): é igual para todas as empresas e SOMENTE LEITURA para o papel da aplicação.
-- A busca do dia a dia usa a cópia embutida no binário (pacote ibge); esta tabela existe para o preenchimento em lote em SQL.
CREATE TABLE municipios_ibge (
  codigo    text PRIMARY KEY CHECK (codigo ~ '^[0-9]{7}$'),
  uf        text NOT NULL CHECK (uf ~ '^[A-Z]{2}$'),
  nome      text NOT NULL,
  nome_norm text NOT NULL
);
CREATE INDEX municipios_ibge_uf_nome_idx ON municipios_ibge (uf, nome_norm);

-- Mesma regra de ibge.Normalizar (Go): minúsculas, sem acento, só letras e números, espaços únicos.
-- +goose StatementBegin
CREATE FUNCTION app_norm_texto(t text) RETURNS text LANGUAGE sql IMMUTABLE PARALLEL SAFE AS $$
  SELECT btrim(regexp_replace(
    translate(lower(translate(coalesce(t, ''), 'ÁÀÂÃÄÉÈÊËÍÌÎÏÓÒÔÕÖÚÙÛÜÇÑ', 'áàâãäéèêëíìîïóòôõöúùûüçñ')),
              'áàâãäéèêëíìîïóòôõöúùûüçñ', 'aaaaaeeeeiiiiooooouuuucn'),
    '[^a-z0-9]+', ' ', 'g'))
$$;
-- +goose StatementEnd

INSERT INTO municipios_ibge (codigo, uf, nome, nome_norm) VALUES"""]
vals = [f"({q(c)}, {q(u)}, {q(n)}, app_norm_texto({q(n)}))" for c, u, n in linhas]
out.append(",\n".join(vals) + ";")
out.append("""
-- +goose StatementBegin
DO $$
BEGIN
  IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'nitrous_app') THEN
    REVOKE INSERT, UPDATE, DELETE, TRUNCATE ON municipios_ibge FROM nitrous_app;
  END IF;
END $$;
-- +goose StatementEnd

-- +goose Down
DROP TABLE municipios_ibge;
DROP FUNCTION app_norm_texto(text);
""")
(raiz / "api/migrations/0245_municipios_ibge.sql").write_text("\n".join(out), encoding="utf-8")
