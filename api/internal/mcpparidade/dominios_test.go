package mcpparidade

// Mapa de paridade API x MCP (MCP-01). Cada tag do OpenAPI (= serviço exposto por HTTP) pertence a exatamente um domínio, e cada
// ferramenta MCP também. Um domínio tem um destes três estados:
//
//   - Tools: tem ferramentas (expressão regular dos nomes). Pode ser parcial: as lacunas por operação ficam em docs/mcp-paridade.md.
//   - Aceito: não terá ferramenta, de propósito, com o motivo. É a lista de exceções da regra 1.
//   - Lacuna: deveria ter ferramenta e ainda não tem; a linha do BACKLOG (ID) que vai criá-la.
//
// Tag nova no OpenAPI ou ferramenta nova sem domínio reprova o teste: quem cria decide aqui, no mesmo PR.
// Ferramentas cujo nome casa com mais de um domínio: o dono é decidido aqui.
var donoDaFerramenta = map[string]string{
	"extrato_pessoa":               "Cadastros: pessoas", // CAD-03: o nome casaria também com Financeiro: bancos («extrato»)
	"anotar_lista_espera":          "Estoque",
	"conferir_migracao":            "Migração do GestãoClick", // MIG-02: «conferir» casaria também com Fiscal: NF-e e NFC-e («nfe» em co-nfe-rir)
	"iniciar_conferencia_migracao": "Migração do GestãoClick",
	"registrar_resultado_visita":   "Vendas: CRM de campo", // o nome casaria também com as rotas de visita
	"painel_supervisor":            "Vendas: CRM de campo", // o nome casaria também com o Painel
	// campo-54: frequência e roteiro são do CRM de campo («visita» casaria também com as rotas de visita)
	"listar_frequencias_visita":           "Vendas: CRM de campo",
	"definir_frequencia_visita":           "Vendas: CRM de campo",
	"remover_frequencia_visita":           "Vendas: CRM de campo",
	"aplicar_sugestoes_frequencia_visita": "Vendas: CRM de campo",
	"adicionar_visita_roteiro":            "Vendas: CRM de campo",
	"reordenar_visitas_roteiro":           "Vendas: CRM de campo",
	"enviar_boleto_email":                 "Financeiro: contas e relatórios",           // BOL-01: a operação é da conta a receber; «boleto» casaria também com o domínio dos bancos
	"extrato_credito_cliente":             "Financeiro: contas e relatórios",           // OE-29b: «extrato» casaria também com a conciliação bancária
	"saldo_credito_cliente":               "Financeiro: contas e relatórios",           // VENDAS-CRED-01
	"anotar_lancamento":                   "Financeiro: contas e relatórios",           // MCP-55: o nome casaria também com Fiscal: NF-e e NFC-e («nota» em anotar)
	"conferir_emissao_boleto_banco_api":   "Financeiro: bancos, boletos e conciliação", // MCP-61: «emissao» casaria também com as notas fiscais
	"anotar_pedido":                       "Vendas e orçamentos",                       // MCP-57: idem
	"listar_anotacoes_pedido":             "Vendas e orçamentos",
	"listar_anotacoes_lancamento":         "Financeiro: contas e relatórios",
	"cadastrar_produto_da_nfe":            "Itens",
	"interpretar_anotacao_agenda":         "Agenda",
	"otimizar_rota_entrega":               "Vendas: entregas",
	"listar_promocoes":                    "Itens: opções auxiliares", // MCP-42: promoção de preço do pedido; o nome casaria também com Marketing (promoção de e-mail)
	"ver_promocao":                        "Itens: opções auxiliares",
	"salvar_promocao":                     "Itens: opções auxiliares",
	"excluir_promocao":                    "Itens: opções auxiliares",
	"conferir_pedido_campo":               "Vendas: rotas de visita e campo",
	"conferir_recebimento_compra":         "Estoque: cotações e compras",
	"enviar_nfe_ao_canal":                 "Canais de venda",
	"listar_canais_venda":                 "Vendas: opções auxiliares",
	"salvar_canal_venda":                  "Vendas: opções auxiliares",
	"excluir_canal_venda":                 "Vendas: opções auxiliares",
	"listar_canais_mensagem":              "Canais de mensagem",
	"gerar_notas_em_lote":                 "Fiscal: compras e lotes", // o nome casaria também com Estoque («lote»)
	"listar_entregas_webhook":             "Webhooks",
	"obter_entrega_webhook":               "Webhooks",
	"listar_agendamentos_relatorio":       "Relatórios",
	"obter_agendamento_relatorio":         "Relatórios",
	"opcoes_agendamento_relatorio":        "Relatórios",
	"historico_agendamento_relatorio":     "Relatórios",
	"contador_conferencia_cfop":           "Contador: portal",
	"contador_conferencia_icms":           "Contador: portal",
	"contador_conferencia_pis_cofins":     "Contador: portal",
}

type dominio struct {
	Nome   string
	Tags   []string
	Tools  string // regexp dos nomes das ferramentas do domínio
	Aceito string // motivo de não ter ferramenta (exceção aceita)
	Lacuna string // ID do BACKLOG que cria as ferramentas que faltam
}

const semTag = "(sem tag)"

var dominios = []dominio{
	// ---- Com ferramentas ----
	{Nome: "Cadastros: pessoas", Tags: []string{"Cadastros: Clientes", "Cadastros: Fornecedors", "Cadastros: Transportadoras", "Cadastros: Funcionários", "Cadastros: Extrato da pessoa", "Cadastros: privacidade"},
		Tools: `^(buscar|ver|criar|atualizar)_(clientes?|fornecedor(es)?|transportadoras?)$|^(listar|ver)_funcionarios?$|^definir_situacao_venda_cliente$|^acao_em_massa_cadastros$|^resumo_cadastros$|^eventos_cadastro$|^listar_duplicados_cadastro$|^mesclar_cadastros$|^listar_solicitacoes_titular$|^extrato_pessoa$|^linha_do_tempo_cliente$`},
	{Nome: "Cadastros: carteira e territórios", Tags: []string{"Cadastros: Carteira"},
		Tools: `^(listar|salvar|excluir)_regi(ao|oes)_carteira$|^previa_transferencia_carteira$|^transferir_carteira$|^historico_carteira$`},
	{Nome: "Consultas externas", Tags: []string{"Consultas"}, Tools: `^consultar_(cnpj|cep|municipio|ncm|cfop|cest)$`},
	{Nome: "Busca geral", Tags: []string{"Busca"}, Tools: `^busca_geral$`},
	{Nome: "Itens", Tags: []string{"Itens: Produtos", "Itens: Serviços", "Compras de produtos", "Itens: tags do produto", "Itens: Reajuste de preços"},
		Tools: `^(buscar|ver|criar|atualizar)_(produtos?|servicos?)$|^opcoes_de_itens$|^buscar_item_por_codigo$|embalage[mn]|^cadastrar_produto_da_nfe$|^servico_uso_consumo$|^servico_ativo_imobilizado$|^ver_movimentacoes_produto$|^preco_resolvido$|^regras_de_preco$|^simular_cupom$|alternativos?_item|^(listar|melhor|definir)_precos?_fornecedor_item$|^(listar|salvar|marcar)_tags?_item$|reajuste_precos$|^acao_em_massa_(produtos|servicos)$|^(listar|ver|desfazer)_reajustes?_preco$|^eventos_item$|^historico_valores_(produto|servico)$|^sugerir_itens$|^resumo_itens$|^obter_item_para_operacao_estoque$|^listar_(produtos_para_compra|itens_para_etiqueta)$|^gerar_codigo_item$|^ordenar_fotos_item$|^excluir_(produto|servico|tag_item)$|^marcar_tags_em_massa_produtos$|^ajustar_precos_em_massa$`},
	{Nome: "Cadastros: opções auxiliares", Tags: []string{"Cadastros: opções auxiliares"},
		Tools: `^(listar|salvar|excluir)_(tipos?_(contato|endereco)|campos?_extras?)$`},
	{Nome: "Itens: opções auxiliares", Tags: []string{"Itens: opções auxiliares"},
		Tools: `^(listar|salvar|excluir)_(unidades?|grupos?_produtos?|tabelas?_preco|grades?|modelos?_etiqueta|cupom|cupons|regras?_preco)$|^(listar|ver|salvar|excluir)_promoc(ao|oes)$`},
	{Nome: "Estoque", Tags: []string{"Estoque: Ajustes", "Estoque: Transferências", "Estoque: Contagens", "Estoque: Custos", "Estoque: Lotes", "Estoque: Reposição", "Estoque: Movimentações", "Estoque: Lista de espera", "Estoque: Desempenho de fornecedores"},
		Tools: `^fazer_ajuste_estoque$|^transferir_estoque$|contage[mn]|^opcoes_de_estoque$|^(ver|listar)_custos?(_por_loja|_produto)?$|^reavaliar_custo_produto$|lotes?$|^sugestao_reposicao$|^gerar_compras_reposicao$|^receber_transferencia$|lista_espera|desempenho_fornecedor|^listar_transferencias_a_caminho$|^(listar|ver|cancelar)_transferencias?$|ajustes?_estoque|perda_estoque|^atualizar_lote$|^listar_movimentacoes_estoque$`},
	{Nome: "Estoque: opções auxiliares e compras de serviços", Tags: []string{"Estoque: Opções auxiliares", "Estoque: Compras de serviços"},
		Tools: `^(listar|salvar|excluir|ordenar)_(situacao|situacoes)_compra$|^(listar|salvar|excluir)_centros?_custo$|^(listar|salvar)_modelos?_email_compra$|^(obter|salvar)_(config|numeracao)_estoque$|^atualizar_compra$|^trocar_situacao_compra$|^excluir_compras$|^eventos_compra$`},
	{Nome: "Estoque: cotações e compras", Tags: []string{"Estoque: Cotações", "Estoque: Compras de produtos"},
		Tools: `^(listar|ver)_(compras?|cotacoes|cotacao)$|^lancar_compra$|^criar_cotacao$|recebimentos?_compra|devoluc(ao|oes)_compra|^ler_xml_compra$|^listar_a_chegar$|^listar_compras_atrasadas$|^(registrar|ver)_previsao_compra$|^(atualizar|enviar)_cotacao$|^excluir_cotacoes$|^gerar_compras_da_cotacao$|^enviar_pedido_compra$|^listar_envios_pedido_compra$`},
	{Nome: "Vendas e orçamentos", Tags: []string{"Vendas: Orçamentos", "Vendas: Vendas", "Vendas: Devoluções", "Vendas: Vale-compras", "Vendas: Comissões", "Vendas: Metas", "Orçamentos: revisões", "Vendas: Modelos de pedido"},
		Tools: `^(listar|ver|criar|atualizar)_(orcamentos?|vendas?)$|^gerar_venda$|^alterar_situacao_pedido$|^registrar_devolucao$|^conta_da_venda$|^(consultar_vale_compra|prorrogar_vale|documento_vale)$|^enviar_pedidos_para_assinatura$|^relatorio_comissoes$|^consultar_metas$|^opcoes_de_vendas$|^simular_conta_item$|^recompra_venda$|revisoes_orcamento|^criar_revisao_orcamento$|modelos?_pedido|^montar_pedido_de_modelo$|regras_venda_funcionario|^buscar_venda_devolucao$|^consultar_garantia$|^listar_orcamentos_para_retomar$|^(previa_fechamento|fechar)_comissoes$|^agrupar_(orcamentos|vendas)$|^(eventos|copiar|anotar|excluir|enviar)_pedidos?$|^listar_(anotacoes|envios)_pedido$|^item_para_venda$|^(ver|restaurar)_revisao_orcamento$|^registrar_motivo_perda_orcamento$|^(listar_devolucoes|ver_devolucao)$|^devolucoes_da_venda$|^(listar|ver|criar|cancelar)_vales?_compra$|^(listar|criar|atualizar|excluir|copiar)_metas?_venda$|^(listar_fechamentos|desfazer_fechamento)_comissoes$|^enviar_pedido_whatsapp$|^visto_(orcamento|venda)$|^ler_pedido_de_arquivo$`},
	{Nome: "Vendas: saldo flex", Tags: []string{"Vendas: saldo flex"},
		Tools: `^saldo_flex$`}, // CRM-G11: o MCP só lê (ligar, definir a verba e ajustar são de uma pessoa logada)
	{Nome: "Vendas: entregas", Tags: []string{"Vendas: Entregas"},
		Tools: `entrega|^(criar|sugerir)_cargas`},
	{Nome: "Vendas: rotas de visita e campo", Tags: []string{"Vendas: Rotas de visita", "Vendas: Campo"},
		Tools: `rota|visita|^ver_config_campo$|^regras_do_campo$|^conferir_pedido_campo$|^listar_perfis_percentuais$`},
	{Nome: "Vendas: CRM de campo", Tags: []string{"Vendas: CRM de campo"},
		Tools: `^(ver_roteiro|gerar_roteiro)_semana$|^registrar_resultado_visita$|^ver_positivacao$|^ver_cliente_360$|^sugestao_pedido_cliente$|^ver_metas_(ranking|vendedor)$|^definir_metas_vendedor$|^painel_supervisor$|oportunidade|execuc(ao|oes)_pdv|cadencias?|campanhas?_execucao|^otimizar_roteiro_dia$|frequencias?_visita|^(adicionar_visita|reordenar_visitas)_roteiro$`},
	{Nome: "Prospecção", Tags: []string{"Prospecção"}, Tools: `prospeccao|prospeccoes|^criar_lead$|^obter_config_leads$`},
	{Nome: "Financeiro: contas e relatórios", Tags: []string{"Financeiro: Contas a pagar", "Financeiro: Contas a receber", "Financeiro: Resumo", "Financeiro: Relatórios", "Financeiro: Pix", "Financeiro: Cheques recebidos", "Financeiro: Orçamento de despesas", "Financeiro: Adiantamentos a fornecedor", "Financeiro: Crédito do cliente", "Financeiro: Cartões da empresa", "Financeiro: Adicionar com IA"},
		Tools: `^listar_contas_a_(pagar|receber)$|^(criar|baixar|ver|atualizar|cancelar|anotar|duplicar)_lancamento$|^cancelar_confirmacao_lancamento$|^(excluir|ajustar|baixar)_lancamentos(_em_massa)?$|^(eventos|listar_anotacoes)_lancamento$|^enviar_pix_conta_a_receber$|^resumo_financeiro$|^consultar_(dre|fluxo_de_caixa|lancamentos_dre)$|^gerar_pix$|^calcular_(encargos_atraso|desconto_antecipacao)$|anexos_lancamento|^documento_recibo$|^envios_lancamento$|^enviar_documento_lancamento$|^enviar_boleto_email$|^listar_faturas_cartao$|^aging_financeiro$|orcamento_despesas$|adiantamentos?_(fornecedor|cliente)$|^((extrato|saldo)_)?credito_cliente$|cheques?$|^rascunho_lancamento$`},
	{Nome: "Financeiro: condições e cobrança", Tags: []string{"Financeiro: Condições de pagamento", "Financeiro: Cobrança"},
		Tools: `condicao|condicoes|cobranca$|^ver_cobranca_conta$|^ler_regua_cobranca$`},
	{Nome: "Financeiro: bancos, boletos e conciliação", Tags: []string{"Financeiro: Bancos por API", "Financeiro: Boletos bancários", "Financeiro: Conciliação bancária", "Financeiro: Mercado Pago"},
		Tools: `boleto|_inter$|_itau$|_c6$|extrato|conciliacao|conciliar_lote|links?_pagamento|cobrancas_point|^consultar_cobranca_|_banco_api$|mercado_pago`},
	// MCP-62: as notas fiscais são três domínios; cada ferramenta casa com um só (por isso nenhuma expressão usa «nota» solto).
	{Nome: "Fiscal: NFS-e", Tags: []string{"Fiscal: NFS-e", "Fiscal: Atividades de serviço"},
		Tools: `nfse|notas?_servico|atividades?_servico`},
	{Nome: "Fiscal: compras e lotes", Tags: []string{"Fiscal: notas em lote", "Fiscal: Notas de compras", "Entrada de XML por e-mail", "Fiscal: Transações de pagamento", "Fiscal: Intermediadores"},
		Tools: `lotes?_notas|notas_em_lote|notas?_compras?|entrada_xml|compras_sefaz|^consulta_automatica_compras$|intermediador|transac(ao|oes)_pagamento|^listar_pix_inter_pagos$|^ver_prontidao_vinculo_pagamento$`},
	{Nome: "Fiscal: NF-e e NFC-e", Tags: []string{"Fiscal: NF-e", "Fiscal: NFC-e", "Fiscal: Homologação", "Fiscal: IBS e CBS", "Fiscal: Configurações", "Fiscal", "Fiscal: Rejeições da SEFAZ"},
		Tools: `nfe|nfce|nota_fiscal|notas_fiscais|homologacao|^explicar_ibscbs$|vinculos?_pagamento_nota|^vincular_pagamento_nota$|^opcoes_fiscais$|^salvar_simples_rtc$|^salvar_numeracao_producao$|^baixar_danfe_pdf$|^consultar_cadastro_sefaz$|^ver_financeiro_da_nota$|^fiscal_divergencias_cadastro$|^explicar_rejeicao_sefaz$|^listar_obrigacoes_fiscais$|modelos?_email_fiscal$`},
	{Nome: "Fiscal: MDF-e", Tags: []string{"Fiscal: MDF-e"}, Tools: `mdfe`},
	{Nome: "Fiscal: pacote do contador", Tags: []string{"Fiscal: pacote do contador"}, Tools: `pacote_contador|pacotes_contador|^contar_pacote_contador$|^gerar_pacote_contador$`},
	{Nome: "Contador: portal", Tags: []string{"Contador: portal"}, Tools: `^contador_`},
	{Nome: "Validade de links", Tags: []string{"Validade de links"}, Tools: `_link_publico$`},
	{Nome: "Relatórios", Tags: []string{"Relatórios", "Relatórios personalizados", "Relatórios agendados"}, Tools: `^clientes_em_risco$|^carteira_do_cliente$|^rfm_do_cliente$|^analise_despesas$|^giro_estoque$|^projecao_financeira$|^aliquotas_loja$|^(listar|gerar)_relatorios?$|relatorio_personalizado|relatorios_personalizados|fontes_relatorio|^grupos_compartilhar_relatorio$|agendamentos?_relatorio`},
	{Nome: "Painel", Tags: []string{"Painel"}, Tools: `painel`},
	{Nome: "Agenda", Tags: []string{"Agenda"}, Tools: `agenda|compromisso|^criar_(tarefa|lembrete)$|^agendar_retorno$`},
	{Nome: "Aprovações", Tags: []string{"Aprovações"}, Tools: `aprovacao|aprovacoes|^obter_alcada$|^listar_creditos_preautorizados$`},
	{Nome: "Notificações", Tags: []string{"Notificações"}, Tools: `notificacoes|^(ler|salvar)_preferencias_notificacao$|^pessoas_para_mencionar$`},
	{Nome: "Comunicados", Tags: []string{"Comunicados"}, Tools: `comunicado`},
	{Nome: "Eventos", Tags: []string{"Eventos"}, Tools: `^(listar|catalogo)_eventos$`},
	{Nome: "Webhooks", Tags: []string{"Webhooks", "Automação"}, Tools: `webhook|^listar_gatilhos_automacao$`},
	{Nome: "Segurança", Tags: []string{"Segurança", "Acesso: delegação"}, Tools: `alertas_seguranca|^(listar|verificar)_trilha_acesso$|^meu_historico_acesso$|^listar_emergencias$|^listar_registros$|^obter_registro$`},
	{Nome: "Inteligência artificial", Tags: []string{"Inteligência artificial", "IA"}, Tools: `^ia_|_ia$|^listar_acoes_ia$`},
	{Nome: "Integrações", Tags: []string{"Integrações"}, Tools: `integracao|integracoes|^status_integracao$`},
	{Nome: "Canais de venda", Tags: []string{"Canais de venda"}, Tools: `canal|canais|anuncio`},
	{Nome: "Canais de mensagem", Tags: []string{"Canais de mensagem", "Conversas", "Atendimento por IA", "Telegram"}, Tools: `^listar_(canais_mensagem|fila_mensagens|consentimentos_mensagem|conversas)$|^ver_conversa$|^responder_conversa$|^ver_arquivos_sem_cadastro$|^apagar_arquivos_sem_cadastro$|consentimento_whatsapp|^estado_telegram$|^estado_whatsapp_oficial$|^listar_modelos_whatsapp_oficial$|^uso_whatsapp_oficial$`},
	{Nome: "Marketing", Tags: []string{"Marketing", "Marketing: Fidelidade"}, Tools: `promocao|promocoes|marketing|jornadas?_email|etiquetas?_cliente|etiquetas_clientes|consentimento_email|contar_publico|^consultar_roi$|^(saldo|resgatar_pontos)_fidelidade$`},
	{Nome: "Preços dos concorrentes", Tags: []string{"Preços dos concorrentes"}, Tools: `concorrente|ranking_preco_item`},
	{Nome: "Migração do GestãoClick", Tags: []string{"Migração do GestãoClick"}, Tools: `migracao`},
	{Nome: "Configurações da empresa", Tags: []string{"Configurações", "Configurações: Numerações", "Conta"},
		Tools: `^ver_plano_da_empresa$|^consultar_servicos_do_plano$|^obter_(config_gerais|dados_empresa|numeracoes|config_emails|transporte_emails)$|^(atualizar|criar|listar)_lojas?(_gestao)?$|avisos_email|^(sugerir|listar)_permissoes(_grupo)?$|^consultar_fechamento_periodo$|^meus_limites$|^meus_campos_protegidos$|^explicar_meu_acesso$|^simular_acesso$|^relatorio_piloto_acesso$`},
	{Nome: "Vendas: pesquisa de satisfação", Tags: []string{"Vendas: pesquisa de satisfação"}, Tools: `^resultado_satisfacao$`},
	{Nome: "Catálogo público", Tags: []string{"Catálogo público", "Catálogo: link público"}, Tools: `^(gerar_catalogo|listar_catalogos)$`},
	{Nome: "Cadastros: portal do cliente", Tags: []string{"Cadastros: Portal do cliente", "Cadastros: Portal do cliente (link público)"}, Tools: `portal_cliente`},
	{Nome: "Financeiro: conciliação de cartões", Tags: []string{"Financeiro: conciliação de cartões"}, Tools: `^divergencias_taxa$|^recebiveis_cartao$|^resumo_cartoes$|^config_cartao$|^(listar|linhas)_repasses?_cartao$|^listar_arquivos_cartao$|^candidatos_conta_cartao$`},
	{Nome: "Aparelhos e sessões", Tags: []string{"Aparelhos e sessões"}, Tools: `^listar_minhas_sessoes$`},
	{Nome: "Equipes", Tags: []string{"Equipes"}, Tools: `^(listar_equipes|obter_equipe)$`},
	{Nome: "Grupo econômico", Tags: []string{"Grupo econômico"}, Tools: `^listar_empresas_do_grupo$|^gestao_grupo_economico$`},
	{Nome: "Vendas: frete", Tags: []string{"Vendas: Frete"}, Tools: `^cotar_frete$`},
	{Nome: "Catálogo de campos", Tags: []string{}, Tools: `^consultar_catalogo_campo$`},

	// ---- Exceções aceitas (não terão ferramenta) ----
	{Nome: "Identidade e acesso", Tags: []string{"Autenticação", "Contador: acesso", "Contabilidade", "OAuth"},
		Aceito: "login, 2FA, senha, OAuth e convites do contador são a identidade de quem chama: o agente já entra com a chave de API ou o token OAuth, e o dono concede acessos só pela tela"},
	{Nome: "Console do dono da plataforma", Tags: []string{"Plataforma (dono)", "Plataforma", "WhatsApp da plataforma", "E-mail da plataforma", "Observabilidade", "Suporte"},
		Aceito: "operação da plataforma (console do dono em outro host), webhooks de entrada de terceiros e chamados de suporte; não são dados da empresa"},
	{Nome: "Preferências da pessoa", Tags: []string{"Preferências"},
		Aceito: "preferências de tela (tema, colunas) de quem está logado; não têm sentido para um agente"},
	{Nome: "Termos de uso", Tags: []string{"Termos de uso"},
		Aceito: "CD-46: ler e aceitar os termos é ato da própria pessoa, na tela; um agente não aceita contrato em nome de ninguém"},
	{Nome: "Links públicos", Tags: []string{"Fiscal: link público", "Vendas: link público"},
		Aceito: "páginas públicas por token enviadas ao cliente final; o agente gera o link pelas ferramentas de criar e enviar"},
	{Nome: "Conversa do Assistente", Tags: []string{"Conversa que opera o ERP"},
		Aceito: "é o próprio assistente de IA do ERP (voz e pedido vivo); o agente MCP já faz o papel dele"},
	{Nome: "Fila de aprovações do MCP", Tags: []string{"Aprovações do MCP"},
		Aceito: "aprovar a escrita de um agente é decisão humana por desenho (P-01b): oferecer ferramenta aqui deixaria o agente aprovar a si mesmo"},
	{Nome: "Arquivos e importações em massa", Tags: []string{"Cadastros: anexos", "Cadastros: importação", "Itens: importação", "Financeiro: importação de lançamentos", "Vendas: Orçamentos (importação)", "Vendas: Vendas (importação)", "Vendas: importação de pedidos"},
		Aceito: "envio de arquivo (anexo, CSV/XLSX) com mapeamento de colunas feito na tela; o agente cria os registros pelas ferramentas criar_*"},
	{Nome: "Segredos e certificados", Tags: []string{"Configurações: e-mails", "Fiscal: Certificado digital"},
		Aceito: "carregam senha SMTP e certificado A1: segredo nunca passa pelo agente (a configuração de e-mails só se LÊ, sem segredo, em obter_config_emails (MCP-31) e obter_transporte_emails (CON-09))"},

	{Nome: "Exportação dos dados da empresa", Tags: []string{"Configurações: exportação dos dados da empresa"},
		Aceito: "EXP-01: leva todos os dados da empresa num ZIP; só o administrador pede, no navegador, reconfirmando a senha (e o código de duas etapas), e baixa por link de uso único. Agente de IA ou chave de API nunca exportam a empresa inteira (dado sensível)"},

	{Nome: "Configuração inicial", Tags: []string{"Configuração inicial"}, Tools: `^(onboarding_status|status_dados_exemplo|carregar_dados_exemplo)$`},
	// Configuração inicial: o passo a passo «Configurar o Nitrous» é conduzido por uma pessoa em tela cheia; o agente só consulta o andamento (onboarding_status).

	// ---- Lacunas (viram linha do BACKLOG; ver docs/mcp-paridade.md) ----
	{Nome: "Vendas: opções auxiliares", Tags: []string{"Vendas: Opções auxiliares"},
		Tools: `^(listar|salvar|excluir|ordenar)_(situacao|situacoes)_pedido$|^(listar|salvar|excluir)_(canal|canais)_venda$|^(listar|salvar|excluir)_(forma|formas)_pagamento$|^(listar|salvar|excluir)_(mensagem|mensagens)_venda$|^texto_whatsapp_venda$|^(listar|salvar|excluir)_(motivo|motivos)_perda$|^(obter|salvar)_(config|numeracao)_vendas$|^(listar|salvar|excluir)_regras?_frete$`},
	{Nome: "Financeiro: opções auxiliares, contas fixas e transferências", Tags: []string{"Financeiro: Opções auxiliares", "Financeiro: Contas fixas", "Financeiro: Transferências"},
		Tools: `^(listar|salvar|excluir)_conta_plano$|^listar_plano_contas$|^(listar|salvar|excluir|ordenar)_categorias?_dre$|^(listar|ver|salvar|excluir)_contas?_bancarias?$|^(listar|salvar|excluir|ordenar)_situac(ao|oes)_financeiro$|^(listar|salvar|excluir)_formas?_financeiro$|^(listar|salvar|excluir)_tabelas?_rateio$|^(listar|salvar)_modelos?_email_financeiro$|^(obter|salvar)_(config|numeracao)_financeiro$|^(listar|ver|salvar|excluir|pausar|reativar)_contas?_fixas?$|^gerar_faturas?_contas?_fixas?$|^gerar_fatura_conta_fixa$|^transferir_entre_contas$|^(listar|excluir)_transferencias?_contas$`},
	{Nome: "Fiscal: tributações, naturezas e configurações", Tags: []string{"Fiscal: Tributações", "Fiscal: Naturezas de operação", "Fiscal: Configurações NFS-e"},
		Tools: `^(listar|ver|salvar|excluir)_(tributacoes|tributacao|naturezas|natureza)$|^(obter|salvar)_config_emissao_servicos$|^(listar|ver|criar|atualizar|excluir)_regras?_ncm$`},
}

