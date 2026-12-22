-- MP-04d: liga à fila os envios por WhatsApp gravados antes da migration 1845, só onde não há dúvida: um único envio e uma única
-- mensagem da fila para o mesmo documento e arquivo, gravados em até um minuto um do outro. Havendo dois de qualquer lado (reenvio,
-- registro que falhou), a linha fica como está. O link wa.me não tem arquivo e não entra.
-- +goose Up
UPDATE pedido_envios e SET outbox_id = o.id FROM msg_outbox o
WHERE e.outbox_id IS NULL AND e.canal = 'whatsapp' AND e.status = 'enviado'
  AND o.tenant_id = e.tenant_id AND o.origem = 'pedido' AND o.origem_id = e.pedido_id AND o.arquivo_nome = e.assunto
  AND e.created_at >= o.criado_em AND e.created_at < o.criado_em + interval '1 minute'
  AND (SELECT count(*) FROM msg_outbox x WHERE x.tenant_id = e.tenant_id AND x.origem = 'pedido' AND x.origem_id = e.pedido_id AND x.arquivo_nome = e.assunto) = 1
  AND (SELECT count(*) FROM pedido_envios y WHERE y.tenant_id = e.tenant_id AND y.pedido_id = e.pedido_id AND y.canal = 'whatsapp' AND y.assunto = e.assunto) = 1;

-- +goose Down
-- Nada a desfazer: a coluna sai junto com a migration 1845.
SELECT 1;
