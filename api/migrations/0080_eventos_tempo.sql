-- W-01b: eventos por tempo (lancamento.vencendo, lancamento.vencido, certificado.vencendo e a varredura do estoque mínimo).
-- Um agendador diário por empresa (dentro do despachante) publica os eventos; evento_marcas guarda o «já avisei» para
-- que cada fato saia uma única vez, mesmo com a rodada repetida ou com várias instâncias da API.

-- +goose NO TRANSACTION
-- +goose Up
-- Uma construção concorrente interrompida pode deixar um índice inválido.
-- Só esses resíduos são removidos; índices prontos permanecem disponíveis.
-- +goose StatementBegin
DO $$
DECLARE
  nome text;
BEGIN
  FOREACH nome IN ARRAY ARRAY['lancamentos_eventos_tempo', 'certificados_eventos_tempo',
      'item_lojas_eventos_tempo', 'eventos_minimo_historico']
  LOOP
    IF EXISTS (SELECT 1 FROM pg_index WHERE indexrelid = to_regclass(format('public.%I', nome)) AND NOT indisvalid) THEN
      EXECUTE format('DROP INDEX public.%I', nome);
    END IF;
  END LOOP;
END;
$$;
-- +goose StatementEnd

CREATE INDEX CONCURRENTLY IF NOT EXISTS lancamentos_eventos_tempo ON lancamentos (tenant_id, vencimento, id)
  WHERE deleted_at IS NULL AND cancelado_em IS NULL AND valor_pago < valor + juros - desconto;
CREATE INDEX CONCURRENTLY IF NOT EXISTS certificados_eventos_tempo ON fiscal_certificados (tenant_id, valido_ate, loja_id);
CREATE INDEX CONCURRENTLY IF NOT EXISTS item_lojas_eventos_tempo ON item_lojas (tenant_id, item_id, loja_id)
  WHERE minimo > 0 AND atual < minimo;

CREATE INDEX CONCURRENTLY IF NOT EXISTS eventos_minimo_historico ON eventos (tenant_id, agregado_id, loja_id, ocorrido_em DESC)
  WHERE tipo = 'estoque.abaixo_do_minimo' AND canal <> 'agendador';

-- +goose StatementBegin
BEGIN;
CREATE TABLE IF NOT EXISTS eventos_tempo (
  tenant_id         uuid PRIMARY KEY REFERENCES tenants(id),
  antecedencia_dias integer NOT NULL DEFAULT 3 CHECK (antecedencia_dias BETWEEN 0 AND 365), -- lancamento.vencendo: quantos dias antes
  ativo             boolean NOT NULL DEFAULT true,
  ultima_rodada     date,                                                                  -- data de Brasília mais recente concluída
  dias_pendentes    date[] NOT NULL DEFAULT ARRAY[]::date[]                               -- datas em fila, inclusive lacunas anteriores
);

ALTER TABLE eventos_tempo ADD COLUMN IF NOT EXISTS dias_pendentes date[] NOT NULL DEFAULT ARRAY[]::date[];
DO $$
BEGIN
  IF EXISTS (SELECT 1 FROM pg_attribute WHERE attrelid = 'eventos_tempo'::regclass
             AND attname = 'rodada_em_andamento' AND NOT attisdropped) THEN
    UPDATE eventos_tempo SET dias_pendentes = array_append(dias_pendentes, rodada_em_andamento)
    WHERE rodada_em_andamento IS NOT NULL AND NOT (rodada_em_andamento = ANY(dias_pendentes));
  END IF;
END;
$$;
ALTER TABLE eventos_tempo DROP COLUMN IF EXISTS rodada_em_andamento,
  DROP COLUMN IF EXISTS tipos_concluidos, DROP COLUMN IF EXISTS limites_lote,
  DROP COLUMN IF EXISTS passagens, DROP COLUMN IF EXISTS cursores_chave, DROP COLUMN IF EXISTS cursores_id;

CREATE TABLE IF NOT EXISTS evento_marcas (
  tenant_id  uuid NOT NULL REFERENCES tenants(id),
  chave      text NOT NULL,                                                                -- ex.: lancamento.vencendo:<id>:<vencimento>
  expira_em  date,                                                                        -- fim da última janela elegível (nulo: episódio de estoque)
  PRIMARY KEY (tenant_id, chave)
);
CREATE INDEX IF NOT EXISTS evento_marcas_expurgo ON evento_marcas (tenant_id, expira_em) WHERE expira_em IS NOT NULL;

DO $$
DECLARE
  tabela regclass;