// Cobertura por operação dos domínios que saíram de «parcial» (MCP-07). Cada operação HTTP do domínio está em UMA das duas listas:
// a ferramenta MCP que a cobre, ou a exceção aceita com o motivo escrito. Operação nova no OpenAPI desses domínios reprova o teste
// até ganhar uma linha aqui.
var dominiosPorOperacao = []string{"Prospecção", "Painel", "Inteligência artificial", "Integrações", "Preços dos concorrentes", "Migração do GestãoClick", "Financeiro: conciliação de cartões",
	"Canais de mensagem", "Grupo econômico", "Aparelhos e sessões", "Equipes", "Segurança", "Configuração inicial", "Eventos", "Cadastros: portal do cliente", "Vendas: pesquisa de satisfação", "Catálogo público",
	"Relatórios", "Webhooks", "Aprovações", "Notificações", "Comunicados", "Financeiro: condições e cobrança",
	"Agenda", "Fiscal: pacote do contador", "Vendas: rotas de visita e campo", "Vendas: entregas", "Vendas: frete", "Itens: opções auxiliares",
	"Cadastros: opções auxiliares", "Fiscal: tributações, naturezas e configurações", "Vendas: opções auxiliares", "Estoque: opções auxiliares e compras de serviços",
	"Financeiro: opções auxiliares, contas fixas e transferências", "Estoque: cotações e compras", "Contador: portal", "Configurações da empresa", "Cadastros: pessoas", "Estoque", "Marketing", "Financeiro: contas e relatórios", "Itens", "Vendas e orçamentos",
	"Financeiro: bancos, boletos e conciliação", "Canais de venda", "Cadastros: carteira e territórios",
	"Consultas externas", "Fiscal: NFS-e", "Fiscal: compras e lotes", "Fiscal: NF-e e NFC-e", "Validade de links"}

