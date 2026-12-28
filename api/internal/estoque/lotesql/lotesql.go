// Package lotesql guarda o pedaço de SQL que diz «lote com saldo» (módulo lote e validade). A lista Estoque › Lotes e o aviso
// do sino (LOT-01, pela rotina diária de platform/eventos) usam o mesmo, para nunca divergirem. Pacote folha: sem imports.
package lotesql

// De é o FROM do saldo por lote e loja: ll = item_lote_lojas, l = item_lotes, i = itens, lo = lojas.
const De = `item_lote_lojas ll JOIN item_lotes l ON l.id = ll.lote_id JOIN itens i ON i.id = l.item_id JOIN lojas lo ON lo.id = ll.loja_id`

// Ativo: só produto que controla lote e não foi excluído.
const Ativo = `i.deleted_at IS NULL AND i.controla_lote`

// ComSaldo: só lote que ainda tem saldo na loja, de produto que controla lote e não foi excluído.
const ComSaldo = `ll.atual > 0 AND ` + Ativo

// Bloqueavel: o saldo por lote e loja (item_id, loja_id, validade, saldo) que deixa de ser vendável quando a validade passa: só de produto
// que bloqueia a venda de vencido. É a única regra de «vencido bloqueado» (ALT-01b, CAMPO-02). Use como tabela derivada: os apelidos de
// `De` ficam fechados dentro dela e não capturam os da consulta de fora.
const Bloqueavel = `SELECT l.item_id, ll.loja_id, l.validade, ll.atual AS saldo FROM ` + De + ` WHERE ` + ComSaldo + ` AND l.validade IS NOT NULL AND i.lote_vencido = 'bloquear'`
