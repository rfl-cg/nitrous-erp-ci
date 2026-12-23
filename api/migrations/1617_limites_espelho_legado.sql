-- +goose Up
-- PERM-08 (docs/modulos/permissoes-v2.md §10.4 e §25.2): o desconto máximo do funcionário (funcionarios.desconto_max_pct) e a alçada
-- (alcada_regras) passam a ter um espelho em `limites` (origem = 'legado'), preenchido agora e mantido por gatilho por uma versão: quem grava
-- pelas telas de hoje continua gravando nas colunas de hoje, e o espelho acompanha (escrita dupla). Em compat o sistema lê só as colunas de
-- hoje (regra 11); em «ativo» lê o espelho junto com os limites novos. As colunas nunca são apagadas nesta versão (Down restaura).
--
-- Chaves: desconto_max_pct → vendas.desconto_pedido_pct (pessoa, «valor», livre_ate = o valor; 100 ou vazio = sem limite = sem linha);
-- alçada de compra → compras.valor; de pagamento → financeiro.pagamento_valor; de venda → vendas.alcada_valor e vendas.alcada_desconto_pct
-- (empresa ou loja, «padrao»). Regra desligada ou régua vazia vira linha com livre_ate nulo: a regra da loja vale mais que a da empresa
-- mesmo desligada (como regraLer faz hoje), e «sem limite» explícito não herda a da empresa.
--
-- As funções são SECURITY DEFINER com search_path fixo (como as da 1600): o gatilho nunca falha por causa do RLS de quem escreve.

-- +goose StatementBegin
CREATE FUNCTION app_limite_espelhar_desconto(t uuid, u uuid) RETURNS void LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp AS $$
DECLARE v numeric;
BEGIN
  SELECT f.desconto_max_pct INTO v FROM funcionarios f WHERE f.tenant_id = t AND f.user_id = u AND f.deleted_at IS NULL ORDER BY f.id LIMIT 1;
  IF v IS NULL OR v >= 100 THEN
    DELETE FROM limites WHERE tenant_id = t AND sujeito_tipo = 'usuario' AND sujeito_id = u AND chave = 'vendas.desconto_pedido_pct' AND papel_regra = 'valor' AND origem = 'legado';
  ELSE
    INSERT INTO limites (tenant_id, sujeito_tipo, sujeito_id, chave, papel_regra, livre_ate, origem)
    VALUES (t, 'usuario', u, 'vendas.desconto_pedido_pct', 'valor', v, 'legado')
    ON CONFLICT (tenant_id, sujeito_tipo, sujeito_id, chave, papel_regra)
    DO UPDATE SET livre_ate = EXCLUDED.livre_ate, origem = 'legado', atualizado_em = now();
  END IF;
END $$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE FUNCTION app_limite_espelhar_alcada(t uuid, tipo text, loja uuid, limite numeric, desconto numeric, ativa boolean) RETURNS void
LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp AS $$
DECLARE
  sujeito text := CASE WHEN loja IS NULL THEN 'empresa' ELSE 'loja' END;
  sid uuid := coalesce(loja, t);
BEGIN
  INSERT INTO limites (tenant_id, sujeito_tipo, sujeito_id, chave, papel_regra, livre_ate, origem)
  VALUES (t, sujeito, sid, CASE tipo WHEN 'compra' THEN 'compras.valor' WHEN 'pagamento' THEN 'financeiro.pagamento_valor' ELSE 'vendas.alcada_valor' END,
          'padrao', CASE WHEN ativa THEN limite END, 'legado')
  ON CONFLICT (tenant_id, sujeito_tipo, sujeito_id, chave, papel_regra)
  DO UPDATE SET livre_ate = EXCLUDED.livre_ate, origem = 'legado', atualizado_em = now();
  IF tipo = 'venda' THEN
    INSERT INTO limites (tenant_id, sujeito_tipo, sujeito_id, chave, papel_regra, livre_ate, origem)
    VALUES (t, sujeito, sid, 'vendas.alcada_desconto_pct', 'padrao', CASE WHEN ativa THEN desconto END, 'legado')
    ON CONFLICT (tenant_id, sujeito_tipo, sujeito_id, chave, papel_regra)
    DO UPDATE SET livre_ate = EXCLUDED.livre_ate, origem = 'legado', atualizado_em = now();
  END IF;