// operacaoCoberta: id da operação no OpenAPI -> ferramenta MCP.
var operacaoCoberta = map[string]string{
	// LINK-01: três ferramentas para o link de qualquer documento (o argumento tipo escolhe); os prazos estão em operacaoAceita
	"ver-link-orcamento":               "ver_link_publico",
	"cancelar-link-orcamento":          "cancelar_link_publico",
	"gerar-link-orcamento":             "gerar_link_publico",
	"ver-link-venda":                   "ver_link_publico",
	"cancelar-link-venda":              "cancelar_link_publico",
	"gerar-link-venda":                 "gerar_link_publico",
	"ver-link-nfe":                     "ver_link_publico",
	"cancelar-link-nfe":                "cancelar_link_publico",
	"gerar-link-nfe":                   "gerar_link_publico",
	"ver-link-nfce":                    "ver_link_publico",
	"ver-link-nfse":                    "ver_link_publico",
	"cancelar-link-nfse":               "cancelar_link_publico",
	"gerar-link-nfse":                  "gerar_link_publico",
	"substituir-nfse":                  "substituir_nfse",
	"cancelar-link-nfce":               "cancelar_link_publico",
	"gerar-link-nfce":                  "gerar_link_publico",
	"ver-link-cotacao-fornecedor":      "ver_link_publico",
	"cancelar-link-cotacao-fornecedor": "cancelar_link_publico",
	"gerar-link-cotacao-fornecedor":    "gerar_link_publico",
	"ver-link-pacote-contador":         "ver_link_publico",
	"cancelar-link-pacote-contador":    "cancelar_link_publico",
	"gerar-link-pacote-contador":       "gerar_link_publico",
	"ver-link-campanha":                "ver_link_publico",
	"cancelar-link-campanha":           "cancelar_link_publico",
	// PERM-04: Equipes (leitura pelo agente; criar, mover, excluir e pôr gente na equipe é da tela).
	"listar-equipes": "listar_equipes",
	"obter-equipe":   "obter_equipe",
	// NPS-01: resultado da pesquisa de satisfação (a configuração e a rota de teste estão em operacaoAceita)
	"resultado-satisfacao": "resultado_satisfacao",
	// EMP-04: o plano da empresa
	"conta-plano": "ver_plano_da_empresa",
	// MCP-71A: os serviços do plano
	"conta-servicos": "consultar_servicos_do_plano",
	// MCP-60: Consultas externas
	"consultar-cnpj": "consultar_cnpj", "consultar-cep": "consultar_cep", "consultar-municipios": "consultar_municipio", "consultar-ncm": "consultar_ncm", "consultar-cfop": "consultar_cfop", "consultar-cest": "consultar_cest",
	// MCP-62: NFS-e e atividades de serviço
	"listar-nfse": "listar_notas_servico", "criar-nfse": "criar_nota_servico", "calcular-nfse": "calcular_nota_servico", "obter-nfse": "ver_nota_servico",
	"atualizar-nfse": "atualizar_nota_servico", "de-venda-nfse": "gerar_nfse_de_venda", "nota-do-recebimento": "ver_nfse_do_recebimento",
	"emitir-nfse-de-recebimento": "emitir_nfse_de_recebimento", "emitir-nfse": "emitir_nfse", "consultar-nfse": "consultar_nfse",
	"eventos-nfse": "listar_eventos_nota_servico", "envios-nfse": "listar_envios_nota_servico", "email-nfse": "enviar_nfse_email",
	"danfse-nfse": "baixar_danfse_pdf", "importar-xml-nfse": "importar_xml_nfse",
	// NFSR-01: NFS-e recebida e a conta a pagar
	"obter-nfse-recebida": "ver_nfse_recebida", "lancar-conta-pagar-nfse-recebida": "lancar_conta_pagar_nfse_recebida",
	"listar-atividades-servico": "listar_atividades_servico", "criar-atividade-servico": "criar_atividade_servico", "obter-atividade-servico": "ver_atividade_servico",
	"listar-opcoes-ibscbs-nfse": "listar_opcoes_ibscbs_nfse",
	// MCP-66: as duas que o MCP-62 tinha deixado como exceção, só pela fila de aprovação
	"atualizar-atividade-servico": "atualizar_atividade_servico", "excluir-atividade-servico": "excluir_atividade_servico",
	// CON-10: entrada de XML por e-mail (só a leitura; o resto está em operacaoAceita)
	"consultar-entrada-xml": "consultar_entrada_xml", "listar-mensagens-entrada-xml": "listar_entrada_xml_mensagens",
	// MCP-63: Fiscal: compras e lotes (25 operações; importar, o XML, rodar a consulta e excluir a nota de compra estão em operacaoAceita)
	"criar-lote-notas": "gerar_notas_em_lote", "listar-lotes-notas": "listar_lotes_notas", "ver-lote-notas": "ver_lote_notas",
	"cancelar-lote-notas": "cancelar_lote_notas", "repetir-lote-notas": "repetir_lote_notas",
	"listar-notas-compras": "listar_notas_compras", "receber-xml-nota-compra": "receber_xml_nota_compra", "obter-nota-compra": "ver_nota_compra",
	"consultar-compras-sefaz": "consultar_compras_sefaz", "consulta-automatica-compras": "consulta_automatica_compras", "manifestar-nota-compra": "manifestar_nota_compra",
	"listar-transacoes-pagamento": "listar_transacoes_pagamento", "criar-transacao-pagamento": "criar_transacao_pagamento",
	"listar-pix-inter-pagos": "listar_pix_inter_pagos", "prontidao-vinculo-pagamento": "ver_prontidao_vinculo_pagamento",
	"listar-regras-ncm": "listar_regras_ncm", "criar-regra-ncm": "criar_regra_ncm", "obter-regra-ncm": "ver_regra_ncm", "atualizar-regra-ncm": "atualizar_regra_ncm", "excluir-regra-ncm": "excluir_regra_ncm",
	"listar-intermediadores": "listar_intermediadores", "criar-intermediador": "criar_intermediador", "obter-intermediador": "ver_intermediador",
	// MCP-64: as três que o MCP-63 tinha deixado como exceção (o escopo mcp:write leva fiscal.auxiliares.editar e excluir desde o MCP-06)
	"atualizar-intermediador": "atualizar_intermediador", "excluir-intermediador": "excluir_intermediador", "excluir-transacao-pagamento": "excluir_transacao_pagamento",
	// MCP-64: Fiscal: NF-e e NFC-e (79 operações; as duas rotas de modelo usam a mesma ferramenta)
	"obter-config-fiscal": "opcoes_fiscais", "obter-recursos-nfe": "opcoes_fiscais", "salvar-numeracao-producao": "salvar_numeracao_producao", "divergencias-fiscais": "fiscal_divergencias_cadastro",
	"estado-homologacao": "ver_homologacao", "rodar-homologacao": "rodar_homologacao", "checar-homologacao": "checar_homologacao",
	"explicar-ibscbs": "explicar_ibscbs", "explicar-rejeicao-sefaz": "explicar_rejeicao_sefaz",
	"listar-nfe": "listar_notas_fiscais", "listar-nfce": "listar_notas_fiscais",
	"criar-nfe": "criar_nota_fiscal", "criar-nfce": "criar_nota_fiscal",
	"calcular-nfe": "calcular_nota_fiscal", "calcular-nfce": "calcular_nota_fiscal",
	"obter-nfe": "ver_nota_fiscal", "obter-nfce": "ver_nota_fiscal",
	"de-venda-nfe": "gerar_nota_fiscal_de_venda", "de-venda-nfce": "gerar_nota_fiscal_de_venda",
	"de-transferencia-nfe": "gerar_nfe_de_transferencia", "de-devolucao-nfe": "gerar_nfe_devolucao",
	"emitir-nfe": "emitir_nfe", "emitir-nfce": "emitir_nfe",
	"emitir-nfe-svc": "emitir_nfe_contingencia_svc",                                                     // svc-55: mesma classe de aprovação da emissão
	"conferir-nfe":   "conferir_nota_antes_de_emitir", "conferir-nfce": "conferir_nota_antes_de_emitir", // FIS-01: só lê; mesmo service da tela
	"consultar-nfe": "consultar_nfe", "consultar-nfce": "consultar_nfe",
	"conciliar-nfe": "conciliar_nfe", "conciliar-nfce": "conciliar_nfe",
	"cancelar-nfe": "cancelar_nfe", "cancelar-nfce": "cancelar_nfe", "cancelar-nfce-por-substituicao": "cancelar_nfce_por_substituicao",
	"listar-contingencias": "listar_contingencias_nfce", "listar-contingencias-nfe": "listar_contingencias_nfe",
	"cartas-nfe": "listar_cartas_correcao_nfe", "cartas-nota-nfe": "listar_cartas_correcao_nfe",
	"inutilizacoes-nfe": "listar_inutilizacoes_nota_fiscal", "inutilizacoes-nfce": "listar_inutilizacoes_nota_fiscal",
	"numeros-pulados-nfe": "listar_numeros_pulados_nota_fiscal", "numeros-pulados-nfce": "listar_numeros_pulados_nota_fiscal",
	"envios-nfe": "listar_envios_nota_fiscal", "envios-nfce": "listar_envios_nota_fiscal",
	"eventos-nfe": "listar_eventos_nota_fiscal", "eventos-nfce": "listar_eventos_nota_fiscal",
	"email-nfe": "enviar_nota_fiscal_email", "email-nfce": "enviar_nota_fiscal_email",
	"danfe-pdf-nfe": "baixar_danfe_pdf", "danfe-pdf-nfce": "baixar_danfe_pdf", "danfe-pdf-nota-compra": "baixar_danfe_pdf",
	"financeiro-nfe": "ver_financeiro_da_nota", "financeiro-nfce": "ver_financeiro_da_nota",
	"diagnosticar-locais-nfe": "diagnosticar_locais_nfe",
	"vinculos-pagamento-nfe":  "listar_vinculos_pagamento_nota", "vinculos-pagamento-nfce": "listar_vinculos_pagamento_nota",
	"vincular-pagamento-nfe": "vincular_pagamento_nota", "vincular-pagamento-nfce": "vincular_pagamento_nota",
	"cancelar-vinculo-pagamento-nfe": "cancelar_vinculo_pagamento_nota", "cancelar-vinculo-pagamento-nfce": "cancelar_vinculo_pagamento_nota",
	"conferir-vinculo-pagamento-nfe": "conferir_vinculo_pagamento_nota", "conferir-vinculo-pagamento-nfce": "conferir_vinculo_pagamento_nota",
	// Prospecção
	"listar-prospeccoes":   "listar_prospeccoes",
	"detalhe-prospeccao":   "ver_prospeccao",
	"prospeccoes-proximas": "prospeccoes_proximas",
	"situacao-prospeccao":  "atualizar_situacao_prospeccao",
	"converter-prospeccao": "converter_prospeccao_em_cliente",
	"config-leads":         "obter_config_leads",
	"criar-lead":           "criar_lead",
	// Painel
	"catalogo-painel":    "listar_widgets_painel",
	"dados-painel":       "consultar_painel",
	"modelos-painel":     "modelos_painel",
	"inicial-painel":     "painel_inicial",
	"implantacao-painel": "implantacao_painel",
	// Inteligência artificial
	"uso-ia":               "ia_uso",
	"listar-acoes-ia":      "listar_acoes_ia",
	"listar-provedores-ia": "listar_provedores_ia",
	"ultimo-ia-resumo":     "ia_resumo_ultimo",
	// Integrações
	"catalogo-integracoes": "listar_integracoes",
	"obter-integracao":     "status_integracao",
	"status-google":        "status_integracao_google",
	"atividade-integracao": "atividade_integracao",
	"sugerir-integracao":   "registrar_sugestao_integracao",
	// Preços dos concorrentes (criar o envio e gravar as linhas são um passo só em registrar_precos_concorrente)
	"listar-concorrentes":                      "listar_concorrentes",
	"criar-concorrente":                        "criar_concorrente",
	"editar-concorrente":                       "atualizar_concorrente",
	"gasto-ia-concorrentes":                    "gasto_ia_concorrentes",
	"listar-envios-concorrentes":               "listar_envios_concorrentes",
	"criar-envio-concorrente":                  "registrar_precos_concorrente",
	"gravar-envio-concorrente":                 "registrar_precos_concorrente",
	"obter-envio-concorrente":                  "ver_envio_concorrente",
	"descartar-envio-concorrente":              "descartar_envio_concorrente",
	"comparar-precos-concorrentes":             "comparar_precos_concorrentes",
	"ranking-preco-concorrentes":               "ranking_preco_item",
	"listar-produtos-sem-ligacao-concorrentes": "listar_produtos_sem_ligacao_concorrentes",
	"ligar-produto-concorrente":                "ligar_produto_concorrente",
	// Migração do GestãoClick (a prévia do lote da planilha é a mesma de previa_migracao_gestaoclick, que recebe o conteúdo direto)
	"obter-conexao-gestaoclick":                    "status_migracao_gestaoclick_api",
	"recursos-migracao-gestaoclick":                "status_migracao_gestaoclick_api",
	"listar-migracoes-gestaoclick-api":             "status_migracao_gestaoclick_api",
	"obter-migracao-gestaoclick-api":               "status_migracao_gestaoclick_api",
	"salvar-mapa-lojas-gestaoclick":                "salvar_mapa_migracao_gestaoclick",
	"testar-conexao-gestaoclick":                   "testar_conexao_migracao_gestaoclick",
	"contagens-migracao-gestaoclick-api":           "contar_migracao_gestaoclick_api",
	"previa-migracao-gestaoclick-api":              "previa_migracao_gestaoclick_api",
	"previa-desfazer-migracao-gestaoclick":         "previa_desfazer_migracao_gestaoclick",
	"ver-previa-migracao-gestaoclick-api":          "previa_migracao_gestaoclick_api",
	"iniciar-migracao-gestaoclick-api":             "iniciar_migracao_gestaoclick_api",
	"cancelar-migracao-gestaoclick-api":            "cancelar_migracao_gestaoclick_api",
	"retomar-migracao-gestaoclick-api":             "retomar_migracao_gestaoclick_api",
	"relatorio-migracao-gestaoclick-api":           "relatorio_migracao_gestaoclick_api",
	"listar-historico-gestaoclick":                 "listar_historico_migracao_gestaoclick",
	"listar-lotes-migracao":                        "listar_lotes_migracao",
	"obter-lote-migracao":                          "ver_lote_migracao",
	"previa-lote-migracao":                         "previa_migracao_gestaoclick",
	"relatorio-lote-migracao":                      "relatorio_lote_migracao",
	"listar-conferencias-migracao-gestaoclick-api": "conferir_migracao",
	"obter-conferencia-migracao-gestaoclick-api":   "conferir_migracao",
	"conferir-migracao-gestaoclick-api":            "iniciar_conferencia_migracao",
	// Financeiro: conciliação de cartões (MCP-35: as 7 leituras; as 9 escritas estão em operacaoAceita)
	"resumo-cartoes":             "resumo_cartoes",
	"config-cartoes":             "config_cartao",
	"listar-parcelas-cartoes":    "recebiveis_cartao",
	"candidatos-parcela-cartoes": "candidatos_conta_cartao",
	"listar-repasses-cartoes":    "listar_repasses_cartao",
	"linhas-repasse-cartoes":     "linhas_repasse_cartao",
	"listar-arquivos-cartoes":    "listar_arquivos_cartao",
	// MCP-36: Canais de mensagem (3 leituras; as 3 escritas estão em operacaoAceita)
	"listar-canais-mensagem":         "listar_canais_mensagem",
	"listar-fila-mensagens":          "listar_fila_mensagens",
	"listar-consentimentos-mensagem": "listar_consentimentos_mensagem",
	// WhatsApp oficial (Meta): as três leituras (estado, modelos e uso por categoria); o envio e o webhook estão em operacaoAceita
	"estado-whatsapp-oficial":         "estado_whatsapp_oficial",
	"listar-modelos-whatsapp-oficial": "listar_modelos_whatsapp_oficial",
	"uso-whatsapp-oficial":            "uso_whatsapp_oficial",
	// CON-11: o estado do Telegram da empresa (as demais rotas do Telegram estão em operacaoAceita)
	"telegram-empresa": "estado_telegram",
	// CH: caixa de conversas e envio do PDF do pedido (as escritas sempre esperam uma pessoa)
	"listar-conversas":             "listar_conversas",
	"ver-conversa":                 "ver_conversa",
	"responder-conversa":           "responder_conversa",
	"ver-arquivos-sem-cadastro":    "ver_arquivos_sem_cadastro",
	"apagar-arquivos-sem-cadastro": "apagar_arquivos_sem_cadastro",
	"enviar-whatsapp-orcamento":    "enviar_pedido_whatsapp",
	"enviar-whatsapp-venda":        "enviar_pedido_whatsapp",
	// Grupo econômico (2 leituras; as 5 que mexem em acesso entre empresas estão em operacaoAceita)
	// SES-01: aparelhos e sessões (5 operações: 1 com ferramenta e 4 exceções aceitas).
	"listar-minhas-sessoes":    "listar_minhas_sessoes",
	"meus-limites":             "meus_limites",            // PERM-08: os limites de valor de quem conectou o agente (leitura, sem permissão)
	"obter-meu-acesso":         "explicar_meu_acesso",     // PERM-29: o que a pessoa que conectou o agente pode fazer, com os limites
	"explicar-meu-acesso":      "explicar_meu_acesso",     // PERM-29: por que pode (ou não) uma ação
	"simular-acesso":           "simular_acesso",          // PERM-29: simulação sem efeito (só com config.grupos)
	"relatorio-piloto-acesso":  "relatorio_piloto_acesso", // PERM-34: relatório da sombra do piloto (só leitura, config.grupos)
	"meus-campos-protegidos":   "meus_campos_protegidos",  // PERM-17: as restrições de campo de quem conectou o agente
	"listar-empresas-do-grupo": "listar_empresas_do_grupo",
	"gestao-grupo-economico":   "gestao_grupo_economico",
	// Segurança
	"listar-alertas-seguranca": "listar_alertas_seguranca",
	"listar-registros":         "listar_registros", // REG-03
	"obter-registro":           "obter_registro",   // REG-05
	// PERM-27: a trilha de acesso (a leitura do auditor, a verificação da cadeia e o histórico da própria pessoa)
	"listar-trilha-acesso": "listar_trilha_acesso", "verificar-trilha-acesso": "verificar_trilha_acesso", "meu-historico-acesso": "meu_historico_acesso", "listar-emergencias": "listar_emergencias",
	// PERM-38: relatório de uso de IA (agregado, sem conversas)
	"relatorio-uso-ia": "uso_ia",
	"meu-uso-ia":       "meu_uso_ia",
	// Configuração inicial (a leitura; as 4 escritas do guia de tela estão em operacaoAceita)
	"ler-onboarding": "onboarding_status",
	// DEMO-01: dados de exemplo (a remoção está em operacaoAceita)
	"status-dados-exemplo": "status_dados_exemplo", "carregar-dados-exemplo": "carregar_dados_exemplo",
	// Eventos
	"listar-eventos":      "listar_eventos",
	"catalogo-de-eventos": "catalogo_eventos",
	// Catálogo público (listar e gerar; revogar, o PDF logado e as 3 públicas estão em operacaoAceita)
	"listar-catalogos": "listar_catalogos",
	"criar-catalogo":   "gerar_catalogo",
	// Cadastros: portal do cliente (listar e enviar; revogar e as 4 públicas estão em operacaoAceita)
	"listar-portal-cliente": "listar_portal_cliente",
	"enviar-portal-cliente": "enviar_portal_cliente",
	// MCP-37: Relatórios (as 3 tags). As leituras têm ferramenta; as escritas e os arquivos estão em operacaoAceita, com o motivo.
	"listar-relatorios":                         "listar_relatorios",
	"gerar-relatorio":                           "gerar_relatorio",
	"carteira-em-risco":                         "clientes_em_risco",
	"carteira-do-cliente":                       "carteira_do_cliente",
	"rfm-do-cliente":                            "rfm_do_cliente",
	"conta-da-venda":                            "conta_da_venda",
	"aliquotas-loja":                            "aliquotas_loja",
	"listar-fontes-personalizados":              "listar_fontes_relatorio_personalizado",
	"listar-relatorios-personalizados":          "listar_relatorios_personalizados",
	"obter-relatorio-personalizado":             "obter_relatorio_personalizado",
	"listar-grupos-compartilhar-personalizados": "grupos_compartilhar_relatorio",
	"gerar-relatorio-personalizado":             "gerar_relatorio_personalizado",
	"gerar-previa-personalizado":                "previa_relatorio_personalizado",
	"criar-relatorio-personalizado":             "salvar_relatorio_personalizado",
	"atualizar-relatorio-personalizado":         "salvar_relatorio_personalizado",
	"excluir-relatorio-personalizado":           "excluir_relatorio_personalizado",
	"listar-relatorios-agendados":               "listar_agendamentos_relatorio",
	"obter-relatorio-agendado":                  "obter_agendamento_relatorio",
	"opcoes-relatorios-agendados":               "opcoes_agendamento_relatorio",
	"historico-relatorio-agendado":              "historico_agendamento_relatorio",
	// MCP-37: Webhooks (as 6 leituras e a pausa; as 6 outras escritas estão em operacaoAceita)
	"listar-webhooks":            "listar_webhooks",
	"obter-webhook":              "obter_webhook",
	"tipos-de-evento-de-webhook": "tipos_evento_webhook",
	"criar-webhook":              "criar_webhook",
	"pausar-webhook":             "desligar_webhook",
	"listar-entregas-de-webhook": "listar_entregas_webhook",
	"obter-entrega-de-webhook":   "obter_entrega_webhook",
	// CON-06: automação aberta (o exemplo de cada gatilho vem no catálogo; a assinatura é um webhook e aparece em listar_webhooks, com a origem)
	"listar-gatilhos-de-automacao":     "listar_gatilhos_automacao",
	"amostras-de-gatilho-de-automacao": "listar_gatilhos_automacao",
	"listar-assinaturas-de-automacao":  "listar_webhooks",
	// MCP-38: Aprovações (as 4 leituras e o pedido; aprovar, rejeitar e mexer na alçada estão em operacaoAceita)
	"listar-aprovacoes":                  "listar_aprovacoes",
	"listar-creditos-preautorizados":     "listar_creditos_preautorizados", // PERM-16b
	"obter-config-credito-preautorizado": "listar_creditos_preautorizados",
	"situacao-aprovacao":                 "situacao_aprovacao",
	"solicitar-aprovacao":                "solicitar_aprovacao",
	"obter-alcada":                       "obter_alcada",
	// MCP-38: Notificações (os avisos e as preferências; marcar como lido e restaurar o padrão estão em operacaoAceita)
	"listar-pessoas-mencionaveis":      "pessoas_para_mencionar",
	"listar-notificacoes":              "listar_notificacoes",
	"contar-notificacoes-nao-lidas":    "contar_notificacoes_nao_lidas",
	"ler-preferencias-notificacoes":    "ler_preferencias_notificacao",
	"salvar-preferencias-notificacoes": "salvar_preferencias_notificacao",
	// LX-12: Comunicados (publicar e as duas listas com quem leu; as operações da pessoa logada e da tela estão em operacaoAceita)
	"listar-comunicados-recebidos": "listar_comunicados", "listar-comunicados-gestao": "listar_comunicados", "listar-leituras-comunicado": "listar_comunicados",
	"publicar-comunicado": "publicar_comunicado",
	// MCP-38: Financeiro: Cobrança (leituras e a anotação de um contato já feito; a configuração da régua e a saída do cliente estão em operacaoAceita)
	"ler-cobranca-config":        "ler_regua_cobranca",
	"sugerir-encargos-cobranca":  "calcular_encargos_atraso",
	"ver-cobranca-conta":         "ver_cobranca_conta",
	"registrar-contato-cobranca": "registrar_contato_cobranca",
	// MCP-38: Financeiro: Condições de pagamento (criar e atualizar são a mesma ferramenta; duplicar está em operacaoAceita)
	"listar-condicoes-pagamento":   "listar_condicoes_pagamento",
	"ver-condicao-pagamento":       "ver_condicao_pagamento",
	"criar-condicao-pagamento":     "salvar_condicao_pagamento",
	"atualizar-condicao-pagamento": "salvar_condicao_pagamento",
	"simular-condicao-pagamento":   "simular_condicao_pagamento",
	"sugerir-desconto-antecipacao": "calcular_desconto_antecipacao",
	// MCP-39: Agenda (o item em todas as operações; preferências e o link do calendário estão em operacaoAceita)
	"listar-agenda":          "listar_agenda",
	"agenda-por-origem":      "agenda_por_origem",
	"agenda-de-hoje":         "agenda_de_hoje",
	"agenda-pessoas":         "pessoas_da_agenda",
	"agenda-disponibilidade": "disponibilidade_agenda",
	"criar-agenda-item":      "criar_compromisso", // também criar_tarefa, criar_lembrete e agendar_retorno: um por tipo de item
	"obter-agenda-item":      "ver_item_agenda",
	"alterar-agenda-item":    "alterar_item_agenda",
	"excluir-agenda-item":    "excluir_item_agenda",
	"concluir-agenda-item":   "concluir_item_agenda",
	"reabrir-agenda-item":    "reabrir_item_agenda",
	"atribuir-agenda-item":   "atribuir_item_agenda",
	"responder-agenda-item":  "responder_convite_agenda",
	"soneca-agenda-item":     "adiar_item_agenda",
	"estado-agenda-ical":     "ver_estado_agenda_ical",
	"anotar-agenda-rascunho": "interpretar_anotacao_agenda",
	// MCP-39: Fiscal: pacote do contador (contar, gerar, ver, listar, enviar e reenviar; a configuração do envio automático e o ZIP estão em operacaoAceita)
	"contar-pacote-contador":   "contar_pacote_contador",
	"gerar-pacote-contador":    "gerar_pacote_contador",
	"listar-pacotes-contador":  "listar_pacotes_contador",
	"ver-pacote-contador":      "ver_pacote_contador",
	"enviar-pacote-contador":   "enviar_pacote_contador",
	"reenviar-pacote-contador": "reenviar_pacote_contador",
	// MCP-40: Vendas: rotas de visita e campo (as 15 operações das rotas e as 12 do modo vendedor; as que gravam configuração, ponto no mapa,
	// perfil ou arquivo estão em operacaoAceita)
	"ler-config-rotas-visita":   "ver_config_rotas_visita",
	"listar-rotas-visita":       "listar_rotas_visita",
	"criar-rota-visita":         "montar_rota_visita",
	"sugerir-ordem-rota-visita": "sugerir_ordem_rota_visita",
	"clientes-para-rota-visita": "clientes_para_rota_visita",
	"listar-visitas-rotas":      "listar_visitas_contestadas",
	"julgar-visita-rota":        "julgar_visita_contestada",
	"obter-rota-visita":         "ver_rota_visita",
	"editar-rota-visita":        "editar_rota_visita",
	"cancelar-rota-visita":      "cancelar_rota_visita",
	"rota-do-campo":             "ver_minha_rota",
	"registrar-visita-campo":    "registrar_visita",
	"catalogo-campo":            "consultar_catalogo_campo",
	"obter-config-campo":        "ver_config_campo",
	"regras-campo":              "regras_do_campo",
	"conferir-pedido-campo":     "conferir_pedido_campo",
	"simular-conta-item":        "simular_conta_item",
	"listar-perfis-percentuais": "listar_perfis_percentuais",
	// MCP-41: Vendas: entregas (as 19 operações do escritório; a rua é do entregador no aparelho) e Vendas: frete
	"entregas-elegiveis":      "vendas_para_entrega",
	"sugerir-cargas-do-dia":   "sugerir_cargas_do_dia",
	"criar-cargas-do-dia":     "criar_cargas",
	"listar-veiculos-entrega": "listar_veiculos_entrega",
	"criar-veiculo-entrega":   "criar_veiculo_entrega",
	"editar-veiculo-entrega":  "editar_veiculo_entrega",
	"remover-veiculo-entrega": "remover_veiculo_entrega",
	"obter-config-entregas":   "ver_config_entregas",
	"listar-entregas":         "listar_entregas",
	"criar-entrega":           "criar_entrega",
	"obter-entrega":           "obter_entrega",
	"lista-separacao-entrega": "lista_separacao_entrega",
	"separar-entrega":         "salvar_separacao_entrega",
	"reordenar-entrega":       "reordenar_entrega",
	"otimizar-rota-entrega":   "otimizar_rota_entrega",
	"cancelar-entrega":        "cancelar_entrega",
	"acompanhamento-entregas": "acompanhamento_entregas_do_dia",
	"obter-avisos-entregas":   "obter_avisos_entregas",
	"salvar-avisos-entregas":  "salvar_avisos_entregas",
	"cotar-frete":             "cotar_frete",
	// MCP-42: Itens: opções auxiliares (35 operações; criar e atualizar são a mesma ferramenta salvar_*; simular, resolver e as regras já tinham ferramenta em server.go)
	"listar-unidades":           "listar_unidades",
	"criar-unidade":             "salvar_unidade",
	"atualizar-unidade":         "salvar_unidade",
	"excluir-unidade":           "excluir_unidade",
	"listar-grupos-produtos":    "listar_grupos_produtos",
	"criar-grupo-produtos":      "salvar_grupo_produtos",
	"atualizar-grupo-produtos":  "salvar_grupo_produtos",
	"excluir-grupo-produtos":    "excluir_grupo_produtos",
	"listar-tabelas-preco":      "listar_tabelas_preco",
	"criar-tabela-preco":        "salvar_tabela_preco",
	"atualizar-tabela-preco":    "salvar_tabela_preco",
	"excluir-tabela-preco":      "excluir_tabela_preco",
	"listar-grades":             "listar_grades",
	"criar-grade":               "salvar_grade",
	"atualizar-grade":           "salvar_grade",
	"excluir-grades":            "excluir_grades",
	"listar-modelos-etiqueta":   "listar_modelos_etiqueta",
	"criar-modelo-etiqueta":     "salvar_modelo_etiqueta",
	"atualizar-modelo-etiqueta": "salvar_modelo_etiqueta",
	"excluir-modelo-etiqueta":   "excluir_modelo_etiqueta",
	"listar-regras-preco":       "regras_de_preco",
	"criar-regra-preco":         "salvar_regra_preco",
	"atualizar-regra-preco":     "salvar_regra_preco",
	"excluir-regra-preco":       "excluir_regra_preco",
	"resolver-preco":            "preco_resolvido",
	"listar-promocoes":          "listar_promocoes",
	"obter-promocao":            "ver_promocao",
	"criar-promocao":            "salvar_promocao",
	"atualizar-promocao":        "salvar_promocao",
	"excluir-promocao":          "excluir_promocao",
	"simular-promocoes":         "simular_cupom",
	"listar-cupons":             "listar_cupons",
	"criar-cupom":               "salvar_cupom",
	"atualizar-cupom":           "salvar_cupom",
	"excluir-cupom":             "excluir_cupom",
	// MCP-43: Cadastros: opções auxiliares (12 operações; criar e atualizar são a mesma ferramenta salvar_*)
	"listar-campos-extras":     "listar_campos_extras",
	"criar-campo-extra":        "salvar_campo_extra",
	"atualizar-campo-extra":    "salvar_campo_extra",
	"excluir-campo-extra":      "excluir_campo_extra",
	"listar/tipos-contato":     "listar_tipos_contato",
	"criar/tipos-contato":      "salvar_tipo_contato",
	"atualizar/tipos-contato":  "salvar_tipo_contato",
	"excluir/tipos-contato":    "excluir_tipo_contato",
	"listar/tipos-endereco":    "listar_tipos_endereco",
	"criar/tipos-endereco":     "salvar_tipo_endereco",
	"atualizar/tipos-endereco": "salvar_tipo_endereco",
	"excluir/tipos-endereco":   "excluir_tipo_endereco",
	// MCP-43: Fiscal: tributações, naturezas e configurações (12 operações)
	"listar-tributacoes":   "listar_tributacoes",
	"obter-tributacao":     "ver_tributacao",
	"criar-tributacao":     "salvar_tributacao",
	"atualizar-tributacao": "salvar_tributacao",
	"excluir-tributacao":   "excluir_tributacao",
	"listar-naturezas":     "listar_naturezas",
	"obter-natureza":       "ver_natureza",
	"criar-natureza":       "salvar_natureza",
	"atualizar-natureza":   "salvar_natureza",
	"excluir-natureza":     "excluir_natureza",
	"obter-config-nfse":    "obter_config_emissao_servicos",
	"salvar-config-nfse":   "salvar_config_emissao_servicos",
	// MCP-44: Estoque: opções auxiliares (15 operações; criar e atualizar são a mesma ferramenta salvar_*) e compras de serviços (7 operações).
	// As compras de serviços usam as mesmas ferramentas das de produtos, com tipo=servico (listar_compras, lancar_compra, atualizar_compra) ou sem
	// tipo (ver_compra, trocar_situacao_compra, excluir_compras e eventos_compra olham a compra pelo id; desde o MCP-46 ver_compra aceita tipo=servico): nenhuma ferramenta nova.
	"listar-situacoes-compra":   "listar_situacoes_compra",
	"criar-situacao-compra":     "salvar_situacao_compra",
	"atualizar-situacao-compra": "salvar_situacao_compra",
	"excluir-situacao-compra":   "excluir_situacao_compra",
	"ordenar-situacoes-compra":  "ordenar_situacoes_compra",
	"listar-centros-custo":      "listar_centros_custo",
	"criar-centro-custo":        "salvar_centro_custo",
	"atualizar-centro-custo":    "salvar_centro_custo",
	"excluir-centro-custo":      "excluir_centro_custo",
	"listar-modelos-email":      "listar_modelos_email_compra",
	"salvar-modelo-email":       "salvar_modelo_email_compra",
	"obter-config-estoque":      "obter_config_estoque",
	"salvar-config-estoque":     "salvar_config_estoque",
	"obter-numeracao":           "obter_numeracao_estoque",
	"salvar-numeracao":          "salvar_numeracao_estoque",
	"listar-compras-servicos":   "listar_compras",
	"obter-compra-servicos":     "ver_compra",
	"criar-compra-servicos":     "lancar_compra",
	"atualizar-compra-servicos": "atualizar_compra",
	"trocar-situacao-servicos":  "trocar_situacao_compra",
	"excluir-compras-servicos":  "excluir_compras",
	"eventos-compra-servicos":   "eventos_compra",
	// MCP-46: Estoque: cotações (9 operações) e compras de produtos (20). As duas públicas (o link do fornecedor) estão em operacaoAceita.
	// ver_compra ganhou o filtro tipo (produto ou servico) e a contagem de atrasadas é o total de listar_compras_atrasadas (mesmo service e mesma permissão; passe loja_id: a rota conta só a loja atual, a lista sem loja_id vale para todas as lojas da chave).
	"listar-cotacoes":               "listar_cotacoes",
	"enviar-pedido-produtos":        "enviar_pedido_compra", // COM-01 (tipo=produto)
	"enviar-pedido-servicos":        "enviar_pedido_compra", // COM-01 (tipo=servico)
	"listar-envios-pedido-produtos": "listar_envios_pedido_compra",
	"listar-envios-pedido-servicos": "listar_envios_pedido_compra",
	"criar-cotacao":                 "criar_cotacao",
	"obter-cotacao":                 "ver_cotacao",
	"atualizar-cotacao":             "atualizar_cotacao",
	"excluir-cotacoes":              "excluir_cotacoes",
	"enviar-cotacao":                "enviar_cotacao",
	"gerar-compras":                 "gerar_compras_da_cotacao",
	"listar-compras-produtos":       "listar_compras",
	"criar-compra-produtos":         "lancar_compra",
	"obter-compra-produtos":         "ver_compra",
	"atualizar-compra-produtos":     "atualizar_compra",
	"trocar-situacao-produtos":      "trocar_situacao_compra",
	"excluir-compras-produtos":      "excluir_compras",
	"eventos-compra-produtos":       "eventos_compra",
	"listar-a-chegar":               "listar_a_chegar",
	"ver-devolucao-compra":          "consultar_devolucao_compra",
	"registrar-devolucao-compra":    "registrar_devolucao_compra",
	"listar-devolucoes-compra":      "listar_devolucoes_compra",
	"contar-compras-atrasadas":      "listar_compras_atrasadas",
	"ver-previsao-compra":           "ver_previsao_compra",
	"registrar-previsao-compra":     "registrar_previsao_compra",
	"ver-recebimento-compra":        "consultar_recebimento_compra",
	"listar-recebimentos-compra":    "listar_recebimentos_compra",
	"registrar-recebimento-compra":  "registrar_recebimento_compra",
	"conferir-recebimento-compra":   "conferir_recebimento_compra",
	"estornar-recebimento-compra":   "estornar_recebimento_compra",
	"ler-xml-nfe":                   "ler_xml_compra",
	// MCP-47: Contador: portal (38 operações: 30 com ferramenta, contando as 3 do CON-07, e 8 exceções aceitas). As ferramentas contador_* só servem o principal «contador»
	// (token nct_), cada uma no mesmo service da rota e com os escopos que a empresa liberou ao contador; criar e responder pendência não mudaram (SEG-38).
	"contador-carteira":                 "contador_listar_carteira",
	"contador-resumo":                   "contador_resumo_competencia",
	"contador-arquivos":                 "contador_listar_arquivos",
	"contador-pacotes":                  "contador_listar_pacotes",
	"contador-gerar-pacote":             "contador_gerar_pacote",
	"contador-pacote-contagem":          "contador_contar_pacotes",
	"contador-ver-pacote":               "contador_ver_pacote",
	"contador-exportar":                 "contador_gerar_exportacao",
	"contador-exportar-layout":          "contador_gerar_exportacao_layout",
	"contador-config-layout":            "contador_ver_config_exportacao",
	"contador-salvar-config-layout":     "contador_salvar_config_exportacao",
	"contador-sped-checar":              "contador_checar_sped",
	"contador-sped-gerar":               "contador_gerar_sped",
	"contador-sped-validado":            "contador_marcar_sped_validado",
	"contador-contrib-checar":           "contador_checar_efd_contribuicoes",
	"contador-contrib-gerar":            "contador_gerar_efd_contribuicoes",
	"contador-contrib-categorias":       "contador_categorias_contribuicoes",
	"contador-contrib-regras":           "contador_regras_contribuicoes",
	"contador-fechar-periodo":           "contador_fechar_periodo",
	"contador-depara":                   "contador_ver_depara",
	"contador-depara-salvar":            "contador_salvar_depara",
	"contador-conferencia-icms":         "contador_conferencia_icms",
	"contador-conferencia-contrib":      "contador_conferencia_pis_cofins",
	"contador-conferencia-cfop":         "contador_conferencia_cfop",
	"contador-conferencia-divergencias": "contador_listar_divergencias",
	"contador-checklist":                "contador_checklist_fechamento",
	"contador-pendencias":               "contador_listar_pendencias",
	"contador-criar-pendencia":          "contador_criar_pendencia",
	"contador-responder-pendencia":      "contador_responder_pendencia",
	"contador-resolver-pendencia":       "contador_resolver_pendencia",
	// MCP-45: Financeiro: opções auxiliares (33 operações), contas fixas (9) e transferências (3). Criar e atualizar são a mesma ferramenta salvar_*.
	"listar-plano-contas":             "listar_plano_contas",
	"criar-conta-plano":               "salvar_conta_plano",
	"atualizar-conta-plano":           "salvar_conta_plano",
	"excluir-conta-plano":             "excluir_conta_plano",
	"listar-categorias-dre":           "listar_categorias_dre",
	"criar-categoria-dre":             "salvar_categoria_dre",
	"atualizar-categoria-dre":         "salvar_categoria_dre",
	"excluir-categoria-dre":           "excluir_categoria_dre",
	"ordenar-categorias-dre":          "ordenar_categorias_dre",
	"listar-contas-bancarias":         "listar_contas_bancarias",
	"obter-conta-bancaria":            "ver_conta_bancaria",
	"criar-conta-bancaria":            "salvar_conta_bancaria",
	"atualizar-conta-bancaria":        "salvar_conta_bancaria",
	"excluir-conta-bancaria":          "excluir_conta_bancaria",
	"listar-situacoes-financeiro":     "listar_situacoes_financeiro",
	"criar-situacao-financeiro":       "salvar_situacao_financeiro",
	"atualizar-situacao-financeiro":   "salvar_situacao_financeiro",
	"excluir-situacao-financeiro":     "excluir_situacao_financeiro",
	"ordenar-situacoes-financeiro":    "ordenar_situacoes_financeiro",
	"listar-formas-financeiro":        "listar_formas_financeiro",
	"criar-forma-financeiro":          "salvar_forma_financeiro",
	"atualizar-forma-financeiro":      "salvar_forma_financeiro",
	"excluir-forma-financeiro":        "excluir_forma_financeiro",
	"listar-tabelas-rateio":           "listar_tabelas_rateio",
	"criar-tabela-rateio":             "salvar_tabela_rateio",
	"atualizar-tabela-rateio":         "salvar_tabela_rateio",
	"excluir-tabela-rateio":           "excluir_tabela_rateio",
	"listar-modelos-email-financeiro": "listar_modelos_email_financeiro",
	"listar-modelos-email-fiscal":     "listar_modelos_email_fiscal",
	"salvar-modelo-email-fiscal":      "salvar_modelo_email_fiscal",
	"salvar-modelo-email-financeiro":  "salvar_modelo_email_financeiro",
	"obter-config-financeiro":         "obter_config_financeiro",
	"salvar-config-financeiro":        "salvar_config_financeiro",
	"obter-numeracao-financeiro":      "obter_numeracao_financeiro",
	"salvar-numeracao-financeiro":     "salvar_numeracao_financeiro",
	"listar-contas-fixas":             "listar_contas_fixas",
	"obter-conta-fixa":                "ver_conta_fixa",
	"criar-conta-fixa":                "salvar_conta_fixa",
	"atualizar-conta-fixa":            "salvar_conta_fixa",
	"excluir-conta-fixa":              "excluir_conta_fixa",
	"pausar-conta-fixa":               "pausar_conta_fixa",
	"reativar-conta-fixa":             "reativar_conta_fixa",
	"gerar-contas-fixas":              "gerar_faturas_contas_fixas",
	"gerar-fatura-conta-fixa":         "gerar_fatura_conta_fixa",
	"listar-transferencias-contas":    "listar_transferencias_contas",
	"transferir-entre-contas":         "transferir_entre_contas",
	"excluir-transferencia-contas":    "excluir_transferencia_contas",
	// MCP-43: Vendas: opções auxiliares (30 operações; criar e atualizar são a mesma ferramenta salvar_*)
	"listar-canais-venda":       "listar_canais_venda",
	"criar-canal-venda":         "salvar_canal_venda",
	"atualizar-canal-venda":     "salvar_canal_venda",
	"excluir-canal-venda":       "excluir_canal_venda",
	"listar-formas-pagamento":   "listar_formas_pagamento",
	"criar-forma-pagamento":     "salvar_forma_pagamento",
	"atualizar-forma-pagamento": "salvar_forma_pagamento",
	"excluir-forma-pagamento":   "excluir_forma_pagamento",
	"listar-regras-frete":       "listar_regras_frete",
	"criar-regra-frete":         "salvar_regra_frete",
	"atualizar-regra-frete":     "salvar_regra_frete",
	"excluir-regra-frete":       "excluir_regra_frete",
	"listar-mensagens-venda":    "listar_mensagens_venda",
	"criar-mensagem-venda":      "salvar_mensagem_venda",
	"atualizar-mensagem-venda":  "salvar_mensagem_venda",
	"excluir-mensagem-venda":    "excluir_mensagem_venda",
	"texto-whatsapp":            "texto_whatsapp_venda",
	"listar-motivos-perda":      "listar_motivos_perda",
	"criar-motivo-perda":        "salvar_motivo_perda",
	"atualizar-motivo-perda":    "salvar_motivo_perda",
	"excluir-motivo-perda":      "excluir_motivo_perda",
	"listar-situacoes-pedido":   "listar_situacoes_pedido",
	"criar-situacao-pedido":     "salvar_situacao_pedido",
	"atualizar-situacao-pedido": "salvar_situacao_pedido",
	"excluir-situacao-pedido":   "excluir_situacao_pedido",
	"ordenar-situacoes-pedido":  "ordenar_situacoes_pedido",
	"obter-config-vendas":       "obter_config_vendas",
	"salvar-config-vendas":      "salvar_config_vendas",
	"obter-numeracao-vendas":    "obter_numeracao_vendas",
	"salvar-numeracao-vendas":   "salvar_numeracao_vendas",
	// MCP-49: Configurações da empresa (33 operações: 12 com ferramenta e 21 exceções aceitas). As que não aparecem aqui ficam pela tela porque a
	// chave de API não leva a permissão delas (config.empresa, config.gerais, config.numeracoes, config.grupos, config.chaves_api): ver PENDENCIAS.md.
	"listar-lojas":             "listar_lojas",
	"gestao-lojas":             "listar_lojas_gestao",
	"criar-loja":               "criar_loja",
	"atualizar-loja":           "atualizar_loja",
	"obter-dados-empresa":      "obter_dados_empresa",
	"obter-fechamento-periodo": "consultar_fechamento_periodo",
	"obter-config-gerais":      "obter_config_gerais",
	"obter-numeracoes":         "obter_numeracoes",
	"ler-avisos-email":         "ler_avisos_email",
	"salvar-avisos-email":      "salvar_avisos_email",
	"listar-permissoes":        "listar_permissoes",
	"sugerir-permissoes-grupo": "sugerir_permissoes_grupo",
	// MCP-51: Cadastros: pessoas (52 operações: 30 com ferramenta e 22 exceções aceitas). As ferramentas por papel (buscar_/ver_/criar_/atualizar_
	// clientes, fornecedores e transportadoras) nascem do laço de cadastros.Papeis em server.go, por isso a leitura por «Name:» não as acha.
	// Excluir por id é a ação «excluir» da ação em massa com um id só: mesma permissão (cadastros.<papel>.excluir), mesma recusa de matriz e mesmo histórico.
	"listar-clientes": "buscar_clientes", "obter-clientes": "ver_cliente", "criar-clientes": "criar_cliente", "atualizar-clientes": "atualizar_cliente",
	"excluir-clientes": "acao_em_massa_cadastros", "acoes-em-massa-clientes": "acao_em_massa_cadastros", "resumo-clientes": "resumo_cadastros", "eventos-clientes": "eventos_cadastro", "linha-do-tempo-cliente": "linha_do_tempo_cliente",
	"listar-fornecedores": "buscar_fornecedores", "obter-fornecedores": "ver_fornecedor", "criar-fornecedores": "criar_fornecedor", "atualizar-fornecedores": "atualizar_fornecedor",
	"excluir-fornecedores": "acao_em_massa_cadastros", "acoes-em-massa-fornecedores": "acao_em_massa_cadastros", "resumo-fornecedores": "resumo_cadastros", "eventos-fornecedores": "eventos_cadastro",
	"listar-transportadoras": "buscar_transportadoras", "obter-transportadoras": "ver_transportadora", "criar-transportadoras": "criar_transportadora", "atualizar-transportadoras": "atualizar_transportadora",
	"excluir-transportadoras": "acao_em_massa_cadastros", "acoes-em-massa-transportadoras": "acao_em_massa_cadastros", "resumo-transportadoras": "resumo_cadastros", "eventos-transportadoras": "eventos_cadastro",
	"situacao-venda-clientes": "definir_situacao_venda_cliente", "consultar-cadastro-sefaz": "consultar_cadastro_sefaz",
	// CAD-01 a CAD-03: duplicados, mesclagem, pedidos do titular (LGPD) e extrato da pessoa.
	"duplicados-clientes": "listar_duplicados_cadastro", "mesclar-clientes": "mesclar_cadastros",
	"duplicados-fornecedores": "listar_duplicados_cadastro", "mesclar-fornecedores": "mesclar_cadastros",
	"duplicados-transportadoras": "listar_duplicados_cadastro", "mesclar-transportadoras": "mesclar_cadastros",
	"listar-solicitacoes-titular": "listar_solicitacoes_titular", "extrato-pessoa": "extrato_pessoa",
	// CRM-G02: carteira e territórios (8 operações, todas com ferramenta; criar e atualizar são a mesma salvar_regiao_carteira)
	"listar-regioes-carteira": "listar_regioes_carteira", "criar-regiao-carteira": "salvar_regiao_carteira", "atualizar-regiao-carteira": "salvar_regiao_carteira",
	"excluir-regiao-carteira": "excluir_regiao_carteira", "previa-transferencia-carteira": "previa_transferencia_carteira", "transferir-carteira": "transferir_carteira",
	"listar-lotes-carteira": "historico_carteira", "listar-clientes-lote-carteira": "historico_carteira",
	"listar-funcionarios": "listar_funcionarios", "obter-funcionario": "ver_funcionario",
	"obter-regras-venda-funcionario": "obter_regras_venda_funcionario", "salvar-regras-venda-funcionario": "definir_regras_venda_funcionario",
	// MCP-55: Financeiro, contas e relatórios (69 operações: 62 com ferramenta e 7 exceções aceitas; BOL-01: o boleto por e-mail, um a um e em lote, é enviar_boleto_email, só pela fila de aprovação). Pagar e receber dividem a mesma ferramenta (campo tipo), como
	// baixar_lancamento já fazia; o recibo e a fatura por e-mail são enviar_documento_lancamento e o Pix da cobrança é enviar_pix_conta_a_receber (os dois só pela
	// fila de aprovação); cancelar a confirmação é estornar a baixa (cancelar_confirmacao_lancamento); anotar e ler as anotações ficam em anotar_lancamento e
	// listar_anotacoes_lancamento (o nome casaria com Fiscal por causa de «nota»: donoDaFerramenta).
	"abater-adiantamento-conta-a-pagar": "abater_adiantamento_fornecedor", "ajustar-em-massa-contas-a-pagar": "ajustar_lancamentos_em_massa", "ajustar-em-massa-contas-a-receber": "ajustar_lancamentos_em_massa",
	"anotacoes-conta-a-pagar": "listar_anotacoes_lancamento", "anotacoes-conta-a-receber": "listar_anotacoes_lancamento", "anotar-conta-a-pagar": "anotar_lancamento",
	"anotar-conta-a-receber": "anotar_lancamento", "atualizar-conta-a-pagar": "atualizar_lancamento", "atualizar-conta-a-receber": "atualizar_lancamento",
	"baixar-conta-a-pagar": "baixar_lancamento", "baixar-conta-a-receber": "baixar_lancamento", "baixar-lote-a-pagar": "baixar_lancamentos_em_massa",
	"baixar-lote-a-receber": "baixar_lancamentos_em_massa", "cancelar-confirmacao-a-pagar": "cancelar_confirmacao_lancamento", "cancelar-confirmacao-a-receber": "cancelar_confirmacao_lancamento",
	"cancelar-conta-a-pagar": "cancelar_lancamento", "cancelar-conta-a-receber": "cancelar_lancamento", "carteira-cheques": "carteira_cheques",
	"compensar-cheque": "compensar_cheque", "criar-adiantamento-fornecedor": "registrar_adiantamento_fornecedor", "criar-cheque": "registrar_cheque",
	"criar-conta-a-pagar": "criar_lancamento", "criar-conta-a-receber": "criar_lancamento", "depositar-cheque": "depositar_cheque",
	"devolver-cheque": "devolver_cheque", "documento-conta-a-pagar": "documento_recibo", "documento-conta-a-receber": "documento_recibo",
	"dre-gerencial": "consultar_dre", "dre-lancamentos": "consultar_lancamentos_dre", "duplicar-conta-a-pagar": "duplicar_lancamento", "duplicar-conta-a-receber": "duplicar_lancamento",
	"enviar-boleto-conta-a-receber": "enviar_boleto_email", "enviar-boletos-lote": "enviar_boleto_email", "enviar-fatura-conta-a-receber": "enviar_documento_lancamento", "enviar-pix-conta-a-receber": "enviar_pix_conta_a_receber", "enviar-recibo-conta-a-pagar": "enviar_documento_lancamento",
	"enviar-recibo-conta-a-receber": "enviar_documento_lancamento", "envios-conta-a-pagar": "envios_lancamento", "envios-conta-a-receber": "envios_lancamento",
	// FIN-04: cartão de crédito da empresa (as quatro leituras são listar_faturas_cartao; as escritas estão em operacaoAceita)
	"listar-cartoes-empresa": "listar_faturas_cartao", "obter-cartao-empresa": "listar_faturas_cartao",
	"listar-faturas-cartao": "listar_faturas_cartao", "obter-fatura-cartao": "listar_faturas_cartao",
	"estornar-adiantamento-fornecedor": "estornar_adiantamento_fornecedor", "eventos-conta-a-pagar": "eventos_lancamento", "eventos-conta-a-receber": "eventos_lancamento",
	"excluir-contas-a-pagar": "excluir_lancamentos", "excluir-contas-a-receber": "excluir_lancamentos",
	"excluir-orcamento-despesas": "excluir_orcamento_despesas", "fluxo-de-caixa": "consultar_fluxo_de_caixa", "gerar-pix": "gerar_pix",
	"ler-codigo-de-barras": "ler_codigo_barras_boleto", "listar-adiantamentos-fornecedor": "consultar_adiantamentos_fornecedor", "listar-cheques": "listar_cheques",
	"listar-contas-a-pagar": "listar_contas_a_pagar", "listar-contas-a-receber": "listar_contas_a_receber", "listar-orcamento-despesas": "consultar_orcamento_despesas",
	"obter-adiantamento-fornecedor": "ver_adiantamento_fornecedor", "obter-cheque": "ver_cheque", "obter-conta-a-pagar": "ver_lancamento",
	"obter-conta-a-receber": "ver_lancamento", "reapresentar-cheque": "reapresentar_cheque", "repassar-cheque": "repassar_cheque",
	"resumo-financeiro": "resumo_financeiro", "saldo-adiantamentos-fornecedor": "saldo_adiantamentos_fornecedor", "salvar-orcamento-despesas": "definir_orcamento_despesas",
	"verificar-orcamento-despesas": "verificar_orcamento_despesas",
	// OE-29b: crédito do cliente. Listar, extrato, registrar o adiantamento e devolvê-lo em dinheiro têm ferramenta; cancelar o crédito e desfazer a devolução ficam na tela (motivoDesfazerCredito).
	"listar-creditos-cliente": "credito_cliente", "extrato-credito-cliente": "extrato_credito_cliente", "registrar-adiantamento-cliente": "registrar_adiantamento_cliente",
	"devolver-credito-cliente": "devolver_adiantamento_cliente", "saldo-credito-cliente": "saldo_credito_cliente",
	// FIN-02: o agente já entende a frase sozinho; a ferramenta recebe os campos que ele extraiu e usa o mesmo ResolverRascunho do «Adicionar com IA» (só leitura)
	"rascunho-ia": "rascunho_lancamento",
	// MCP-59: Financeiro, bancos, boletos e conciliação (63 operações: 41 com ferramenta e 22 exceções aceitas). Emitir o boleto, consultar o banco e importar o
	// extrato pela API são as ferramentas por banco (emitir_boleto_<banco>, consultar_cobranca_<banco>, importar_extrato_<banco>; o corpo é o mesmo, o banco
	// é o da conexão da conta); criar e alterar a regra de conciliação são salvar_regra_conciliacao; as linhas do extrato (a lista, pendentes ou não) são
	// extrato_bancario_pendente com o filtro de situação.
	"listar-boletos": "listar_boletos", "obter-boleto": "consultar_boleto", "gerar-boletos": "emitir_boleto_inter", "eventos-boleto": "eventos_boleto",
	"listar-bancos-boleto": "listar_bancos_boleto", "listar-recebimentos-para-boleto": "listar_recebimentos_para_boleto", "listar-remessas-boleto": "listar_remessas_boleto",
	"obter-remessa-boleto": "ver_remessa_boleto", "listar-retornos-boleto": "listar_retornos_boleto", "obter-retorno-boleto": "ver_retorno_boleto",
	"obter-config-boleto": "ver_config_boleto", "salvar-config-boleto": "salvar_config_boleto", "consultar-boleto-banco-api": "consultar_cobranca_inter",
	"sincronizar-extrato-banco-api": "importar_extrato_inter", "emitir-pix-banco-api": "emitir_pix_banco_api", "consultar-pix-banco-api": "consultar_pix_banco_api",
	"listar-pix-banco-api": "listar_pix_banco_api", "listar-extratos-bancarios": "listar_extratos_bancarios", "obter-extrato-bancario": "ver_extrato_bancario",
	"excluir-extrato-bancario": "excluir_extrato_bancario", "listar-linhas-extrato": "extrato_bancario_pendente", "candidatos-linha-extrato": "candidatos_linha_extrato",
	"conciliar-linha-extrato": "conciliar_linha_extrato", "criar-lancamento-linha-extrato": "criar_lancamento_linha_extrato", "dividir-linha-extrato": "dividir_linha_extrato",
	"ignorar-linha-extrato": "ignorar_linha_extrato", "desfazer-linha-extrato": "desfazer_linha_extrato", "listar-lotes-extrato": "listar_lotes_conciliacao",
	"conciliar-lote-extrato": "conciliar_lote_extrato", "desfazer-lote-extrato": "desfazer_lote_conciliacao", "listar-regras-conciliacao": "listar_regras_conciliacao",
	"criar-regra-conciliacao": "salvar_regra_conciliacao", "atualizar-regra-conciliacao": "salvar_regra_conciliacao", "excluir-regra-conciliacao": "excluir_regra_conciliacao",
	"ordenar-regras-conciliacao": "ordenar_regras_conciliacao", "estado-mercado-pago": "estado_mercado_pago", "criar-link-mercado-pago": "criar_link_pagamento",
	"listar-links-mercado-pago": "listar_links_pagamento", "enviar-link-mercado-pago": "enviar_link_pagamento_email", "listar-links-mercado-pago-venda": "listar_links_pagamento_venda", "criar-link-mercado-pago-venda": "criar_link_pagamento", "obter-link-mercado-pago": "status_link_pagamento", "consultar-link-mercado-pago": "consultar_link_pagamento",
	"obter-point-do-lancamento":           "listar_cobrancas_point",
	"listar-cobrancas-point-pendentes":    "listar_cobrancas_point_pendentes",
	"listar-links-mercado-pago-pendentes": "listar_links_pagamento_pendentes",
	"cancelar-link-mercado-pago":          "cancelar_link_pagamento",
	// MCP-61: os boletos que ficaram fora do MCP-59 por permissão (financeiro.boletos.criar, editar, exportar e importar entram em mcp:write): 6 ferramentas novas, todas só pela fila de aprovação
	// (63 operações: 47 com ferramenta e 16 exceções aceitas). O arquivo da remessa, o PDF do banco e o upload do retorno seguem fora.
	"cancelar-boleto": "cancelar_boleto", "protestar-boleto": "protestar_boleto", "conferir-emissao-boleto-banco-api": "conferir_emissao_boleto_banco_api",
	"gerar-remessa-boleto": "gerar_remessa_boleto", "aplicar-retorno-boleto": "aplicar_retorno_boleto", "descartar-retorno-boleto": "descartar_retorno_boleto",
	// MCP-56: Itens (64 operações: 53 com ferramenta e 11 exceções aceitas; IT-01 acrescentou o histórico de valores). Produto e serviço dividem a ferramenta nas leituras novas (campo tipo); criar e editar a embalagem,
	// o alternativo e a tag são a mesma ferramenta salvar_*; as alternativas com saldo são listar_alternativos_item com loja_id ou quantidade; excluir produto e serviço
	// e desfazer o reajuste só passam pela fila de aprovação.
	"listar-produtos": "buscar_produtos", "listar-servicos": "buscar_servicos", "criar-produtos": "criar_produto", "criar-servicos": "criar_servico",
	"obter-produtos": "ver_produto", "obter-servicos": "ver_servico", "atualizar-produtos": "atualizar_produto", "atualizar-servicos": "atualizar_servico",
	"excluir-produtos": "excluir_produto", "excluir-servicos": "excluir_servico", "acoes-em-massa-produtos": "acao_em_massa_produtos", "acoes-em-massa-servicos": "acao_em_massa_servicos",
	"eventos-produtos": "eventos_item", "eventos-servicos": "eventos_item", "historico-valores-produtos": "historico_valores_produto", "historico-valores-servicos": "historico_valores_servico", "resumo-produtos": "resumo_itens", "resumo-servicos": "resumo_itens",
	"obter-para-operacao-estoque-produtos": "obter_item_para_operacao_estoque", "obter-para-operacao-estoque-servicos": "obter_item_para_operacao_estoque",
	"ordenar-fotos-produtos": "ordenar_fotos_item", "ordenar-fotos-servicos": "ordenar_fotos_item",
	"cadastrar-produto-da-nfe": "cadastrar_produto_da_nfe", "servico-uso-consumo": "servico_uso_consumo", "servico-ativo-imobilizado": "servico_ativo_imobilizado", "listar-produtos-para-compra": "listar_produtos_para_compra",
	"gerar-codigo-item": "gerar_codigo_item", "sugerir-itens": "sugerir_itens", "itens-para-etiqueta": "listar_itens_para_etiqueta", "buscar-item-por-codigo": "buscar_item_por_codigo",
	"ajustar-precos": "ajustar_precos_em_massa", "listar-embalagens-produto": "listar_embalagens_produto", "criar-embalagem-produto": "salvar_embalagem_produto",
	"atualizar-embalagem-produto": "salvar_embalagem_produto", "excluir-embalagem-produto": "excluir_embalagem_produto",
	"listar-alternativos-produto": "listar_alternativos_item", "criar-alternativo-produto": "salvar_alternativo_item", "atualizar-alternativo-produto": "salvar_alternativo_item",
	"excluir-alternativo-produto": "excluir_alternativo_item", "alternativas-com-saldo-produto": "listar_alternativos_item",
	"listar-precos-fornecedor-produto": "listar_precos_fornecedor_item", "definir-preco-fornecedor-produto": "definir_preco_fornecedor_item",
	"listar-tags-produto": "listar_tags_item", "criar-tag-produto": "salvar_tag_item", "atualizar-tag-produto": "salvar_tag_item", "excluir-tag-produto": "excluir_tag_item",
	"tags-em-massa-produtos": "marcar_tags_em_massa_produtos", "listar-tags-do-produto": "listar_tags_item", "vincular-tags-do-produto": "marcar_tags_item",
	"previa-reajuste-precos": "prever_reajuste_precos", "aplicar-reajuste-precos": "aplicar_reajuste_precos", "listar-reajustes-preco": "listar_reajustes_preco",
	"obter-reajuste-preco": "ver_reajuste_preco", "desfazer-reajuste-preco": "desfazer_reajuste_preco",
	// MCP-57: Vendas e orçamentos (69 operações: 63 com ferramenta e 6 exceções aceitas). Orçamento e venda dividem a ferramenta nas operações novas (campo etapa);
	// criar e editar o modelo de pedido são a mesma salvar_modelo_pedido; excluir e agrupar, enviar (mensagem ao cliente), vale, metas e desfazer o fechamento de
	// comissões só passam pela fila de aprovação.
	"listar-orcamentos": "listar_orcamentos", "criar-orcamento": "criar_orcamento", "obter-orcamento": "ver_orcamento", "atualizar-orcamento": "atualizar_orcamento",
	"listar-vendas": "listar_vendas", "criar-venda": "criar_venda", "obter-venda": "ver_venda", "atualizar-venda": "atualizar_venda",
	"trocar-situacao-orcamento": "alterar_situacao_pedido", "trocar-situacao-venda": "alterar_situacao_pedido", "gerar-venda": "gerar_venda", "recompra-venda": "recompra_venda",
	"listar-orcamentos-para-retomar": "listar_orcamentos_para_retomar", "copiar-orcamento": "copiar_pedido", "copiar-venda": "copiar_pedido",
	"excluir-orcamentos": "excluir_pedidos", "excluir-vendas": "excluir_pedidos", "agrupar-orcamentos": "agrupar_orcamentos", "agrupar-vendas": "agrupar_vendas",
	"enviar-orcamentos": "enviar_pedidos", "enviar-vendas": "enviar_pedidos", "enviar-assinaturas-orcamento": "enviar_pedidos_para_assinatura", "enviar-assinaturas-venda": "enviar_pedidos_para_assinatura", "envios-orcamento": "listar_envios_pedido", "envios-venda": "listar_envios_pedido",
	"visto-link-orcamento": "visto_orcamento", "visto-link-venda": "visto_venda",
	"eventos-orcamento": "eventos_pedido", "eventos-venda": "eventos_pedido", "anotacoes-orcamento": "listar_anotacoes_pedido", "anotacoes-venda": "listar_anotacoes_pedido",
	"anotar-orcamento": "anotar_pedido", "anotar-venda": "anotar_pedido", "motivo-perda-orcamento": "registrar_motivo_perda_orcamento", "item-para-venda": "item_para_venda",
	"listar-revisoes-orcamento": "listar_revisoes_orcamento", "criar-revisao-orcamento": "criar_revisao_orcamento", "comparar-revisoes-orcamento": "comparar_revisoes_orcamento",
	"obter-revisao-orcamento": "ver_revisao_orcamento", "restaurar-revisao-orcamento": "restaurar_revisao_orcamento",
	"listar-modelos-pedido": "listar_modelos_pedido", "ver-modelo-pedido": "ver_modelo_pedido", "criar-modelo-pedido": "salvar_modelo_pedido", "atualizar-modelo-pedido": "salvar_modelo_pedido",
	"excluir-modelo-pedido": "excluir_modelo_pedido", "montar-pedido-de-modelo": "montar_pedido_de_modelo",
	"listar-devolucoes": "listar_devolucoes", "registrar-devolucao": "registrar_devolucao", "buscar-venda-devolucao": "buscar_venda_devolucao", "obter-devolucao": "ver_devolucao",
	"devolucoes-da-venda": "devolucoes_da_venda", "consultar-garantia": "consultar_garantia",
	"listar-vales": "listar_vales_compra", "criar-vale": "criar_vale_compra", "consultar-vale": "consultar_vale_compra", "obter-vale": "ver_vale_compra", "cancelar-vale": "cancelar_vale_compra",
	"comprovante-vale": "documento_vale", "prorrogar-vale": "prorrogar_vale",
	"listar-metas-venda": "listar_metas_venda", "criar-meta-venda": "criar_meta_venda", "atualizar-meta-venda": "atualizar_meta_venda", "excluir-meta-venda": "excluir_meta_venda",
	"copiar-metas-venda": "copiar_metas_venda", "relatorio-comissoes": "relatorio_comissoes", "previa-fechamento-comissoes": "previa_fechamento_comissoes", "fechar-comissoes": "fechar_comissoes",
	"listar-fechamentos-comissoes": "listar_fechamentos_comissoes", "desfazer-fechamento-comissoes": "desfazer_fechamento_comissoes",
	// MCP-58: Canais de venda (62 operações: 48 com ferramenta e 14 exceções aceitas). Reenviar estoque e preço de um anúncio e ressincronizar a conta inteira são a mesma
	// sincronizar_anuncio_canal (conta_id sem anuncio_id); as três leituras de configuração da conta são ver_config_conta_canal (campo tipo); criar e editar resposta rápida
	// são a mesma salvar_resposta_rapida_canal. Conciliar o repasse e o lote que pausa anúncios só passam pela fila de aprovação.
	"listar-contas-canais": "listar_contas_canais", "listar-canais-disponiveis": "listar_canais_disponiveis", "obter-conta-canal": "ver_conta_canal", "sincronizar-conta-canal": "sincronizar_conta_canal",
	"atividade-canais": "atividade_canais", "ressincronizar-conta-canal": "sincronizar_anuncio_canal", "reenviar-anuncio-canal": "sincronizar_anuncio_canal",
	"obter-config-conta-canal": "ver_config_conta_canal", "obter-config-pedidos-canal": "ver_config_conta_canal", "obter-config-tarifas-canal": "ver_config_conta_canal",
	"listar-anuncios-canais": "listar_anuncios_canais", "obter-anuncio-canal": "ver_anuncio_canal", "vincular-anuncio-canal": "vincular_anuncio_canal", "regras-anuncio-canal": "salvar_regras_anuncio_canal",
	"pausar-anuncio-canal": "pausar_anuncio_canal", "lote-anuncios-canais": "lote_anuncios_canais", "importar-anuncios-canais": "importar_anuncios_canais",
	"sugerir-categorias-publicacao": "sugerir_categoria_anuncio", "opcoes-publicacao": "opcoes_publicar_anuncio", "previa-publicacao": "previa_publicar_anuncio", "publicar-anuncio-canal": "publicar_anuncio_canal",
	"listar-publicacoes-canais": "listar_publicacoes_canais", "obter-publicacao-canal": "situacao_publicacao_canal",
	"listar-pedidos-canais": "listar_pedidos_canais", "obter-pedido-canal": "ver_pedido_canal", "importar-pedidos-canais": "importar_pedidos_canais", "faturar-pedidos-canais": "faturar_pedido_canal",
	"enviar-nfe-ao-canal": "enviar_nfe_ao_canal", "listar-pedidos-etiquetas-canais": "listar_pedidos_etiquetas_canais", "gerar-etiquetas-canais": "gerar_etiquetas_canais",
	"marcar-etiquetas-impressas-canais": "marcar_etiquetas_impressas_canais", "lista-separacao-canais": "lista_separacao_canais",
	"listar-perguntas-canais": "listar_perguntas_canais", "resumo-perguntas-canais": "resumo_perguntas_canais", "obter-pergunta-canal": "ver_pergunta_canal", "responder-pergunta-canal": "responder_pergunta_canal",
	"listar-conversas-canais": "listar_conversas_canais", "obter-conversa-canal": "ver_conversa_canal", "marcar-conversa-canal-lida": "marcar_conversa_canal_lida", "enviar-mensagem-canal": "enviar_mensagem_canal",
	"listar-respostas-rapidas-canais": "listar_respostas_rapidas_canais", "criar-resposta-rapida-canal": "salvar_resposta_rapida_canal", "editar-resposta-rapida-canal": "salvar_resposta_rapida_canal",
	"excluir-resposta-rapida-canal": "excluir_resposta_rapida_canal",
	"listar-repasses-canais":        "listar_repasses_canais", "resumo-repasses-canais": "resumo_repasses_canais", "obter-repasse-canal": "ver_repasse_canal", "conciliar-repasse-canal": "conciliar_repasse_canal",
	"atualizar-repasses-canais": "atualizar_repasses_canais", "importar-liberacoes-canais": "importar_liberacoes_canais",
	// MCP-54: Marketing (46 operações: 36 com ferramenta e 10 exceções aceitas). Criar e editar a etiqueta, e criar e editar a campanha de marketing (ROI),
	// são a mesma ferramenta salvar_*; «campanha» do HTTP é a promoção por e-mail (sufixo _email nas ferramentas, para não colidir com a promoção de
	// preço do pedido, de Itens) e «campanha-roi» é o cadastro de campanhas de marketing do ROI.
	"extrato-fidelidade": "saldo_fidelidade", "resgatar-fidelidade": "resgatar_pontos_fidelidade", "mk-ver-consentimento": "ver_consentimento_email", "mk-alterar-consentimento": "registrar_consentimento_email", "mk-solicitar-consentimento-whatsapp": "preparar_pedido_consentimento_whatsapp",
	"mk-listar-bloqueios": "listar_bloqueios_promocoes", "mk-criar-bloqueios": "bloquear_emails_promocoes", "mk-liberar-bloqueio": "liberar_bloqueio_promocoes",
	"mk-listar-etiquetas": "listar_etiquetas_clientes", "mk-criar-etiqueta": "salvar_etiqueta_cliente", "mk-editar-etiqueta": "salvar_etiqueta_cliente", "mk-excluir-etiqueta": "excluir_etiqueta_cliente",
	"mk-etiquetas-cliente": "ver_etiquetas_cliente", "mk-vincular-etiquetas-cliente": "vincular_etiquetas_cliente",
	"mk-listar-publicos": "listar_publicos_promocao", "mk-salvar-publico": "salvar_publico_promocao", "mk-contar-publico": "contar_publico_promocao", "mk-contar-publico-campanha": "contar_publico_da_promocao",
	"mk-listar-campanhas": "listar_promocoes_email", "mk-criar-campanha": "criar_rascunho_promocao", "mk-ler-campanha": "ver_promocao_email", "mk-editar-campanha": "atualizar_promocao_email",
	"mk-excluir-campanha": "excluir_promocao_email", "mk-duplicar-campanha": "duplicar_promocao_email", "mk-relatorio-campanha": "relatorio_promocao", "mk-previsao-campanha": "previsao_promocao_email",
	"mk-resumo-campanhas": "resumo_promocoes_email", "mk-agendar-campanha": "enviar_promocao", "mk-teste-campanha": "enviar_teste_promocao_email",
	"mk-pausar-campanha": "pausar_promocao_email", "mk-retomar-campanha": "retomar_promocao_email", "mk-cancelar-campanha": "cancelar_promocao_email",
	"mk-listar-jornadas": "listar_jornadas_email", "mk-criar-jornada": "salvar_jornada_email", "mk-editar-jornada": "salvar_jornada_email", "mk-ler-jornada": "ver_jornada_email",
	"mk-ativar-jornada": "ativar_jornada_email", "mk-desativar-jornada": "desativar_jornada_email", // CRM-G13
	"listar-campanhas-roi": "listar_campanhas_marketing", "selecionar-campanha-roi": "selecionar_campanha_marketing", "ver-campanha-roi": "ver_campanha_marketing",
	"criar-campanha-roi": "salvar_campanha_marketing", "atualizar-campanha-roi": "salvar_campanha_marketing", "relatorio-roi": "consultar_roi",
	// MCP-53: Estoque (52 operações: 49 com ferramenta e 3 exceções aceitas). Criar e atualizar o motivo de perda são a mesma ferramenta salvar_*;
	// a perda de estoque é um ajuste de saída com motivo, em ferramenta própria (registrar_perda_estoque); a lista de produtos atrasados da contagem
	// cíclica vem junto da cobertura (cobertura_contagem_ciclica traz a lista paginada); movimentacoes-produto é ver_movimentacoes_produto (domínio
	// Itens, mesmo service).
	"listar-ajustes": "listar_ajustes_estoque", "criar-ajuste": "fazer_ajuste_estoque", "criar-perda": "registrar_perda_estoque", "obter-ajuste": "ver_ajuste_estoque",
	"listar-motivos-perda-estoque": "listar_motivos_perda_estoque", "criar-motivo-perda-estoque": "salvar_motivo_perda_estoque",
	"atualizar-motivo-perda-estoque": "salvar_motivo_perda_estoque", "excluir-motivo-perda-estoque": "excluir_motivo_perda_estoque",
	"listar-contagens": "listar_contagens", "abrir-contagem": "abrir_contagem", "contagens-abertas": "listar_contagens_abertas", "ver-contagem": "ver_contagem",
	"sugestao-contagem-ciclica": "sugestao_contagem_ciclica", "aceitar-contagem-ciclica": "aceitar_contagem_ciclica",
	"cobertura-contagem-ciclica": "cobertura_contagem_ciclica", "atrasados-contagem-ciclica": "cobertura_contagem_ciclica",
	"ver-config-contagem-ciclica": "ver_config_contagem_ciclica", "salvar-config-contagem-ciclica": "salvar_config_contagem_ciclica",
	"cancelar-contagem": "cancelar_contagem", "desfazer-contagem": "desfazer_contagem", "fechar-contagem": "fechar_contagem",
	"registrar-leitura-contagem": "registrar_leitura_contagem", "minhas-leituras-contagem": "minhas_leituras_contagem",
	"produto-para-contar": "achar_produto_contagem", "recontar-contagem": "pedir_recontagem",
	"listar-custos-estoque": "listar_custos_por_loja", "obter-custo-produto": "ver_custo_produto", "reavaliar-custo": "reavaliar_custo_produto", "reavaliar-custos-lote": "reavaliar_custos_lote",
	"listar-desempenho-fornecedores": "listar_desempenho_fornecedores", "obter-desempenho-fornecedor": "consultar_desempenho_fornecedor",
	"sugestao-reposicao": "sugestao_reposicao", "gerar-compras-reposicao": "gerar_compras_reposicao",
	"listar-lista-espera": "listar_lista_espera", "anotar-lista-espera": "anotar_lista_espera", "avisei-lista-espera": "marcar_avisado_lista_espera", "cancelar-lista-espera": "cancelar_lista_espera",
	"listar-lotes-estoque": "listar_lotes", "sugerir-lotes-estoque": "sugerir_lotes", "atualizar-lote-estoque": "atualizar_lote",
	"rastrear-lote-por-codigo": "rastrear_lote", "rastrear-lote-estoque": "rastrear_lote",
	"movimentacoes-produto": "ver_movimentacoes_produto", "listar-movimentacoes-estoque": "listar_movimentacoes_estoque",
	"listar-transferencias": "listar_transferencias", "obter-transferencia": "ver_transferencia", "criar-transferencia": "transferir_estoque",
	"cancelar-transferencia": "cancelar_transferencia", "receber-transferencia": "receber_transferencia", "listar-a-caminho": "listar_transferencias_a_caminho",
}

