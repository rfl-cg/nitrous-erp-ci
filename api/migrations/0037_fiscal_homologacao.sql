-- +goose Up
-- Os contadores antigos passam a representar Produção. Preserva o valor configurado
-- no ambiente ativo; no outro, usa as notas/faixas já registradas, sem misturar bases.
-- Loja em Homologação que nunca emitiu nem inutilizou em Homologação: o último número digitado era o da
-- produção (ex.: o do GestãoClick) e passa a valer para os dois contadores.
ALTER TABLE fiscal_lojas
    ADD COLUMN nfe_ultimo_homologacao bigint NOT NULL DEFAULT 0 CHECK (nfe_ultimo_homologacao >= 0),
    ADD COLUMN nfce_ultimo_homologacao bigint NOT NULL DEFAULT 0 CHECK (nfce_ultimo_homologacao >= 0);
ALTER TABLE fiscal_inutilizacoes ADD COLUMN ambiente smallint NOT NULL DEFAULT 2 CHECK (ambiente IN (1,2));
-- Recupera o ambiente histórico do protocolo XML; no simulado, da nota que a faixa criou.
UPDATE fiscal_inutilizacoes i SET ambiente = coalesce(
    ((regexp_match(i.xml, '<tpAmb>([12])</tpAmb>'))[1])::smallint,
    (SELECT n.ambiente FROM notas_fiscais n WHERE n.tenant_id=i.tenant_id AND n.loja_id=i.loja_id
      AND n.modelo=i.modelo AND n.serie=i.serie AND n.numero BETWEEN i.numero_inicial AND i.numero_final
      AND n.status='inutilizada' AND n.protocolo=i.protocolo ORDER BY n.created_at LIMIT 1),
    (SELECT CASE WHEN i.modelo=65 THEN f.nfce_ambiente ELSE f.nfe_ambiente END FROM fiscal_lojas f WHERE f.loja_id=i.loja_id), 2);
UPDATE fiscal_lojas f SET
    nfe_ultimo_homologacao = greatest(CASE WHEN nfe_ambiente=2 THEN nfe_ultimo ELSE 0 END,
      coalesce((SELECT max(numero) FROM notas_fiscais n WHERE n.loja_id=f.loja_id AND n.modelo=55 AND n.ambiente=2 AND n.deleted_at IS NULL),0),
      coalesce((SELECT max(numero_final) FROM fiscal_inutilizacoes i WHERE i.loja_id=f.loja_id AND i.modelo=55 AND i.ambiente=2 AND i.status='homologada'),0)),
    nfce_ultimo_homologacao = greatest(CASE WHEN nfce_ambiente=2 THEN nfce_ultimo ELSE 0 END,
      coalesce((SELECT max(numero) FROM notas_fiscais n WHERE n.loja_id=f.loja_id AND n.modelo=65 AND n.ambiente=2 AND n.deleted_at IS NULL),0),
      coalesce((SELECT max(numero_final) FROM fiscal_inutilizacoes i WHERE i.loja_id=f.loja_id AND i.modelo=65 AND i.ambiente=2 AND i.status='homologada'),0)),
    nfe_ultimo = greatest(CASE WHEN nfe_ambiente=1 OR (NOT EXISTS (SELECT 1 FROM notas_fiscais n WHERE n.loja_id=f.loja_id AND n.modelo=55 AND n.ambiente=2)
        AND NOT EXISTS (SELECT 1 FROM fiscal_inutilizacoes i WHERE i.loja_id=f.loja_id AND i.modelo=55 AND i.ambiente=2)) THEN nfe_ultimo ELSE 0 END,
      coalesce((SELECT max(numero) FROM notas_fiscais n WHERE n.loja_id=f.loja_id AND n.modelo=55 AND n.ambiente=1 AND n.deleted_at IS NULL),0),
      coalesce((SELECT max(numero_final) FROM fiscal_inutilizacoes i WHERE i.loja_id=f.loja_id AND i.modelo=55 AND i.ambiente=1 AND i.status='homologada'),0)),
    nfce_ultimo = greatest(CASE WHEN nfce_ambiente=1 OR (NOT EXISTS (SELECT 1 FROM notas_fiscais n WHERE n.loja_id=f.loja_id AND n.modelo=65 AND n.ambiente=2)
        AND NOT EXISTS (SELECT 1 FROM fiscal_inutilizacoes i WHERE i.loja_id=f.loja_id AND i.modelo=65 AND i.ambiente=2)) THEN nfce_ultimo ELSE 0 END,
      coalesce((SELECT max(numero) FROM notas_fiscais n WHERE n.loja_id=f.loja_id AND n.modelo=65 AND n.ambiente=1 AND n.deleted_at IS NULL),0),
      coalesce((SELECT max(numero_final) FROM fiscal_inutilizacoes i WHERE i.loja_id=f.loja_id AND i.modelo=65 AND i.ambiente=1 AND i.status='homologada'),0));
