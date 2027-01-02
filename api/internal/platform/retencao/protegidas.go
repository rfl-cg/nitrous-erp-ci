package retencao

// Protegidas são as tabelas que nenhuma rotina de retenção pode tocar: dado fiscal, financeiro ou de auditoria que a lei
// manda guardar (documentos fiscais: 5 anos, CTN art. 173/174; lançamentos financeiros e contábeis: 5 anos; pedidos e
// compras que sustentam esses documentos). Registrar rotina sobre uma delas falha, e o teste TestProtegidasSemRotina falha se
// alguma rotina do projeto cair aqui. Acrescentar tabela fiscal ou financeira nova a esta lista é parte do pronto do módulo;
// tirar uma exige decisão do Rafael registrada em PENDENCIAS.md.
var Protegidas = map[string]string{
	// fiscal
	"notas_fiscais": "documento fiscal", "nota_itens": "documento fiscal", "nota_eventos": "eventos do documento fiscal",
	"nota_envios": "histórico de envio do DANFE e do XML", "notas_servico": "NFS-e", "notas_compras": "entrada de nota",
	"notas_lotes": "lote de emissão", "notas_lote_itens": "lote de emissão", "fiscal_certificados": "certificado",
	"fiscal_inutilizacoes": "inutilização de numeração", "fiscal_numeracoes": "numeração fiscal consumida",
	"fiscal_transacoes_pagamento": "vínculo de pagamento da nota", "fiscal_homologacoes": "homologação fiscal",
	"pacotes_contador": "pacote entregue ao contador",
	// financeiro e contábil
	"lancamentos": "financeiro", "lancamento_baixas": "financeiro", "lancamento_rateios": "financeiro",
	"boletos": "financeiro", "boleto_remessas": "financeiro", "boleto_remessa_itens": "financeiro",
	"boleto_retornos": "financeiro", "boleto_retorno_itens": "financeiro",
	"extratos": "financeiro", "extrato_linhas": "financeiro", "extrato_linha_itens": "financeiro",
	"caixa_movimentos": "financeiro", "mp_cobrancas": "financeiro", "mp_pagamentos": "financeiro", "mp_relatorios": "financeiro", "mp_point_cobrancas": "financeiro",
	"banco_api_pix": "financeiro", "vales_compra": "financeiro",
	"cartao_faturas": "fatura do cartão da empresa", "cartao_itens": "fatura do cartão da empresa",
	"contab_competencias": "contabilidade", "contab_geracoes": "contabilidade", "contab_vinculos": "contabilidade",
	// documentos comerciais que sustentam os fiscais e financeiros
	"pedidos": "venda", "pedido_itens": "venda", "pedido_parcelas": "venda",
	"compras": "compra", "compra_itens": "compra", "compra_parcelas": "compra",
	"devolucoes": "devolução", "devolucao_itens": "devolução", "devolucoes_compra": "devolução", "devolucao_compra_itens": "devolução",
	// estoque, recebimentos, transferências e vales: sustentam o custo e os documentos fiscais
	"estoque_movimentos": "razão do estoque", "estoque_movimento_lotes": "razão do estoque", "estoque_ajustes": "ajustes de estoque",
	"compra_recebimentos": "recebimento de compra", "compra_recebimento_itens": "recebimento de compra",
	"transferencias": "transferência entre lojas", "transferencia_itens": "transferência entre lojas",
	"vale_movimentos": "razão dos vales",
	// canais: repasses e pedidos de marketplace
	"mkt_repasses": "repasse financeiro", "mkt_repasse_linhas": "repasse financeiro", "mkt_repasse_arquivos": "repasse financeiro",
	"mkt_pedidos": "pedido de marketplace",
	// financeiro: cadastros e conciliação
	"contas_bancarias": "financeiro", "conciliacao_lotes": "conciliação bancária", "contas_fixas": "financeiro", "conta_fixa_rateios": "financeiro", "plano_contas": "contabilidade",
	"banco_api_eventos": "eventos da API bancária (conciliação)",
	// históricos de envio de documentos
	"cobranca_envios": "histórico de cobrança enviada", "pedido_envios": "histórico de envio do pedido",
	// lote 38: MDF-e, cartões, adiantamentos, créditos, cheques, comissões, contabilidade e histórico dos documentos
	"mdfe_documentos": "documento fiscal (MDF-e)", "mdfe_itens": "documento fiscal (MDF-e)", "mdfe_eventos": "eventos do documento fiscal (MDF-e)",
	"nota_locais":     "locais de retirada e entrega da NF-e",
	"cartao_arquivos": "financeiro", "cartao_eventos": "financeiro", "cartao_liquidacoes": "financeiro", "cartao_pagamentos": "financeiro",
	"cartao_parcelas": "financeiro", "cartao_transacoes": "financeiro",
	"adiantamentos_fornecedor": "financeiro", "adiantamento_abatimentos": "financeiro", "creditos_cliente": "financeiro", "credito_devolucoes": "financeiro",
	"cheques": "financeiro", "comissao_fechamentos": "financeiro", "comissao_fechamento_itens": "financeiro", "comissao_saldos": "financeiro",
	"contab_pendencias": "contabilidade", "contab_pendencia_msgs": "contabilidade",
	"boleto_envios": "histórico de envio do boleto", "compra_envios": "histórico de envio da compra", "compra_acompanhamento": "compra",
	"pedido_revisoes": "histórico do pedido", "pedido_liberacoes": "liberação do pedido",
	// autorização de desconto além do limite: quem liberou e quanto cada venda usou (PERM-16b)
	"creditos_preautorizados": "autorização de desconto", "credito_preautorizado_usos": "autorização de desconto", "credito_preautorizado_pedidos": "autorização de desconto",
	// mensalidades do Nitrous (SAAS-06)
	"plataforma_faturas": "cobrança da assinatura", "plataforma_assinaturas": "contrato da assinatura", "plataforma_cobranca_eventos": "avisos do provedor de pagamento",
	// auditoria da plataforma
	"plataforma_auditoria": "auditoria do console do dono",
}

// Excecoes são tabelas de auditoria que JÁ tinham expurgo antes do DB-01 (decisão R-13: aos seis meses, só o que nenhuma tela
// lê). A rotina só vale com Rotina.Excecao preenchida e continua poupando as entidades fiscais e as fichas.
var Excecoes = map[string]string{
	"audit_log":  "R-13: após seis meses exclui apenas entidades não exibidas em nenhuma tela; mantém fichas e numeração fiscal",
	"acesso_log": "PERM-27: a trilha de acesso remove apenas a partição mensal inteira, depois da retenção de todas as empresas nela (6 a 60 meses) e com a âncora do último dia armazenada",
}