const motivoExportarRelatorio = "devolve um arquivo .xlsx ou .csv (binário, até 50 mil linhas) e o MCP não entrega arquivo; o agente lê os mesmos dados, em JSON paginado, por gerar_relatorio ou gerar_relatorio_personalizado"
const motivoAgendarRelatorio = "o service só deixa a pessoa logada na tela agendar, mudar, pausar ou excluir um envio (sessao: chave de API e OAuth só consultam), porque o envio sai por e-mail real com os dados do relatório; o agente só lê em listar_agendamentos_relatorio, obter_agendamento_relatorio e historico_agendamento_relatorio"
const motivoImprimirRelatorio = "é a autorização da impressão feita no navegador da pessoa (PRINT-02): o agente não imprime, e lê os mesmos dados em gerar_relatorio ou gerar_relatorio_personalizado"
const motivoRestHook = "é o protocolo REST hook que o Zapier, o Make e o n8n chamam com a chave de automação (escopo «automacao», que o MCP recusa); cria ou apaga o destino dos eventos da empresa, então não é ação de agente: o agente consulta os gatilhos e as assinaturas"

const motivoWebhookEscrita = "muda para onde a empresa envia os eventos (endereço do cliente) e exige config.webhooks, que nenhum escopo do MCP (mcp:read ou mcp:write) leva, então o agente não grava webhook; criar_webhook só funciona para quem entra com sessão ou OAuth de pessoa com config.webhooks, e alterar o endereço fica com a pessoa, pela tela"

