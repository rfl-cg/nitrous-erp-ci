-- MP-04d: liga à fila os envios por WhatsApp gravados antes da migration 1845, só onde não há dúvida: um único envio e uma única
-- mensagem da fila para o mesmo documento e arquivo, gravados em até um minuto um do outro. Havendo dois de qualquer lado (reenvio,
-- registro que falhou), a linha fica como está. O link wa.me não tem arquivo e não entra.
-- +goose Up
-- Os dois lados são contados uma vez, agrupados (a fila não tem índice por documento).
WITH o AS (SELECT tenant_id, origem_id, arquivo_nome, (array_agg(id))[1] AS id, min(criado_em) AS criado_em
		FROM msg_outbox WHERE origem = 'pedido' GROUP BY tenant_id, origem_id, arquivo_nome HAVING count(*) = 1),
	um AS (SELECT tenant_id, pedido_id, assunto FROM pedido_envios WHERE canal = 'whatsapp' GROUP BY tenant_id, pedido_id, assunto HAVING count(*) = 1)
UPDATE pedido_envios e SET outbox_id = o.id FROM o, um
WHERE e.outbox_id IS NULL AND e.canal = 'whatsapp' AND e.status = 'enviado'
  AND o.tenant_id = e.tenant_id AND o.origem_id = e.pedido_id AND o.arquivo_nome = e.assunto
  AND um.tenant_id = e.tenant_id AND um.pedido_id = e.pedido_id AND um.assunto = e.assunto
  AND e.created_at >= o.criado_em AND e.created_at < o.criado_em + interval '1 minute';

-- +goose Down
-- Nada a desfazer: a coluna sai junto com a migration 1845.
SELECT 1;
