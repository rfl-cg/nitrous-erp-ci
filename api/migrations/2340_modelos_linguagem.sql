-- +goose Up
-- LING-64: os modelos de e-mail e de mensagem de uma empresa NOVA nascem em linguagem corporativa. As sementes de 0007, 0008 e
-- 0011 não mudam: como na 1120 e na 1470, cada uma ganha um envoltório que chama a anterior e só então troca o texto recém-criado.
-- Empresa que já tem o modelo não é tocada (o texto é dela). Nenhuma tabela nova.

ALTER FUNCTION app_seed_estoque(uuid) RENAME TO app_seed_estoque_texto_antigo;
-- +goose StatementBegin
CREATE FUNCTION app_seed_estoque(t uuid) RETURNS void LANGUAGE plpgsql AS $$
DECLARE nova_cotacao boolean; nova_compra boolean;
BEGIN
  nova_cotacao := NOT EXISTS (SELECT 1 FROM modelos_email WHERE tenant_id = t AND modelo = 'cotacao');
  nova_compra := NOT EXISTS (SELECT 1 FROM modelos_email WHERE tenant_id = t AND modelo = 'compra');
  PERFORM app_seed_estoque_texto_antigo(t);
  IF nova_cotacao THEN
    UPDATE modelos_email
       SET corpo = E'Olá, [fornecedor].\n\nSolicitamos os preços para a cotação nº [codigo].\nResponda pelo link abaixo:\n\n[link]\n\nPrazo para resposta: [prazo]\n\nAtenciosamente,\n[empresa]'
     WHERE tenant_id = t AND modelo = 'cotacao';
  END IF;
  IF nova_compra THEN
    UPDATE modelos_email
       SET assunto = 'Compra de [data], no valor de R$ [valor_total]',
           corpo = E'Olá, [fornecedor].\n\nSegue a compra nº [codigo], de [data], no valor de R$ [valor_total].\n\nAtenciosamente,\n[empresa]'
     WHERE tenant_id = t AND modelo = 'compra';
  END IF;
END;
$$;
-- +goose StatementEnd

ALTER FUNCTION app_seed_vendas(uuid) RENAME TO app_seed_vendas_texto_antigo;
-- +goose StatementBegin
CREATE FUNCTION app_seed_vendas(t uuid) RETURNS void LANGUAGE plpgsql AS $$
DECLARE nova boolean;
BEGIN
  nova := NOT EXISTS (SELECT 1 FROM modelos_mensagem WHERE tenant_id = t);
  PERFORM app_seed_vendas_texto_antigo(t);
  IF nova THEN
    UPDATE modelos_mensagem
       SET corpo_email = E'Olá, [nome_cliente].\nSegue a nossa proposta comercial. Em caso de dúvida, estamos à disposição.\n\n[link]',
           corpo_sms = 'Olá, [nome_cliente]. Segue a nossa proposta comercial. Em caso de dúvida, estamos à disposição.'
     WHERE tenant_id = t AND modelo = 'orcamento';
    UPDATE modelos_mensagem
       SET corpo_email = E'Olá, [nome_cliente].\nSegue a venda realizada em [data]. Em caso de dúvida, estamos à disposição.\n\n[link]',
           corpo_sms = 'Olá, [nome_cliente]. A venda [codigo], de [data], no valor de R$ [valor_total], está disponível.'
     WHERE tenant_id = t AND modelo = 'venda';
  END IF;
END;
$$;
-- +goose StatementEnd

ALTER FUNCTION app_seed_financeiro(uuid) RENAME TO app_seed_financeiro_texto_antigo;
-- +goose StatementBegin
CREATE FUNCTION app_seed_financeiro(t uuid) RETURNS void LANGUAGE plpgsql AS $$
DECLARE novo_boleto boolean; novo_link boolean;
BEGIN
  novo_boleto := NOT EXISTS (SELECT 1 FROM modelos_email WHERE tenant_id = t AND modelo = 'boleto');
  novo_link := NOT EXISTS (SELECT 1 FROM modelos_email WHERE tenant_id = t AND modelo = 'link_pagamento');
  PERFORM app_seed_financeiro_texto_antigo(t);
  IF novo_boleto THEN
    UPDATE modelos_email
       SET corpo = E'Olá, [cliente].\n\nSegue o boleto nº [codigo], no valor de R$ [valor], com vencimento em [vencimento].\n\n[link]\n\nAtenciosamente,\n[empresa]'
     WHERE tenant_id = t AND modelo = 'boleto';
  END IF;
  IF novo_link THEN
    -- o mesmo texto de financeiro.CorpoLinkPadrao (o teste compara os dois)
    UPDATE modelos_email
       SET corpo = E'Olá, [cliente].\n\nPague o valor de R$ [valor] (vencimento [vencimento]) pelo link abaixo:\n\n[link]\n\nAtenciosamente,\n[empresa]'
     WHERE tenant_id = t AND modelo = 'link_pagamento';
  END IF;
END;
$$;
-- +goose StatementEnd

-- +goose Down
DROP FUNCTION app_seed_financeiro(uuid);
ALTER FUNCTION app_seed_financeiro_texto_antigo(uuid) RENAME TO app_seed_financeiro;
DROP FUNCTION app_seed_vendas(uuid);
ALTER FUNCTION app_seed_vendas_texto_antigo(uuid) RENAME TO app_seed_vendas;
DROP FUNCTION app_seed_estoque(uuid);
ALTER FUNCTION app_seed_estoque_texto_antigo(uuid) RENAME TO app_seed_estoque;