const motivoDecidirAprovacao = "aprovar ou rejeitar uma compra, um pagamento ou uma venda acima da alçada é decisão humana por desenho (P-01b): o service só deixa uma pessoa logada decidir (chave de API e MCP pedem e leem, nunca decidem) e oferecer ferramenta aqui deixaria o agente aprovar a si mesmo; ele pede em solicitar_aprovacao e vê a decisão em situacao_aprovacao"
const motivoPedirExportacao = "o agente não baixa arquivos (veja a exceção da exportação correspondente), então também não pede a aprovação de uma exportação: o pedido só existe para a pessoa que vai baixar o arquivo e a decisão é sempre humana (PERM-18)"
const motivoConfigAprovacao = "a configuração das aprovações (links por mensagem, política de exportação, substitutos) define quem pode decidir e o agente nunca a edita: mudá-la anularia a regra que o governa; só uma pessoa logada com config.alcada altera (PERM-13); a leitura segue em obter_alcada, que já devolve os substitutos"
const motivoDelegacao = "a delegação passa a autoridade de uma pessoa a outra por tempo limitado e só uma pessoa logada a cria ou a revoga: o agente (chave de API ou MCP) nunca herda delegação nem delega (§12.7 item 6); a faixa e a lista ficam na tela de acesso"
const motivoAlcada = "a alçada define quem precisa de aprovação e a partir de que valor: o agente que a mudasse anularia a regra que o governa, então o service só deixa uma pessoa logada com config.alcada definir ou remover (P-01b); o agente lê a regra em obter_alcada"
const motivoNotificacaoLida = "marcar como lido muda o estado do sino da pessoa logada (quais avisos ela já viu), sem sentido para um agente que não é ela: o agente lê os avisos em listar_notificacoes e contar_notificacoes_nao_lidas e quem marca é a própria pessoa, na tela (o mesmo caso do domínio «Preferências»)"
const motivoConfigSatisfacao = "liga e ajusta a pesquisa de satisfação, que manda e-mail de verdade aos clientes dias depois da venda (regra 9: nada de mensagem real sem OK de uma pessoa); exige config.satisfacao, que nenhum escopo MCP leva, e a pessoa liga pela tela; o agente lê o resultado em resultado_satisfacao"
const motivoComunicadoPessoa = "ler e confirmar a leitura é um ato da própria pessoa (o gestor confia nos números de «quem leu»): só a sessão dela faz, o service recusa chave de API e OAuth; o agente lê o que a pessoa recebeu em listar_comunicados"
const motivoPushAparelho = "o push é um consentimento do navegador de uma pessoa (a assinatura nasce no aparelho dela, com a permissão dada na tela): não tem sentido para um agente"
const motivoReguaCobranca = "configura a régua de cobrança (multa, juros, passos e lojas), que manda e-mails reais de cobrança aos clientes nos dias combinados (regra 9: nada de mensagem real sem OK) e a política que vira encargo em contas a receber; exige config.cobranca, que nenhum escopo MCP leva, e a pessoa liga e ajusta pela tela; o agente só lê em ler_regua_cobranca"

const motivoLerPreferenciaAgenda = "são as escolhas de tela da pessoa logada (camadas que ela desliga, visão padrão, antecedência do lembrete e se recebe o resumo diário por e-mail): sem sentido para um agente, que lê a própria agenda e as camadas em listar_agenda e agenda_de_hoje; o mesmo caso do domínio «Preferências»"
const motivoSalvarPreferenciaAgenda = "o service só deixa a sessão da pessoa gravar (chave de API e OAuth recebem recusa) porque as escolhas são dela, inclusive o resumo diário que sai por e-mail para o endereço dela (regra 9); ficam pela tela, o mesmo caso do domínio «Preferências»"
const motivoLinkIcal = "o link do calendário (.ics) é um segredo: quem o tem lê a agenda inteira da pessoa sem login, e o token só aparece uma vez na resposta de gerar, o que o deixaria no histórico da conversa com o agente; gerar, revogar e usar o feed ficam com a pessoa, pela tela, e o agente só vê se há link ativo em ver_estado_agenda_ical"
const motivoConfigRotas = "a configuração das rotas (raio do check-in, precisão do GPS e checklist) vale para todos os vendedores da empresa e decide quando uma visita fica contestada; mudá-la é decisão da gestão, pela tela, como as demais configurações da empresa (MCP-31): o agente a lê em ver_config_rotas_visita"
const motivoPontoCliente = "o ponto do cliente no mapa é a localização do estabelecimento, dado pessoal que o MCP nunca devolve (coordenadas e endereço saem das respostas), e o raio dele decide se a visita fica contestada; o gestor marca ou tira o ponto olhando o mapa, pela tela"
const motivoGeocodificar = "achar o endereço dos clientes no mapa chama um serviço externo (Nominatim) com o endereço de cada cliente e tem limite de uso e custo; fica pela tela, onde uma pessoa escolhe quais clientes e confere o resultado (regra 9)"
const motivoFotoBinaria = "devolve uma imagem (binário JPEG) e o MCP não entrega arquivo; o agente não precisa dela: a visita e o motivo da contestação vêm em ver_rota_visita e listar_visitas_contestadas e a pessoa vê a foto pela tela"
const motivoConfigCampo = "a configuração do catálogo do vendedor (esconder produto sem estoque e liberar grupos) vale para todos os vendedores e mexe na versão do catálogo que os aparelhos sincronizam; é decisão da gestão, pela tela, como as demais configurações da empresa (MCP-31): o agente a lê em ver_config_campo"
const motivoPerfilPercentuais = "o perfil de percentuais é a conta pessoal de quem o salvou: o service só deixa a sessão da pessoa gravar e exige ver custos, que nenhum escopo MCP leva; criar e apagar perfil fica pela tela, e a leitura está em listar_perfis_percentuais"

const motivoRuaEntrega = "é o ato do entregador na rua, pelo aparelho dele (a parte da rua não existe no MCP, de propósito: entregas.go): leva o ponto de GPS de onde ele está e, ao concluir, a prova de entrega com foto, assinatura e o recebimento na porta; a permissão dela, vendas.entregas.editar, nenhum escopo MCP leva; o agente do escritório acompanha o resultado em obter_entrega e acompanhamento_entregas_do_dia"
const motivoSairEntrega = "marca a carga em rota e manda ao cliente, por mensagem de verdade, o aviso «saiu para entrega» (regra 9: nada de mensagem real sem uma pessoa); é o ato do entregador ao sair, pelo aparelho dele (a permissão, vendas.entregas.editar, nenhum escopo MCP leva), e o agente liga ou desliga o aviso em salvar_avisos_entregas e acompanha em obter_entrega"
const motivoDesfazerEntrega = "estorna o que foi recebido na porta (baixas no caixa do entregador), apaga a prova de entrega (foto e assinatura) e devolve a situação da venda, tudo sem volta (apagar dados, regra 9); quem desfaz é uma pessoa que conferiu a prova, pela tela, com a permissão de excluir entregas"
const motivoReprocessarEntrega = "refaz a troca de situação da venda entregue, e as automações da situação rodam de verdade (baixa de estoque e financeiro, nota fiscal e mensagem ao cliente); o MCP não troca a situação de uma venda, a permissão (vendas.entregas.editar) nenhum escopo MCP leva, e o atalho fica pela tela, onde a pessoa vê a pendência da parada antes de insistir"
const motivoImagemProva = "devolve a imagem da prova de entrega (foto ou assinatura, binário) e o MCP não entrega arquivo nem dado pessoal do cliente; o agente vê só se a parada tem foto e assinatura (tem_foto e tem_assinatura em obter_entrega) e a pessoa abre a imagem pela tela"
const motivoConfigEntregas = "a configuração das entregas (a situação em que a venda fica ao ser entregue, com as automações dela, e o caixa de cada entregador, onde cai o dinheiro da porta) vale para a empresa toda e muda para onde vai o dinheiro; é decisão da gestão, pela tela, como as demais configurações da empresa (MCP-31): o agente a lê em ver_config_entregas"

const motivoConfigPacote = "a configuração do envio automático do pacote guarda o e-mail do contador, a cópia e o dia em que o ZIP sai sozinho todo mês, com os XML das notas da empresa (regra 9: nada de e-mail real sem OK de uma pessoa); ligar, mudar o destino ou ler essa configuração fica pela tela, exige fiscal.pacote_contador (gerar, baixar e enviar) e o agente acompanha o resultado em listar_pacotes_contador e ver_pacote_contador"

const motivoLayoutPainel = "layouts são preferência de tela da pessoa logada (o service recusa chave de API, que não tem usuário); não têm sentido para um agente"

// MCP-64: motivos que valem para a rota da NF-e e a da NFC-e.
const (
	motivoZIPDanfes          = "monta um arquivo ZIP com os DANFEs selecionados, e o MCP não entrega ZIP; o agente baixa um PDF por vez em baixar_danfe_pdf"
	motivoEmitirSelecionadas = "transmite até 500 rascunhos à SEFAZ com um só pedido: uma aprovação autorizaria atos fiscais irreversíveis em lote, vistos só por ids; o agente emite uma a uma em emitir_nfe e, para vendas, usa gerar_notas_em_lote (proposta em PENDENCIAS.md)"
	motivoExcluirNotas       = "apaga rascunhos e exige fiscal.notas.excluir, que o escopo mcp:write não leva de propósito (a chave nunca teria a permissão); a pessoa exclui pela tela"
	motivoImportarNotas      = "envio de até 50 arquivos XML de 5 MB (multipart) que ainda cadastra clientes, produtos e fornecedores, e o MCP não recebe arquivo; a importação é feita pela tela"
	motivoAtualizarNota      = "substitui o rascunho inteiro e exige fiscal.notas.editar, que o escopo mcp:write não leva de propósito (o escopo não é alargado para o MCP); a pessoa altera pela tela"
	motivoInutilizar         = "inutilizar numeração é ato fiscal irreversível registrado na SEFAZ; nenhum ato assim novo vira ferramenta (MCP-64): a pessoa inutiliza pela tela (proposta em PENDENCIAS.md)"
	motivoContingenciaSVC    = "a chave da empresa para o servidor reserva é ligada só por quem administra, pelo navegador (svc-55: nasce desligada e nenhum agente a liga); emitir_nfe_contingencia_svc diz quando ela está desligada"
	motivoRegularizar        = "gera o rascunho que desfaz no estoque uma nota autorizada já fora do prazo de cancelamento: é decisão fiscal com prazo legal, que a fila 995 deixa com a pessoa, na tela (proposta em PENDENCIAS.md)"
	motivoDuplicarNota       = "atalho de tela que copia uma nota inteira, inclusive já emitida, e gasta um número da série; o agente monta o rascunho em criar_nota_fiscal com os dados lidos em ver_nota_fiscal, e a pessoa confere o que muda"
	motivoDadosDanfe         = "são os dados que a tela desenha para imprimir o DANFE; o agente recebe o documento pronto em baixar_danfe_pdf e os dados da nota em ver_nota_fiscal"
	motivoGerarFinanceiro    = "o F-04b deixou o MCP só consultar o financeiro da nota (ver_financeiro_da_nota); lançar as contas é de quem confere pagamentos e vencimentos na tela (o mcp:write leva as permissões: proposta em PENDENCIAS.md)"
	motivoXMLNota            = "devolve o arquivo XML da nota para download, e o MCP não entrega arquivo; o agente lê os dados em ver_nota_fiscal e o arquivo sai pela tela"
)

// operacaoAceita: id da operação -> motivo de não ter ferramenta.
const motivoPerfilIA = "PERM-36: o perfil de IA e o consumo por pessoa ficam na tela de acesso; o agente não lê nem altera os próprios limites de IA"

