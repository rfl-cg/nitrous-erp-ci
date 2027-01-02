-- SAAS-06 (72A): motor de cobrança das mensalidades do Nitrous com o Asaas. Nada é cobrado por esta migration: nenhuma empresa ganha
-- assinatura (R2) e a cobrança nasce desligada (NITROUS_COBRANCA vazio).
--
-- As três tabelas são da PLATAFORMA (empresa_id, sem tenant_id), fechadas ao nitrous_app: a empresa lê o que é dela pelas funções
-- app_mensalidade_*() (SECURITY DEFINER filtradas por app_tenant()) e grava só pelos services. Fatura e aviso não se apagam.
-- Nenhum dado de cartão existe aqui: o pagamento acontece na página do Asaas.
-- +goose Up

CREATE TABLE plataforma_assinaturas (
  empresa_id          uuid PRIMARY KEY,
  ciclo               text NOT NULL CHECK (ciclo IN ('mensal', 'anual')),
  plano               text NOT NULL,
  -- preço do plano por ciclo, congelado na contratação (R6); os adicionais vão à parte
  valor               numeric(12,2) NOT NULL CHECK (valor >= 0),
  adicionais          jsonb NOT NULL DEFAULT '[]',   -- [{"servico","nome","valor"}], valor por ciclo
  estado              text NOT NULL DEFAULT 'aguardando' CHECK (estado IN ('aguardando', 'ativa', 'cancelada')),
  cliente_externo     text UNIQUE,                   -- cliente no Asaas (R23: um por empresa)
  inicio_periodo      date,                          -- último período faturado (base do proporcional, R14)
  dia_ciclo           integer NOT NULL DEFAULT 1 CHECK (dia_ciclo BETWEEN 1 AND 31), -- dia âncora: 31/01 → 28/02 → 31/03
  proximo_vencimento  date,
  pago_ate            date,
  atraso_desde        date,                          -- vencimento mais antigo ainda em aberto e já passado
  restrita_desde      timestamptz,                   -- somente consulta por atraso ou fim do cancelamento (R10)
  restricao_motivo    text CHECK (restricao_motivo IN ('atraso', 'cancelamento')),
  cancela_no_fim      boolean NOT NULL DEFAULT false,
  cancelada_em        timestamptz,
  cancelamento_motivo text NOT NULL DEFAULT '' CHECK (char_length(cancelamento_motivo) <= 500),
  mudanca             jsonb,                         -- mudança agendada para a renovação (R15)
  -- desconto dado pelo dono no console; os cupons continuam em plataforma_cupom_usos
  desconto_percentual numeric CHECK (desconto_percentual > 0 AND desconto_percentual <= 100),
  desconto_valor      numeric(12,2) CHECK (desconto_valor > 0),
  desconto_ate        date,
  termos_versao       integer,
  contratada_em       timestamptz NOT NULL DEFAULT now(),
  contratada_por      uuid,
  versao              integer NOT NULL DEFAULT 1,
  atualizada_em       timestamptz NOT NULL DEFAULT now(),
  CHECK ((restrita_desde IS NULL) = (restricao_motivo IS NULL))
);
CREATE INDEX plataforma_assinaturas_restritas_idx ON plataforma_assinaturas (empresa_id) WHERE restrita_desde IS NOT NULL;

