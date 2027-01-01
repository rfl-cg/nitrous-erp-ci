-- +goose Up
-- ONB-01: «Configurar o Nitrous» (docs/modulos/onboarding.md §4). O progresso da configuração é gravado a cada passo no
-- servidor, por empresa e por pessoa, para retomar em qualquer aparelho. A lista de passos é fechada no service
-- (internal/onboarding); o estado «feito» também vem dos dados (cnpj, marca…), calculado na leitura, nunca gravado aqui.
-- Usuários nunca são apagados de verdade pelo sistema (só desativados), então o ON DELETE CASCADE não zera passos da empresa;
-- se um dia houver exclusão definitiva, mover os passos da empresa para linhas sem user_id (SET NULL + índices únicos parciais).
-- Passo da empresa: uma linha só por (empresa, passo), com o user_id de quem fez. Passo da pessoa: uma linha por pessoa.
CREATE TABLE onboarding_passos (
  tenant_id     uuid NOT NULL REFERENCES tenants(id),
  user_id       uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  passo         text NOT NULL CHECK (passo ~ '^[a-z][a-z0-9_]{0,39}$'),
  estado        text NOT NULL CHECK (estado IN ('feito', 'pulado', 'pendente')),
  atualizado_em timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (tenant_id, user_id, passo)
);
CREATE INDEX onboarding_passos_passo_idx ON onboarding_passos (tenant_id, passo);

ALTER TABLE onboarding_passos ENABLE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON onboarding_passos USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());
GRANT SELECT, INSERT, UPDATE, DELETE ON onboarding_passos TO nitrous_app;

-- Ramos de venda da empresa (Varejo, Atacado…): só ordenam e sugerem (dock, formas de pagamento, grupos), nunca escondem nada.
ALTER TABLE tenants ADD COLUMN segmentos text[] NOT NULL DEFAULT '{}';
ALTER TABLE tenants ADD CONSTRAINT tenants_segmentos_chk CHECK (segmentos <@ ARRAY['varejo', 'atacado', 'externas', 'ecommerce', 'servicos']::text[]);

SELECT app_fk_tenant();

-- +goose Down
ALTER TABLE tenants DROP CONSTRAINT tenants_segmentos_chk;
ALTER TABLE tenants DROP COLUMN segmentos;
DROP TABLE onboarding_passos;