var operacaoAceita = map[string]string{
	// LINK-01: os prazos dos links são configuração da empresa (config.empresa fora dos escopos das chaves): só na tela
	"ler-validade-links":    "configuração da empresa: fica na tela (config.empresa não está nos escopos das chaves)",
	"salvar-validade-links": "configuração da empresa: fica na tela (config.empresa não está nos escopos das chaves)",
	// PERM-36/38: o perfil de IA (política, publicação e o uso por pessoa) é configuração de acesso: nenhum agente lê nem edita o próprio perfil (permissoes-v2 §21 e §23).
	"ler-perfil-ia": motivoPerfilIA, "rascunho-perfil-ia": motivoPerfilIA, "publicar-perfil-ia": motivoPerfilIA,
	// PERM-04: Equipes. Quem muda a árvore decide quem alcança quem no escopo «equipe» (permissoes-v2 §21: nenhuma ferramenta altera equipe).
	"criar-equipe": motivoEscreverEquipe, "atualizar-equipe": motivoEscreverEquipe, "mover-equipe": motivoEscreverEquipe, "excluir-equipe": motivoEscreverEquipe,
	"adicionar-integrante-equipe": motivoEscreverEquipe, "remover-integrante-equipe": motivoEscreverEquipe,
	// PERM-06: o alcance (escopo de registro) dos grupos mora na tela de grupos de acesso, que o agente também não lê nem edita.
	"catalogo-escopos": motivoEscopos, "obter-escopos-grupo": motivoEscopos, "salvar-escopos-grupo": motivoEscopos,
	// PERM-22: grupos adicionais, ajustes individuais e visão efetiva moram na aba «Pessoas» da tela de grupos (permissoes-v2 §6 e §21: nenhum agente edita acesso).
	"listar-acesso-pessoas": motivoAcessoPessoa, "obter-acesso-pessoa": motivoAcessoPessoa, "obter-acesso-efetivo-pessoa": motivoAcessoPessoa,
	"salvar-acesso-grupos-pessoa": motivoAcessoPessoa, "salvar-acesso-ajustes-pessoa": motivoAcessoPessoa,
	// PERM-24: rascunho, impacto, publicação e versões da política moram na tela de grupos; publicar política é ato de pessoa (e de uma segunda pessoa, quando a empresa quer).
	"obter-rascunho-politica": motivoPolitica, "salvar-rascunho-politica": motivoPolitica, "descartar-rascunho-politica": motivoPolitica, "obter-impacto-rascunho-politica": motivoPolitica,
	"listar-revisoes-politica": motivoPolitica, "obter-rascunho-politica-de": motivoPolitica, "obter-impacto-rascunho-politica-de": motivoPolitica, "publicar-rascunho-politica": motivoPolitica,
	"listar-versoes-politica": motivoPolitica, "obter-versao-politica": motivoPolitica, "obter-impacto-versao-politica": motivoPolitica, "restaurar-versao-politica": motivoPolitica,
	"obter-config-politica": motivoPolitica, "salvar-config-politica": motivoPolitica,
	"obter-contexto-grupo": motivoContexto, "salvar-contexto-grupo": motivoContexto, "listar-redes-conhecidas": motivoContexto, "criar-rede-conhecida": motivoContexto, "excluir-rede-conhecida": motivoContexto,
	"capacidades-pessoa": motivoSimulador, "comparar-acesso": motivoSimulador, "impacto-politica-simulado": motivoSimulador,
	// PERM-23: modelos de grupo, exportação e importação mudam o que as pessoas podem fazer; são atos de quem administra os grupos, na tela.
	"listar-modelos-grupo": motivoPolitica, "instanciar-modelo-grupo": motivoPolitica, "atualizar-grupo-do-modelo": motivoPolitica, "exportar-politica": motivoPolitica, "importar-politica": motivoPolitica,
	// PERM-08: o editor de limites de valor (empresa, loja, grupo e pessoa) e a visão efetiva de outra pessoa moram na tela de grupos; o agente lê os próprios em meus_limites.
	"catalogo-limites": motivoLimites, "listar-limites": motivoLimites, "salvar-limites": motivoLimites, "obter-limites-efetivos-pessoa": motivoLimites,
	// PERM-17: o editor dos campos sensíveis decide quem vê dado pessoal (tela de grupos); «Mostrar» um campo é ato de pessoa, com registro (o agente não revela, §13.3)
	"catalogo-campos-sensiveis": motivoCampos, "listar-campos-sensiveis": motivoCampos, "salvar-campos-sensiveis": motivoCampos, "revelar-campo-sensivel": motivoRevelar,
	"usuarios-das-equipes": "só alimenta a escolha de integrante na tela de equipes (id e nome dos usuários ativos); o agente acha o usuário nas ferramentas de cadastro e lê as equipes em listar_equipes e obter_equipe",
	// CRM-G12: «cliente abriu a proposta»
	"rastreio-link-orcamento": "liga ou desliga o rastreio de aberturas do link do orçamento: é uma escolha de privacidade que o vendedor faz na tela; o agente só lê o «visto em» (visto_orcamento)",
	"rastreio-link-venda":     "liga ou desliga o rastreio de aberturas do link da venda: é uma escolha de privacidade que o vendedor faz na tela; o agente só lê o «visto em» (visto_venda)",
	// VALE-02: abre o rascunho da venda nova da troca, com o vale aplicado; é escrita que fica para a pessoa na tela (o agente cria a venda por criar_venda)
	"venda-da-troca": "abre o rascunho da venda do cliente da troca já ligado ao vale da devolução (idempotente pela devolução); decisão do VALE-02 em PENDENCIAS.md: a abertura é da pessoa, na tela; o agente cria a venda por criar_venda e consulta o vale por consultar_vale_compra",
	// NPS-01: pesquisa de satisfação pós-venda
	"ler-satisfacao-config":     motivoConfigSatisfacao,
	"salvar-satisfacao-config":  motivoConfigSatisfacao,
	"executar-satisfacao-teste": "rota só de dev e test, que publica na hora as pesquisas devidas para os testes de ponta a ponta; não existe em produção",
	// CAD-01 a CAD-03
	"comparar-mesclagem-clientes":            "o comparativo campo a campo é a tela de conferência antes de mesclar; o agente compara com ver_cliente, ver_fornecedor ou ver_transportadora dos dois cadastros, e mesclar_cadastros sempre pede a aprovação de uma pessoa",
	"privacidade-anonimizar-clientes":        "apaga dados pessoais sem desfazer e exige a confirmação digitada por uma pessoa na tela; nenhum ato assim vira ferramenta de agente (LGPD)",
	"privacidade-relatorio-clientes":         "entrega todos os dados pessoais do titular (PDF ou JSON) e registra o pedido com o prazo legal; só uma pessoa logada, na tela, e o agente lê os pedidos em listar_solicitacoes_titular",
	"comparar-mesclagem-fornecedores":        "o comparativo campo a campo é a tela de conferência antes de mesclar; o agente compara com ver_cliente, ver_fornecedor ou ver_transportadora dos dois cadastros, e mesclar_cadastros sempre pede a aprovação de uma pessoa",
	"privacidade-anonimizar-fornecedores":    "apaga dados pessoais sem desfazer e exige a confirmação digitada por uma pessoa na tela; nenhum ato assim vira ferramenta de agente (LGPD)",
	"privacidade-relatorio-fornecedores":     "entrega todos os dados pessoais do titular (PDF ou JSON) e registra o pedido com o prazo legal; só uma pessoa logada, na tela, e o agente lê os pedidos em listar_solicitacoes_titular",
	"comparar-mesclagem-transportadoras":     "o comparativo campo a campo é a tela de conferência antes de mesclar; o agente compara com ver_cliente, ver_fornecedor ou ver_transportadora dos dois cadastros, e mesclar_cadastros sempre pede a aprovação de uma pessoa",
	"privacidade-anonimizar-transportadoras": "apaga dados pessoais sem desfazer e exige a confirmação digitada por uma pessoa na tela; nenhum ato assim vira ferramenta de agente (LGPD)",
	"privacidade-relatorio-transportadoras":  "entrega todos os dados pessoais do titular (PDF ou JSON) e registra o pedido com o prazo legal; só uma pessoa logada, na tela, e o agente lê os pedidos em listar_solicitacoes_titular",
	"extrato-pessoa-arquivo":                 "devolve PDF ou CSV para download e o MCP não entrega arquivo; o agente lê os mesmos dados em extrato_pessoa",
	"extrato-pessoa-email":                   "envia e-mail real ao cliente ou ao fornecedor com o extrato em anexo; só uma pessoa, na tela (regra 9: nada externo sem OK)",
	// V-07: prévia rápida da lista de orçamentos e vendas (cartão de passar o mouse)
	"previa-orcamento": motivoPreviaPedido,
	"previa-venda":     motivoPreviaPedido,
	// CON-10: XML de compras por e-mail
	"entrada-xml-receber":            "rota máquina a máquina do Worker do Cloudflare, autenticada por HMAC; o agente envia XML por receber_xml_nota_compra",
	"gerar-entrada-xml":              "gerar ou girar o endereço muda por onde a empresa recebe notas e quebra a regra de encaminhamento; a pessoa faz na tela",
	"definir-remetentes-entrada-xml": "a lista de remetentes confiáveis decide o que entra sem conferência; só uma pessoa, na tela, pode afrouxá-la",
	"confirmar-mensagem-entrada-xml": "a mensagem espera justamente a conferência de uma pessoa antes de importar anexos de remetente não confiável",
	"descartar-mensagem-entrada-xml": "apaga os anexos recebidos sem importar e sem desfazer; a decisão é da pessoa que confere a tela",
	// MCP-62: NFS-e e atividades de serviço
	"cancelar-nfse":                   "cancelar a NFS-e aprovada é ato fiscal irreversível registrado na Sefin; nenhum ato assim novo vira ferramenta (MCP-62): a pessoa cancela pela tela (proposta em PENDENCIAS.md)",
	"excluir-nfse":                    "apaga rascunhos e reprovadas e exige fiscal.nfse.excluir, que o escopo mcp:write não leva (a chave nunca teria a permissão); a pessoa exclui pela tela",
	"definir-substituicao-nfse":       "liga ou desliga a substituição de NFS-e na loja: só o administrador, pelo navegador (nfse-55)",
	"definir-ibscbs-producao-nfse":    "liga ou desliga o envio do IBS/CBS da NFS-e em produção: só o administrador, pelo navegador (rtc-55)",
	"definir-ibscbs-homologacao-nfse": "liga ou desliga o IBS/CBS das NFS-e de homologação: só o administrador, pelo navegador (natureza-56)",
	"definir-leiaute-102-nfse":        "liga ou desliga o leiaute 1.02 da NFS-e por ambiente: só o administrador, pelo navegador (nfse102-56)",
	"definir-obra-nfse":               "liga ou desliga os dados de obra na NFS-e da loja: só o administrador, pelo navegador (nfse-55)",
	"enviar-link-nfse":                "prepara o envio por WhatsApp, que só a pessoa faz no aparelho dela; o agente lê o link em ver_link_publico",
	"imprimir-nfse-em-lote":           "monta um PDF para impressão na tela; o agente baixa um DANFSe por vez em baixar_danfse_pdf",
	"exportar-xmls-nfse":              "monta um arquivo ZIP com os XMLs, e o MCP não entrega ZIP; o agente lê os dados em ver_nota_servico",
	"pedir-exportacao-xmls-nfse":      motivoPedirExportacao,
	"duplicar-nfse":                   "copia uma nota existente, inclusive já enviada, num rascunho novo e gasta um número de DPS; o agente cria o rascunho por criar_nota_servico, com os dados lidos em ver_nota_servico",
	"xml-nfse":                        "devolve o arquivo XML da NFS-e (ou da DPS) para download e o MCP não entrega arquivo; o agente lê os mesmos dados em ver_nota_servico e o XML sai pela tela",
	// MCP-63: Fiscal: compras e lotes
	"rodar-consulta-automatica-compras": "só existe com o emissor simulado, para testes (em uso real responde 404); o agente consulta a SEFAZ por consultar_compras_sefaz e vê a situação da rotina em consulta_automatica_compras",
	"importar-notas-compras":            "envio de até 50 arquivos XML de 5 MB (multipart), e o MCP não recebe arquivo; o agente manda um XML autorizado (nfeProc) por vez, em texto, em receber_xml_nota_compra, com a mesma permissão e a mesma idempotência pela chave de acesso",
	"xml-nota-compra":                   "baixa o XML da nota de compra em arquivo, e o MCP não entrega arquivo; o agente lê os dados da nota em ver_nota_compra e o arquivo sai pela tela",
	"excluir-nota-compra":               "descarta a nota da lista e exige fiscal.compras.excluir, que o escopo mcp:write não leva de propósito; descartar fica na tela, por decisão de uma pessoa",
	// MCP-64: Fiscal: NF-e e NFC-e (uma entrada por rota; as de modelo dividem o motivo)
	"salvar-config-fiscal":     "grava o CSC da NFC-e (segredo que não passa por agente), o ambiente (homologação ou produção) e a numeração da loja inteira; o agente lê em opcoes_fiscais, muda o regime do IBS/CBS em salvar_simples_rtc e a numeração de Produção em salvar_numeracao_producao; o resto fica na tela",
	"divergencias-fiscais-csv": "baixa as divergências em arquivo CSV, e o MCP não entrega arquivo; o agente lê as mesmas divergências em fiscal_divergencias_cadastro",
	"exportar-danfes-nfe":      motivoZIPDanfes,
	"exportar-danfes-nfce":     motivoZIPDanfes,
	"emitir-lote-nfe":          motivoEmitirSelecionadas,
	"emitir-lote-nfce":         motivoEmitirSelecionadas,
	"excluir-nfe":              motivoExcluirNotas,
	"excluir-nfce":             motivoExcluirNotas,
	"importar-xml-nfe":         motivoImportarNotas,
	"importar-xml-nfce":        motivoImportarNotas,
	"atualizar-nfe":            motivoAtualizarNota,
	"atualizar-nfce":           motivoAtualizarNota,
	"obter-contingencia-svc":   motivoContingenciaSVC,
	"salvar-contingencia-svc":  motivoContingenciaSVC,
	"disponibilidade-nfe-svc":  "é a pergunta que a tela faz para mostrar o botão «Emitir pelo servidor reserva»; emitir_nfe_contingencia_svc confere o mesmo antes de emitir e devolve o motivo quando recusa",
	"inutilizar-nfe":           motivoInutilizar,
	"inutilizar-nfce":          motivoInutilizar,
	"carta-correcao-nfe":       "a carta de correção é ato fiscal irreversível registrado na SEFAZ; nenhum ato assim novo vira ferramenta (MCP-64): a pessoa envia pela tela e o agente lê em listar_cartas_correcao_nfe (proposta em PENDENCIAS.md)",
	"regularizar-nfe":          motivoRegularizar,
	"regularizar-nfce":         motivoRegularizar,
	"duplicar-nfe":             motivoDuplicarNota,
	"duplicar-nfce":            motivoDuplicarNota,
	"danfe-nfe":                motivoDadosDanfe,
	"danfe-nfce":               motivoDadosDanfe,
	"gerar-financeiro-nfe":     motivoGerarFinanceiro,
	"gerar-financeiro-nfce":    motivoGerarFinanceiro,
	"xml-nfe":                  motivoXMLNota,
	"xml-nfce":                 motivoXMLNota,
	// Prospecção
	"criar-prospeccao":       "o cadastro leva a foto da fachada (base64, até 550 KB) e as coordenadas do aparelho em campo; só o app do vendedor tira a foto no local",
	"ler-fachada-prospeccao": "lê a foto da fachada por IA: recebe imagem e chama provedor pago de visão; o agente MCP já é uma IA e pode ler a imagem por conta própria",
	"mapa-prospeccao":        "só entrega a URL dos blocos do mapa e a lista de ramos para a tela desenhar o mapa; não é dado da empresa",
	"foto-prospeccao":        "devolve a foto JPEG da fachada (binário) e o MCP não entrega arquivo; a foto também não sai em nenhuma outra ferramenta de prospecção, por privacidade",
	"vendedores-prospeccao":  "o service só deixa administrador logado na tela (recusa o canal MCP) porque revela os funcionários com acesso ao sistema",
	"encaminhar-prospeccao":  "o service só deixa administrador logado na tela (recusa o canal MCP): atribuir a um vendedor muda a carteira e a rota dele, decisão humana",
	"apagar-prospeccao":      "apagar a ficha, a foto e o histórico é irreversível e o service o reserva a administrador logado na tela (recusa o canal MCP)",
	// Entrada de leads (CRM-G10): o agente lê a configuração e cria lead; o resto é decisão de tela ou rota pública
	"salvar-recursos-nfe":     "liga recursos que mudam o XML da nota: o service o reserva a administrador logado na tela (recusa o canal MCP); o agente lê em opcoes_fiscais",
	"salvar-config-leads":     "liga o formulário público e o lead do WhatsApp, que passam a receber contatos de desconhecidos: o service o reserva a administrador logado na tela (recusa o canal MCP)",
	"gerar-link-leads":        "o link do formulário público é uma credencial que só aparece uma vez, para o administrador copiar na tela; o service recusa o canal MCP e nenhuma ferramenta a mostra",
	"modelo-importacao-leads": motivoImportarLeads, "iniciar-importacao-leads": motivoImportarLeads, "historico-importacoes-leads": motivoImportarLeads,
	"obter-importacao-leads": motivoImportarLeads, "mapear-importacao-leads": motivoImportarLeads, "confirmar-importacao-leads": motivoImportarLeads,
	"formulario-lead-publico": "rota pública que o visitante do site abre pelo link, sem login: o token do link é a credencial e nunca passa por agente",
	"enviar-formulario-lead":  "rota pública em que o visitante do site envia o formulário, com desafio Turnstile e limite por IP: não é chamada de agente; o agente cadastra um lead por criar_lead, com a mesma regra",
	// Painel
	"listar-painel-layouts":        motivoLayoutPainel,
	"criar-painel-layout":          motivoLayoutPainel,
	"atualizar-painel-layout":      motivoLayoutPainel,
	"excluir-painel-layout":        motivoLayoutPainel,
	"definir-painel-layout-padrao": motivoLayoutPainel,
	"remover-painel-layout-padrao": motivoLayoutPainel,
	"revisar-passo-implantacao":    "«Marcar como revisado» é a pessoa afirmando que conferiu o plano de contas ou as formas de pagamento; exige financeiro.auxiliares.editar|criar, que o escopo mcp:write não leva de propósito (MCP-04), então a chave sempre seria recusada",
	// Inteligência artificial
	"ver-acao-ia":              "a ação é só de quem pediu e o cartão mostra os campos da proposta: o agente vê o resumo em listar_acoes_ia, sem os campos do cartão, por desenho (IA-01)",
	"editar-acao-ia":           "editar o cartão de uma proposta é decisão da pessoa logada (RequireHumano): ferramenta aqui deixaria o agente reescrever o que a pessoa vai confirmar",
	"cancelar-acao-ia":         "cancelar uma proposta é só da pessoa logada (RequireHumano), como confirmar",
	"confirmar-acao-ia":        "confirmar executa a ação proposta e é só da pessoa logada, pelo cartão na tela: ferramenta aqui deixaria o agente aprovar a si mesmo (P-01b)",
	"ler-config-ia":            "exige config.ia ou ia.usar, que nenhum escopo MCP leva; o estado ligado, o teto e o gasto já saem em ia_uso",
	"salvar-config-ia":         "mudar o teto diário de gasto com IA é só da pessoa logada (RequireHumano): o agente não pode liberar o próprio orçamento",
	"conversar-ia":             "é uma rodada do Assistente do ERP e chama provedor de IA pago (gasta o teto da empresa); o agente MCP já faz o papel dele e opera o ERP pelas ferramentas",
	"conversar-ia-stream":      "é a mesma rodada de conversar-ia, entregue em tempo real (SSE) para a tela; chama provedor de IA pago e o agente MCP já opera o ERP pelas ferramentas",
	"votar-resposta-ia":        "o voto é da pessoa sobre a resposta que ela recebeu na conversa dela (privada, filtrada pelo usuário logado); a chave de API não é uma pessoa",
	"resumo-joinha-ia":         "exige config.ia ou ia.ver, que nenhum escopo MCP leva; é um total de votos da empresa para quem administra o Assistente, na tela de configurações",
	"exportar-joinha-ia":       "exige config.ia ou ia.ver, que nenhum escopo MCP leva; é o arquivo de votos que a pessoa que administra baixa na tela para alimentar a avaliação",
	"ler-recursos-ia":          "exige config.ia (administrar a IA), que nenhum escopo MCP leva; quais recursos do Assistente estão ligados já aparece para a pessoa em /ia/uso",
	"salvar-recursos-ia":       "ligar recursos do Assistente muda custo e comportamento para a empresa inteira: só a pessoa logada com config.ia (RequireHumano)",
	"listar-memoria-ia":        "a memória do Assistente é privada de cada pessoa (filtrada pelo usuário logado); a chave de API não é uma pessoa",
	"salvar-memoria-ia":        "a memória do Assistente é privada de cada pessoa e só a própria pessoa confirma o que ele lembra (RequireHumano): o agente não grava preferência no nome dela",
	"apagar-memoria-ia":        "a memória do Assistente é privada de cada pessoa; só a própria pessoa apaga o que ficou guardado",
	"listar-conversas-ia":      "as conversas são privadas de cada pessoa (filtradas pelo usuário logado, com retenção curta); a chave de API não é uma pessoa",
	"ver-conversa-ia":          "as conversas são privadas de cada pessoa (filtradas pelo usuário logado, com retenção curta); a chave de API não é uma pessoa",
	"ler-ia-resumo-config":     "a configuração do resumo diário exige config.ia (administrar a IA), que nenhum escopo MCP leva, e lista os e-mails dos usuários; o último resumo sai em ia_resumo_ultimo",
	"salvar-ia-resumo-config":  "mexe em quem recebe o e-mail diário e exige config.ia, que nenhum escopo MCP leva; configuração de IA é decisão da pessoa logada",
	"previa-ia-resumo":         "gera um resumo agora com provedor de IA pago, grava no sino e envia e-mail, e o service o reserva a pessoa logada na tela (recusa chave de API)",
	"executar-ia-resumo-teste": "rota só de dev e teste, que roda o resumo da empresa inteira e chama provedor pago",
	// Integrações
	"conectar-integracao-chaves":     "recebe as chaves do provedor (segredo): chave nunca passa por agente; a pessoa conecta pela Central de integrações",
	"trocar-credenciais-integracao":  "recebe as novas chaves do provedor (segredo) e derruba a conexão se vierem erradas; só pela tela",
	"desconectar-conexao-integracao": "apaga as credenciais e só se reconecta com as chaves, que o agente não tem: a ação não tem volta para ele, então fica com uma pessoa",
	"testar-conexao-integracao":      "exige integracoes.configurar, a mesma permissão de trocar credenciais e desconectar; pôr essa permissão no escopo mcp:write daria à chave de API também essas rotas HTTP. O estado de cada conexão (conectada, com erro, reconectar) já vem em listar_integracoes e status_integracao",
	"configurar-conexao-integracao":  "altera as opções de uma conexão (campos do provedor, inclusive os que levam segredo) e exige integracoes.configurar, que nenhum escopo MCP leva: configurar é decisão da pessoa, pela Central de integrações",
	"iniciar-conexao-integracao":     "devolve a tela do módulo, o endereço de autorização OAuth ou o formulário de chaves: tudo precisa do navegador de uma pessoa",
	"retorno-oauth-integracao":       "é a volta do navegador depois de autorizar no site do provedor (redirecionamento com código e cookie); não é chamada de agente",
	"preferencias-google":            "liga ou desliga o envio e a volta de «ocupado» da agenda da própria pessoa no Google: é escolha dela, na tela da Agenda, sobre a conta Google que ela conectou; o agente só lê o estado em status_integracao_google",
	"sincronizar-google":             "chama a API do Google em nome da pessoa logada (escreve na agenda dela) e só vale para a conta que ela mesma conectou: ação da tela, não de agente",
	"desligar-google":                "apaga o calendário «Nitrous» no Google da pessoa e solta a conexão pessoal dela; a conta é dela e a ação não tem volta para o agente",
	"listar-sugestoes-integracao":    "mostra as sugestões de todas as empresas, só para a administração do produto (lista de e-mails de admin do produto); dado de outras empresas, fora do escopo de uma chave de empresa",
	// Preços dos concorrentes
	"ler-envio-concorrente":        "chama o provedor de IA e gasta dinheiro em cada leitura, e o resultado precisa de conferência humana linha a linha; o agente lança os preços já conferidos com registrar_precos_concorrente",
	"anexar-pagina-concorrente":    "envio de arquivo (foto, print ou PDF do encarte) em multipart; o agente lança os preços como texto pelas linhas de registrar_precos_concorrente",
	"obter-pagina-concorrente":     "baixa o arquivo binário do encarte (imagem ou PDF), sem texto para um agente; a pessoa vê na conferência",
	"definir-teto-ia-concorrentes": "o teto diário é o limite de gasto com IA da empresa: um agente não eleva o próprio limite de gasto; gasto_ia_concorrentes mostra o valor",
	"excluir-envio-concorrente":    "apagar um envio e os preços que ele gravou fica com uma pessoa: a permissão precos.concorrentes.excluir não entra no escopo mcp:write, porque o escopo da chave de API vale também nas rotas HTTP",
	// Migração do GestãoClick
	"desfazer-migracao-gestaoclick":                    "retira saldos ou contas já importados de uma loja inteira, com o nome da loja digitado e o motivo: decisão de uma pessoa, depois de ver a prévia (previa_desfazer_migracao_gestaoclick)",
	"retomar-desfazimento-migracao-gestaoclick":        "continua a retirada de saldos ou contas que uma pessoa confirmou na tela; retomar também fica com ela",
	"cancelar-desfazimento-migracao-gestaoclick":       "interrompe no meio a retirada que uma pessoa confirmou e acompanha na tela",
	"listar-desfazimentos-migracao-gestaoclick":        "andamento da ação feita só pela tela; o agente vê o que resta em previa_desfazer_migracao_gestaoclick",
	"obter-desfazimento-migracao-gestaoclick":          "andamento da ação feita só pela tela; o agente vê o que resta em previa_desfazer_migracao_gestaoclick",
	"relatorio-conferencia-migracao-gestaoclick-api":   "baixa o PDF ou o CSV da conferência, arquivo binário que o agente não abre; conferir_migracao devolve os mesmos números e a lista de divergências em JSON",
	"reprocessar-conferencia-migracao-gestaoclick-api": "apaga do mapa os registros perdidos e roda a migração de novo só para os recursos com diferença: a pessoa decide na tela, depois de ver a conferência; o agente que quiser migrar de novo usa iniciar_migracao_gestaoclick_api",
	"salvar-conexao-gestaoclick":                       "recebe o Access Token e o Secret Access Token do GestãoClick (segredos): só pela tela, que os cifra; o agente não os vê nem os troca",
	"remover-conexao-gestaoclick":                      "apaga os tokens guardados, que só uma pessoa tem para guardar de novo: fica na tela, como desconectar uma integração",
	"enviar-lote-migracao":                             "envio da planilha .csv/.xlsx em multipart, com o mapeamento de colunas conferido na tela (mesma exceção de «Arquivos e importações em massa»); para só conferir uma planilha o agente usa previa_migracao_gestaoclick, que recebe o conteúdo e não grava nada",
	"confirmar-lote-migracao":                          "grava a planilha de verdade nos cadastros, saldos e contas, e o lote só nasce de um envio feito na tela, com mapeamento e prévia conferidos por uma pessoa; ela confirma lá",
	// Financeiro: cartão de crédito da empresa (FIN-04: só as leituras viram ferramenta; escrever aqui cria dívida, fecha fatura e tira dinheiro da conta)
	"criar-cartao-empresa":         "cadastra o cartão com o dia de fechamento, o de vencimento, o limite e a loja onde as compras e a conta da fatura nascem: define quando e onde a dívida vira conta a pagar, decisão da pessoa na tela de Cartões",
	"atualizar-cartao-empresa":     "muda os dias de fechamento e vencimento e o limite do cartão, o que desloca as faturas que ainda vão nascer e a conta que paga cada uma: decisão da pessoa, que confere na tela as datas resultantes",
	"lancar-compra-cartao-empresa": "lança compra, parcelada ou não, que entra na DRE pelo mês de cada parcela e consome o limite do cartão; o agente não vê o extrato real, então uma compra lançada por ele seria despesa inventada: fica na tela",
	"fechar-fatura-cartao":         "fecha a fatura e gera a conta a pagar única com o vencimento do cartão, rateada pelos itens: dívida real nas listas, nos avisos e no fluxo de caixa, que a pessoa só gera depois de conferir os itens com o extrato do banco emissor",
	"reabrir-fatura-cartao":        "reabre a fatura fechada e apaga a conta a pagar que ela gerou, mexendo em lista, avisos e fluxo; só vale em período aberto e a pessoa decide na tela depois de ver o que muda",
	"pagar-fatura-cartao":          "dá a baixa da fatura inteira, e o dinheiro sai da conta bancária; pagamento passa por alçada e fechamento do período, e pagar a fatura errada ou com a conta errada é prejuízo real: fica na tela, com a conferência de uma pessoa",
	"estornar-item-cartao-empresa": "estorna a compra (total ou parcial) e cancela ou espalha as parcelas futuras, abatendo a despesa da DRE; só a pessoa com o comprovante do emissor sabe o valor devolvido, então fica na tela",
	"editar-item-cartao-empresa":   "troca a classificação (plano e centro) de uma compra e das parcelas, o que muda a DRE de meses já apurados e a rateio da conta da fatura; decisão da contabilidade, feita na tela com o histórico à vista",
	"excluir-item-cartao-empresa":  "apaga a compra de uma fatura aberta (o parcelamento sai inteiro), e a despesa some da DRE e do limite; apagar dado é decisão da pessoa, que confirma na tela",
	// Financeiro: conciliação de cartões (CON-01: escrever aqui baixa conta a receber e mexe em saldo; só as leituras viram ferramenta)
	"salvar-config-cartoes":           "troca a conta do banco e o plano da taxa onde as baixas caem, as tolerâncias e o MDR esperado: mexe em para onde vai o dinheiro e em como as baixas são feitas, decisão da pessoa na tela",
	"importar-arquivo-cartoes":        "importa o arquivo de conciliação da adquirente em multipart (XML, também .gz, até 64 MB) e grava parcelas e repasses; envio de arquivo fica na tela, como as demais importações em massa",
	"sincronizar-cartoes":             "chama a API da adquirente com as credenciais da conexão e grava os arquivos que faltam: dispara chamada externa e escrita em massa, e o agente não opera a conexão da Central de integrações",
	"reprocessar-cartoes":             "casa de novo as parcelas soltas com as contas a receber e reconfere as taxas, regravando parcelas já importadas em massa; decisão da pessoa, depois de conferir a configuração na tela",
	"vincular-parcela-cartoes":        "liga à mão a parcela a uma conta a receber, e a conciliação depois baixa essa conta com o líquido da adquirente: escolher a conta errada baixa o dinheiro errado, então fica com a pessoa",
	"desvincular-parcela-cartoes":     "solta a parcela da conta a receber que a conciliação casou: desfaz um casamento de dinheiro que a pessoa conferiu na tela e muda quais contas serão baixadas",
	"revisar-parcela-cartoes":         "marca como revisada a parcela que mudou depois do pagamento: é a pessoa afirmando que conferiu o valor, e o agente confirmaria a si mesmo o que ele mesmo deveria sinalizar",
	"conciliar-repasse-cartoes":       "baixa as contas a receber do repasse com a linha do extrato e lança a taxa como despesa: mexe em saldo e em baixas e não tem desfazer simples, só a pessoa na tela confere e confirma",
	"conciliar-repasses-lote-cartoes": "baixa em lote todos os repasses que casam com uma linha única do extrato, mexendo em saldo e baixas de muitas contas de uma vez: decisão da pessoa, depois de olhar a lista na tela",
	// Canais de mensagem (MCP-36: ler os canais, a fila e o consentimento tem ferramenta; escrever mexe em credencial, em envio real e em consentimento)
	"estado-conexao-whatsapp": "consulta o provedor sobre o número da empresa para a tela de pareamento (config.canais, que nenhum escopo MCP leva); o agente vê o canal em listar_canais_mensagem",
	"conectar-whatsapp":       "cria a instância da empresa no provedor e devolve o QR code que pareia o celular: quem lê o QR assume o número, e só a pessoa, com o aparelho na mão, o usa",
	"desconectar-whatsapp":    "derruba o número de WhatsApp da empresa e para os envios: decisão da pessoa na tela de canais",
	"listar-modelos-mensagem": "modelos de texto da tela de configuração dos canais (config.canais, que nenhum escopo MCP leva); o envio pelo agente já usa o modelo salvo",
	"salvar-modelo-mensagem":  "troca o texto que os clientes recebem em nome da empresa (config.canais, que nenhum escopo MCP leva): a pessoa escreve e confere a prévia na tela",
	"enviar-whatsapp-oficial": "manda a um cliente, de verdade, texto livre ou um modelo da Meta (que a Meta cobra por conversa): regra 9, nada de mensagem real sem a pessoa; o agente responde por responder_conversa e enviar_pedido_whatsapp, que esperam a aprovação",
	"marcar-conversa-lida":    "o contador de não lidas é da equipe: um agente que marcasse como lida esconderia a mensagem de quem precisa responder",
	"arquivar-conversa":       "tira a conversa do cliente da caixa da equipe: quem decide que o atendimento terminou é a pessoa, na tela",
	// CH-IA: a configuração e o controle por conversa são da pessoa; o agente enxerga ia_estado e o filtro em listar_conversas
	"ver-atendimento-ia":       "configuração das respostas automáticas aos clientes (config.canais, que nenhum escopo MCP leva); o agente vê o estado de cada conversa (ia_estado) em listar_conversas",
	"salvar-atendimento-ia":    "liga e desliga a IA que responde clientes de verdade e fixa horário, tom e teto de gasto: decisão da pessoa na tela (regra 9: nada de mensagem real sem OK) e um agente não eleva o próprio limite de gasto",
	"definir-ia-conversa":      "devolve a conversa à IA (que volta a escrever ao cliente) ou assume por uma pessoa: quem decide quando a máquina responde é a equipe, na tela",
	"teste-mensageria-entrada": "simula uma mensagem recebida; a rota só existe em dev, test e ci e serve aos testes de tela",
	"teste-mensageria-arquivo": "simula um arquivo recebido; a rota só existe em dev, test e ci e serve aos testes de tela",
	"apagar-arquivo-conversa":  "apaga de vez o arquivo que o cliente mandou: é decisão de uma pessoa, na tela da conversa",
	"baixar-arquivo-conversa":  "devolve o arquivo que o cliente mandou (binário) e o MCP não entrega arquivo; ver_conversa já traz o nome, o tipo, o tamanho e a situação dele, e a pessoa abre pela tela",
	// CON-11: Telegram. A conexão é da pessoa logada (um agente não tem Telegram) e o bot, o token e o consentimento do cliente são decisões da tela.
	"telegram-webhook":                 "entrada pública do Telegram: só o Telegram chama, com o segredo do bot no cabeçalho; não é dado da empresa nem ação de agente",
	"telegram-estado":                  "é o Telegram da pessoa logada (a conexão dela e o que ela escolheu espelhar); chave de API e agente não têm Telegram próprio",
	"telegram-conectar":                "gera o link de uso único que liga o Telegram de uma PESSOA à conta dela: só a sessão da pessoa, com o aparelho na mão, conecta",
	"telegram-desconectar":             "desliga o Telegram da pessoa logada: decisão dela, na tela",
	"telegram-preferencias":            "escolhe o que do sino sai para os servidores do Telegram (conteúdo de avisos fora do ERP): decisão de privacidade da própria pessoa",
	"telegram-empresa-salvar":          "liga o Telegram da empresa e troca o bot: o token entra no cofre e o webhook é registrado no Telegram (config.canais, que nenhum escopo MCP leva); segredo que nunca passa por agente",
	"telegram-empresa-verificar":       "testa o bot e o webhook no Telegram para a tela de configuração (config.canais); o agente vê a situação em estado_telegram",
	"telegram-cliente-convite":         "gera o convite pelo qual um CLIENTE aceita receber avisos no Telegram: o consentimento é do cliente, e quem o oferece é a equipe, na tela do cadastro",
	"telegram-cliente-status":          "mostra se o cliente conectou o Telegram e o consentimento dele, na tela do cadastro; o consentimento em si já aparece em listar_consentimentos_mensagem",
	"salvar-canal-mensagem":            "grava a credencial do provedor (WhatsApp, Telegram) e liga ou desliga o canal: segredo que nunca passa por agente, e ligar o canal faz a empresa passar a enviar mensagem de verdade, decisão da pessoa na tela",
	"reenviar-mensagem-fila":           "devolve à fila uma mensagem morta ou bloqueada, e o envio acontece de verdade ao cliente (regra 9: nada de mensagem real sem OK): uma pessoa confere na tela por que ela falhou e decide mandar de novo",
	"registrar-consentimento-mensagem": "registra ou revoga o consentimento de contato (LGPD): é a pessoa que afirma que o contato aceitou ou recusou, e um agente que registrasse o próprio consentimento liberaria envio sem o aceite de quem recebe",
	// Grupo econômico (identidade e acesso entre empresas: mesma exceção de «Identidade e acesso»; a pessoa faz na tela)
	"trocar-empresa":           "abre outra sessão da pessoa em outra empresa do grupo e revoga o refresh token da de origem: troca de identidade e de empresa de quem está logado, feita pela tela do Nitrous",
	"criar-empresa-no-grupo":   "cria outra empresa (outro CNPJ e outro tenant) com acesso de administrador para a pessoa: identidade e acesso entre empresas, decisão da pessoa logada na tela",
	"convidar-para-grupo":      "emite o convite que dá a outra empresa acesso a esta: dar acesso entre empresas é decisão de uma pessoa administradora, na tela",
	"aceitar-convite-de-grupo": "aceita o convite de outra empresa e passa a dar acesso entre as duas: dar acesso entre empresas é decisão de uma pessoa administradora, na tela",
	"revogar-vinculo-de-grupo": "derruba o acesso de um membro do grupo a esta empresa e suas sessões: mudar quem entra na empresa é decisão de uma pessoa administradora, na tela",
	// Segurança (a escrita muda quem recebe os alertas)
	"ler-config-seguranca":        "a chave mcp:read não leva config.seguranca (SEG-17, mcpserver/seguranca.go): a configuração diz quem recebe cada alerta e o agente só lê os alertas em listar_alertas_seguranca",
	"ler-config-trilha-acesso":    "a chave mcp:read não leva config.seguranca (SEG-17): a retenção é decisão do dono, escolhida e consultada na tela de Segurança",
	"estado-emergencia":           "é o botão da própria pessoa em Minha conta (PERM-26): o agente não entra em emergência nem sabe se a pessoa pode",
	"iniciar-emergencia":          "exige o código do aplicativo autenticador da pessoa e o motivo dela: emergência nunca vale para chave de API nem agente (PERM-26, invariante 3)",
	"encerrar-emergencia":         "é da pessoa que está em emergência, na tela (PERM-26)",
	"revisar-emergencia":          "a revisão é um ato humano de outra pessoa que administra, na tela (PERM-26); o agente só lê em listar_emergencias",
	"ler-config-emergencia":       "a chave mcp:read não leva config.seguranca; a duração e as pessoas são decisão do dono, na tela (PERM-26)",
	"salvar-config-emergencia":    "só o dono da empresa escolhe quem pode usar a emergência, na tela: o agente não amplia quem tem acesso total (PERM-26)",
	"ler-config-anomalias":        "a chave mcp:read não leva config.seguranca; ligar a detecção é decisão de quem administra, na tela (PERM-28)",
	"salvar-config-anomalias":     "ligar ou calar a detecção de comportamento fora do padrão: o agente não decide o que é vigiado sobre ele mesmo; fica com a pessoa na tela (PERM-28)",
	"salvar-config-trilha-acesso": "escolhe por quanto tempo a trilha de acesso é guardada (6 a 60 meses): o agente não decide por quanto tempo o rastro do que ele mesmo faz fica guardado; fica com a pessoa na tela (PERM-27)",
	"salvar-config-seguranca":     "escolhe quais alertas a empresa recebe e quem os recebe: o agente se autoalertaria ou calaria o aviso do que ele mesmo faz, então fica com a pessoa na tela (SEG-17)",
	// Configuração inicial (as 4 escritas conduzem o guia de tela «Configurar o Nitrous»)
	"marcar-passo-onboarding":      "marca um passo do guia «Configurar o Nitrous» como feito, pulado ou pendente: é o assistente de tela conduzido por uma pessoa, e o agente só consulta o andamento em onboarding_status",
	"definir-segmentos-onboarding": "define os ramos de venda da empresa dentro do guia «Configurar o Nitrous», que sugere o que configurar em seguida: escolha da pessoa durante o assistente de tela",
	"concluir-onboarding":          "conclui ou deixa para depois o guia «Configurar o Nitrous»: encerra o assistente de tela, que a pessoa conduz; o agente só consulta o andamento",
	"pular-tudo-onboarding":        "pula todo o guia «Configurar o Nitrous» de uma vez: decisão da pessoa no assistente de tela, e o agente só consulta o andamento",
	"remover-dados-exemplo":        "apaga os dados de exemplo (clientes, produtos, vendas e contas de mentira): é decisão da pessoa na tela e exige excluir cadastros, que está fora do escopo do agente; o agente só consulta (status_dados_exemplo) e, com aprovação, carrega (carregar_dados_exemplo)",
	// Catálogo público (listar_catalogos e gerar_catalogo cobrem a gestão; as três públicas são do cliente)
	"revogar-catalogo":      "derruba o link do catálogo que o cliente recebeu: cortar o acesso a uma lista de preços já enviada é decisão de quem a gerou, pela tela de Produtos; um agente não revoga link público",
	"catalogo-pdf":          "baixa o PDF do catálogo para a pessoa na tela de Produtos: é arquivo binário; o agente usa gerar_catalogo, que devolve o link com o PDF do mesmo catálogo",
	"catalogo-publico":      "rota pública que o cliente abre pelo link, sem login: o token do link é a credencial e nunca passa por agente (listar_catalogos mostra os links sem o token)",
	"catalogo-publico-pdf":  "rota pública que baixa o PDF do catálogo com o token do link, sem login: arquivo e credencial que o agente não tem",
	"catalogo-publico-foto": "rota pública da miniatura de um produto do catálogo, com o token do link, sem login: imagem e credencial que o agente não tem",
	// Cadastros: portal do cliente (listar_portal_cliente e enviar_portal_cliente cobrem a gestão; as quatro públicas são do cliente)
	"revogar-portal-cliente":       "derruba o link do portal que o cliente recebeu e usa: cortar o acesso de um cliente a boletos e notas é decisão de quem atende, pela ficha do cliente na tela",
	"revogar-todos-portal-cliente": "derruba de uma vez todos os links do portal do cliente: corta o acesso a boletos e notas em massa, decisão de quem atende, pela ficha do cliente na tela",
	"portal-cliente-publico":       "rota pública que o cliente abre pelo link do e-mail ou do WhatsApp, sem login: o token do link é a credencial e nunca passa por agente (listar_portal_cliente nem o mostra)",
	"portal-cliente-boleto":        "rota pública da 2ª via de boleto aberta pelo cliente com o token do link, sem login: o token é a credencial e o agente não o tem; boletos se leem em listar_boletos pela permissão da pessoa",
	"portal-cliente-nota-xml":      "rota pública que baixa o XML da nota com o token do link do cliente, sem login: arquivo e credencial que o agente não tem; as notas se leem pelas ferramentas de fiscal",
	"portal-cliente-nota-pdf":      "rota pública que baixa o DANFE em PDF com o token do link do cliente, sem login: arquivo e credencial que o agente não tem; as notas se leem pelas ferramentas de fiscal",
	// MCP-37: Relatórios (escritas, e-mail real e arquivos)
	"salvar-aliquotas-loja":                      "troca as alíquotas de imposto da loja, que alimentam a estimativa da sobra e a margem de todas as vendas: exige config.lojas, que só o escopo mcp:write leva, e é decisão de quem cuida da contabilidade da loja, pela tela",
	"duplicar-relatorio-personalizado":           "é só obter_relatorio_personalizado seguido de salvar_relatorio_personalizado com outro nome: a ferramenta de salvar já cria a cópia, sem uma rota a mais para o agente",
	"exportar-previa-personalizado":              motivoExportarRelatorio,
	"exportar-relatorio-personalizado":           motivoExportarRelatorio,
	"exportar-relatorio":                         motivoExportarRelatorio,
	"autorizar-impressao-relatorio":              motivoImprimirRelatorio,
	"autorizar-impressao-personalizado":          motivoImprimirRelatorio,
	"obter-planilha-google-relatorio-agendado":   "mostra a planilha do Google ligada ao agendamento, que pertence à conta Google pessoal de quem agendou: só a tela mostra o endereço",
	"definir-planilha-google-relatorio-agendado": "liga o relatório agendado a uma planilha da conta Google da própria pessoa e passa a escrever dados reais lá (regra 9); fica com a tela, junto de motivoAgendarRelatorio",
	"criar-relatorio-agendado":                   motivoAgendarRelatorio,
	"atualizar-relatorio-agendado":               motivoAgendarRelatorio,
	"excluir-relatorio-agendado":                 motivoAgendarRelatorio,
	"pausar-relatorio-agendado":                  motivoAgendarRelatorio,
	"retomar-relatorio-agendado":                 motivoAgendarRelatorio,
	"enviar-agora-relatorio-agendado":            "dispara na hora o e-mail real do relatório para os destinatários (regra 9: nada de mensagem real sem OK) e o service o reserva à pessoa logada na tela; o agente só lê o histórico em historico_agendamento_relatorio",
	// MCP-37: Webhooks (escritas, segredo e chamada de saída real)
	"atualizar-webhook":        motivoWebhookEscrita,
	"excluir-webhook":          "apaga o webhook e todo o histórico de entregas dele, sem desfazer, e exige config.webhooks, que nenhum escopo MCP leva; a pessoa exclui pela tela depois de conferir o histórico",
	"religar-webhook":          "religa o webhook (inclusive o que o sistema desligou depois de muitas falhas) e zera a contagem: volta a mandar eventos reais ao endereço do cliente, decisão da pessoa depois de ver por que ele falhou; exige config.webhooks, que nenhum escopo MCP leva",
	"girar-segredo-de-webhook": "gera outro segredo de assinatura (HMAC) e o devolve uma única vez: segredo nunca passa por agente (nem na resposta nem no histórico da conversa), e o receptor precisa ser atualizado na mesma hora pela pessoa",
	"testar-webhook":           "faz uma chamada de saída real ao endereço do cliente agora (regra 9: nada de chamada externa sem OK), com o evento webhook.teste; a pessoa dispara o teste pela tela e vê a resposta",
	// CON-06: o REST hook e o envio de exemplo
	"assinar-gatilho-de-automacao":     motivoRestHook,
	"cancelar-assinatura-de-automacao": motivoRestHook,
	"enviar-exemplo-de-automacao":      "faz uma chamada de saída real ao endereço da plataforma agora (regra 9: nada de chamada externa sem OK); a pessoa dispara pela Central de integrações",
	"reenviar-canceladas-de-webhook":   "devolve à fila todas as entregas canceladas de um webhook, e os eventos saem de novo, de verdade, para o endereço do cliente (regra 9); quem religou confere e reenvia pela tela",
	"reenviar-entrega-de-webhook":      "devolve a entrega à fila com as tentativas zeradas, e o evento sai de novo, de verdade, para o endereço do cliente (regra 9); a pessoa confere o que falhou em obter_entrega_webhook e reenvia pela tela",
	// MCP-38: Aprovações (decisão humana por desenho, P-01b, e a regra que define quem pode decidir)
	"aprovar-aprovacao": motivoDecidirAprovacao,
	// Q11: o lote é a mesma decisão humana, com confirmação digitada na tela
	"aprovar-aprovacoes-em-lote": motivoDecidirAprovacao,
	"rejeitar-aprovacao":         motivoDecidirAprovacao,
	"definir-alcada":             motivoAlcada,
	// PERM-16b: conceder, revogar e ligar o crédito pré-autorizado liberam dinheiro acima do limite: decisão de pessoa logada
	"conceder-credito-preautorizado":       motivoDecidirAprovacao,
	"revogar-credito-preautorizado":        motivoDecidirAprovacao,
	"definir-config-credito-preautorizado": motivoConfigAprovacao,
	"remover-alcada":                       motivoAlcada,
	// MCP-38: Notificações (estado da pessoa logada)
	"marcar-notificacao-lida":             motivoNotificacaoLida,
	"marcar-notificacoes-lidas":           motivoNotificacaoLida,
	"restaurar-preferencias-notificacoes": "volta as preferências de aviso da pessoa ao padrão da empresa e religa o sino e o e-mail que ela tinha desligado: é preferência de quem está logada (o mesmo caso do domínio «Preferências»), sem sentido para um agente; ele só desliga o e-mail em salvar_preferencias_notificacao",
	// LX-12: Comunicados e push (estado da pessoa logada e do aparelho dela)
	"ler-comunicado":             motivoComunicadoPessoa,
	"confirmar-comunicado":       motivoComunicadoPessoa,
	"arquivar-comunicado":        "arquivar tira o comunicado da vista de toda a equipe (e marca o aviso do sino como lido): decisão de quem gere, feita na tela; o agente publica e lê pelas ferramentas de comunicados",
	"desarquivar-comunicado":     "devolve à equipe um comunicado arquivado: mesma decisão de gestão da tela (arquivar-comunicado)",
	"opcoes-publico-comunicado":  "só alimenta o formulário da tela (lojas, grupos e pessoas que ela oferece); o agente informa os ids em alvo_ids, que o service confere",
	"ler-push-notificacoes":      motivoPushAparelho,
	"assinar-push-notificacoes":  motivoPushAparelho,
	"cancelar-push-notificacoes": motivoPushAparelho,
	// MCP-38: Cobrança (a régua manda e-mail real a clientes) e a saída do cliente dela
	"salvar-cobranca-config": motivoReguaCobranca,
	"salvar-cobranca-passos": motivoReguaCobranca,
	"salvar-cobranca-loja":   motivoReguaCobranca,
	"sair-cobranca-cliente":  "tira o cliente da cobrança automática (ou o recoloca): decide se a régua manda ou deixa de mandar e-mails reais de cobrança a ele (regra 9) e o service guarda a opção na ficha dele; o agente lê o estado em ver_cobranca_conta e a pessoa muda pela tela",
	// MCP-38: Condições de pagamento
	"duplicar-condicao-pagamento": "é só ver_condicao_pagamento seguido de salvar_condicao_pagamento com os mesmos dados e outro nome: a ferramenta de salvar já cria a cópia, sem uma rota a mais para o agente",
	// MCP-39: Agenda (preferências da pessoa e o link secreto do calendário) e pacote do contador (configuração e arquivo)
	"obter-agenda-preferencias":     motivoLerPreferenciaAgenda,
	"salvar-agenda-preferencias":    motivoSalvarPreferenciaAgenda,
	"gerar-agenda-ical":             motivoLinkIcal,
	"revogar-agenda-ical":           motivoLinkIcal,
	"feed-agenda-ical":              motivoLinkIcal,
	"ler-config-pacote-contador":    motivoConfigPacote,
	"salvar-config-pacote-contador": motivoConfigPacote,
	"baixar-pacote-contador":        "devolve o ZIP do pacote (binário) e o MCP não entrega arquivo; o agente vê o nome do arquivo, o tamanho e se ainda está guardado em ver_pacote_contador e a pessoa baixa pela tela",
	// MCP-40: Vendas: rotas de visita e campo (configurações, ponto do cliente no mapa, geocodificação, fotos e perfis ficam pela tela)
	"salvar-config-rotas-visita":        motivoConfigRotas,
	"salvar-ancora-cliente":             motivoPontoCliente,
	"remover-ancora-cliente":            motivoPontoCliente,
	"geocodificar-clientes-rota-visita": motivoGeocodificar,
	"foto-visita-rota":                  motivoFotoBinaria,
	"miniatura-foto-campo":              motivoFotoBinaria,
	"salvar-config-campo":               motivoConfigCampo,
	"salvar-perfil-percentuais":         motivoPerfilPercentuais,
	"apagar-perfil-percentuais":         motivoPerfilPercentuais,
	// MCP-41: Vendas: entregas (a rua, as imagens da prova, o que desfaz e o que reabre a situação da venda ficam pela tela)
	"salvar-config-entregas":           motivoConfigEntregas,
	"sair-entrega":                     motivoSairEntrega,
	"chegou-parada-entrega":            motivoRuaEntrega,
	"entregar-parada-entrega":          motivoRuaEntrega,
	"nao-entregue-parada-entrega":      motivoRuaEntrega,
	"adiar-parada-entrega":             motivoRuaEntrega,
	"desfazer-parada-entrega":          motivoDesfazerEntrega,
	"reprocessar-parada-entrega":       motivoReprocessarEntrega,
	"imagem-foto-parada-entrega":       motivoImagemProva,
	"imagem-assinatura-parada-entrega": motivoImagemProva,
	// MCP-47: Contador: portal.
	"contador-baixar-arquivo":         motivoArquivoContador,
	"contador-anexar-pendencia":       motivoAnexoContador,
	"contador-baixar-anexo-pendencia": motivoAnexoContador,
	"contador-baixar-pacote":          motivoArquivoContador,
	"contador-conferencia-cfop-csv":   motivoArquivoContador,
	"contador-depara-csv":             motivoArquivoContador,
	"contador-depara-importar":        "importação em massa do de-para (CSV ou plano do escritório): arquivo com mapeamento conferido na tela, mesma exceção de «Arquivos e importações em massa»; o agente grava o de-para linha a linha em contador_salvar_depara",
	"contador-abrir-empresa":          motivoSessaoContador,
	"contador-sair":                   motivoSessaoContador,
	"contador-reabrir-periodo":        "reabre o mês que foi fechado e que pode já ter ido ao Fisco, e avisa a empresa: decisão da pessoa, não do agente (o fechamento tem ferramenta, a reabertura não)",
	// MCP-46: Estoque: cotações. As duas rotas públicas são o link que o fornecedor abre, sem sessão.
	"cotacao-publica": motivoCotacaoPublica,
	// COM-01: o pedido de compra visto pelo fornecedor (link do e-mail) e o PDF do pedido.
	"pedido-compra-publico": motivoPedidoCompraPublico, "pedido-compra-publico-pdf": motivoPedidoCompraPublico, "confirmar-pedido-compra": motivoPedidoCompraPublico,
	"pdf-pedido-compra-produtos": motivoPedidoCompraPDF, "pdf-pedido-compra-servicos": motivoPedidoCompraPDF,
	"responder-cotacao": motivoCotacaoPublica,
	// MCP-49: Configurações da empresa. Fechamento: o motivo é o de operacaoForaDoMCPConfig (MCP-31), um só texto para os dois lugares.
	"definir-fechamento-periodo": operacaoForaDoMCPConfig["definir-fechamento-periodo"],
	"abrir-excecao-fechamento":   operacaoForaDoMCPConfig["abrir-excecao-fechamento"],
	"revogar-excecao-fechamento": operacaoForaDoMCPConfig["revogar-excecao-fechamento"],
	"encerrar-minha-sessao":      motivoEncerrarSessao,
	"encerrar-outras-sessoes":    motivoEncerrarSessao,
	"listar-sessoes-de-usuario":  motivoSessoesDeOutro,
	"encerrar-sessao-de-usuario": motivoSessoesDeOutro,
	// PERM-20: aparelhos e regras de sessão são segurança de quem entra; só pessoa na tela.
	"listar-aparelhos-de-usuario":          motivoSessoesDeOutro,
	"bloquear-aparelho":                    motivoSessoesDeOutro,
	"desbloquear-aparelho":                 motivoSessoesDeOutro,
	"confiar-aparelho-de-usuario":          motivoSessoesDeOutro,
	"encerrar-todas-as-sessoes-de-usuario": motivoSessoesDeOutro,
	"confiar-meu-aparelho":                 "confirma o próprio aparelho com o código da verificação em duas etapas: é a pessoa na tela provando quem é, o agente nunca confirma nada",
	"listar-regras-de-sessao":              motivoRegrasSessao,
	"registrar-marco-piloto-acesso":        "anotar explicação ou correção do piloto reinicia ou libera a contagem dos sete dias que embasam a decisão do Rafael de ativar permissões (config.grupos, que nenhum escopo de chave leva): é decisão humana auditada, e o agente só lê o relatório em relatorio_piloto_acesso",
	"salvar-regras-de-sessao":              motivoRegrasSessao,
	"listar-chaves-api":                    motivoChaveAPI,
	"criar-chave-api":                      motivoChaveAPI,
	"revogar-chave-api":                    motivoChaveAPI,
	"listar-grupos-acesso":                 motivoLerGrupo,
	"obter-grupo-acesso":                   motivoLerGrupo,
	"criar-grupo-acesso":                   motivoEscreverGrupo,
	"atualizar-grupo-acesso":               motivoEscreverGrupo,
	"duas-etapas-redefinir":                "tira a verificação em duas etapas de outra pessoa (segurança de quem entra no sistema) e exige config.grupos, que nenhum escopo de chave leva: o agente não redefine segurança de ninguém, a pessoa que administra faz pela tela",
	// PERM-19: a confirmação reforçada é de quem está na tela; o agente nunca confirma (a ação vira pedido de aprovação humana em aprovacaomcp).
	"listar-acoes-perigosas":      motivoAcoesPerigosas,
	"salvar-acoes-perigosas":      motivoAcoesPerigosas,
	"obter-logo-loja":             motivoLogoLoja,
	"enviar-logo-loja":            motivoLogoLoja,
	"remover-logo-loja":           motivoLogoLoja,
	"salvar-dados-empresa":        motivoEscreverEmpresa,
	"renomear-empresa":            motivoEscreverEmpresa,
	"salvar-config-gerais":        "muda as regras gerais da empresa (registros por página, documento repetido e casas decimais de quantidades e valores, que valem para todo cálculo) e exige config.gerais, que o escopo mcp:write não leva; é configuração da empresa, como no MCP-31/37/40/41: o agente lê em obter_config_gerais e a pessoa muda pela tela (item aberto em PENDENCIAS.md)",
	"salvar-numeracoes":           motivoNumeracaoEmpresa,
	"definir-modo-numeracao":      motivoNumeracaoEmpresa,
	"encerrar-primeiro-acesso":    "grava que a pessoa que criou a empresa terminou ou dispensou o passo a passo do primeiro acesso: o service só aceita essa pessoa (ou o administrador total) e é estado da tela dela, sem sentido para um agente",
	"executar-avisos-email-teste": "a rota só existe em dev e teste (nunca em produção) e dispara os avisos por e-mail na hora, com e-mail de verdade aos destinatários (regra 9); o agente liga os avisos em salvar_avisos_email e eles saem no horário",
	// MCP-51: Cadastros: pessoas. Cada exceção diz por que o agente não faz (arquivo, dado pessoal em lote, permissão que nenhuma chave leva).
	"exportar-compras-produtos": motivoExportarEstoque, "exportar-compras-servicos": motivoExportarEstoque, "exportar-cotacoes": motivoExportarEstoque,
	"pedir-exportacao-compras-produtos": motivoPedirExportacao, "pedir-exportacao-compras-servicos": motivoPedirExportacao, "pedir-exportacao-cotacoes": motivoPedirExportacao,
	"foto-clientes": motivoFotoCadastro, "exportar-clientes": motivoExportarCadastro,
	"foto-fornecedores": motivoFotoCadastro, "exportar-fornecedores": motivoExportarCadastro,
	"foto-transportadoras": motivoFotoCadastro, "exportar-transportadoras": motivoExportarCadastro,
	"enviar-minha-foto":        motivoFotoCadastro,
	"foto-funcionario":         motivoFotoCadastro,
	"exportar-emails-clientes": motivoExportarCadastro,
	"letras-clientes":          motivoIndiceDeLetras, "letras-fornecedores": motivoIndiceDeLetras, "letras-transportadoras": motivoIndiceDeLetras,
	// PERM-25: delegação temporária. Delegar é passar a própria autoridade a outra pessoa: só uma pessoa logada o faz (a chave de API e o MCP
	// nunca herdam nem criam delegação, §12.7 item 6), então não há ferramenta.
	"listar-delegacoes": motivoDelegacao, "listar-pessoas-delegacao": motivoDelegacao, "criar-delegacao": motivoDelegacao, "revogar-delegacao": motivoDelegacao,
	// PERM-13/15/18: aprovações v2.
	"acessar-link-aprovacao":                "link de decisão para a pessoa aprovadora: exige a sessão dela e o código do autenticador, e vale uma só vez; o agente nunca decide uma aprovação (PERM-15)",
	"pedir-exportacao-emails-clientes":      motivoPedirExportacao,
	"pedir-exportacao-clientes":             motivoPedirExportacao,
	"pedir-exportacao-fornecedores":         motivoPedirExportacao,
	"pedir-exportacao-transportadoras":      motivoPedirExportacao,
	"pedir-exportacao-produtos":             motivoPedirExportacao,
	"pedir-exportacao-servicos":             motivoPedirExportacao,
	"pedir-exportacao-rastreio-lote":        motivoPedirExportacao,
	"pedir-exportacao-previa-personalizado": motivoPedirExportacao,
	"pedir-exportacao-personalizado":        motivoPedirExportacao,
	"pedir-exportacao-relatorio":            motivoPedirExportacao,
	"obter-opcoes-aprovacao":                motivoConfigAprovacao,
	"definir-opcoes-aprovacao":              motivoConfigAprovacao,
	"listar-substitutos-aprovacao":          motivoConfigAprovacao,
	"definir-substituto-aprovacao":          motivoConfigAprovacao,
	"remover-substituto-aprovacao":          motivoConfigAprovacao,
	"clientes-campo":                        motivoCacheCampo, "cadastrar-cliente-campo": motivoCacheCampo,
	"visita-ditada-campo":            motivoVisitaDitada,
	"historico-importacoes-clientes": motivoImportarCadastro, "iniciar-importacao-clientes": motivoImportarCadastro, "modelo-importacao-clientes": motivoImportarCadastro,
	"historico-importacoes-fornecedores": motivoImportarCadastro, "iniciar-importacao-fornecedores": motivoImportarCadastro, "modelo-importacao-fornecedores": motivoImportarCadastro,
	"criar-funcionario": motivoEscreverFuncionario, "atualizar-funcionario": motivoEscreverFuncionario, "excluir-funcionario": motivoEscreverFuncionario,
	"cancelar-email-funcionario": motivoEmailFuncionario, "reenviar-email-funcionario": motivoEmailFuncionario,
	"eventos-funcionario": motivoLerFuncionarioPessoal,
	// MCP-55: Financeiro. As seis operações de importação de planilha (enviar o arquivo, o modelo e o histórico, nas contas a pagar e a receber).
	"iniciar-importacao-contas-a-pagar": motivoImportarLancamentos, "iniciar-importacao-contas-a-receber": motivoImportarLancamentos,
	"historico-importacoes-contas-a-pagar": motivoImportarLancamentos, "historico-importacoes-contas-a-receber": motivoImportarLancamentos,
	"modelo-importacao-contas-a-pagar": motivoImportarLancamentos, "modelo-importacao-contas-a-receber": motivoImportarLancamentos,
	// MCP-55: Financeiro. Excluir cheque: o escopo mcp:write da chave não leva financeiro.cheques.excluir.
	"excluir-cheque": motivoExcluirCheque,
	// OE-29b: desfazer o crédito do cliente exige financeiro.receber.editar (cancelar) ou financeiro.pagar.editar (desfazer a devolução), fora do escopo mcp:write.
	"cancelar-credito-cliente": motivoDesfazerCredito, "desfazer-devolucao-credito-cliente": motivoDesfazerCredito,
	"status-rascunho-ia": "só diz à tela se o botão «Adicionar com IA» aparece (chave de IA do servidor e permissão); o agente não tem botão e chama rascunho_lancamento direto",
	// MCP-59: Financeiro, bancos, boletos e conciliação. Credencial e certificado do banco, o token do Mercado Pago, os arquivos, os avisos de entrada e o que
	// exige permissão fora do escopo da chave.
	"salvar-conexao-banco-api": motivoConexaoBanco, "remover-conexao-banco-api": motivoConexaoBanco, "registrar-webhook-banco-api": motivoConexaoBanco,
	"salvar-config-mercado-pago": motivoRepassesMercadoPago, "sincronizar-repasses-mercado-pago": motivoRepassesMercadoPago,
	"cobrar-na-point": motivoPointSoPessoa, "cancelar-cobranca-point": motivoPointSoPessoa, "consultar-cobranca-point": motivoPointSoPessoa,
	"listar-terminais-point": motivoPointSoPessoa, "integrar-terminal-point": motivoPointSoPessoa, "configurar-point-mercado-pago": motivoPointSoPessoa, "ligar-terminal-point-loja": motivoPointSoPessoa,
	"resolver-pagamento-link-mercado-pago": motivoResolverSoPessoa,
	"aviso-point-mercado-pago":             motivoAvisoBanco,
	"aviso-banco-api":                      motivoAvisoBanco, "aviso-banco-api-pix": motivoAvisoBanco, "aviso-mercado-pago": motivoAvisoBanco,
	"arquivo-remessa-boleto": motivoArquivoBoleto, "pdf-boleto-banco-api": motivoArquivoBoleto,
	"importar-retorno-boleto": motivoUploadBanco, "importar-extrato-bancario": motivoUploadBanco, "previa-extrato-bancario": motivoUploadBanco,
	"testar-conexao-banco-api": motivoLerConexaoBanco, "obter-conexao-banco-api": motivoLerConexaoBanco, "eventos-banco-api": motivoLerConexaoBanco,
	// MCP-56: Itens. Importação de planilha (enviar, modelo e histórico), envio de foto e as exportações em arquivo.
	"iniciar-importacao-produtos": motivoImportarItens, "iniciar-importacao-servicos": motivoImportarItens, "historico-importacoes-produtos": motivoImportarItens,
	"historico-importacoes-servicos": motivoImportarItens, "modelo-importacao-produtos": motivoImportarItens, "modelo-importacao-servicos": motivoImportarItens,
	"enviar-foto-produtos": motivoFotoItem, "enviar-foto-servicos": motivoFotoItem,
	"exportar-produtos": motivoExportarItens, "exportar-servicos": motivoExportarItens, "exportar-previa-reajuste-precos": motivoExportarItens,
	// MCP-57: Vendas e orçamentos. Assinatura presencial (traço desenhado na tela), a imagem dela e a impressão (PDF).
	"assinar-presencial-orcamento": motivoAssinaturaPresencial, "assinar-presencial-venda": motivoAssinaturaPresencial,
	"imagem-assinatura-orcamento": motivoAssinaturaPresencial, "imagem-assinatura-venda": motivoAssinaturaPresencial,
	"foto-assinatura-orcamento": motivoImagemProva, "foto-assinatura-venda": motivoImagemProva,
	"ver-lembrete-assinatura": motivoLembreteAssinatura, "salvar-lembrete-assinatura": motivoLembreteAssinatura,
	"imprimir-orcamento": motivoImprimirPedido, "imprimir-venda": motivoImprimirPedido,
	// MCP-58: Canais de venda. OAuth e webhook de entrada, desconectar, os arquivos (etiquetas e PDF da separação), as três configurações da conta e a LGPD (canais.configurar).
	"iniciar-conexao-canal": motivoOAuthCanal, "retorno-oauth-canal": motivoOAuthCanal, "receber-aviso-canal": motivoAvisoCanal, "desconectar-conta-canal": motivoDesconectarCanal,
	"baixar-etiquetas-canais": motivoArquivoCanal, "lista-separacao-pdf-canais": motivoArquivoCanal,
	"salvar-config-conta-canal": motivoConfigurarCanal, "salvar-config-pedidos-canal": motivoConfigurarCanal, "salvar-config-tarifas-canal": motivoConfigurarCanal,
	"listar-privacidade-canais": motivoPrivacidadeCanal, "obter-privacidade-canal": motivoPrivacidadeCanal, "entregar-privacidade-canal": motivoPrivacidadeCanal,
	// MCP-54: Marketing. As 9 rotas /publico/* (a página do cliente final) e o envio de imagem em arquivo.
	"mk-publico-consentimento": motivoPublicoMarketing, "mk-publico-descadastro": motivoPublicoMarketing, "mk-confirmar-consentimento": motivoPublicoMarketing,
	"mk-confirmar-descadastro": motivoPublicoMarketing, "mk-motivo-descadastro": motivoPublicoMarketing, "mk-descadastro-one-click": motivoPublicoMarketing,
	"mk-ver-imagem-campanha": motivoPublicoMarketing, "mk-ver-logo-campanha": motivoPublicoMarketing, "mk-ver-mensagem-campanha": motivoPublicoMarketing,
	"mk-upload-imagem-campanha": motivoImagemMarketing,
	// FID-01: fidelidade. O extrato do cliente (saldo_fidelidade) e o resgate (resgatar_pontos_fidelidade, só pela fila de aprovação) têm ferramenta; as regras do programa ficam com a pessoa.
	"listar-fidelidade-config": motivoConfigFidelidade, "salvar-fidelidade-config": motivoConfigFidelidade,
	// MCP-53: Estoque. Três exceções: arquivo, e dois atos que o escopo da chave nunca cobre (zerar o estoque da loja; aprovar a diferença de contagem).
	"exportar-rastreio-lote": motivoExportarRastroLote, "zerar-estoque": motivoZerarEstoque, "aprovar-diferenca-contagem": motivoAprovarContagem,
}

