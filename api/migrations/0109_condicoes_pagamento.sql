-- OE-11: condições de pagamento configuráveis ("30/60/90", "entrada 30 % + 2x", "28 dias fora o mês", "todo dia 10 do mês seguinte")
-- e desconto por antecipação. A condição só gera as parcelas (vencimento e valor); quem não usa condição segue como hoje.
-- Os percentuais das parcelas fecham 100 %; o resto de centavos vai na última parcela (calculado no service, não aqui).

-- +goose Up
CREATE TABLE condicoes_pagamento (
  id                 uuid PRIMARY KEY,
  tenant_id          uuid NOT NULL REFERENCES tenants(id),
  nome               text NOT NULL CHECK (length(btrim(nome)) BETWEEN 1 AND 80),
  ativa              boolean NOT NULL DEFAULT true,
  padrao             boolean NOT NULL DEFAULT false,                                   -- a condição padrão da empresa (uma só)
  desconto_pct       numeric(5,2) NOT NULL DEFAULT 0 CHECK (desconto_pct >= 0 AND desconto_pct < 100), -- desconto por antecipação
  desconto_dias      integer NOT NULL DEFAULT 0 CHECK (desconto_dias BETWEEN 0 AND 365),                -- vale até N dias antes do vencimento (0 = até o vencimento)
  desconto_parcelas  text NOT NULL DEFAULT 'todas' CHECK (desconto_parcelas IN ('todas', 'marcadas')),   -- todas as parcelas ou só as marcadas
  observacao         text NOT NULL DEFAULT '' CHECK (length(observacao) <= 200),
  created_at         timestamptz NOT NULL DEFAULT now(),
  updated_at         timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX condicoes_pagamento_nome_uq ON condicoes_pagamento (tenant_id, lower(nome));
CREATE UNIQUE INDEX condicoes_pagamento_padrao_uq ON condicoes_pagamento (tenant_id) WHERE padrao;

CREATE TABLE condicao_parcelas (
  tenant_id     uuid NOT NULL REFERENCES tenants(id),
  condicao_id   uuid NOT NULL REFERENCES condicoes_pagamento(id) ON DELETE CASCADE,
  numero        integer NOT NULL CHECK (numero BETWEEN 1 AND 120),
  base          text NOT NULL DEFAULT 'emissao' CHECK (base IN ('emissao', 'fim_mes', 'dia_fixo')),
  dias          integer NOT NULL DEFAULT 0 CHECK (dias BETWEEN 0 AND 365),          -- emissao: dias depois; fim_mes: dias depois do fim do mês; dia_fixo: o dia do mês (1 a 31)
  meses         integer NOT NULL DEFAULT 0 CHECK (meses BETWEEN 0 AND 24),           -- só dia_fixo: quantos meses depois da emissão
  percentual    numeric(5,2) NOT NULL CHECK (percentual > 0 AND percentual <= 100),
  com_desconto  boolean NOT NULL DEFAULT false,                                      -- vale o desconto por antecipação (quando a condição escolhe "só as marcadas")
  PRIMARY KEY (condicao_id, numero),
  CHECK (base <> 'dia_fixo' OR (dias BETWEEN 1 AND 31 AND meses >= 1)),
  CHECK (base = 'dia_fixo' OR meses = 0)
);

ALTER TABLE condicoes_pagamento ENABLE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON condicoes_pagamento USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());
ALTER TABLE condicao_parcelas ENABLE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON condicao_parcelas USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());
GRANT SELECT, INSERT, UPDATE, DELETE ON condicoes_pagamento, condicao_parcelas TO nitrous_app;

SELECT app_fk_tenant();

-- +goose Down
DROP TABLE condicao_parcelas, condicoes_pagamento;
