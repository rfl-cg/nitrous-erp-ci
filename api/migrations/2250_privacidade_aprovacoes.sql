-- +goose Up
SET LOCAL lock_timeout = '10s';

-- lgpd-59: a anonimização (LGPD) alcança o módulo de aprovações. O texto do pedido e da alteração guardada leva o nome do cliente ou do
-- fornecedor; «pessoa_id» diz de quem é esse nome e «pessoa_antes_id», na troca, de quem é o nome que saiu. O documento sozinho não
-- basta: depois de salva a troca, ele já não aponta para quem saiu, e antes de salva ainda não aponta para quem entra.
ALTER TABLE aprovacoes ADD COLUMN pessoa_id uuid REFERENCES pessoas(id), ADD COLUMN pessoa_antes_id uuid REFERENCES pessoas(id);
-- «id»: a rotina de retenção apaga por ele as alterações guardadas que venceram (as 72 horas para pedir)
ALTER TABLE aprovacao_propostas ADD COLUMN pessoa_id uuid REFERENCES pessoas(id), ADD COLUMN pessoa_antes_id uuid REFERENCES pessoas(id),
  ADD COLUMN id uuid NOT NULL DEFAULT gen_random_uuid();

-- a mesclagem, a anonimização e a cópia do titular procuram por essas colunas
CREATE INDEX aprovacoes_pessoa_idx ON aprovacoes (tenant_id, pessoa_id) WHERE pessoa_id IS NOT NULL;
CREATE INDEX aprovacoes_pessoa_antes_idx ON aprovacoes (tenant_id, pessoa_antes_id) WHERE pessoa_antes_id IS NOT NULL;
CREATE INDEX aprovacao_propostas_pessoa_idx ON aprovacao_propostas (tenant_id, pessoa_id) WHERE pessoa_id IS NOT NULL;
CREATE INDEX aprovacao_propostas_pessoa_antes_idx ON aprovacao_propostas (tenant_id, pessoa_antes_id) WHERE pessoa_antes_id IS NOT NULL;

-- A pessoa do documento de um pedido de aprovação: o cliente da venda, o fornecedor da compra, a pessoa da conta.
-- +goose StatementBegin
CREATE FUNCTION app_pessoa_documento(tipo_alvo text, alvo uuid) RETURNS uuid LANGUAGE sql STABLE AS $$
 SELECT CASE tipo_alvo
  WHEN 'venda' THEN (SELECT cliente_id FROM pedidos WHERE id = alvo)
  WHEN 'compra' THEN (SELECT fornecedor_id FROM compras WHERE id = alvo)
  WHEN 'pagamento' THEN coalesce((SELECT pessoa_id FROM lancamentos WHERE id = alvo),
    (SELECT fornecedor_id FROM compras WHERE id = alvo), (SELECT cliente_id FROM creditos_cliente WHERE id = alvo))
 END
$$;
-- +goose StatementEnd

-- As partes de app_partes_documento que levam o documento e o nome da pessoa: fornecedor, cliente da devolução de adiantamento (a mesma
-- forma) e favorecido da conta (a conta com pessoa não tem funcionário). A forma é a de lá: TestPrivacidadeAprovacoesPartesDaPessoa falha
-- se as duas divergirem.
-- +goose StatementBegin
CREATE FUNCTION app_partes_da_pessoa(pessoa uuid) RETURNS TABLE (chave text, impressao text) LANGUAGE sql STABLE AS $$
 SELECT x.chave, md5(x.v::text) FROM pessoas p
  CROSS JOIN LATERAL (SELECT coalesce(nullif(p.razao_social, ''), p.nome) AS nome) n
  CROSS JOIN LATERAL (
   VALUES ('fornecedor', jsonb_build_array(p.id, p.documento, n.nome)),
    ('cliente', jsonb_build_array(p.id, p.documento, n.nome)),
    ('favorecido', jsonb_build_array(p.id, NULL::uuid, p.documento, n.nome))
  ) x (chave, v)
 WHERE p.id = pessoa
$$;
-- +goose StatementEnd