CREATE TABLE plataforma_faturas (
  id                uuid PRIMARY KEY,                -- é a externalReference no Asaas (R23)
  empresa_id        uuid NOT NULL,
  tipo              text NOT NULL CHECK (tipo IN ('mensalidade', 'proporcional', 'avulsa')),
  competencia       date NOT NULL,                   -- início do período cobrado (no proporcional, o dia da ampliação)
  periodo_fim       date,
  descricao         text NOT NULL DEFAULT '' CHECK (char_length(descricao) <= 200),
  valor_cheio       numeric(12,2) NOT NULL CHECK (valor_cheio >= 0),
  desconto          numeric(12,2) NOT NULL DEFAULT 0 CHECK (desconto >= 0),
  valor             numeric(12,2) NOT NULL CHECK (valor >= 0),
  vencimento        date NOT NULL,
  estado            text NOT NULL CHECK (estado IN ('a_enviar', 'aberta', 'paga', 'vencida', 'cancelada', 'estornada', 'isenta', 'contestada')),
  pagamento_externo text UNIQUE,
  link              text NOT NULL DEFAULT '',        -- invoiceUrl (só https://*.asaas.com)
  link_boleto       text NOT NULL DEFAULT '',
  forma             text NOT NULL DEFAULT '',        -- billingType informado pelo Asaas depois do pagamento
  pago_em           timestamptz,
  estornado         numeric(12,2) NOT NULL DEFAULT 0 CHECK (estornado >= 0),
  estorno_pendente  numeric(12,2) NOT NULL DEFAULT 0 CHECK (estorno_pendente >= 0), -- pedido e ainda sem DONE (R19)
  estorno_url       text NOT NULL DEFAULT '',        -- boleto: onde o pagador informa a conta
  cupom_id          uuid,                            -- uso de cupom que deu o desconto
  avisos            jsonb NOT NULL DEFAULT '{}',     -- passos da régua já enviados: {"antes": "...", "vencimento": "..."}
  divergencia       text NOT NULL DEFAULT '',        -- diferença achada na conciliação, ainda não revista (R24)
  divergencia_em    timestamptz,
  -- nota fiscal da mensalidade (72D); a nota é da empresa emissora do dono, sem FK
  nota_id           uuid,
  nota_situacao     text NOT NULL DEFAULT '' CHECK (nota_situacao IN ('', 'pendente', 'rascunho', 'emitida', 'erro')),
  nota_motivo       text NOT NULL DEFAULT '' CHECK (char_length(nota_motivo) <= 300),
  versao            integer NOT NULL DEFAULT 1,
  criada_em         timestamptz NOT NULL DEFAULT now(),
  atualizada_em     timestamptz NOT NULL DEFAULT now()
);
-- R23: uma mensalidade por empresa e competência. A cancelada sai da conta (para a fatura ser refeita); a proporcional é protegida pela
-- trava da assinatura e a avulsa é decisão do dono.
CREATE UNIQUE INDEX plataforma_faturas_competencia_uq ON plataforma_faturas (empresa_id, competencia, tipo) WHERE estado <> 'cancelada' AND tipo = 'mensalidade';
CREATE INDEX plataforma_faturas_empresa_idx ON plataforma_faturas (empresa_id, vencimento DESC, id);
CREATE INDEX plataforma_faturas_abertas_idx ON plataforma_faturas (vencimento) WHERE estado IN ('a_enviar', 'aberta', 'vencida');

CREATE TABLE plataforma_cobranca_eventos (
  id             text PRIMARY KEY CHECK (char_length(id) BETWEEN 1 AND 120), -- id do evento no Asaas (R21)
  tipo           text NOT NULL CHECK (char_length(tipo) <= 80),
  cobranca       text NOT NULL DEFAULT '' CHECK (char_length(cobranca) <= 120),
  criado_externo timestamptz,
  recebido_em    timestamptz NOT NULL DEFAULT now(),
  estado         text NOT NULL DEFAULT 'recebido' CHECK (estado IN ('recebido', 'processado', 'ignorado', 'erro')),
  tentativas     integer NOT NULL DEFAULT 0,
  erro           text NOT NULL DEFAULT '' CHECK (char_length(erro) <= 60), -- código, nunca corpo
  origem         text NOT NULL DEFAULT ''            -- rede de onde veio, mascarada
);
CREATE INDEX plataforma_cobranca_eventos_pendentes_idx ON plataforma_cobranca_eventos (recebido_em) WHERE estado IN ('recebido', 'erro');

-- +goose StatementBegin
DO $$
DECLARE t text;
BEGIN
  FOREACH t IN ARRAY ARRAY['plataforma_assinaturas', 'plataforma_faturas', 'plataforma_cobranca_eventos'] LOOP
    EXECUTE format('REVOKE ALL ON %I FROM PUBLIC', t);
    IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'nitrous_app') THEN
      EXECUTE format('REVOKE ALL ON %I FROM nitrous_app', t);
    END IF;
    EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
    EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
    EXECUTE format('CREATE POLICY sys_console ON %I FOR ALL TO nitrous_sys USING (true) WITH CHECK (true)', t);
    -- as funções SECURITY DEFINER abaixo leem como dono (FORCE RLS vale para o dono também)
    EXECUTE format('CREATE POLICY ler_mensalidade ON %I FOR SELECT TO CURRENT_USER USING (true)', t);
  END LOOP;