const motivoAssinaturaPresencial = "é o aceite presencial: o cliente desenha a assinatura na tela do vendedor, na frente dele, e a rota recebe e devolve o traço como imagem (binário); é um ato da pessoa diante do cliente, que o agente não pode fazer nem testemunhar, e o MCP não entrega arquivo. O estado da assinatura (pendente, assinado ou alterado) o agente lê em ver_orcamento e ver_venda"

const motivoLembreteAssinatura = "configura o lembrete automático da e-Assinatura (ASS-01): a rotina diária reenvia o link ao cliente que não assinou, por e-mail de verdade, nos dias combinados (regra 9: nada de mensagem real sem OK de uma pessoa); ligar e ajustar fica pela tela, como a régua de cobrança, e o agente pede o envio do dia em enviar_pedidos_para_assinatura (aprovação humana)"

const motivoImprimirPedido = "devolve os dados de impressão (A4 e cupom) que a tela transforma em PDF para o papel; é saída para impressora, não dado de negócio, e o MCP não entrega arquivo; o agente lê o mesmo documento, em JSON, por ver_orcamento e ver_venda"

const motivoImportarLeads = "é a importação de leads por planilha: o arquivo CSV/XLSX sobe pela tela, o mapeamento de colunas e a conferência das linhas são feitos nela, o modelo e o histórico são arquivos; o MCP não entrega arquivo, e o agente cadastra cada lead por criar_lead, com a mesma regra"

