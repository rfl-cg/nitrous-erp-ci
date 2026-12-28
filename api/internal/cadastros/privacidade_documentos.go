package cadastros

// CAD-02 (revisão): dados pessoais que ficam em tabelas SEM chave para a pessoa, ligadas só ao documento dela (pedido, nota, conta).
// Usam o mesmo formato do marketplace (tratamentoMarketplace) e entram no relatório e na anonimização pelos mesmos laços. O teste
// TestPrivacidadeDocumentosDerivados confere cada uma.

const (
	// notasDaPessoa: o dono do envio de e-mail é a NF-e, a NFS-e ou a conta da pessoa ($1).
	notasDaPessoa = `(nota_id IN (SELECT id FROM notas_fiscais WHERE destinatario_id = $1) OR nota_servico_id IN (SELECT id FROM notas_servico WHERE tomador_id = $1)
		OR lancamento_id IN (SELECT id FROM lancamentos WHERE pessoa_id = $1))`
	// paradasDaPessoa: as paradas de entrega dos pedidos da pessoa.
	paradasDaPessoa = `(SELECT id FROM entrega_paradas WHERE pedido_id IN ` + pedidosDaPessoa + `)`
)

var tratamentosPorDocumento = []tratamentoMarketplace{
	{Chave: "pedido_envios.destino", Rotulo: "Envios de orçamentos e vendas (e-mail ou WhatsApp de destino)", Tabela: "pedido_envios", Filtro: `pedido_id IN ` + pedidosDaPessoa,
		Colunas: `canal, destino, assunto, status, created_at`, Ordem: `t.created_at DESC`,
		Anonimizar: `UPDATE pedido_envios SET destino = '` + MarcadorAnonimo + `', assunto = '', erro = '' WHERE pedido_id IN ` + pedidosDaPessoa},
	{Chave: "nota_envios.destino", Rotulo: "Envios de notas e contas por e-mail (endereço de destino)", Tabela: "nota_envios", Filtro: notasDaPessoa,
		Colunas: `canal, destino, assunto, status, created_at`, Ordem: `t.created_at DESC`,
		Anonimizar: `UPDATE nota_envios SET destino = '` + MarcadorAnonimo + `', assunto = '', erro = '' WHERE ` + notasDaPessoa},
	{Chave: "notas_lote_itens.cliente_nome", Rotulo: "Emissão de notas em lote (nome do cliente)", Tabela: "notas_lote_itens", Filtro: `pedido_id IN ` + pedidosDaPessoa,
		Colunas: `numero_venda, cliente_nome, status, motivo`, Ordem: `t.updated_at DESC`,
		Anonimizar: `UPDATE notas_lote_itens SET cliente_nome = '` + MarcadorAnonimo + `', motivo = '' WHERE pedido_id IN ` + pedidosDaPessoa},
	{Chave: "entrega_paradas.recebeu_nome", Rotulo: "Paradas de entrega (quem recebeu e onde)", Tabela: "entrega_paradas", Filtro: `pedido_id IN ` + pedidosDaPessoa,
		Colunas: `status, chegou_em, concluida_em, recebeu_nome, motivo, lat, lng`, Ordem: `t.created_at DESC`,
		Anonimizar: `UPDATE entrega_paradas SET recebeu_nome = '', lat = NULL, lng = NULL, precisao_m = NULL, distancia_m = NULL WHERE pedido_id IN ` + pedidosDaPessoa},
	{Chave: "entrega_provas.foto", Rotulo: "Foto e assinatura de entrega", Tabela: "entrega_provas", Filtro: `parada_id IN ` + paradasDaPessoa,
		Colunas: `foto_tipo, (foto IS NOT NULL) AS tem_foto, (assinatura IS NOT NULL) AS tem_assinatura, colhida_em`, Ordem: `t.colhida_em DESC`,
		Anonimizar: `DELETE FROM entrega_provas WHERE parada_id IN ` + paradasDaPessoa},
	// LX-11: só a foto da fachada sai; a assinatura é o comprovante do pedido
	{Chave: "assinaturas.foto", Rotulo: "Foto da fachada na assinatura do pedido", Tabela: "assinaturas", Filtro: `foto IS NOT NULL AND pedido_id IN ` + pedidosDaPessoa,
		Colunas: `etapa, true AS tem_foto, created_at`, Ordem: `t.created_at DESC`,
		Anonimizar: `UPDATE assinaturas SET foto = NULL WHERE foto IS NOT NULL AND pedido_id IN ` + pedidosDaPessoa},
}

// tratamentosDerivados são os tratamentos sem chave para a pessoa: o comprador de marketplace (só cliente) e os ligados ao documento.
func tratamentosDerivados(papel Papel) []tratamentoMarketplace {
	var out []tratamentoMarketplace
	if papel == Cliente {
		out = append(out, tratamentosMarketplace...)
	}
	return append(out, tratamentosPorDocumento...)
}
