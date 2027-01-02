package eventos

import "sort"

// Tipos de evento. O nome é o contrato com quem consome (webhooks, avisos, agentes): só se acrescenta; mudar o
// formato da carga de um tipo exige subir TipoEvento.Versao (docs/modulos/eventos-webhooks.md §3).
const (
	OrcamentoCriado             = "orcamento.criado"
	OrcamentoAtualizado         = "orcamento.atualizado"
	OrcamentoSituacaoAlterada   = "orcamento.situacao_alterada"
	OrcamentoExcluido           = "orcamento.excluido"
	PropostaVista               = "orcamento.visto" // CRM-G12: o cliente abriu o link da proposta pela primeira vez
	VendaCriada                 = "venda.criada"
	VendaAtualizada             = "venda.atualizada"
	VendaSituacaoAlterada       = "venda.situacao_alterada"
	VendaGerada                 = "venda.gerada"
	VendaExcluida               = "venda.excluida"
	VendaRevertidaParaOrcamento = "venda.revertida_para_orcamento"
	DevolucaoCriada             = "devolucao.criada"
	NotaAutorizada              = "nota.autorizada"
	NotaRejeitada               = "nota.rejeitada"
	NotaDenegada                = "nota.denegada"
	NotaCancelada               = "nota.cancelada"
	NotaCompraRecebida          = "nota_compra.recebida"
	CompraCriada                = "compra.criada"
	CompraAtualizada            = "compra.atualizada"
	CompraSituacaoAlterada      = "compra.situacao_alterada"
	CompraExcluida              = "compra.excluida"
	LancamentoCriado            = "lancamento.criado"
	LancamentoAtualizado        = "lancamento.atualizado"
	LancamentoCancelado         = "lancamento.cancelado"
	LancamentoExcluido          = "lancamento.excluido"
	PagamentoBaixado            = "pagamento.baixado"
	PagamentoEstornado          = "pagamento.estornado"
	BoletoPago                  = "boleto.pago"
	EstoqueAjustado             = "estoque.ajustado"
	EstoqueTransferido          = "estoque.transferido"
	EstoqueAbaixoDoMinimo       = "estoque.abaixo_do_minimo"
	ContagemCiclicaSugerida     = "estoque.contagem_ciclica_sugerida"
	EstoqueSaldoAlterado        = "estoque.saldo_alterado"
	ClienteCriado               = "cliente.criado"
	ClienteAtualizado           = "cliente.atualizado"
	ClienteExcluido             = "cliente.excluido"
	FornecedorCriado            = "fornecedor.criado"
	FornecedorAtualizado        = "fornecedor.atualizado"
	FornecedorExcluido          = "fornecedor.excluido"
	TransportadoraCriada        = "transportadora.criada"
	TransportadoraAtualizada    = "transportadora.atualizada"
	TransportadoraExcluida      = "transportadora.excluida"
	ProdutoCriado               = "produto.criado"
	ProdutoAtualizado           = "produto.atualizado"
	ProdutoExcluido             = "produto.excluido"
	ServicoCriado               = "servico.criado"
	ServicoAtualizado           = "servico.atualizado"
	ServicoExcluido             = "servico.excluido"
	CertificadoEnviado          = "certificado.enviado"
	CertificadoRemovido         = "certificado.removido"
	LancamentoVencendo          = "lancamento.vencendo"
	LancamentoVencido           = "lancamento.vencido"
	CertificadoVencendo         = "certificado.vencendo"
	FlexMesFechado              = "flex.mes_fechado"
	FlexOrcamentoExpirado       = "flex.orcamento_expirado"
	TesteTerminando             = "teste.terminando"
	MensalidadeAVencer          = "mensalidade.a_vencer"
	MensalidadeVencida          = "mensalidade.vencida"
	MensalidadePaga             = "mensalidade.paga"
	MensalidadeAcessoRestrito   = "mensalidade.acesso_restrito"
	MensalidadeReativada        = "mensalidade.reativada"
	CobrancaPasso               = "cobranca.passo"
	OrcamentoParado             = "orcamento.parado"
	CompraAtrasada              = "compra.atrasada"
	ChequeBomPara               = "cheque.bom_para"
	ValeVencendo                = "vale.vencendo"
	FidelidadePontosVencendo    = "fidelidade.pontos_vencendo"
	SatisfacaoDevida            = "satisfacao.devida"
	SatisfacaoNotaBaixa         = "satisfacao.nota_baixa"
	AssinaturaLembrete          = "assinatura.lembrete"
	AprovacaoSolicitada         = "aprovacao.solicitada"
	AprovacaoAprovada           = "aprovacao.aprovada"
	AprovacaoRejeitada          = "aprovacao.rejeitada"
	AprovacaoCancelada          = "aprovacao.cancelada"
	AprovacaoInvalidada         = "aprovacao.invalidada"
	AprovacaoExpirada           = "aprovacao.expirada"
	AprovacaoEscalada           = "aprovacao.escalada"
	WebhookDesligado            = "webhook.desligado"
	IntegracaoReconectar        = "integracao.reconectar"
	McpPedidoSolicitado         = "mcp_pedido.solicitado"
	McpPedidoAprovado           = "mcp_pedido.aprovado"
	McpPedidoRejeitado          = "mcp_pedido.rejeitado"
	McpPedidoExpirado           = "mcp_pedido.expirado"
	McpPedidoFalhou             = "mcp_pedido.falhou"
	PromocaoEmailPausada        = "marketing.promocao_pausada"
	PacoteContadorPronto        = "pacote_contador.pronto"
	PacoteContadorFalhou        = "pacote_contador.falhou"
	ExportacaoEmpresaPronta     = "exportacao_empresa.pronta"
	ExportacaoEmpresaFalhou     = "exportacao_empresa.falhou"
	EntregaSaiu                 = "entrega.saiu"
	EntregaEntregue             = "entrega.entregue"
	EntregaNaoEntregue          = "entrega.nao_entregue"
	SegurancaAlerta             = "seguranca.alerta"
	CanalPerguntaNova           = "canal.pergunta_nova"
	AcessoPoliticaAlterada      = "acesso.politica_alterada"
	AcessoGrupoAlterado         = "acesso.grupo_alterado"
	AcessoRedeAlterada          = "acesso.rede_alterada"
	AcessoSessaoEncerrada       = "acesso.sessao_encerrada"
	CanalPrivacidadeDados       = "canal_privacidade.dados"
	EntradaXMLRecebida          = "entrada_xml.recebida"
	PedidoParado                = "pedido.parado"
	MetaEmRisco                 = "meta.em_risco"
	CreditoEstourado            = "cliente.credito_estourado"
	LoteVencendo                = "lote.vencendo"
	LoteVencido                 = "lote.vencido"
	CustoSubiu                  = "custo.subiu"
)