END $$;
-- +goose StatementEnd
GRANT SELECT, INSERT, UPDATE ON plataforma_assinaturas, plataforma_faturas, plataforma_cobranca_eventos TO nitrous_sys;

-- O que a empresa lê da própria assinatura (sem o cliente do Asaas nem as anotações do dono).
-- +goose StatementBegin
CREATE FUNCTION app_mensalidade_assinatura() RETURNS TABLE (
  ciclo text, plano text, valor numeric, adicionais jsonb, estado text, proximo_vencimento date, pago_ate date, atraso_desde date,
  restrita_desde timestamptz, restricao_motivo text, cancela_no_fim boolean, cancelada_em timestamptz, mudanca jsonb, termos_versao integer, versao integer)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = public, pg_temp AS $$
  SELECT a.ciclo, a.plano, a.valor, a.adicionais, a.estado, a.proximo_vencimento, a.pago_ate, a.atraso_desde,
         a.restrita_desde, a.restricao_motivo, a.cancela_no_fim, a.cancelada_em, a.mudanca, a.termos_versao, a.versao
  FROM plataforma_assinaturas a WHERE a.empresa_id = app_tenant()
$$;
-- +goose StatementEnd

-- As faturas da empresa da sessão. A «a_enviar» ainda não existe para quem paga.
-- +goose StatementBegin
CREATE FUNCTION app_mensalidade_faturas() RETURNS TABLE (
  id uuid, tipo text, competencia date, periodo_fim date, descricao text, valor_cheio numeric, desconto numeric, valor numeric,
  vencimento date, estado text, link text, link_boleto text, forma text, pago_em timestamptz, estornado numeric, estorno_url text,
  nota_id uuid, nota_situacao text, criada_em timestamptz)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = public, pg_temp AS $$
  SELECT f.id, f.tipo, f.competencia, f.periodo_fim, f.descricao, f.valor_cheio, f.desconto, f.valor, f.vencimento, f.estado, f.link,
         f.link_boleto, f.forma, f.pago_em, f.estornado, f.estorno_url, f.nota_id, f.nota_situacao, f.criada_em
  FROM plataforma_faturas f WHERE f.empresa_id = app_tenant() AND f.estado <> 'a_enviar'
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION app_mensalidade_assinatura(), app_mensalidade_faturas() FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app_mensalidade_assinatura(), app_mensalidade_faturas() TO nitrous_app, nitrous_sys;

-- A situação de cobrança da empresa (R13): só o motor grava. Ativar continua sendo app_console_tenant_atualizar.
-- +goose StatementBegin
CREATE FUNCTION app_console_tenant_cobranca(p_id uuid, p_status text) RETURNS void
LANGUAGE sql VOLATILE SECURITY DEFINER SET search_path = public, pg_temp AS $$
  UPDATE tenants SET cobranca_status = p_status WHERE id = p_id
$$;
-- +goose StatementEnd

-- R3: a empresa não paga quando não tem limites ou quando tem um usuário que administra o produto (empresas do dono). A liberação manual
-- de todos os serviços é conferida pelo service.
-- +goose StatementBegin
CREATE FUNCTION app_console_tenant_isento(p_id uuid, p_emails text[]) RETURNS boolean
LANGUAGE plpgsql VOLATILE SECURITY DEFINER SET search_path = public, pg_temp AS $$
DECLARE
  anterior text := current_setting('app.tenant_id', true);
  r        boolean;
BEGIN
  PERFORM set_config('app.tenant_id', p_id::text, true);
  SELECT coalesce((SELECT sem_limites FROM tenants WHERE id = p_id), false)
      OR EXISTS (SELECT 1 FROM users WHERE tenant_id = p_id AND lower(email) = ANY (p_emails))
    INTO r;
  PERFORM set_config('app.tenant_id', coalesce(anterior, ''), true);
  RETURN r;
END
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION app_console_tenant_cobranca(uuid, text), app_console_tenant_isento(uuid, text[]) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app_console_tenant_cobranca(uuid, text), app_console_tenant_isento(uuid, text[]) TO nitrous_sys;

SELECT app_fk_tenant();

-- +goose Down
DROP FUNCTION app_console_tenant_isento(uuid, text[]), app_console_tenant_cobranca(uuid, text), app_mensalidade_faturas(), app_mensalidade_assinatura();
DROP TABLE plataforma_cobranca_eventos, plataforma_faturas, plataforma_assinaturas;
