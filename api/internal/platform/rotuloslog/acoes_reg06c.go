package rotuloslog

// Rótulos dos registros acrescentados em integrações, mensagens, marketing e IA (REG-06C). Arquivo à parte para não disputar
// acoes.go e entidades.go com os outros pacotes; o init daqui roda antes do de rotulos.go (ordem dos arquivos).
func init() {
	for k, v := range map[string]string{
		"agenda_preferencias": "Preferências da Agenda", "etiqueta_cliente": "Etiqueta de cliente", "etiqueta_cliente_vinculo": "Etiquetas do cliente", "avisos_email": "Avisos por e-mail", "canal_pergunta": "Pergunta de canal de venda",
		"canal_resposta_rapida": "Resposta rápida", "consentimento_email": "Autorização de e-mail promocional", "ia_resumo": "Resumo diário",
		"integracao_sugestao": "Sugestão de integração", "integracao_teste": "Teste de integração", "migracao_planilha": "Importação de planilha", "mk_bloqueio": "Bloqueio de e-mail promocional",
		"mk_campanha": "Promoção por e-mail", "mk_jornada": "Jornada de e-mail", "mk_publico": "Público de promoções",
		"mkt_mensagem": "Mensagem ao comprador", "notificacao_preferencias": "Preferências de notificações", "push_aparelho": "Aparelho com notificações",
	} {
		entidades[k] = v
	}
	for k, v := range map[string]string{
		"adicionados": "Endereços bloqueados", "descadastrado": "Descadastrado pelo link", "testado": "Envio testado", "alterado": "Alterado", "ativada": "Ativada", "ativado": "Ativado", "desativada": "Desativada", "agendada": "Agendada", "alteradas": "Alteradas", "arquivo_enviado": "Arquivo enviado",
		"aviso_adiado": "Aviso adiado", "bloqueado_por_retorno": "Bloqueado por retorno do e-mail", "cancelamento_pedido": "Cancelamento solicitado",
		"concedido": "Autorização concedida", "conexao_testada": "Conexão testada", "duplicada": "Duplicada", "email_desligado": "E-mail dos avisos desativado",
		"envio_concluido": "Envio concluído", "envio_da_nota_pedido": "Envio da nota ao canal solicitado", "envio_iniciado": "Envio iniciado",
		"etiquetas_geradas": "Etiquetas geradas", "etiquetas_impressas": "Etiquetas marcadas como impressas", "gerado": "Gerado",
		"importacao_anuncios_pedida": "Importação de anúncios solicitada", "importacao_pedidos_pedida": "Importação de pedidos solicitada",
		"importada": "Importada", "liberado": "Bloqueio removido", "mapa_salvo": "Correspondência de lojas alterada", "mapeamento_salvo": "Correspondência de colunas alterada",
		"motivo_informado": "Motivo do descadastro informado", "pausada": "Pausada", "pausada_pelo_sistema": "Pausada pelo sistema",
		"preferencias_alteradas": "Preferências alteradas", "previa_gerada": "Prévia gerada", "previa_iniciada": "Prévia iniciada",
		"reconexao_necessaria": "Reconexão necessária", "reenvio_pedido": "Reenvio ao canal solicitado", "removido": "Removido",
		"respondida": "Respondida", "restauradas": "Preferências padrão restauradas", "retomada": "Retomada", "revogado": "Autorização revogada",
		"sincronizacao_pedida": "Sincronização solicitada", "tarifas_atualizadas": "Tarifas atualizadas", "teste_enviado": "Teste enviado",
		"testada": "Conexão testada",
	} {
		// ação que outro módulo já nomeia continua com o texto dele
		if _, ok := acoes[k]; !ok {
			acoes[k] = v
		}
	}
}
