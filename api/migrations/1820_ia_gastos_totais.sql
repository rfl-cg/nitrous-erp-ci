-- IA-RESERVA-PERF: a reserva de gasto de IA somava as linhas do mês inteiro de ia_gastos (50 mil linhas: ~25 ms no p95, meta de 3 ms).
-- ia_gastos_totais guarda o total LIQUIDADO por dia (de São Paulo) e por teto: empresa, origem, pessoa e grupo. As reservas em aberto
-- continuam lidas do razão (são poucas e vencem em 10 minutos), na MESMA instrução que lê os totais.
-- Gatilhos de STATEMENT com tabelas de transição (como em 1530_resumo_vendas_dia) mantêm a tabela na mesma transação de qualquer
-- escrita em ia_gastos; o mês é a soma dos seus dias (no máximo 31 linhas por teto).
-- ATENÇÃO, expurgo futuro de ia_gastos (retenção, apagar empresa): os totais acompanham o razão. Um DELETE os subtrai (apague o razão
-- antes dos totais); TRUNCATE NÃO dispara os gatilhos, então quem truncar ia_gastos tem de limpar ia_gastos_totais junto.
-- +goose Up
CREATE TABLE ia_gastos_totais (
  tenant_id      uuid NOT NULL REFERENCES tenants(id),
  dimensao       text NOT NULL CHECK (dimensao IN ('empresa', 'origem', 'usuario', 'grupo')),
  chave          text NOT NULL, -- '' (empresa), a origem, o id da pessoa ou o id do grupo
  dia            date NOT NULL,
  custo_microusd bigint NOT NULL DEFAULT 0,
  PRIMARY KEY (tenant_id, dimensao, chave, dia)
);
ALTER TABLE ia_gastos_totais ENABLE ROW LEVEL SECURITY;
ALTER TABLE ia_gastos_totais FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON ia_gastos_totais USING (tenant_id = app_tenant()) WITH CHECK (tenant_id = app_tenant());

SELECT app_fk_tenant();

-- O app só LÊ os totais: quem escreve são os gatilhos (SECURITY DEFINER, empresa tirada da própria linha do razão, que passou pela RLS).
-- +goose StatementBegin
DO $$
BEGIN
  IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'nitrous_app') THEN
    REVOKE INSERT, UPDATE, DELETE, TRUNCATE ON ia_gastos_totais FROM nitrous_app;
  END IF;
END $$;
-- +goose StatementEnd

CREATE INDEX ia_gastos_reservados ON ia_gastos (tenant_id, created_at) WHERE estado = 'reservado';

-- Tira o que saiu e soma o que entrou (só o liquidado conta). ORDER BY: duas transações travam as linhas na mesma ordem.
-- +goose StatementBegin
CREATE FUNCTION app_ia_gastos_somar(saiu ia_gastos[], entrou ia_gastos[]) RETURNS void
LANGUAGE sql SECURITY DEFINER SET search_path = public, pg_temp AS $$
  INSERT INTO ia_gastos_totais AS t (tenant_id, dimensao, chave, dia, custo_microusd)
  SELECT x.tenant_id, d.dimensao, d.chave, x.dia, sum(x.custo)::bigint
    FROM (SELECT g.tenant_id, g.dia, g.origem, g.usuario_id, g.grupos, -g.custo_microusd AS custo FROM unnest(saiu) g WHERE g.estado = 'liquidado'
          UNION ALL
          SELECT g.tenant_id, g.dia, g.origem, g.usuario_id, g.grupos, g.custo_microusd FROM unnest(entrou) g WHERE g.estado = 'liquidado') x
   CROSS JOIN LATERAL (
     SELECT 'empresa' AS dimensao, '' AS chave
     UNION SELECT 'origem', x.origem
     UNION SELECT 'usuario', x.usuario_id::text WHERE x.usuario_id IS NOT NULL
     UNION SELECT 'grupo', g::text FROM unnest(x.grupos) g) d
   GROUP BY 1, 2, 3, 4 HAVING sum(x.custo) <> 0 ORDER BY 1, 2, 3, 4
  ON CONFLICT (tenant_id, dimensao, chave, dia) DO UPDATE SET custo_microusd = t.custo_microusd + EXCLUDED.custo_microusd
$$;

CREATE FUNCTION app_ia_gastos_totais() RETURNS trigger LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp AS $$
BEGIN
  IF TG_OP = 'INSERT' THEN
    -- a reserva (o caminho quente) não soma nada: sai antes de chamar a função
    IF EXISTS (SELECT 1 FROM novas WHERE estado = 'liquidado') THEN
      PERFORM app_ia_gastos_somar('{}', ARRAY(SELECT n::ia_gastos FROM novas n WHERE n.estado = 'liquidado'));
    END IF;
  ELSIF TG_OP = 'UPDATE' THEN
    PERFORM app_ia_gastos_somar(ARRAY(SELECT v::ia_gastos FROM velhas v WHERE v.estado = 'liquidado'),
                                ARRAY(SELECT n::ia_gastos FROM novas n WHERE n.estado = 'liquidado'));
  ELSIF EXISTS (SELECT 1 FROM velhas WHERE estado = 'liquidado') THEN -- cancelar apaga só reserva: nada a tirar
    PERFORM app_ia_gastos_somar(ARRAY(SELECT v::ia_gastos FROM velhas v WHERE v.estado = 'liquidado'), '{}');
  END IF;
  RETURN NULL;
END $$;
-- +goose StatementEnd
-- Com SECURITY DEFINER, uma chamada direta do app poderia mexer nos totais de outra empresa; os gatilhos não exigem EXECUTE de quem escreve.
REVOKE EXECUTE ON FUNCTION app_ia_gastos_somar(ia_gastos[], ia_gastos[]) FROM PUBLIC;

-- Criar o gatilho trava as escritas em ia_gastos até o fim da migration: o preenchimento abaixo não perde nem conta linha duas vezes.
CREATE TRIGGER ia_gastos_totais_i AFTER INSERT ON ia_gastos REFERENCING NEW TABLE AS novas FOR EACH STATEMENT EXECUTE FUNCTION app_ia_gastos_totais();
CREATE TRIGGER ia_gastos_totais_u AFTER UPDATE ON ia_gastos REFERENCING OLD TABLE AS velhas NEW TABLE AS novas FOR EACH STATEMENT EXECUTE FUNCTION app_ia_gastos_totais();
CREATE TRIGGER ia_gastos_totais_d AFTER DELETE ON ia_gastos REFERENCING OLD TABLE AS velhas FOR EACH STATEMENT EXECUTE FUNCTION app_ia_gastos_totais();

SELECT app_ia_gastos_somar('{}', ARRAY(SELECT g FROM ia_gastos g WHERE g.estado = 'liquidado'));

-- +goose Down
DROP TRIGGER ia_gastos_totais_i ON ia_gastos;
DROP TRIGGER ia_gastos_totais_u ON ia_gastos;
DROP TRIGGER ia_gastos_totais_d ON ia_gastos;
DROP FUNCTION app_ia_gastos_totais(), app_ia_gastos_somar(ia_gastos[], ia_gastos[]);
DROP INDEX ia_gastos_reservados;
DROP TABLE ia_gastos_totais;