const motivoImportarItens = "é a importação de produtos e serviços por planilha: o arquivo CSV/XLSX sobe pela tela, o mapeamento de colunas e a conferência das linhas são feitos nela, o modelo e o histórico são arquivos; o MCP não entrega arquivo, e o agente cria cada item por criar_produto e criar_servico, com a mesma regra"

const motivoFotoItem = "recebe a foto do produto ou do serviço em arquivo binário (envio multipart de até 5 MB, no máximo 10 por item) e o MCP não entrega arquivo; a foto sobe pela tela, e o agente só muda a ordem delas em ordenar_fotos_item"

const motivoExportarEstoque = "devolve a lista de compras ou de cotações em arquivo .xlsx ou .csv (binário) e o MCP não entrega arquivo; o agente lê a mesma lista, com os mesmos filtros e paginada, por listar_compras e listar_cotacoes"

const motivoExportarItens = "devolve a lista (ou a prévia do reajuste) em arquivo .xlsx ou .csv (binário) e o MCP não entrega arquivo; o agente lê os mesmos dados, em JSON paginado, por buscar_produtos, buscar_servicos e prever_reajuste_precos"

const motivoImportarLancamentos = "é a importação de contas por planilha: o arquivo CSV/XLSX sobe pela tela, o mapeamento de colunas e a conferência das linhas são feitos nela, o modelo e o histórico são arquivos; o MCP não entrega arquivo, e o agente cria cada conta pelas ferramentas criar_lancamento e baixar_lancamento, com a mesma regra"

const motivoExcluirCheque = "excluir um cheque da carteira exige financeiro.cheques.excluir, que o escopo mcp:write não leva (a chave nunca teria a permissão e a ferramenta seria impossível de executar); quem erra o registro corrige pela tela, e o agente registra o cheque certo em registrar_cheque"

const motivoConexaoBanco = "conectar, desconectar ou registrar o aviso de pagamento de uma conta no banco mexe em credencial (client id e segredo), certificado e endereço de aviso: segredo e certificado nunca passam pelo agente (a mesma regra de «Segredos e certificados», MCP-31); a pessoa conecta pela tela, e o agente usa a conexão que já existe em emitir_pix_banco_api, emitir_boleto_<banco> e importar_extrato_<banco>"

const motivoRepassesMercadoPago = "escolher a conta dos repasses do Mercado Pago e trazer o relatório de liberações exigem integracoes.mercadopago.repasses, que o escopo mcp:write da chave não leva (a chave nunca teria a permissão e a ferramenta seria impossível de executar); a pessoa faz pela tela, e o agente lê o estado em estado_mercado_pago e cria e acompanha os links em criar_link_pagamento e consultar_link_pagamento"

const motivoResolverSoPessoa = "declarar que um dinheiro recebido já teve destino, sem movimento, é ato de uma pessoa, na tela (o service recusa chave de API e agente); o agente vê o que está pendente em listar_links_pagamento_pendentes"

const motivoPointSoPessoa = "a maquininha Point é um aparelho físico: enviar, cancelar, conferir e configurar são atos de uma pessoa, com um clique na tela (o service recusa chave de API e agente no envio); o agente lê o resultado em listar_cobrancas_point"

const motivoAvisoBanco = "é o webhook de entrada que o banco ou o Mercado Pago chama (rota /publico, sem sessão): o token no endereço é a credencial de quem avisa, não de um agente, e o aviso só manda o sistema conferir o pagamento no banco; o agente confere por conta própria em consultar_cobranca_<banco>, consultar_pix_banco_api e consultar_link_pagamento"

const motivoArquivoBoleto = "devolve um arquivo (a remessa CNAB em texto ou o boleto em PDF direto do banco) e o MCP não entrega arquivo; a remessa e o PDF baixam pela tela, e o agente lê os dados do boleto e da remessa em consultar_boleto e ver_remessa_boleto"

const motivoUploadBanco = "recebe um arquivo (OFX do extrato ou retorno CNAB do banco) em envio multipart e o MCP não entrega arquivo; o agente importa o extrato pela API do banco em importar_extrato_<banco>, e o arquivo de retorno sobe pela tela, onde a pessoa confere cada boleto antes de baixar"

const motivoLerConexaoBanco = "testar e ler a conexão da conta com o banco (estado da integração e avisos do banco) exigem financeiro.bancos.api.configurar ou financeiro.bancos.api.ver, que nenhum escopo de chave (mcp:read ou mcp:write) leva; a pessoa vê e testa pela tela, e a proposta de levar a leitura ao escopo mcp:read está em PENDENCIAS.md (MCP-59)"
const motivoOAuthCanal = "é a autorização do canal pelo vendedor: o navegador vai ao Mercado Livre ou à Shopee, a pessoa entra e concede o acesso, e o retorno público carrega o código de autorização e o nonce do cookie dela; a credencial é a pessoa diante do canal, não de um agente. O agente vê o resultado em listar_contas_canais e ver_conta_canal"

const motivoAvisoCanal = "é o webhook de entrada que o próprio canal chama, sem sessão: o token no endereço e a assinatura são a credencial do canal, não de um agente; o Nitrous já transforma cada aviso em busca do recurso, e o agente acompanha o resultado em atividade_canais"

const motivoDesconectarCanal = "apaga as credenciais da conta e para as tarefas dela: só uma pessoa religa, refazendo o OAuth pelo navegador; o agente não deve poder derrubar um canal que ele mesmo não consegue reconectar (regra 9: nada irreversível sem OK)"

const motivoArquivoCanal = "devolve um arquivo (etiquetas em PDF ou ZPL, ou a lista de separação em PDF) em binário, e o MCP não entrega arquivo; o agente lê os mesmos dados em JSON por lista_separacao_canais e listar_pedidos_etiquetas_canais e gera o lote em gerar_etiquetas_canais, e a pessoa imprime pela tela"

const motivoConfigurarCanal = "permissão fora do escopo da chave: salvar a configuração da conta (regras de preço e estoque, mapa de status e opções fiscais, conta do plano das tarifas e conta bancária dos repasses) exige canais.configurar, que nenhum escopo mcp:read ou mcp:write leva (a chave nunca teria a permissão e a ferramenta seria impossível de executar); é decisão da gestão, pela tela, e o agente lê as três em ver_config_conta_canal e muda as regras de cada anúncio em salvar_regras_anuncio_canal (proposta em PENDENCIAS.md)"

const motivoPrivacidadeCanal = "permissão fora do escopo da chave: as solicitações de dados dos consumidores (LGPD) trazem a exportação dos dados pessoais do comprador e exigem canais.configurar, que nenhum escopo mcp:read ou mcp:write leva (a chave nunca teria a permissão); marcar como entregue responde ao canal em nome da empresa, e fica com a pessoa, pela tela (proposta em PENDENCIAS.md)"

const motivoConfigFidelidade = "as regras do programa de pontos (quantos pontos por real, o valor do vale e a validade, por loja) são decisão da gestão, pela tela, como as demais configurações da empresa (MCP-31); o agente vê o efeito em saldo_fidelidade"
const motivoPublicoMarketing = "é a página do cliente final (consentimento, descadastro, motivo do descadastro, imagem, logo e mensagem da promoção), aberta pelo token no endereço do e-mail, sem sessão: o token é a credencial de quem recebeu, não de um agente; o agente já registra a revogação em registrar_consentimento_email e bloqueia o endereço em bloquear_emails_promocoes, com a mesma regra"

const motivoImagemMarketing = "recebe a imagem do e-mail em arquivo binário (envio multipart de até 1 MB) e o MCP não entrega arquivo; a imagem entra no conteúdo da promoção pela tela, e o agente usa o endereço dela nos blocos de criar_rascunho_promocao"

const motivoEncerrarSessao = "derruba o acesso da própria pessoa (o «Sair» de um ou de todos os aparelhos): o agente entra pela chave de API ou pelo token OAuth e não deve desconectar quem o conectou; a pessoa encerra pela tela e o agente só lê (listar_minhas_sessoes)"
const motivoSessoesDeOutro = "ver ou derrubar as sessões de outra pessoa da empresa é decisão humana de segurança (usuarios.sessoes, com motivo auditado) e exige a sessão de uma pessoa, que nenhum escopo de chave leva: o agente não encerra o acesso de ninguém"
const motivoRegrasSessao = "define o limite de sessões e a exigência de aparelho confiável (config.grupos, que nenhum escopo de chave leva): é a regra de quem entra no sistema, e o agente não muda nem consulta; a pessoa que administra configura pela API ou pela tela"
const motivoAcoesPerigosas = "escolhe quais ações perigosas pedem confirmação reforçada (senha, código, aplicativo ou segunda pessoa) e exige config.grupos, que nenhum escopo de chave leva: é segurança da empresa, e o agente nunca confirma nada (a ação protegida vira um pedido de aprovação humana); a pessoa que administra configura pela API ou pela tela"

const motivoChaveAPI = "chave de API é a credencial do próprio agente: criar, listar ou revogar chaves exige config.chaves_api, que nenhum escopo leva (SEG-17 proíbe «chaves_api» no mcp:read), e o segredo da chave nova nunca pode passar pela conversa do agente; o dono cuida das chaves pela tela"

const motivoEscreverEquipe = "muda a árvore de equipes e os supervisores, que decidem quem cada pessoa alcança no escopo «equipe»: o agente não altera equipe nem a própria (senão a injeção de prompt viraria supervisor de todos); exige config.equipes, que nenhum escopo de chave leva, e é decisão do dono pela tela"

const motivoLerGrupo = "lê os grupos de acesso (permissões, quem está em cada um e quem usa a verificação em duas etapas) e exige config.grupos ou a ficha de funcionário, que o escopo mcp:read não leva (SEG-17 proíbe config.grupos e funcionários no agente que só lê); o agente sugere permissões em sugerir_permissoes_grupo e consulta o catálogo em listar_permissoes (item aberto em PENDENCIAS.md)"

const motivoAcessoPessoa = "grupos adicionais, ajustes individuais e visão efetiva de uma pessoa exigem config.grupos, que nenhum escopo de chave leva, e o agente não pode dar nem tirar acesso (senão a injeção de prompt viraria escalada); a leitura de «por que a pessoa pode ou não pode» fica nas ferramentas de explicação do PERM-29/30"

const motivoPolitica = "o rascunho, a publicação e a restauração da política de acesso mudam o que todas as pessoas podem fazer: exigem config.grupos, que nenhum escopo de chave leva, e o agente não pode dar nem tirar acesso (senão a injeção de prompt viraria escalada); a leitura do que cada pessoa pode fica nas ferramentas de explicação e simulação do PERM-29"

const motivoContexto = "o horário, a rede e o canal por grupo decidem quem entra e por onde (inclusive negar os próprios agentes): ler ou mudar exige config.grupos, que nenhum escopo de chave leva, e um agente não pode afrouxar o corte que o limita"

const motivoSimulador = "comparar duas pessoas, listar a matriz inteira de outra e calcular o impacto de um rascunho revelam a estrutura do acesso de terceiros e exigem config.grupos, que nenhum escopo de chave leva; o agente com config.grupos simula uma decisão por vez em simular_acesso"

const motivoCampos = "o modo dos campos sensíveis decide quem vê dado pessoal, custo e banco: ler ou mudar o de outra pessoa ou grupo exige config.grupos e é feito pelo dono na tela de grupos, como o editor de limites; o agente lê os próprios em meus_campos_protegidos"

const motivoRevelar = "revelar um campo mascarado é ato de uma pessoa logada, registrado no histórico com o nome dela (permissoes-v2 §13.3): o agente nunca clica «Mostrar» e a chave de API recebe 403"

const motivoLimites = "o limite de valor decide até onde cada pessoa vai sem pedir aprovação (desconto, alçada…): ler ou mudar o de outra pessoa ou grupo exige config.grupos, que nenhum escopo de chave leva, e o agente não pode se dar um limite maior (senão a injeção de prompt viraria desconto ilimitado); o agente lê os limites de quem o conectou em meus_limites"

const motivoEscopos = "o alcance (Meus, Equipe, Loja, Todos) de cada grupo decide quais registros cada pessoa enxerga e mexe: ler ou mudar exige config.grupos, que nenhum escopo de chave leva (SEG-17), e o agente não pode se dar um alcance maior (senão a injeção de prompt viraria acesso a tudo); é decisão do dono pela tela do grupo, e o efeito do escopo já vale para o agente (a chave herda o alcance de quem a criou)"

const motivoEscreverGrupo = "decide o que cada pessoa pode fazer no sistema: o agente não edita permissão de grupo (nem a própria), senão a injeção de prompt viraria administrador; exige config.grupos, que nenhum escopo de chave leva, e é decisão do dono pela tela"

const motivoLogoLoja = "o logo é imagem em binário (envio em base64, leitura e remoção do arquivo) e o MCP não entrega arquivo; a marca da loja é trocada pela tela"

const motivoEscreverEmpresa = "muda o nome ou o cadastro fiscal da empresa (razão social, CNPJ, inscrições e regime), que vai para o e-mail, a nota e o Fisco, e exige config.empresa, que o escopo mcp:write não leva: é configuração da empresa, como no MCP-31/37/40/41; o agente lê em obter_dados_empresa e a pessoa muda pela tela (item aberto em PENDENCIAS.md)"

const motivoNumeracaoEmpresa = "muda o último número usado de cada registro ou o modo em que as lojas compartilham a numeração, o que pode repetir ou pular número de documento fiscal, e exige config.numeracoes, que o escopo mcp:write não leva: é configuração da empresa, como no MCP-31/37/40/41; o agente lê em obter_numeracoes e a pessoa muda pela tela (item aberto em PENDENCIAS.md)"

const motivoExportarRastroLote = "devolve a lista de clientes afetados pelo lote em arquivo .csv, .xlsx ou .pdf (binário, com nome e contato das pessoas, em lote) e o MCP não entrega arquivo nem leva dado pessoal em massa; o agente lê o mesmo rastro, em JSON, por rastrear_lote (os clientes que ainda estão com a mercadoria)"

const motivoZerarEstoque = "leva a zero o saldo de todos os produtos da loja de uma vez e exige estoque.ajustes.zerar, que nenhum escopo de chave (mcp:read ou mcp:write) leva de propósito: é ato de implantação decidido por uma pessoa, na tela, e o agente faz ajustes pontuais em fazer_ajuste_estoque ou registrar_perda_estoque (regra 9: nada irreversível sem OK)"

const motivoAprovarContagem = "aprovar a diferença grande de uma contagem (acima de 20 % ou de R$ 100 por produto) é decisão humana por desenho: o service só deixa uma pessoa logada com estoque.contagens.aprovar decidir (chave de API e MCP não decidem), senão o agente aprovaria a própria contagem antes de fechar_contagem"

const motivoFotoCadastro = "a foto da pessoa é imagem em binário (envio de arquivo de até 5 MB) e o MCP não entrega arquivo; a foto é trocada pela tela"

const motivoExportarCadastro = "devolve a lista inteira de pessoas em arquivo .xlsx ou .csv (nome, documento, telefone e e-mail, em lote) e o MCP não entrega arquivo nem leva dado pessoal em massa; o agente lê a mesma lista, paginada e com teto, em buscar_clientes, buscar_fornecedores e buscar_transportadoras, e a exportação sai pela tela com a permissão de exportar"

const motivoIndiceDeLetras = "CEL-04: é o índice lateral A–Z da lista no celular (só a quantidade por inicial); o agente lê os mesmos cadastros, com o total e os mesmos filtros, em buscar_clientes, buscar_fornecedores e buscar_transportadoras"

const motivoVisitaDitada = "CRM-G08: recebe o ÁUDIO gravado no aparelho do vendedor (corpo bruto, até 4 MB e 60 s, que o MCP não entrega) e devolve o rascunho do formulário do check-out para a pessoa conferir; nada é gravado. O agente já informa resultado, motivo e nota direto em registrar_resultado_visita, com o mesmo service do check-out, sem passar por áudio"

const motivoCacheCampo = "é a rota do aplicativo de vendas em campo: baixa o cache offline dos clientes (delta por data) ou cadastra um cliente digitado sem rede, com a chave de idempotência do aparelho; o agente busca em buscar_clientes e cadastra em criar_cliente, com as mesmas regras de documento repetido"

const motivoImportarCadastro = "importação em massa de planilha (envio do arquivo, mapeamento de colunas e modelo .xlsx) e o histórico dela: exige cadastros.<papel>.importar, que nenhum escopo de chave leva, e o domínio «Arquivos e importações em massa» já deixa o arquivo para a tela; o agente cadastra um a um em criar_cliente e criar_fornecedor"

const motivoEscreverFuncionario = "criar, mudar ou excluir funcionário decide quem entra no sistema e com que permissões (cria o acesso, manda o convite por e-mail e guarda CPF, RG, nascimento e comissão) e exige cadastros.funcionarios.criar, .editar ou .excluir, que nenhum escopo de chave leva (SEG-17 e SEG-19): injeção de prompt no agente viraria acesso novo ao sistema; o agente lê em listar_funcionarios e ver_funcionario e a pessoa que administra grava pela tela (item aberto em PENDENCIAS.md)"

const motivoEmailFuncionario = "reenviar o código de troca de e-mail manda e-mail de verdade a uma pessoa de fora e cancelar a troca mexe no e-mail com que ela entra no sistema (identidade, como a 2FA); as duas exigem cadastros.funcionarios.editar, que nenhum escopo de chave leva, então uma ferramenta com aprovação só abriria pedido que sempre falha; a pessoa que administra faz pela tela (item aberto em PENDENCIAS.md)"

const motivoLerFuncionarioPessoal = "o histórico do funcionário traz o que mudou em dado pessoal (CPF, RG, nascimento, comissão, acesso) e exige cadastros.funcionarios.ver, que o escopo mcp:read não leva (SEG-19, TestEscopoMCPReadEnxuto); o agente lê o cadastro em ver_funcionario e a pessoa que administra vê o histórico pela tela"

const motivoArquivoContador = "baixa o arquivo ou o CSV em binário e o MCP não entrega arquivo: o agente lê o mesmo dado pelas ferramentas de listagem (contador_listar_arquivos, contador_listar_pacotes, contador_conferencia_cfop, contador_ver_depara) e o arquivo sai pela tela"

const motivoAnexoContador = "enviar ou baixar o anexo de uma pendência é arquivo binário (mesma exceção de «Arquivos e importações em massa»): o agente vê o nome e o tamanho dos anexos em contador_listar_pendencias e o arquivo passa pela tela"

const motivoSessaoContador = "a sessão do portal é da pessoa que entrou (troca a empresa aberta ou encerra todas as sessões do contador), não do agente: a ferramenta contador_* já fica presa à empresa do token"

const motivoPedidoCompraPublico = "link público do fornecedor, sem sessão: quem abre é o fornecedor, pelo token do e-mail, e não há empresa nem pessoa por trás (mesma exceção da cotação); o agente pede o envio (enviar_pedido_compra, que espera aprovação de uma pessoa) e lê a abertura e a confirmação em listar_envios_pedido_compra"
const motivoPedidoCompraPDF = "devolve o PDF do pedido em binário e o MCP não entrega arquivo; o agente lê o mesmo pedido em JSON por ver_compra e leva o PDF ao fornecedor por enviar_pedido_compra"

const motivoCotacaoPublica = "link público do fornecedor, sem sessão: quem abre é o fornecedor, pelo token do e-mail, e não há empresa nem pessoa por trás (como os «Links públicos» do domínio já aceito); o agente cria a cotação (criar_cotacao), pede o envio (enviar_cotacao, que espera aprovação de uma pessoa) e lê as respostas em ver_cotacao"

// MCP-31: no domínio «Configurações da empresa» (grande demais para a lista por operação acima) as duas leituras do fechamento de período
// e da configuração de e-mails têm ferramenta (consultar_fechamento_periodo, obter_config_emails e obter_transporte_emails). A escrita fica FORA do MCP de
// propósito: id da operação -> motivo. TestConfigForaDoMCP confere que a operação existe e que nenhuma ferramenta a cobre.
var operacaoForaDoMCPConfig = map[string]string{
	"definir-fechamento-periodo": "o fechamento.soSessaoHumana recusa chave de API e OAuth: definir ou reabrir a data de bloqueio é decisão de uma pessoa logada, senão o agente reabriria o próprio período para lançar o que foi recusado",
	"abrir-excecao-fechamento":   "o fechamento.soSessaoHumana recusa chave de API e OAuth: dar a si mesmo uma exceção ao período fechado anularia o fechamento; o agente só lê o estado em consultar_fechamento_periodo",
	"revogar-excecao-fechamento": "o fechamento.soSessaoHumana recusa chave de API e OAuth: encerrar uma exceção de outra pessoa é decisão de quem tem a permissão, logado na tela",
	"salvar-config-emails":       "troca o servidor SMTP da empresa (host, usuário e senha): a senha é segredo que nunca passa por agente, e redirecionar o e-mail da empresa para um servidor de terceiros é decisão da pessoa logada; o agente só lê em obter_config_emails, sem a senha",
	"testar-config-emails":       "envia um e-mail de teste ao próprio usuário com a senha do SMTP no corpo da chamada (segredo) e conta tentativas por pessoa: só pela tela, por quem digita a senha",
	"escolher-transporte-emails": "decide por qual conta sai todo o e-mail da empresa (CON-09) e exige também integracoes.configurar: é decisão da pessoa logada; o agente só lê em obter_transporte_emails",
	"testar-transporte-emails":   "manda um e-mail de verdade ao usuário pela conta Gmail ou Outlook da empresa e conta tentativas por pessoa: só pela tela",
}

// motivoPreviaPedido vale para as duas etapas da prévia rápida.
const motivoPreviaPedido = "é o cartão da prévia rápida da tela (cinco linhas e o resumo); o agente lê o documento inteiro em ver_orcamento ou ver_venda e as mesmas colunas em listar_orcamentos ou listar_vendas com o parâmetro colunas"

const motivoDesfazerCredito = "cancelar um crédito do cliente exige financeiro.receber.editar e desfazer a devolução exige financeiro.pagar.editar, que o escopo mcp:write não leva (a chave nunca teria a permissão e a ferramenta seria impossível de executar); o desfazer é correção feita por uma pessoa na tela Crédito do cliente"
