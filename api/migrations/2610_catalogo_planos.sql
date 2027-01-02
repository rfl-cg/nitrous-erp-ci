-- SAAS-01A: o catálogo passa a guardar preço, limites, serviços e o contrato congelado de cada empresa (docs/modulos/planos-cupons-contratacao.md).
-- Só acrescenta colunas e tabelas. As empresas que já existem continuam iguais: mesmo plano, mesma isenção de limites (sem_limites) e os mesmos
-- módulos devolvidos por app_plano_empresa(). Nada aqui bloqueia nem cobra.
-- +goose Up

-- As cargas abaixo escrevem em tabelas com FORCE RLS; o dono da migration pode não ignorar o RLS, então o FORCE sai durante a carga e volta.
ALTER TABLE plataforma_planos NO FORCE ROW LEVEL SECURITY;
ALTER TABLE plataforma_config NO FORCE ROW LEVEL SECURITY;

ALTER TABLE plataforma_planos
  ADD COLUMN preco_mensal            numeric CHECK (preco_mensal IS NULL OR (preco_mensal >= 0 AND preco_mensal <= 1000000)),
  ADD COLUMN preco_anual             numeric CHECK (preco_anual IS NULL OR (preco_anual >= 0 AND preco_anual <= 12000000)),
  ADD COLUMN max_notas_mes           integer CHECK (max_notas_mes IS NULL OR max_notas_mes >= 1),
  ADD COLUMN max_mensagens_mes       integer CHECK (max_mensagens_mes IS NULL OR max_mensagens_mes >= 1),
  ADD COLUMN max_ia_brl_mes          numeric CHECK (max_ia_brl_mes IS NULL OR (max_ia_brl_mes >= 0 AND max_ia_brl_mes <= 1000000)),
  -- guardado para o catálogo; nenhuma rotina confere o espaço ainda
  ADD COLUMN max_armazenamento_bytes bigint CHECK (max_armazenamento_bytes IS NULL OR max_armazenamento_bytes >= 1),
  ADD COLUMN destaque                boolean NOT NULL DEFAULT false,
  ADD COLUMN visivel_cadastro        boolean NOT NULL DEFAULT true,
  ADD COLUMN todos_servicos          boolean NOT NULL DEFAULT true;

-- Plano que já restringia módulos continua com a lista dele.
UPDATE plataforma_planos SET todos_servicos = false WHERE cardinality(modulos) > 0;

-- Nome único sem distinguir maiúsculas. Se já houver nomes repetidos, o índice fica para depois (o service confere os novos).
-- +goose StatementBegin
DO $$ BEGIN
  IF NOT EXISTS (SELECT 1 FROM plataforma_planos GROUP BY lower(btrim(nome)) HAVING count(*) > 1) THEN
    CREATE UNIQUE INDEX plataforma_planos_nome_uq ON plataforma_planos (lower(btrim(nome)));
  END IF;
END $$;
-- +goose StatementEnd