BEGIN
  FOREACH tabela IN ARRAY ARRAY['eventos_tempo'::regclass, 'evento_marcas'::regclass]
  LOOP
    IF NOT (SELECT relrowsecurity FROM pg_class WHERE oid = tabela) THEN
      EXECUTE format('ALTER TABLE %s ENABLE ROW LEVEL SECURITY', tabela);
    END IF;
    IF NOT EXISTS (SELECT 1 FROM pg_policy WHERE polrelid = tabela AND polname = 'tenant_isolation') THEN
      EXECUTE format('CREATE POLICY tenant_isolation ON %s USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant())', tabela);
    END IF;
    IF EXISTS (SELECT 1 FROM unnest(ARRAY['SELECT', 'INSERT', 'UPDATE', 'DELETE']) AS permissao
               WHERE NOT has_table_privilege('nitrous_app', tabela, permissao)) THEN
      EXECUTE format('GRANT SELECT, INSERT, UPDATE, DELETE ON %s TO nitrous_app', tabela);
    END IF;
  END LOOP;
END;
$$;

CREATE OR REPLACE FUNCTION evento_chave_minimo(item uuid, loja uuid) RETURNS text
LANGUAGE sql IMMUTABLE STRICT AS $$
  SELECT 'estoque.abaixo_do_minimo:' || item || ':' || loja;
$$;

ALTER TABLE item_lojas ADD COLUMN IF NOT EXISTS minimo_recuperado_em timestamptz;

-- A linha item_lojas serializa a varredura, o movimento e as mudanças de mínimo.
-- A marca pertence ao episódio aberto e termina na recuperação, mesmo entre duas varreduras.
CREATE OR REPLACE FUNCTION evento_encerrar_minimo() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
  IF TG_OP = 'DELETE' OR NEW.minimo <= 0 OR NEW.atual >= NEW.minimo THEN
    DELETE FROM evento_marcas WHERE tenant_id = OLD.tenant_id AND chave = evento_chave_minimo(OLD.item_id, OLD.loja_id);
    IF TG_OP = 'UPDATE' THEN
      NEW.minimo_recuperado_em := clock_timestamp();
    END IF;
  END IF;
  IF TG_OP = 'DELETE' THEN
    RETURN OLD;
  END IF;
  RETURN NEW;
END;
$$;

-- A rotina diária só descobre quais empresas ainda não rodaram hoje sob nitrous_sys.
DO $$
BEGIN
  IF NOT EXISTS (SELECT 1 FROM pg_trigger WHERE tgrelid = 'item_lojas'::regclass AND tgname = 'evento_encerrar_minimo') THEN
    CREATE TRIGGER evento_encerrar_minimo
    BEFORE UPDATE OF atual, minimo OR DELETE ON item_lojas
    FOR EACH ROW WHEN (OLD.minimo > 0 AND OLD.atual < OLD.minimo)
    EXECUTE FUNCTION evento_encerrar_minimo();
  END IF;

  IF NOT has_column_privilege('nitrous_sys', 'tenants', 'id', 'SELECT') THEN
    GRANT SELECT (id) ON tenants TO nitrous_sys;
  END IF;
  IF NOT EXISTS (SELECT 1 FROM pg_policy WHERE polrelid = 'tenants'::regclass AND polname = 'sys_listar') THEN
    CREATE POLICY sys_listar ON tenants FOR SELECT TO nitrous_sys USING (true);
  END IF;
  IF NOT has_column_privilege('nitrous_sys', 'eventos_tempo', 'tenant_id', 'SELECT')
     OR NOT has_column_privilege('nitrous_sys', 'eventos_tempo', 'ultima_rodada', 'SELECT')
     OR NOT has_column_privilege('nitrous_sys', 'eventos_tempo', 'dias_pendentes', 'SELECT') THEN
    GRANT SELECT (tenant_id, ultima_rodada, dias_pendentes) ON eventos_tempo TO nitrous_sys;
  END IF;
  IF NOT EXISTS (SELECT 1 FROM pg_policy WHERE polrelid = 'eventos_tempo'::regclass AND polname = 'sys_listar') THEN
    CREATE POLICY sys_listar ON eventos_tempo FOR SELECT TO nitrous_sys USING (true);
  END IF;
END;
$$;

SELECT app_fk_tenant();
COMMIT;
-- +goose StatementEnd

-- +goose Down
DROP POLICY IF EXISTS sys_listar ON tenants;
REVOKE SELECT (id) ON tenants FROM nitrous_sys;
DROP TRIGGER IF EXISTS evento_encerrar_minimo ON item_lojas;
DROP FUNCTION IF EXISTS evento_encerrar_minimo();
ALTER TABLE item_lojas DROP COLUMN IF EXISTS minimo_recuperado_em;
DROP FUNCTION IF EXISTS evento_chave_minimo(uuid, uuid);
DROP INDEX CONCURRENTLY IF EXISTS item_lojas_eventos_tempo;
DROP INDEX CONCURRENTLY IF EXISTS certificados_eventos_tempo;
DROP INDEX CONCURRENTLY IF EXISTS lancamentos_eventos_tempo;
DROP INDEX CONCURRENTLY IF EXISTS eventos_minimo_historico;
DROP TABLE IF EXISTS evento_marcas, eventos_tempo;