// TipoEvento descreve um tipo de evento: de que agregado ele fala, em que versão está o formato da carga e o que ela traz.
type TipoEvento struct {
	Tipo      string `json:"tipo"`
	Agregado  string `json:"agregado"`
	Versao    int    `json:"versao"`
	Descricao string `json:"descricao"`
	Carga     string `json:"carga" doc:"Campos da carga, para documentação"`
}

func def(tipo, agregado, descricao, carga string) TipoEvento {
	return TipoEvento{Tipo: tipo, Agregado: agregado, Versao: 1, Descricao: descricao, Carga: carga}
}

var catalogo = func() map[string]TipoEvento {
	const pedido = "id, etapa, tipo, cliente_id, total"
	const pessoa = "id, papel, codigo, nome"
	const item = "id, tipo, codigo, nome"
	const nota = "id, tipo (nfe, nfce ou nfse), serie, numero, status, chave, pedido_id"
	const lanc = "id, numero, tipo (pagar ou receber), valor, vencimento, pessoa_id"
	const compra = "id, numero, fornecedor_id, total"
	const mcpPedido = "id, numero, ferramenta, titulo, risco, loja_id, agente, solicitante_usuario_id, decisor, motivo, erro"
	const aprovacao = "id, tipo (compra ou pagamento), alvo_id (a compra ou a conta), alvo_numero, loja_id, valor, solicitante, decisor, motivo"
	defs := []TipoEvento{
		def(OrcamentoCriado, "pedido", "Orçamento criado.", pedido),
		def(OrcamentoAtualizado, "pedido", "Orçamento alterado.", pedido),
		def(OrcamentoSituacaoAlterada, "pedido", "Orçamento mudou de situação.", pedido+", de, para"),
		def(OrcamentoExcluido, "pedido", "Orçamento excluído.", pedido),
		def(PropostaVista, "pedido", "O cliente abriu o link da proposta pela primeira vez (CRM-G12).", pedido+", numero, cliente_nome, usuario_id"),
		def(VendaCriada, "pedido", "Venda criada.", pedido),
		def(VendaAtualizada, "pedido", "Venda alterada.", pedido),
		def(VendaSituacaoAlterada, "pedido", "Venda mudou de situação.", pedido+", de, para"),
		def(VendaGerada, "pedido", "Orçamento convertido em venda.", pedido+", numero_venda, situacao"),
		def(VendaExcluida, "pedido", "Venda excluída.", pedido),
		def(VendaRevertidaParaOrcamento, "pedido", "Venda desfeita: o pedido voltou a ser orçamento.", pedido+", numero_venda, volta_orcamento"),
		def(DevolucaoCriada, "devolucao", "Devolução registrada.", "id, codigo, venda, tipo, valor"),
		def(NotaAutorizada, "nota_fiscal", "Nota autorizada (NF-e, NFC-e ou NFS-e).", nota),
		def(NotaRejeitada, "nota_fiscal", "Nota rejeitada ou reprovada.", nota+", motivo"),
		def(NotaDenegada, "nota_fiscal", "Nota denegada.", nota+", motivo"),
		def(NotaCancelada, "nota_fiscal", "Nota cancelada.", nota),
		def(NotaCompraRecebida, "nota_compra", "Nota de compra recebida (consulta automática ou XML).", "id, chave, loja_id"),
		def(CompraCriada, "compra", "Compra criada.", compra),
		def(CompraAtualizada, "compra", "Compra alterada.", compra),
		def(CompraSituacaoAlterada, "compra", "Compra mudou de situação.", compra+", de, para"),
		def(CompraExcluida, "compra", "Compra excluída.", compra),
		def(LancamentoCriado, "lancamento", "Conta a pagar ou a receber criada.", lanc),
		def(LancamentoAtualizado, "lancamento", "Conta a pagar ou a receber alterada.", lanc),
		def(LancamentoCancelado, "lancamento", "Conta cancelada.", lanc),
		def(LancamentoExcluido, "lancamento", "Conta excluída.", lanc),
		def(PagamentoBaixado, "lancamento", "Baixa (pagamento ou recebimento) registrada.", lanc+", valor_baixa, parcial, data"),
		def(PagamentoEstornado, "lancamento", "Baixa estornada.", lanc),
		def(BoletoPago, "boleto", "Boleto pago (retorno do banco).", "id, data, valor_pago"),
		def(EstoqueAjustado, "ajuste_estoque", "Ajuste de estoque registrado.", "id, numero, tipo, itens"),
		def(EstoqueTransferido, "transferencia", "Transferência entre lojas registrada.", "id, numero, origem, destino, itens"),
		def(EstoqueAbaixoDoMinimo, "item", "O saldo de um produto numa loja ficou abaixo do mínimo.", "id (do produto), loja_id, saldo, minimo"),
		def(ContagemCiclicaSugerida, "loja", "Há uma rodada de contagem cíclica sugerida para a semana (EST-01; por tempo: uma por loja e semana, apenas com a contagem cíclica ativada e sem contagem aberta).", "id (da loja), loja_id"),
		def(EstoqueSaldoAlterado, "item", "O saldo de um produto numa loja mudou (CV-01). Interno: só existe quando a loja tem conta de canal de venda conectada; alimenta o envio de estoque aos canais. Não pode ser assinado por webhook.", "id (do produto), loja_id"),
		def(ClienteCriado, "pessoa", "Cliente criado.", pessoa),
		def(ClienteAtualizado, "pessoa", "Cliente alterado.", pessoa),
		def(ClienteExcluido, "pessoa", "Cliente excluído.", pessoa),
		def(FornecedorCriado, "pessoa", "Fornecedor criado.", pessoa),
		def(FornecedorAtualizado, "pessoa", "Fornecedor alterado.", pessoa),
		def(FornecedorExcluido, "pessoa", "Fornecedor excluído.", pessoa),
		def(TransportadoraCriada, "pessoa", "Transportadora criada.", pessoa),
		def(FlexMesFechado, "funcionario", "Saldo flex do vendedor zerado na virada do mês (CRM-G11; por tempo: uma vez por vendedor e mês, só com saldo diferente de zero).", "id (do funcionário), loja_id, periodo (AAAA-MM do mês que fechou), saldo (R$ restantes ou em falta)"),
		def(FlexOrcamentoExpirado, "pedido", "Orçamento vencido devolveu o saldo flex que o desconto consumiu (CRM-G11; por tempo: uma vez por orçamento).", "id (do orçamento), loja_id, funcionario_id, numero, saldo_devolvido (R$)"),
		def(TransportadoraAtualizada, "pessoa", "Transportadora alterada.", pessoa),
		def(TransportadoraExcluida, "pessoa", "Transportadora excluída.", pessoa),
		def(ProdutoCriado, "item", "Produto criado.", item),
		def(ProdutoAtualizado, "item", "Produto alterado.", item),
		def(ProdutoExcluido, "item", "Produto excluído.", item),
		def(ServicoCriado, "item", "Serviço criado.", item),
		def(ServicoAtualizado, "item", "Serviço alterado.", item),
		def(ServicoExcluido, "item", "Serviço excluído.", item),
		def(LancamentoVencendo, "lancamento", "Conta a pagar ou a receber perto do vencimento (por tempo: uma vez por conta e vencimento).", lanc+", loja_id, dias"),
		def(LancamentoVencido, "lancamento", "Conta que passou do vencimento sem baixa (por tempo: uma vez por conta e vencimento).", lanc+", loja_id, dias (negativo: dias de atraso)"),
		def(CompraAtrasada, "compra", "Entrega da compra atrasada (COM-04): a previsão de entrega venceu e ainda há mercadoria pendente de entrega (por tempo: um evento por compra, previsão e semana de atraso).", "id, numero, loja_id, fornecedor_id, fornecedor_nome, prevista_em, dias (de atraso), confirmado (o fornecedor confirmou a data)"),
		def(CobrancaPasso, "lancamento", "Passo da régua de cobrança (OE-17): conta a receber de loja com a régua ativada chegou ao dia de um passo (por tempo: um evento por conta, vencimento e passo; só o passo mais alto já alcançado).", "id, numero, loja_id, pessoa_id, vencimento, valor, passo_dias, atraso (dias após o vencimento; negativo: antes)"),
		def(OrcamentoParado, "pedido", "Orçamento aberto sem resposta há dias ou perto da validade (ORC-02; por tempo, somente se a empresa ativar a rotina em Vendas › Configurações de vendas › Configurações; uma vez por orçamento e episódio). Avisa o vendedor; nada é enviado ao cliente.", "id, loja_id, numero, cliente_id, total, motivo (sem_resposta ou vencendo), validade, vendedor_user_id, dias"),
		def(ValeVencendo, "vale_compra", "Vales-compra com saldo que vencem em até 7 dias (VALE-03; por tempo: cada vale entra num aviso uma vez por validade; um evento junta os vales do lote). Sem loja.", "id (do primeiro vale), quantidade, saldo (soma), primeira_validade, codigos (até 5), dias"),
		def(ChequeBomPara, "cheque", "Cheque recebido chegou ao «bom para» e ainda está na carteira (por tempo: um evento por cheque).", "id, loja_id, numero, valor, bom_para, emitente, cliente_id"),
		def(FidelidadePontosVencendo, "pessoa", "Pontos de fidelidade perto de vencer (FID-01; por tempo: um evento por cliente e data de vencimento). Só de cliente que aceitou receber promoções por e-mail.", "id (do cliente), loja_id, pontos, vence_em, dias"),
		def(SatisfacaoDevida, "pedido", "Venda entregue ou paga há N dias, de cliente que aceita e-mails: momento de enviar a pesquisa de satisfação (NPS-01; por tempo: um evento por venda). Interno.", "id (da venda), loja_id, cliente_id, vendedor_id, numero_venda"),
		def(SatisfacaoNotaBaixa, "pesquisa_satisfacao", "Cliente respondeu a pesquisa de satisfação com nota 0 a 6 (NPS-01). Sem o nome do cliente. Interno.", "id, loja_id, pedido_id, numero_venda, nota, comentario (início)"),
		def(AssinaturaLembrete, "pedido", "Lembrete de e-Assinatura (ASS-01): documento enviado para assinatura e ainda sem aceite depois de N dias (por tempo; desativado por padrão; um evento por documento e envio).", "id (do documento), loja_id, etapa, envios"),
		def(CertificadoVencendo, "fiscal_loja", "Certificado digital perto de vencer: avisa com 30, 15, 7 e 1 dia (por tempo).", "id (da loja), loja_id, valido_ate, dias"),
		def(TesteTerminando, "empresa", "O período de teste da empresa está terminando: avisa com 7, 3 e 1 dia, e quando termina (EMP-04; por tempo, uma vez por data de fim e limiar).", "id (da primeira loja), loja_id, teste_ate, dias (0 ou negativo: já terminou)"),
		def(MensalidadeAVencer, "empresa", "Mensalidade do Nitrous ERP a vencer ou renovação anual próxima (SAAS-06).", "fatura_id, valor, vencimento, dias"),
		def(MensalidadeVencida, "empresa", "Mensalidade do Nitrous ERP vencida (SAAS-06).", "fatura_id, valor, vencimento, dias"),
		def(MensalidadePaga, "empresa", "Pagamento da mensalidade do Nitrous ERP confirmado (SAAS-06).", "fatura_id, valor, vencimento"),
		def(MensalidadeAcessoRestrito, "empresa", "Acesso em modo somente consulta por mensalidade em atraso ou por cancelamento (SAAS-06).", "motivo"),
		def(MensalidadeReativada, "empresa", "Acesso completo restabelecido (SAAS-06).", "id"),
		def(CertificadoEnviado, "fiscal_loja", "Certificado digital enviado.", "id (da loja), valido_ate"),
		def(CertificadoRemovido, "fiscal_loja", "Certificado digital removido.", "id (da loja)"),
		def(AprovacaoSolicitada, "aprovacao", "Pedido de aprovação de compra, pagamento ou venda acima da alçada (OE-19, ALC-02).", aprovacao),
		def(AprovacaoAprovada, "aprovacao", "Compra, pagamento ou venda aprovado por quem tem a permissão.", aprovacao),
		def(AprovacaoRejeitada, "aprovacao", "Compra, pagamento ou venda rejeitado, com o motivo.", aprovacao),
		def(AprovacaoCancelada, "aprovacao", "Pedido de aprovação cancelado porque o documento mudou antes da decisão (PERM-13).", "id"),
		def(AprovacaoInvalidada, "aprovacao", "Aprovação que perdeu a validade porque o documento mudou depois da decisão (PERM-13).", "id"),
		def(AprovacaoExpirada, "aprovacao", "Pedido de aprovação vencido sem decisão ou sem uso (PERM-13).", "id"),
		def(AprovacaoEscalada, "aprovacao", "Pedido de aprovação passado a outro grupo por demora (PERM-13).", "id"),
		def(McpPedidoSolicitado, "mcp_pedido", "Um agente de IA (MCP) pediu uma escrita que espera aprovação humana (P-01b).", mcpPedido),
		def(McpPedidoAprovado, "mcp_pedido", "Pedido de agente aprovado por uma pessoa e executado.", mcpPedido),
		def(McpPedidoRejeitado, "mcp_pedido", "Pedido de agente rejeitado, com o motivo.", mcpPedido),
		def(McpPedidoExpirado, "mcp_pedido", "Pedido de agente que ninguém decidiu a tempo.", mcpPedido),
		def(SegurancaAlerta, "seguranca_alerta", "Alerta de segurança para quem administra a empresa (força bruta, aparelho novo, mudança de acesso, varredura). Sem senha, token ou IP inteiro.", "id, tipo, severidade, titulo, texto, ip (mascarado), destinatarios, sino, email"),
		def(AcessoPoliticaAlterada, "politica", "A política de acesso da empresa mudou: versão publicada, modo do controle de acesso, regra de quatro mãos ou grupos importados. Sem o conteúdo da política.", "id, acao"),
		def(AcessoGrupoAlterado, "grupo_acesso", "Um grupo de acesso mudou: modelo, tipo, negações, verificação em duas etapas ou regras de horário, rede e canal. Sem as permissões.", "id (do grupo), acao"),
		def(AcessoRedeAlterada, "rede_conhecida", "Uma rede conhecida foi cadastrada ou excluída. Sem os endereços.", "id (da rede), acao"),
		def(AcessoSessaoEncerrada, "sessao", "Uma sessão foi encerrada ou um aparelho foi bloqueado. Sem o nome do aparelho nem o motivo.", "id (da pessoa), acao"),
		def(CanalPrivacidadeDados, "canal_privacidade", "Um consumidor pediu, pelo canal de venda, os dados que a empresa armazena sobre ele (LGPD). A exportação fica pronta em Vendas online › Dados de consumidores para a empresa entregar. Sem dado pessoal na carga.", "id, canal, conta_id, loja_id, titulo, texto"),
		def(McpPedidoFalhou, "mcp_pedido", "Pedido aprovado, mas recusado pela regra do sistema na execução (nada foi salvo).", mcpPedido),
		def(PacoteContadorPronto, "pacote_contador", "Pacote do contador pronto para baixar (YT-05).", "id, titulo, detalhe, user_id, automatico"),
		def(PacoteContadorFalhou, "pacote_contador", "Pacote do contador que não pôde ser gerado ou enviado (YT-05).", "id, titulo, detalhe, user_id, automatico"),
		def(ExportacaoEmpresaPronta, "exportacao_empresa", "A exportação de todos os dados da empresa ficou pronta para baixar (EXP-01). É enviado apenas a quem solicitou e não pode ser assinado por webhook.", "id, titulo, detalhe, user_id"),
		def(ExportacaoEmpresaFalhou, "exportacao_empresa", "A exportação de todos os dados da empresa não pôde ser gerada (EXP-01). É enviado apenas a quem solicitou e não pode ser assinado por webhook.", "id, titulo, detalhe, user_id"),
		def(EntregaSaiu, "entrega", "A carga saiu para entrega (LX-07).", "id, numero, loja_id, entregador_id, paradas"),
		def(EntregaEntregue, "entrega", "Uma parada da carga foi entregue (LX-07).", "id, numero, loja_id, entregador_id, parada_id, pedido_id, numero_venda, recebeu_nome, valor_recebido"),
		def(EntregaNaoEntregue, "entrega", "Uma parada da carga não foi entregue (LX-07).", "id, numero, loja_id, entregador_id, parada_id, pedido_id, numero_venda, motivo, depois"),
		def(CanalPerguntaNova, "pergunta_canal", "Um comprador fez uma pergunta num anúncio de um canal de venda (CV-09). Sem o nome do comprador.", "id, conta_id, canal, loja_id, anuncio (título), texto (início da pergunta)"),
		def(EntradaXMLRecebida, "entrada_xml", "Um e-mail com XMLs de compras chegou pelo endereço da empresa (CON-10): importado, parcial, com erro ou aguardando confirmação. Sem o corpo do e-mail.", "id, estado (importada, parcial, erro ou aguardando_confirmacao), remetente (mascarado), arquivos, importadas, duplicadas, erros, nao_suportados, loja_id"),
		def(PedidoParado, "pedido", "Venda aprovada que segue sem lançar o financeiro há mais dias do que a empresa aceita (NOT-02; por tempo: uma vez por venda).", "id, numero_venda, loja_id, cliente_id, total, data_venda, dias"),
		def(MetaEmRisco, "meta_venda", "A projeção do mês de uma loja ficou abaixo de 80% da meta (NOT-02; por tempo: no máximo uma vez por semana e meta).", "id (da meta), loja_id, mes, meta, realizado, projecao, pct"),
		def(CreditoEstourado, "pessoa", "Uma venda excedeu o limite de crédito do cliente (liberada pelo cadastro do cliente ou pelo código de gerente; NOT-02). Uma vez por venda.", "id (do cliente), pedido_id, loja_id, limite, esta_venda, liberado_por"),
		def(LoteVencendo, "item_lote", "Lote com saldo perto do vencimento: avisa com 30, 15 e 7 dias (LOT-01; por tempo: uma vez por marco, lote e loja).", "id (do lote), loja_id, item_id, validade, dias, saldo"),
		def(LoteVencido, "item_lote", "Lote que venceu e ainda tem saldo (LOT-01; por tempo: uma vez por lote e loja).", "id (do lote), loja_id, item_id, validade, dias (negativo: dias de atraso), saldo"),
		def(CustoSubiu, "loja", "Compras recebidas no dia anterior registraram custo acima do custo registrado da loja (NOT-03; por tempo: uma vez por loja e dia). Sem custos em R$.", "id (da loja), loja_id, dia, produtos (quantos), item_id e produto (o de maior aumento), alta_pct (a dele)"),
		def(PromocaoEmailPausada, "promocao_email", "Envio de promoção pausado pelo provedor.", "nome, motivo"),
		def(WebhookDesligado, "webhook", "O sistema desativou um webhook depois de muitas falhas seguidas (W-03). Não pode ser assinado por webhook.", "id, nome, motivo, falhas_seguidas"),
		def(IntegracaoReconectar, "integracao", "Um canal de venda ou uma integração recusou o acesso e precisa ser conectado novamente. Não pode ser assinado por webhook.", "id, nome, origem (canal ou integracao)"),
	}
	m := make(map[string]TipoEvento, len(defs))
	for _, d := range defs {
		m[d.Tipo] = d
	}
	return m
}()

// Catalogo devolve todos os tipos publicados, em ordem alfabética.
func Catalogo() []TipoEvento {
	out := make([]TipoEvento, 0, len(catalogo))
	for _, d := range catalogo {
		out = append(out, d)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Tipo < out[j].Tipo })
	return out
}

// Definir devolve a definição de um tipo.
func Definir(tipo string) (TipoEvento, bool) { d, ok := catalogo[tipo]; return d, ok }
