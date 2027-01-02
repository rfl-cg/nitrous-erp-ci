package registros

import (
	"maps"
	"slices"
	"strings"

	"nitrous/api/internal/integracoes"
	"nitrous/api/internal/platform/eventos"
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

// opcoesDeArea são as áreas em ordem de nome, com «Outros» no fim: a tela monta o filtro por aqui.
func opcoesDeArea() []OpcaoAreaRegistros {
	out := make([]OpcaoAreaRegistros, 0, len(nomesArea))
	for area, nome := range nomesArea {
		out = append(out, OpcaoAreaRegistros{Area: area, Nome: nome})
	}
	slices.SortFunc(out, func(a, b OpcaoAreaRegistros) int {
		if (a.Area == "outros") != (b.Area == "outros") {
			if a.Area == "outros" {
				return 1
			}
			return -1
		}
		return strings.Compare(a.Nome, b.Nome)
	})
	return out
}

// nomesFonte é o nome de cada fonte na tela e no arquivo exportado.
var nomesFonte = map[string]string{
	"alteracoes": "Alterações", "acessos": "Acessos", "integracoes": "Integrações", "banco": "Avisos do banco",
	"notas": "Eventos de notas fiscais", "console": "Ações do console", "eventos": "Eventos", "entregas": "Entregas de eventos",
	"tecnicos": "Registros técnicos",
}

// situacaoDaFonte monta a resposta de uma fonte, com o nome dela; motivo vazio = respondeu.
func situacaoDaFonte(fonte, motivo string) FonteRegistros {
	return FonteRegistros{Fonte: fonte, Nome: nomesFonte[fonte], Disponivel: motivo == "", Motivo: motivo}
}

// entidadesPorArea: as entidades (audit_log e eventos) e os domínios da trilha de acesso de cada área.
var entidadesPorArea = map[string]string{
	"vendas": "pedido devolucao entrega entrega_config entrega_veiculo vale_compra promocao cupom tabela_preco tabela_preco_regra meta_venda " +
		"promocao_email flex modelo_pedido situacao_pedido lista_espera cotacao_venda leads_config crm_oportunidades crm_oport_etapas crm_cadencias crm_cadencia_inscricoes " +
		"crm_exec_campanhas crm_execucoes visita rota_visita rotas_visita_config comissao_fechamento comissao_saldo prospeccao campanha carteira " +
		"carteira_regioes metas_campo catalogo pesquisa_satisfacao satisfacao_config fidelidade_config venda vendas " +
		"anotacao canal_venda motivo_perda pedido_envio pedido_revisao vendas_config campo_config " +
		"mk_campanha mk_jornada mk_publico",
	"cadastros": "item item_lote cliente fornecedor pessoa funcionario transportadora produto servico grupo_produto cliente_ancora cliente_portal " +
		"cliente_visita_frequencia equipe empresa loja reajuste_preco grupo_economico clientes produtos fidelidade " +
		"campo_extra grade modelo_etiqueta tag_produto tipo_contato tipo_endereco unidade implantacao " +
		"etiqueta_cliente etiqueta_cliente_vinculo migracao_planilha",
	"estoque": "ajuste_estoque contagem_estoque contagem_ciclica_config transferencia lote custo_loja estoque estoque_config motivo_perda_estoque",
	"compras": "compra compras devolucao_compra recebimento_compra nota_compra cotacao situacao_compra adiantamento_fornecedor entrada_xml entrada_xml_endereco " +
		"monitor_config monitor_empresa monitor_envio monitor_produto",
	"financeiro": "lancamento boleto boleto_remessa boleto_retorno conta_bancaria conta_fixa extrato conciliacao_regra cheque cartao cartao_arquivo " +
		"cartao_config cartao_fatura cartao_item cartao_parcela cobranca_cliente cobranca_loja cobranca_regua forma_pagamento condicao_pagamento " +
		"plano_conta categoria_dre orcamento_despesa tabela_rateio situacao_financeiro credito_cliente credito_preautorizado antecipacao_parcial " +
		"fechamento financeiro contab_depara contab_geracao contab_layout_config contab_pendencia contab_periodo contab_vinculo " +
		"centro_custo cobranca_contato financeiro_config perfil_percentuais",
	"fiscal": "nota_fiscal nota_lote nota_servico mdfe numeracao fiscal_grupo fiscal_intermediador fiscal_loja fiscal_natureza fiscal_regra_ncm " +
		"fiscal_transacao_pagamento nfse_atividade nfse_loja consulta_cadastro_sefaz pacote_contador pacote_contador_config fiscal",
	"integracoes": "canal_privacidade pergunta_canal integracao integracao_conexao canal_anuncio canal_conta canal_pedido canal_publicacao mkt_conta mkt_repasses webhook " +
		"google_vinculo migracao_gestaoclick agenda_ical oauth_conexao exportacao " +
		"canal_pergunta canal_resposta_rapida integracao_sugestao integracao_teste mkt_mensagem",
	"mensagens": "canal_mensagem mensagem modelo_mensagem conversa_mensagem consentimento_mensagem whatsapp_atendente telegram email_config " +
		"email_transporte comunicado " +
		"avisos_email consentimento_email notificacao_preferencias push_aparelho mk_bloqueio",
	"ia": "ia ia_acao ia_passo ia_resumo_config atendimento_ia politica_ia politica_ia_rascunhos ia_resumo",
	"seguranca": "usuario grupo_acesso usuario_acesso politica politica_campos sessao sessoes_politicas limites escopos_registro acoes_confirmacao acesso_emergencia " +
		"delegacao rede_conhecida seguranca seguranca_alerta seguranca_config anomalias_config stepup suporte mcp_config mcp_pedido chave alcada aprovacao exportacao_empresa trilha_acesso",
	"tarefas": "relatorio_agendamento assinatura_lembrete agenda_item agenda_preferencias",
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

// outrosProvedores são os meios que gravam em integracoes_eventos e não têm cartão no catálogo de integrações.
var outrosProvedores = map[string]string{"smtp": "Servidor de e-mail (SMTP)", "sistema": "E-mail do Nitrous", "google": "Google", "microsoft": "Microsoft"}

func nomeProvedor(id string) string {
	if n := integracoes.NomeProvedor(id); n != "" {
		return n
	}
	if n := outrosProvedores[id]; n != "" {
		return n
	}
	return "Outro serviço"
}

// Para os alertas do console (REG-07), que falam das mesmas áreas e serviços da Central de registros.

// NomeArea é o nome em português da área.
func NomeArea(area string) string { return nomeDe(nomesArea, area) }

// NomeProvedor é o nome do serviço integrado.
func NomeProvedor(id string) string { return nomeProvedor(id) }

// AreasDasEntidades é o filtro «areas» de app_registros_sql.
func AreasDasEntidades() map[string]string { return maps.Clone(areaDe) }

func nomeDe(m map[string]string, codigo string) string {
	if n, ok := m[codigo]; ok {
		return n
	}
	return rotuloDesconhecido
}

const rotuloDesconhecido = "Atualização do sistema"

// nomeEvento é o nome curto do evento; sem um, a descrição do catálogo (já curta), sem o ponto final.
func nomeEvento(tipo string) string {
	t, ok := eventos.Definir(tipo)
	if !ok {
		return rotuloDesconhecido
	}
	if n := rotuloslog.Eventos[tipo]; n != "" {
		return n
	}
	return strings.TrimSuffix(t.Descricao, ".")
}

var nomesBanco = map[string]string{"aviso_pix": "Aviso do banco sobre Pix", "aviso_boleto": "Aviso do banco sobre boleto"}

// rotulo é o nome em português do registro, montado só dos códigos dele.
func rotulo(l linha) string {
	_, resto, _ := strings.Cut(l.acao, ".")
	switch l.fonte {
	case "alteracoes":
		return rotuloslog.Nome(l.objetoTipo, resto)
	case "acessos":
		n := nomeDe(rotuloslog.Acessos, resto)
		if l.objetoTipo != "" {
			n += " · " + rotuloslog.Dominio(l.objetoTipo)
		}
		return n
	case "integracoes":
		return "Integração " + nomeProvedor(l.objetoTipo) + " · " + nomeDe(rotuloslog.TiposIntegracao, resto)
	case "banco":
		return nomeDe(nomesBanco, resto)
	case "notas":
		return "Nota fiscal · " + nomeDe(rotuloslog.Notas, resto)
	case "eventos":
		return nomeEvento(l.acao)
	case "entregas":
		return "Entrega do evento · " + nomeDe(rotuloslog.Consumidores, resto)
	}
	return rotuloslog.NomeConsole(l.acao)
}

// procurarNomes são os códigos cujo nome casa com a busca: tipos de objeto e ações completas, de todas as fontes, e as ações
// genéricas do audit_log.
func procurarNomes(casa func(string) bool) (objetos, acoes, genericas []string) {
	objetos, acoes, genericas = rotuloslog.Procurar(casa)
	somar := func(prefixo string, m map[string]string) {
		for k, v := range m {
			if casa(v) {
				acoes = append(acoes, prefixo+k)
			}
		}
	}
	somar("", rotuloslog.Console)
	somar("acesso.", rotuloslog.Acessos)
	somar("integracao.", rotuloslog.TiposIntegracao)
	somar("banco.", nomesBanco)
	somar("nota.", rotuloslog.Notas)
	somar("entrega.", rotuloslog.Consumidores)
	for _, t := range eventos.Catalogo() {
		if casa(nomeEvento(t.Tipo)) {
			acoes = append(acoes, t.Tipo)
		}
	}
	for d, v := range rotuloslog.Dominios {
		if casa(v) {
			objetos = append(objetos, d)
		}
	}
	provedores := append(integracoes.IDsProvedores(), slices.Collect(maps.Keys(outrosProvedores))...)
	for _, id := range provedores {
		if casa(nomeProvedor(id)) {
			objetos = append(objetos, id)
		}
	}
	return objetos, acoes, genericas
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