-- De quem são os nomes de um pedido (ou alteração guardada) que ainda não diz: «fica» é quem o documento tem (ou terá), «sai» quem a troca
-- tira. Só aponta a pessoa que a própria linha confirma: o documento é o mesmo que ela viu, a impressão de quem recebe é a dela ou o texto
-- traz o nome dela.
-- +goose StatementBegin
CREATE FUNCTION app_vinculo_aprovacao(tipo_alvo text, alvo uuid, texto text, mudancas jsonb, partes jsonb, feito bytea, base bytea,
  OUT fica uuid, OUT sai uuid) LANGUAGE sql STABLE AS $$
 WITH d AS (SELECT p.id, p.nome, coalesce(p.razao_social, p.nome, '') AS razao FROM pessoas p WHERE p.id = app_pessoa_documento(tipo_alvo, alvo)),
 -- troca ainda não salva: a pessoa do documento é a que sairia
 s AS (SELECT d.id FROM d WHERE mudancas->'pessoa' IS NOT NULL AND (app_hash_confere(base, tipo_alvo, alvo) OR d.nome = mudancas#>>'{pessoa,de}')),
 f AS (
  SELECT d.id FROM d WHERE d.id NOT IN (SELECT id FROM s) AND (app_hash_confere(feito, tipo_alvo, alvo)
    OR partes->>'cliente' = md5(to_jsonb(d.id)::text)
    OR EXISTS (SELECT 1 FROM app_partes_da_pessoa(d.id) x WHERE partes->>x.chave = x.impressao)
    OR mudancas->>'quem' = d.nome
    OR mudancas IS NULL AND (texto = d.nome OR texto = 'Devolução de adiantamento a ' || d.razao)
    OR mudancas->'pessoa' IS NULL AND app_hash_confere(base, tipo_alvo, alvo))
  UNION ALL
  -- quem entraria na troca: achado pelo nome e pela impressão que a linha guarda, que leva o id
  SELECT p.id FROM pessoas p WHERE p.nome = mudancas#>>'{pessoa,para}' AND (partes->>'cliente' = md5(to_jsonb(p.id)::text)
    OR EXISTS (SELECT 1 FROM app_partes_da_pessoa(p.id) x WHERE partes->>x.chave = x.impressao)))
 SELECT (SELECT id FROM f LIMIT 1), (SELECT id FROM s)
$$;
-- +goose StatementEnd

-- Liga à pessoa os pedidos e as alterações guardadas que ainda não dizem de quem são: aqui (pessoa NULL), todos os que já existem; na
-- anonimização, os da pessoa, inclusive os que a versão anterior gravou depois desta migração. O que não se confirma (o documento trocou de
-- pessoa e nada na linha aponta a de hoje) fica sem ligação: não é apontado para ninguém, o texto fica como está e a anonimização não o
-- alcança; a alteração guardada é apagada em 72 horas.
-- +goose StatementBegin
CREATE FUNCTION app_vincular_aprovacoes(pessoa uuid) RETURNS void LANGUAGE sql AS $$
 UPDATE aprovacoes a SET (pessoa_id, pessoa_antes_id) = (SELECT coalesce(a.pessoa_id, v.fica), coalesce(a.pessoa_antes_id, v.sai)
   FROM app_vinculo_aprovacao(a.tipo, a.alvo_id, a.alvo_descricao, a.mudancas, a.partes, a.hash_alvo, a.hash_base) v)
  WHERE a.tipo <> 'exportacao' AND (a.pessoa_id IS NULL OR a.pessoa_antes_id IS NULL AND a.mudancas->'pessoa' IS NOT NULL)
   AND (pessoa IS NULL OR app_pessoa_documento(a.tipo, a.alvo_id) = pessoa
    OR a.mudancas#>>'{pessoa,para}' = (SELECT nome FROM pessoas WHERE id = pessoa));
 UPDATE aprovacao_propostas a SET (pessoa_id, pessoa_antes_id) = (SELECT coalesce(a.pessoa_id, v.fica), coalesce(a.pessoa_antes_id, v.sai)
   FROM app_vinculo_aprovacao(a.tipo, a.alvo_id, a.descricao, a.mudancas, a.partes, a.hash, a.hash_base) v)
  WHERE (a.pessoa_id IS NULL OR a.pessoa_antes_id IS NULL AND a.mudancas->'pessoa' IS NOT NULL)
   AND (pessoa IS NULL OR app_pessoa_documento(a.tipo, a.alvo_id) = pessoa
    OR a.mudancas#>>'{pessoa,para}' = (SELECT nome FROM pessoas WHERE id = pessoa));
$$;
-- +goose StatementEnd

SELECT app_vincular_aprovacoes(NULL);

-- Quem já foi anonimizado por completo antes desta migração não pode ser anonimizado de novo, e o nome antigo já não existe para conferir
-- a ligação: pela pessoa do documento de hoje, sai o nome e o texto livre, como na anonimização. Repetir não muda nada. Só as linhas
-- dessas pessoas são travadas.
WITH anonimizadas AS (SELECT id FROM pessoas WHERE anonimizado_em IS NOT NULL AND anonimizacao_completa_em IS NULL),
 pedidos AS (
  UPDATE aprovacoes a SET
   alvo_descricao = CASE WHEN coalesce(alvo_descricao, '') = '' THEN alvo_descricao WHEN mudancas IS NULL THEN '[anonimizado]'
     ELSE replace(replace(alvo_descricao, coalesce(mudancas->>'quem', ''), '[anonimizado]'), coalesce(mudancas#>>'{pessoa,de}', ''), '[anonimizado]') END,
   mudancas = jsonb_set(jsonb_set(jsonb_set(mudancas, '{quem}', '"[anonimizado]"', false), '{pessoa,de}', '"[anonimizado]"', false), '{pessoa,para}', '"[anonimizado]"', false),
   motivo_pedido = CASE WHEN canal_decisao = 'presencial' THEN motivo_pedido END,
   decisao_motivo = CASE WHEN decisao_motivo IS NOT NULL THEN '[anonimizado]' END
  WHERE a.tipo <> 'exportacao' AND (a.pessoa_id IN (SELECT id FROM anonimizadas) OR a.pessoa_antes_id IN (SELECT id FROM anonimizadas)
    OR app_pessoa_documento(a.tipo, a.alvo_id) IN (SELECT id FROM anonimizadas))
  RETURNING a.id, a.alvo_id),
 trilha_do_pedido AS (
  UPDATE audit_log SET dados = dados - 'motivo' WHERE entidade = 'aprovacao' AND entidade_id IN (SELECT id FROM pedidos) AND dados ? 'motivo'),
 trilha_do_documento AS (
  UPDATE audit_log SET dados = dados - 'motivo' WHERE entidade IN ('compra', 'pedido', 'lancamento') AND entidade_id IN (SELECT alvo_id FROM pedidos)
    AND dados->>'aprovacao_id' IN (SELECT id::text FROM pedidos) AND dados ? 'motivo')
UPDATE aprovacao_propostas a SET
  descricao = replace(replace(descricao, coalesce(mudancas->>'quem', ''), '[anonimizado]'), coalesce(mudancas#>>'{pessoa,de}', ''), '[anonimizado]'),
  mudancas = jsonb_set(jsonb_set(jsonb_set(mudancas, '{quem}', '"[anonimizado]"', false), '{pessoa,de}', '"[anonimizado]"', false), '{pessoa,para}', '"[anonimizado]"', false)
 WHERE a.pessoa_id IN (SELECT id FROM anonimizadas) OR a.pessoa_antes_id IN (SELECT id FROM anonimizadas)
   OR app_pessoa_documento(a.tipo, a.alvo_id) IN (SELECT id FROM anonimizadas);
UPDATE mcp_aprovacoes SET decisao_motivo = '[anonimizado]' WHERE titulo = '[anonimizado]' AND decisao_motivo IS NOT NULL AND decisao_motivo <> '[anonimizado]';

-- retenção das alterações guardadas: o nitrous_sys só enxerga e apaga as vencidas
GRANT SELECT (id, criada_em), DELETE ON aprovacao_propostas TO nitrous_sys;
CREATE POLICY sys_expurgo_ler ON aprovacao_propostas FOR SELECT TO nitrous_sys USING (criada_em < now() - interval '72 hours');
CREATE POLICY sys_expurgar ON aprovacao_propostas FOR DELETE TO nitrous_sys USING (criada_em < now() - interval '72 hours');

SELECT app_fk_tenant();

-- +goose Down
DROP POLICY IF EXISTS sys_expurgar ON aprovacao_propostas;
DROP POLICY IF EXISTS sys_expurgo_ler ON aprovacao_propostas;
REVOKE SELECT (id, criada_em), DELETE ON aprovacao_propostas FROM nitrous_sys;
DROP FUNCTION IF EXISTS app_vincular_aprovacoes(uuid);
DROP FUNCTION IF EXISTS app_vinculo_aprovacao(text,uuid,text,jsonb,jsonb,bytea,bytea);
DROP FUNCTION IF EXISTS app_partes_da_pessoa(uuid);
DROP FUNCTION IF EXISTS app_pessoa_documento(text,uuid);
ALTER TABLE aprovacao_propostas DROP COLUMN IF EXISTS pessoa_id, DROP COLUMN IF EXISTS pessoa_antes_id, DROP COLUMN IF EXISTS id;
ALTER TABLE aprovacoes DROP COLUMN IF EXISTS pessoa_id, DROP COLUMN IF EXISTS pessoa_antes_id;
