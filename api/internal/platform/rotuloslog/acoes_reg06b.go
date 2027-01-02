package rotuloslog

// Rótulos dos registros acrescentados em vendas, cadastros, estoque, financeiro e fiscal (REG-06B). Arquivo à parte para não
// disputar acoes.go e entidades.go com os outros pacotes; o init daqui roda antes do de rotulos.go (ordem dos arquivos).
func init() {
	for k, v := range map[string]string{
		"anotacao": "Comentário", "cobranca_contato": "Contato de cobrança", "pedido_envio": "Envio ao cliente", "pedido_revisao": "Revisão de orçamento",
		"campo_config": "Configuração do Campo", "campo_extra": "Campo extra", "canal_venda": "Canal de venda", "centro_custo": "Centro de custo",
		"config_gerais": "Configurações gerais", "entrada_xml": "E-mail com XML recebido", "estoque_config": "Configuração de estoque",
		"financeiro_config": "Configuração do financeiro", "grade": "Grade de variações", "modelo_etiqueta": "Modelo de etiqueta",
		"motivo_perda": "Motivo de perda de orçamento", "motivo_perda_estoque": "Motivo de perda de estoque", "painel_layout": "Layout do painel",
		"perfil_percentuais": "Perfil de percentuais", "relatorio_personalizado": "Relatório personalizado", "unidade": "Unidade de medida",
		"vendas_config": "Configuração de vendas", "tag_produto": "Tag de produto", "tipo_contato": "Tipo de contato", "tipo_endereco": "Tipo de endereço",
	} {
		entidades[k] = v
	}
	for k, v := range map[string]string{
		"chegada_registrada": "Chegada ao cliente registrada", "cliente_existente": "Contato de cliente já cadastrado",
		"contato_repetido": "Novo contato do mesmo interessado", "convertida": "Convertida em cliente",
		"encaminhada": "Encaminhada ao vendedor", "enviado_por_whatsapp": "Enviado por WhatsApp", "excluidas_em_massa": "Excluídas em massa",
		"foto_enviada": "Foto enviada", "fotos_ordenadas": "Ordem das fotos alterada", "geocodificados": "Endereços localizados no mapa",
		"padrao_definido": "Padrão definido", "pagina_anexada": "Página anexada", "parada_adiada": "Parada adiada", "preco_fornecedor_definido": "Preço do fornecedor alterado",
		"recebida": "Recebida", "reordenada": "Ordem alterada", "reordenadas": "Ordem alterada", "reprocessadas": "Reprocessadas",
		"sem_interesse": "Marcada sem interesse", "padrao_removido": "Padrão removido", "tags_alteradas": "Tags alteradas", "em_massa": "Alterados em massa", "visita": "Visita registrada",
	} {
		// ação que outro módulo já nomeia continua com o texto dele
		if _, ok := acoes[k]; !ok {
			acoes[k] = v
		}
	}
}
