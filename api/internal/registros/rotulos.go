package registros

import (
	"strings"

	"nitrous/api/internal/platform/rotuloslog"
)

// As áreas da central (docs/modulos/central-registros.md §3). O que não estiver no mapa cai em «outros»: área nova de um pacote
// não quebra a consulta.
var nomesArea = map[string]string{
	"vendas": "Vendas e entregas", "cadastros": "Cadastros e produtos", "estoque": "Estoque", "compras": "Compras",
	"financeiro": "Financeiro e bancos", "fiscal": "Fiscal", "integracoes": "Vendas online e integrações",
	"mensagens": "WhatsApp, e-mail e Telegram", "ia": "Inteligência artificial", "seguranca": "Segurança e permissões",
	"tarefas": "Tarefas e filas", "plataforma": "Console do Nitrous", "outros": "Outros",
}

// entidadesPorArea: as entidades (audit_log e eventos) e os domínios da trilha de acesso de cada área.
var entidadesPorArea = map[string]string{
	"vendas": "pedido devolucao entrega entrega_config entrega_veiculo vale_compra promocao cupom tabela_preco tabela_preco_regra meta_venda " +
		"flex modelo_pedido situacao_pedido lista_espera cotacao_venda crm_oportunidades crm_oport_etapas crm_cadencias crm_cadencia_inscricoes " +
		"crm_exec_campanhas crm_execucoes visita rota_visita rotas_visita_config comissao_fechamento comissao_saldo prospeccao campanha carteira " +
		"carteira_regioes metas_campo catalogo pesquisa_satisfacao satisfacao_config fidelidade_config venda vendas",
	"cadastros": "cliente fornecedor pessoa funcionario transportadora produto servico grupo_produto cliente_ancora cliente_portal " +
		"cliente_visita_frequencia equipe empresa loja reajuste_preco grupo_economico clientes produtos fidelidade",
	"estoque": "ajuste_estoque contagem_estoque contagem_ciclica_config transferencia lote custo_loja estoque",
	"compras": "compra compras devolucao_compra recebimento_compra nota_compra cotacao situacao_compra adiantamento_fornecedor entrada_xml_endereco " +
		"monitor_config monitor_empresa monitor_envio monitor_produto",
	"financeiro": "lancamento boleto boleto_remessa boleto_retorno conta_bancaria conta_fixa extrato conciliacao_regra cheque cartao cartao_arquivo " +
		"cartao_config cartao_fatura cartao_item cartao_parcela cobranca_cliente cobranca_loja cobranca_regua forma_pagamento condicao_pagamento " +
		"plano_conta categoria_dre orcamento_despesa tabela_rateio situacao_financeiro credito_cliente credito_preautorizado antecipacao_parcial " +
		"fechamento financeiro contab_depara contab_geracao contab_layout_config contab_pendencia contab_periodo contab_vinculo",
	"fiscal": "nota_fiscal nota_lote nota_servico mdfe numeracao fiscal_grupo fiscal_intermediador fiscal_loja fiscal_natureza fiscal_regra_ncm " +
		"fiscal_transacao_pagamento nfse_atividade nfse_loja consulta_cadastro_sefaz pacote_contador pacote_contador_config fiscal",
	"integracoes": "integracao integracao_conexao canal_anuncio canal_conta canal_pedido canal_publicacao mkt_conta mkt_repasses webhook " +
		"google_vinculo migracao_gestaoclick agenda_ical oauth_conexao exportacao",
	"mensagens": "canal_mensagem mensagem modelo_mensagem conversa_mensagem consentimento_mensagem whatsapp_atendente telegram email_config " +
		"email_transporte comunicado",
	"ia": "ia ia_acao ia_passo ia_resumo_config atendimento_ia politica_ia politica_ia_rascunhos",
	"seguranca": "usuario grupo_acesso usuario_acesso politica politica_campos sessao sessoes_politicas limites escopos_registro acoes_confirmacao acesso_emergencia " +
		"delegacao rede_conhecida seguranca seguranca_alerta seguranca_config anomalias_config stepup suporte mcp_config mcp_pedido chave alcada aprovacao exportacao_empresa",
	"tarefas": "relatorio_agendamento assinatura_lembrete agenda_item",
}

var areaDe = func() map[string]string {
	m := map[string]string{}
	for area, lista := range entidadesPorArea {
		for _, e := range strings.Fields(lista) {
			m[e] = area
		}
	}
	return m
}()

var nomesAcesso = map[string]string{
	"ver": "Consulta", "listar": "Listagem", "revelar": "Dado sensível revelado", "exportar": "Exportação", "imprimir": "Impressão",
	"enviar": "Envio", "negado": "Acesso negado", "aprovado": "Aprovação concedida", "rejeitado": "Aprovação recusada",
	"emergencia": "Acesso de emergência", "politica": "Mudança de permissão",
}

var nomesNota = map[string]string{
	"cancelamento": "Cancelamento", "carta_correcao": "Carta de correção", "cancelamento_substituicao": "Cancelamento por substituição",
	"vinculo_pagamento": "Vínculo de pagamento", "cancelamento_vinculo": "Cancelamento do vínculo de pagamento",
}

// rotulo é o nome em português do registro, montado só dos códigos dele.
func rotulo(l linha) string {
	_, resto, _ := strings.Cut(l.acao, ".")
	switch l.fonte {
	case "alteracoes":
		return rotuloslog.Nome(l.objetoTipo, resto)
	case "acessos":
		n, ok := nomesAcesso[resto]
		if !ok {
			n = resto
		}
		if l.objetoTipo != "" {
			n += " · " + l.objetoTipo
		}
		return n
	case "integracoes":
		return "Integração " + l.objetoTipo + " · " + resto
	case "banco":
		if resto == "aviso_pix" {
			return "Aviso do banco sobre Pix"
		}
		return "Aviso do banco sobre boleto"
	case "notas":
		n, ok := nomesNota[resto]
		if !ok {
			n = resto
		}
		return "Nota fiscal · " + n
	case "eventos":
		return "Evento · " + l.acao
	case "entregas":
		return "Entrega do evento · " + resto
	}
	return "Console · " + l.acao
}

func rotuloAtor(tipo, sufixo string) string {
	n := map[string]string{"usuario": "Usuário", "chave_api": "Chave de API", "oauth": "Aplicativo conectado", "contador": "Contador",
		"suporte": "Suporte Nitrous", "sistema": "Sistema", "dono": "Dono do Nitrous", "link": "Link público"}[tipo]
	if n == "" {
		n = "Agente"
	}
	if sufixo == "" {
		return n
	}
	return n + " " + sufixo
}