DROP INDEX notas_fiscais_numero_uq;
CREATE UNIQUE INDEX notas_fiscais_numero_uq ON notas_fiscais (tenant_id, loja_id, modelo, ambiente, serie, numero) WHERE deleted_at IS NULL;
-- tpAmb não faz parte da chave de acesso; até uma chave idêntica pode existir nas duas bases.
DROP INDEX notas_fiscais_chave_uq;
CREATE UNIQUE INDEX notas_fiscais_chave_uq ON notas_fiscais (tenant_id, ambiente, chave) WHERE chave IS NOT NULL AND deleted_at IS NULL;
ALTER TABLE fiscal_naturezas ADD COLUMN somente_homologacao boolean NOT NULL DEFAULT false;
ALTER TABLE fiscal_grupos ADD COLUMN somente_homologacao boolean NOT NULL DEFAULT false;
UPDATE fiscal_naturezas SET somente_homologacao=true WHERE nome LIKE 'Homologação automática %';
UPDATE fiscal_grupos SET somente_homologacao=true WHERE nome LIKE 'Homologação automática %';

CREATE TABLE fiscal_homologacoes (
    id uuid PRIMARY KEY,
    tenant_id uuid NOT NULL REFERENCES tenants(id),
    loja_id uuid NOT NULL REFERENCES lojas(id),
    status text NOT NULL CHECK (status IN ('executando', 'concluido', 'erro')),
    resultado jsonb NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);
ALTER TABLE fiscal_homologacoes ENABLE ROW LEVEL SECURITY;
ALTER TABLE fiscal_homologacoes FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON fiscal_homologacoes USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());
CREATE UNIQUE INDEX fiscal_homologacao_em_curso ON fiscal_homologacoes(tenant_id, loja_id) WHERE status = 'executando';
GRANT SELECT, INSERT, UPDATE, DELETE ON fiscal_homologacoes TO nitrous_app;
SELECT app_fk_tenant();

-- +goose Down
DROP TABLE fiscal_homologacoes;
-- Falha sem apagar dados se os ambientes já tiverem números iguais.
DROP INDEX notas_fiscais_numero_uq;
CREATE UNIQUE INDEX notas_fiscais_numero_uq ON notas_fiscais (tenant_id, loja_id, modelo, serie, numero) WHERE deleted_at IS NULL;
DROP INDEX notas_fiscais_chave_uq;
CREATE UNIQUE INDEX notas_fiscais_chave_uq ON notas_fiscais (tenant_id, chave) WHERE chave IS NOT NULL AND deleted_at IS NULL;
UPDATE fiscal_lojas SET nfe_ultimo=CASE WHEN nfe_ambiente=2 THEN nfe_ultimo_homologacao ELSE nfe_ultimo END,
    nfce_ultimo=CASE WHEN nfce_ambiente=2 THEN nfce_ultimo_homologacao ELSE nfce_ultimo END;
ALTER TABLE fiscal_lojas DROP COLUMN nfe_ultimo_homologacao, DROP COLUMN nfce_ultimo_homologacao;
ALTER TABLE fiscal_inutilizacoes DROP COLUMN ambiente;
ALTER TABLE fiscal_naturezas DROP COLUMN somente_homologacao;
ALTER TABLE fiscal_grupos DROP COLUMN somente_homologacao;