-- A mensalidade informada em «Custos» (JSON da configuração) passa para o catálogo. JSON ausente ou fora do formato: nada muda.
-- +goose StatementBegin
DO $$
DECLARE j jsonb;
BEGIN
  BEGIN
    SELECT valor::jsonb INTO j FROM plataforma_config WHERE chave = 'custos';
  EXCEPTION WHEN others THEN RETURN;
  END;
  IF jsonb_typeof(j -> 'planos_brl') IS DISTINCT FROM 'object' THEN RETURN; END IF;
  UPDATE plataforma_planos p SET preco_mensal = v.preco
  FROM (SELECT e.key AS codigo, CASE WHEN jsonb_typeof(e.value) = 'number' THEN (e.value #>> '{}')::numeric END AS preco
        FROM jsonb_each(j -> 'planos_brl') e) v
  WHERE p.codigo = v.codigo AND v.preco > 0 AND v.preco <= 1000000;
END $$;
-- +goose StatementEnd

ALTER TABLE plataforma_planos FORCE ROW LEVEL SECURITY;
ALTER TABLE plataforma_config FORCE ROW LEVEL SECURITY;
GRANT DELETE ON plataforma_planos TO nitrous_sys;

-- Serviços que um plano inclui (plataforma_planos.modulos guarda os códigos; todos_servicos = todos).
CREATE TABLE plataforma_servicos (
  codigo        text PRIMARY KEY CHECK (codigo ~ '^[a-z][a-z0-9_]{1,31}$'),
  nome          text NOT NULL CHECK (char_length(btrim(nome)) BETWEEN 2 AND 60),
  descricao     text NOT NULL DEFAULT '' CHECK (char_length(descricao) <= 300),
  preco_mensal  numeric CHECK (preco_mensal IS NULL OR (preco_mensal >= 0 AND preco_mensal <= 1000000)),
  ordem         integer NOT NULL DEFAULT 0,
  ativo         boolean NOT NULL DEFAULT true,
  depende       text[] NOT NULL DEFAULT '{}',
  atualizado_em timestamptz NOT NULL DEFAULT now()
);
-- antes do RLS: a proposta do plano (seção 2), sem preço
INSERT INTO plataforma_servicos (codigo, nome, descricao, ordem, depende) VALUES
  ('fiscal', 'Fiscal', 'Emissão de NF-e, NFC-e e NFS-e.', 1, '{}'),
  ('vendas_online', 'Vendas online', 'Loja virtual e canais de venda.', 2, '{}'),
  ('crm_rotas', 'CRM e rotas', 'Relacionamento com clientes e rotas de visita.', 3, '{}'),
  ('marketing', 'Marketing', 'Campanhas para os clientes.', 4, '{}'),
  ('whatsapp', 'WhatsApp', 'Atendimento e avisos pelo WhatsApp.', 5, '{}'),
  ('assistente_ia', 'Assistente de IA', 'Assistente que consulta e propõe ações no sistema.', 6, '{}'),
  ('contabilidade_sped', 'Contabilidade e SPED', 'Arquivos fiscais e acesso do contador.', 7, '{fiscal}'),
  ('agenda_equipe', 'Agenda da equipe', 'Compromissos e tarefas da equipe.', 8, '{}')
ON CONFLICT (codigo) DO NOTHING;

-- Contrato congelado: a empresa mantém o preço, os limites e os serviços de quando a mudança do plano valeu só para novos contratos.
-- NULL num limite do contrato = sem limite (não é «usar o do catálogo»). Só vale enquanto a empresa continua neste plano.
CREATE TABLE plataforma_contratos (
  empresa_id              uuid PRIMARY KEY,
  plano                   text NOT NULL REFERENCES plataforma_planos (codigo) ON DELETE CASCADE,
  preco_mensal            numeric,
  preco_anual             numeric,
  max_usuarios            integer,
  max_lojas               integer,
  max_notas_mes           integer,
  max_mensagens_mes       integer,
  max_ia_brl_mes          numeric,
  max_armazenamento_bytes bigint,
  todos_servicos          boolean NOT NULL,
  modulos                 text[] NOT NULL DEFAULT '{}',
  desde                   timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX plataforma_contratos_plano_idx ON plataforma_contratos (plano);

-- +goose StatementBegin
DO $$
DECLARE t text;
BEGIN
  FOREACH t IN ARRAY ARRAY['plataforma_servicos', 'plataforma_contratos'] LOOP
    EXECUTE format('REVOKE ALL ON %I FROM PUBLIC', t);
    IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'nitrous_app') THEN
      EXECUTE format('REVOKE ALL ON %I FROM nitrous_app', t);
    END IF;
    EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
    EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
    EXECUTE format('CREATE POLICY sys_console ON %I FOR ALL TO nitrous_sys USING (true) WITH CHECK (true)', t);
  END LOOP;
END $$;
-- +goose StatementEnd
GRANT SELECT, INSERT, UPDATE ON plataforma_servicos TO nitrous_sys;
GRANT SELECT, INSERT, UPDATE, DELETE ON plataforma_contratos TO nitrous_sys;
-- a função SECURITY DEFINER abaixo lê o contrato como dono
CREATE POLICY ler_contratos ON plataforma_contratos FOR SELECT TO CURRENT_USER USING (true);

-- O que vale para uma empresa: o contrato congelado do plano atual ou, sem ele, o catálogo. Base de app_plano_empresa() e da liberação
-- de serviços; só o console (nitrous_sys) e outras funções SECURITY DEFINER a executam.
-- +goose StatementBegin
CREATE FUNCTION app_contrato_empresa(p_empresa uuid) RETURNS TABLE (
  plano text, congelado boolean, preco_mensal numeric, preco_anual numeric, max_usuarios integer, max_lojas integer, max_notas_mes integer,
  max_mensagens_mes integer, max_ia_brl_mes numeric, max_armazenamento_bytes bigint, todos_servicos boolean, modulos text[])
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = public, pg_temp AS $$
  SELECT t.plano, c.empresa_id IS NOT NULL,
         CASE WHEN c.empresa_id IS NULL THEN p.preco_mensal ELSE c.preco_mensal END,
         CASE WHEN c.empresa_id IS NULL THEN p.preco_anual ELSE c.preco_anual END,
         CASE WHEN c.empresa_id IS NULL THEN p.max_usuarios ELSE c.max_usuarios END,
         CASE WHEN c.empresa_id IS NULL THEN p.max_lojas ELSE c.max_lojas END,
         CASE WHEN c.empresa_id IS NULL THEN p.max_notas_mes ELSE c.max_notas_mes END,
         CASE WHEN c.empresa_id IS NULL THEN p.max_mensagens_mes ELSE c.max_mensagens_mes END,
         CASE WHEN c.empresa_id IS NULL THEN p.max_ia_brl_mes ELSE c.max_ia_brl_mes END,
         CASE WHEN c.empresa_id IS NULL THEN p.max_armazenamento_bytes ELSE c.max_armazenamento_bytes END,
         coalesce(CASE WHEN c.empresa_id IS NULL THEN p.todos_servicos ELSE c.todos_servicos END, true),
         coalesce(CASE WHEN c.empresa_id IS NULL THEN p.modulos ELSE c.modulos END, '{}')
  FROM tenants t
  LEFT JOIN plataforma_planos p ON p.codigo = t.plano
  LEFT JOIN plataforma_contratos c ON c.empresa_id = t.id AND c.plano = t.plano
  WHERE t.id = p_empresa
$$;
-- +goose StatementEnd

-- Mesma assinatura da 1472: passa a respeitar o contrato congelado.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app_plano_empresa() RETURNS TABLE (situacao text, plano text, plano_nome text, teste_ate timestamptz, max_usuarios integer, max_lojas integer, modulos text[], cobranca_status text)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = public, pg_temp AS $$
  SELECT t.situacao, t.plano, coalesce(p.nome, t.plano), t.teste_ate,
         CASE WHEN NOT t.sem_limites THEN c.max_usuarios END, CASE WHEN NOT t.sem_limites THEN c.max_lojas END,
         CASE WHEN c.todos_servicos THEN '{}' ELSE c.modulos END, t.cobranca_status
  FROM tenants t
  LEFT JOIN plataforma_planos p ON p.codigo = t.plano
  CROSS JOIN LATERAL app_contrato_empresa(t.id) c
  WHERE t.id = app_tenant()
$$;
-- +goose StatementEnd

-- Transferência de plano (exclusão do plano): muda SÓ o plano. Não usa app_console_tenant_atualizar, que encerra a isenção de limites.
-- +goose StatementBegin
CREATE FUNCTION app_console_tenant_transferir_plano(p_id uuid, p_plano text) RETURNS void
LANGUAGE sql VOLATILE SECURITY DEFINER SET search_path = public, pg_temp AS $$
  UPDATE tenants SET plano = p_plano WHERE id = p_id
$$;
-- +goose StatementEnd

-- A isenção de cada empresa (sem_limites) para a prévia do console: app_console_tenants() não a devolve.
-- +goose StatementBegin
CREATE FUNCTION app_console_tenants_isentas() RETURNS TABLE (id uuid)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = public, pg_temp AS $$
  SELECT t.id FROM tenants t WHERE t.sem_limites
$$;
-- +goose StatementEnd

-- A criação de empresa pelo console confere o plano dentro da própria transação (papel da aplicação): só diz se o código está ativo.
-- +goose StatementBegin
CREATE FUNCTION app_plano_disponivel(p_codigo text) RETURNS boolean
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = public, pg_temp AS $$
  SELECT EXISTS (SELECT 1 FROM plataforma_planos WHERE codigo = p_codigo AND ativo)
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION app_plano_disponivel(text) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app_plano_disponivel(text) TO nitrous_app, nitrous_sys;

REVOKE ALL ON FUNCTION app_contrato_empresa(uuid), app_console_tenant_transferir_plano(uuid, text), app_console_tenants_isentas() FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app_contrato_empresa(uuid), app_console_tenant_transferir_plano(uuid, text), app_console_tenants_isentas() TO nitrous_sys;

SELECT app_fk_tenant();

-- +goose Down
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app_plano_empresa() RETURNS TABLE (situacao text, plano text, plano_nome text, teste_ate timestamptz, max_usuarios integer, max_lojas integer, modulos text[], cobranca_status text)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = public, pg_temp AS $$
  SELECT t.situacao, t.plano, coalesce(p.nome, t.plano), t.teste_ate,
         CASE WHEN NOT t.sem_limites THEN p.max_usuarios END, CASE WHEN NOT t.sem_limites THEN p.max_lojas END,
         coalesce(p.modulos, '{}'), t.cobranca_status
  FROM tenants t LEFT JOIN plataforma_planos p ON p.codigo = t.plano WHERE t.id = app_tenant()
$$;
-- +goose StatementEnd
DROP FUNCTION app_plano_disponivel(text), app_console_tenants_isentas(), app_console_tenant_transferir_plano(uuid, text), app_contrato_empresa(uuid);
DROP TABLE plataforma_contratos, plataforma_servicos;
DROP INDEX IF EXISTS plataforma_planos_nome_uq;
REVOKE DELETE ON plataforma_planos FROM nitrous_sys;
ALTER TABLE plataforma_planos
  DROP COLUMN preco_mensal, DROP COLUMN preco_anual, DROP COLUMN max_notas_mes, DROP COLUMN max_mensagens_mes, DROP COLUMN max_ia_brl_mes,
  DROP COLUMN max_armazenamento_bytes, DROP COLUMN destaque, DROP COLUMN visivel_cadastro, DROP COLUMN todos_servicos;