END $$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE FUNCTION app_limite_apagar_alcada(t uuid, tipo text, loja uuid) RETURNS void LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp AS $$
BEGIN
  DELETE FROM limites WHERE tenant_id = t AND origem = 'legado' AND papel_regra = 'padrao'
    AND sujeito_tipo = CASE WHEN loja IS NULL THEN 'empresa' ELSE 'loja' END AND sujeito_id = coalesce(loja, t)
    AND chave = ANY (CASE tipo WHEN 'compra' THEN ARRAY['compras.valor'] WHEN 'pagamento' THEN ARRAY['financeiro.pagamento_valor']
                               ELSE ARRAY['vendas.alcada_valor', 'vendas.alcada_desconto_pct'] END);
END $$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE FUNCTION app_limite_gatilho_funcionarios() RETURNS trigger LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp AS $$
BEGIN
  IF TG_OP <> 'INSERT' THEN
    IF OLD.user_id IS NOT NULL THEN
      PERFORM app_limite_espelhar_desconto(OLD.tenant_id, OLD.user_id);
    END IF;
  END IF;
  IF TG_OP <> 'DELETE' THEN
    IF NEW.user_id IS NOT NULL THEN
      PERFORM app_limite_espelhar_desconto(NEW.tenant_id, NEW.user_id);
    END IF;
  END IF;
  RETURN NULL;
END $$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE FUNCTION app_limite_gatilho_alcada() RETURNS trigger LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp AS $$
BEGIN
  IF TG_OP = 'DELETE' THEN
    PERFORM app_limite_apagar_alcada(OLD.tenant_id, OLD.tipo, OLD.loja_id);
    RETURN NULL;
  END IF;
  IF TG_OP = 'UPDATE' THEN
    IF OLD.tipo IS DISTINCT FROM NEW.tipo OR OLD.loja_id IS DISTINCT FROM NEW.loja_id THEN
      PERFORM app_limite_apagar_alcada(OLD.tenant_id, OLD.tipo, OLD.loja_id);
    END IF;
  END IF;
  PERFORM app_limite_espelhar_alcada(NEW.tenant_id, NEW.tipo, NEW.loja_id, NEW.limite, NEW.limite_desconto, NEW.ativo);
  RETURN NULL;
END $$;
-- +goose StatementEnd

CREATE TRIGGER funcionarios_limite_espelho AFTER INSERT OR DELETE OR UPDATE OF desconto_max_pct, user_id, deleted_at ON funcionarios
  FOR EACH ROW EXECUTE FUNCTION app_limite_gatilho_funcionarios();
CREATE TRIGGER alcada_regras_limite_espelho AFTER INSERT OR DELETE OR UPDATE ON alcada_regras
  FOR EACH ROW EXECUTE FUNCTION app_limite_gatilho_alcada();

-- Preenchimento (idempotente: rodar de novo regrava as mesmas linhas, nunca duplica).
SELECT app_limite_espelhar_desconto(f.tenant_id, f.user_id) FROM (SELECT DISTINCT tenant_id, user_id FROM funcionarios WHERE user_id IS NOT NULL) f;
SELECT app_limite_espelhar_alcada(r.tenant_id, r.tipo, r.loja_id, r.limite, r.limite_desconto, r.ativo) FROM alcada_regras r;

-- +goose Down
DROP TRIGGER alcada_regras_limite_espelho ON alcada_regras;
DROP TRIGGER funcionarios_limite_espelho ON funcionarios;
DROP FUNCTION app_limite_gatilho_alcada();
DROP FUNCTION app_limite_gatilho_funcionarios();
DROP FUNCTION app_limite_apagar_alcada(uuid, text, uuid);
DROP FUNCTION app_limite_espelhar_alcada(uuid, text, uuid, numeric, numeric, boolean);
DROP FUNCTION app_limite_espelhar_desconto(uuid, uuid);
DELETE FROM limites WHERE origem = 'legado';
