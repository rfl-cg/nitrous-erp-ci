// Package notificacoes é o sino do ERP (W-02): o consumidor «sino» do despachante de eventos (W-01) transforma
// eventos em avisos por usuário (quem tem a permissão e acessa a loja), e a API lista, conta e marca como lidos os
// avisos de quem está logado. Plano e decisões: docs/modulos/eventos-webhooks.md (W-02) e PENDENCIAS.md.
package notificacoes

import (
	"context"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/authctx"
)

// Categorias (filtro da lista e cor do aviso) e importâncias.
const (
	CatFiscal      = "fiscal"
	CatEstoque     = "estoque"
	CatFinanceiro  = "financeiro"
	CatCompras     = "compras"
	CatVendas      = "vendas"
	CatSistema     = "sistema"
	CatAgenda      = "agenda"
	CatComunicados = "comunicados"

	ImpCritica  = "critica"
	ImpAtencao  = "atencao"
	ImpInfo     = "info"
	DiasGuarda  = 90 // quanto tempo um aviso fica guardado
	maxTitulo   = 200
	maxTexto    = 500
	maxCritMais = 100 // o selo do sino conta até aqui (a tela mostra 99+)
)

// TipoAviso é um tipo de aviso: o que a pessoa liga ou desliga nas preferências. Um aviso pode nascer de mais de um tipo
// de evento (nota rejeitada e nota denegada, por exemplo).
type TipoAviso struct {
	Chave       string `json:"chave"`
	Nome        string `json:"nome"`
	Descricao   string `json:"descricao"`
	Grupo       string `json:"grupo" doc:"Seção da tela de preferências"`
	Categoria   string `json:"categoria" enum:"fiscal,estoque,financeiro,compras,vendas,sistema,agenda,comunicados"`
	Importancia string `json:"importancia" enum:"critica,atencao,info"`
	Critico     bool   `json:"critico" doc:"Aviso crítico: o sino não pode ser desativado"`
	// Permissao: quem vê o aviso (alternativas separadas por «|»). É conferida na hora de avisar e de novo na hora de ler.
	Permissao string `json:"-"`
}

// Os tipos de aviso, na ordem da tela de preferências.
const (
	NotaRejeitada      = "nota_rejeitada"
	CertificadoVence   = "certificado_vencendo"
	NotaCompraRecebida = "nota_compra_recebida"
	ContaVencendo      = "conta_vencendo"
	ContaVencida       = "conta_vencida"
	BoletoPago         = "boleto_pago"
	ChequeBomPara      = "cheque_bom_para"
	EstoqueMinimo      = "estoque_minimo"
	ContagemCiclica    = "contagem_ciclica"
	Devolucao          = "devolucao_registrada"
	OrcamentoParado    = "orcamento_parado"
	AprovacaoPedida    = "aprovacao_pedida"
	AprovacaoDecidida  = "aprovacao_decidida"
	McpPedida          = "mcp_aprovacao_pedida"
	McpDecidida        = "mcp_aprovacao_decidida"
	CompraAtrasada     = "compra_atrasada"
	ValeVencendo       = "vale_vencendo"
)

const PromocaoPausada = "promocao_pausada"

// Avisos de acompanhamento de vendas (NOT-02), de estoque (LOT-01) e de custo (NOT-03): nascem da rotina diária de platform/eventos
// (e o do limite de crédito, da venda que o passa). Os de vendas e o de custo vêm desligados no sino até a pessoa ligar (padraoDesligado).
const (
	PedidoParado     = "pedido_parado"
	MetaEmRisco      = "meta_em_risco"
	CreditoEstourado = "credito_estourado"
	LoteVencendo     = "lote_vencendo"
	LoteVencido      = "lote_vencido"
	CustoSubiu       = "custo_subiu"
)

// permLotes é a permissão de ver lotes (a mesma de Estoque › Lotes).
const permLotes = "estoque.movimentacoes.ver|relatorios.estoque.ver|estoque.ajustes.ver"

// padraoDesligado são os tipos que a pessoa precisa ligar: sem escolha gravada, o sino não os recebe.
var padraoDesligado = map[string]bool{PedidoParado: true, MetaEmRisco: true, CreditoEstourado: true, CustoSubiu: true}

// sinoPadrao é o valor do sino para quem nunca escolheu.
func sinoPadrao(chave string) bool { return !padraoDesligado[chave] }

// CanalPergunta (CV-09): um comprador fez uma pergunta num anúncio de um canal de venda.
const CanalPergunta = "canal_pergunta"

// ListaEspera (EST-08): o produto de uma lista de espera chegou. Nasce do motor de tempo (estoque.RodarEspera), não de um evento; só o vendedor da anotação o recebe.
const ListaEspera = "lista_espera_chegou"

// TransferenciaChegando (EST-09): uma transferência saiu da origem e está em trânsito para a loja de destino. Nasce de estoque.CriarTransferencia
// (empresa com transferência em dois passos); some do sino (marcada como lida) quando a transferência é recebida ou cancelada.
const TransferenciaChegando = "transferencia_chegando"

// TesteTerminando (EMP-04): o período de teste da empresa está acabando ou acabou. Quem administra a empresa (config.grupos) o recebe;
// crítico: o sino não se desliga. O banner da tela e a página «Plano» mostram o mesmo fato.
const TesteTerminando = "teste_terminando"

// Mensalidade (SAAS-06): cobrança do próprio Nitrous (a vencer, vencida, paga, somente consulta e reativada). Crítico: o sino não se desliga.
const Mensalidade = "mensalidade"

// EntradaXML (CON-10): um e-mail com XMLs de compras chegou pelo endereço da empresa.
const EntradaXML = "entrada_xml"

// WebhookDesligado (W-03): o sistema desligou um webhook depois de muitas falhas. Só chega a quem administra os webhooks
// (config.webhooks em todas as lojas), porque só essa pessoa consegue religar.
const WebhookDesligado = "webhook_desligado"

// IntegracaoReconectar: um canal de venda ou uma integração recusou o acesso e parou até alguém conectar a conta de novo.
const IntegracaoReconectar = "integracao_reconectar"

// PropostaVista (CRM-G12): o cliente abriu o link do orçamento pela primeira vez; só chega a quem fez ou é o vendedor da proposta.
const PropostaVista = "proposta_vista"

// AgendaLembrete é o lembrete de um item da Agenda (AG-05): o agendador de lembretes grava o aviso na hora marcada.
const AgendaLembrete = "agenda_lembrete"

// AgendaConvite e AgendaResposta (AG-08): uma pessoa atribuiu uma tarefa ou convidou para um compromisso; e a resposta (aceitou ou recusou) volta a quem pediu.
const (
	AgendaConvite  = "agenda_convite"
	AgendaResposta = "agenda_resposta"
)

// ResumoDiario (IA-03): o resumo diário inteligente no sino. Nasce do pacote iaresumo, não de um evento; só quem usa o Assistente de IA o recebe.
const ResumoDiario = "resumo_diario"

// RelatorioAgendado (REL-01): avisa que um envio agendado de relatório foi pausado (quem agendou perdeu o acesso). Nasce do pacote
// relatorios/agendados, não de um evento.
const RelatorioAgendado = "relatorio_agendado"

// ConversaAtendente (CH-IA): a IA passou uma conversa do WhatsApp para uma pessoa. Nasce do pacote atendimentoia, não de um evento.
const ConversaAtendente = "conversa_atendente"

// ArquivosConversas (L5): o espaço dos arquivos que os clientes mandam está acabando, ou um número passou do limite do dia. Nasce do
// pacote mensageria, não de um evento.
const ArquivosConversas = "conversa_arquivos"

// SegurancaAlerta (S-09): alerta de segurança para quem administra a empresa; crítico, o sino não se desliga.
const SegurancaAlerta = "seguranca_alerta"

// IntegracaoSugerida (INT-00): sugestão de integração enviada por uma empresa. Só chega a quem administra o PRODUTO (lista
// NITROUS_ADMIN_PRODUTO_EMAILS); o aviso nasce na função app_integracoes_avisar_admin, não de um evento. Não é um tipo do
// catálogo (a tela de preferências não o oferece): visiveis só o inclui para quem tem integracoes.ver, e a linha só existe
// para quem está na lista.
const IntegracaoSugerida = "integracao_sugerida"

// CanalPrivacidade (CON-04): um consumidor pediu, pelo canal de venda, os dados que a empresa guarda dele (LGPD); a empresa precisa entregá-los.
const CanalPrivacidade = "canal_privacidade"

// EmailEnvioFalhou (CON-09): o envio pela conta Gmail/Outlook da empresa falhou (autorização revogada, limite diário, provedor fora).
// Nasce do pacote emailoauth, direto no sino, no máximo uma vez por causa a cada 6 horas.
const EmailEnvioFalhou = "email_envio_falhou"

// SatisfacaoBaixa (NPS-01): um cliente respondeu a pesquisa de satisfação pós-venda com nota de 0 a 6.
const SatisfacaoBaixa = "satisfacao_baixa"

// ComunicadoAviso (LX-12): comunicado do escritório para a equipe. Nasce do pacote comunicados (não de um evento), com o id do
// comunicado no lugar do id do evento. Qualquer pessoa da empresa o recebe (sem permissão) e ele é crítico: o sino não se desliga,
// porque o gestor precisa saber que o comunicado chegou. O push, esse, é por aparelho e por categoria («comunicados»).
const ComunicadoAviso = "comunicado"

// PacoteContador avisa que o pacote do contador ficou pronto ou falhou (YT-05).
const PacoteContador = "pacote_contador"

// PendenciaContador (CT-09): o contador abriu, respondeu, anexou um arquivo ou deu baixa numa pendência. Nasce no service da
// contabilidade, por AvisarEmpresaTx; o e-mail da pendência já sai de lá.
const PendenciaContador = "pendencia_contador"

// ExportacaoEmpresa avisa quem pediu que a exportação de todos os dados da empresa ficou pronta (ou falhou) (EXP-01). Só administradores.
const ExportacaoEmpresa = "exportacao_empresa"

// ConsultaNotasFalhando e ConsultaNotasVoltou (FIS-04): a consulta agendada das notas de compras falhou em 3 rodadas seguidas numa loja (um só
// aviso enquanto durar) e voltou ao normal. Nascem do job da consulta (fiscal/notas), por AvisarLojaTx, não de um evento. Não são críticos.
const (
	ConsultaNotasFalhando = "consulta_notas_falhando"
	ConsultaNotasVoltou   = "consulta_notas_voltou"
)

var avisos = []TipoAviso{
	{ExportacaoEmpresa, "Exportação dos dados da empresa", "Ficou pronta para baixar (vale por 7 dias) ou não pôde ser gerada. Só chega a quem pediu", "Sistema", CatSistema, ImpAtencao, true, "*"},
	{ComunicadoAviso, "Comunicado da empresa", "Comunicados do escritório para a equipe. Os que pedem confirmação ficam em destaque até você confirmar a leitura", "Sistema", CatComunicados, ImpAtencao, true, ""},
	{Mencao, "Citação em anotação", "Alguém citou você com @ numa anotação de venda, orçamento ou conta", "Sistema", CatSistema, ImpInfo, false, permMencao},
	{TesteTerminando, "Período de teste", "7, 3 e 1 dia antes do fim do teste e quando ele termina; depois do fim a empresa apenas consulta", "Sistema", CatSistema, ImpCritica, true, "config.grupos"},
	{Mensalidade, "Mensalidade do Nitrous ERP", "Vencimento, atraso, pagamento confirmado e mudança de acesso da mensalidade", "Sistema", CatSistema, ImpCritica, true, "config.empresa"},
	{ConsultaNotasFalhando, "Falha na consulta de notas de compras", "A consulta automática da SEFAZ falhou 3 vezes seguidas numa loja (certificado, consumo indevido ou rede). Avisa uma vez e novamente quando for restabelecida", "Fiscal", CatFiscal, ImpAtencao, false, "fiscal.notas.ver"},
	{ConsultaNotasVoltou, "Consulta de notas de compras restabelecida", "A consulta automática foi restabelecida após um aviso de falha", "Fiscal", CatFiscal, ImpInfo, false, "fiscal.notas.ver"},
	{AgendaConvite, "Tarefa atribuída ou convite da agenda", "Alguém atribuiu uma tarefa a você ou convidou você para um compromisso", "Agenda", CatAgenda, ImpInfo, false, "agenda.ver"},
	{AgendaResposta, "Resposta a convite da agenda", "A pessoa aceitou ou recusou a tarefa ou o convite que você fez", "Agenda", CatAgenda, ImpInfo, false, "agenda.ver"},
	{AgendaLembrete, "Lembrete da agenda", "Compromisso, tarefa ou retorno no horário marcado", "Agenda", CatAgenda, ImpInfo, false, "agenda.ver"},
	{SegurancaAlerta, "Alerta de segurança", "Tentativa de invasão, aparelho novo de administrador e mudanças de acesso. Quais alertas a empresa recebe fica em Configurações › Segurança", "Sistema", CatSistema, ImpCritica, true, "config.grupos"},
	{CanalPrivacidade, "Pedido de dados de consumidor (LGPD)", "Um consumidor solicitou, pelo canal de venda, os dados que a empresa mantém sobre ele: a empresa precisa entregá-los", "Sistema", CatSistema, ImpCritica, true, "canais.configurar"},
	{PacoteContador, "Pacote do contador", "Ficou pronto para baixar ou o envio ao contador falhou", "Fiscal", CatFiscal, ImpAtencao, false, "fiscal.pacote_contador"},
	{PendenciaContador, "Pendência do contador", "O contador abriu, respondeu, anexou um arquivo ou deu baixa numa pendência", "Fiscal", CatFiscal, ImpAtencao, false, "config.contabilidade"},
	{EmailEnvioFalhou, "Envio de e-mails pelo Gmail ou Outlook falhou", "A conta conectada foi revogada ou atingiu o limite de envio. Os e-mails não são enviados automaticamente por outro servidor", "Sistema", CatSistema, ImpCritica, false, "integracoes.configurar"},
	{ResumoDiario, "Resumo diário", "O que pede atenção hoje: contas, estoque, notas e vendas. Horário e assuntos ficam em Configurações › Resumo diário", "Sistema", CatSistema, ImpInfo, false, "ia.usar"},
	{CanalPergunta, "Pergunta num canal de venda", "Um comprador enviou uma pergunta em um anúncio do Mercado Livre ou da Shopee", "Estoque e vendas", CatVendas, ImpAtencao, false, "canais.perguntas.ver"},
	{RelatorioAgendado, "Envio de relatório pausado", "Um relatório que você agendou deixou de ser enviado, por exemplo porque você perdeu o acesso a ele", "Sistema", CatSistema, ImpAtencao, false, "relatorios.cadastros.ver|relatorios.vendas.ver|relatorios.estoque.ver|relatorios.financeiro.ver|relatorios.fiscal.ver|relatorios.personalizados.editar|financeiro.relatorios.ver"},
	{EntradaXML, "XML de compras por e-mail", "Um e-mail encaminhado ao endereço da empresa foi importado, apresentou erro ou aguarda sua confirmação", "Fiscal", CatCompras, ImpInfo, false, "fiscal.compras.ver"},
	{SatisfacaoBaixa, "Nota baixa na pesquisa de satisfação", "Um cliente deu nota de 0 a 6 depois da compra (e o comentário)", "Estoque e vendas", CatVendas, ImpAtencao, false, "config.satisfacao|relatorios.vendas.ver"},
	{WebhookDesligado, "Webhook desativado", "O sistema desativou um webhook após muitas falhas seguidas e cancelou as entregas pendentes", "Sistema", CatSistema, ImpAtencao, false, "config.webhooks"},
	{IntegracaoReconectar, "Conta conectada parou", "Um canal de venda ou uma integração recusou o acesso e é retomada somente após reconectar a conta", "Sistema", CatSistema, ImpAtencao, false, "canais.configurar|integracoes.configurar"},
	{PromocaoPausada, "Promoção pausada", "O provedor suspendeu o envio de uma promoção", "Sistema", CatSistema, ImpAtencao, false, "marketing.promocoes.enviar"},
	{NotaRejeitada, "Nota rejeitada ou denegada", "NF-e, NFC-e e NFS-e", "Fiscal", CatFiscal, ImpCritica, true, "fiscal.notas.ver|fiscal.nfse.ver"},
	{CertificadoVence, "Certificado vencendo", "30, 15, 7 e 1 dia antes", "Fiscal", CatFiscal, ImpCritica, true, "fiscal.certificado.ver"},
	{NotaCompraRecebida, "Nota de compra recebida", "Recebida pela consulta automática da SEFAZ ou pelo XML", "Fiscal", CatCompras, ImpInfo, false, "fiscal.compras.ver"},
	{ContaVencendo, "Conta vencendo", "Todos os dias às 08:00, só o que vence em até 3 dias", "Financeiro", CatFinanceiro, ImpAtencao, false, "financeiro.pagar.ver|financeiro.receber.ver"},
	{CompraAtrasada, "Compra atrasada", "Previsão de entrega vencida com mercadoria pendente de recebimento: no dia seguinte e a cada 7 dias. Nada é enviado ao fornecedor", "Estoque e vendas", CatCompras, ImpAtencao, false, "estoque.compras.ver"},
	{ContaVencida, "Conta vencida", "Uma vez, no dia seguinte ao vencimento", "Financeiro", CatFinanceiro, ImpAtencao, false, "financeiro.pagar.ver|financeiro.receber.ver"},
	{ChequeBomPara, "Cheque para depositar", "No dia do «bom para» de um cheque recebido que ainda está na carteira", "Financeiro", CatFinanceiro, ImpAtencao, false, "financeiro.cheques.ver"},
	{BoletoPago, "Boleto pago", "Retorno bancário liquidou", "Financeiro", CatFinanceiro, ImpInfo, false, "financeiro.boletos.ver"},
	{TransferenciaChegando, "Transferência em trânsito", "Uma transferência saiu de outra loja e está em trânsito para a sua; confira e registre o recebimento quando a mercadoria for entregue", "Estoque e vendas", CatEstoque, ImpInfo, false, "estoque.transferencias.ver"},
	{ListaEspera, "Produto da lista de espera disponível", "O saldo da loja passou a atender a espera do cliente; avise o cliente", "Estoque e vendas", CatEstoque, ImpAtencao, false, "estoque.movimentacoes.ver|vendas.orcamentos.ver|vendas.vendas.ver"},
	{LoteVencendo, "Lote vencendo", "30, 15 e 7 dias antes da validade, uma vez por marco e por lote com saldo", "Estoque e vendas", CatEstoque, ImpAtencao, false, permLotes},
	{LoteVencido, "Lote vencido com saldo", "Uma vez, depois da validade, se o lote ainda tem saldo", "Estoque e vendas", CatEstoque, ImpAtencao, false, permLotes},
	{CustoSubiu, "Custo que subiu", "Compras do dia anterior que trouxeram o custo 5% ou mais acima do custo da loja; no máximo um aviso por loja e dia. Somente para quem vê custos. Desativado por padrão", "Estoque e vendas", CatEstoque, ImpAtencao, false, "relatorios.custos.ver"},
	{PedidoParado, "Venda aprovada parada", "Aprovada e sem lançar o financeiro há mais de 3 dias (o prazo fica em Vendas › Configurações de vendas). Desativado por padrão", "Estoque e vendas", CatVendas, ImpAtencao, false, "vendas.vendas.ver"},
	{MetaEmRisco, "Meta do mês em risco", "A projeção do mês de uma loja ficou abaixo de 80% da meta; no máximo uma vez por semana. Desativado por padrão", "Estoque e vendas", CatVendas, ImpAtencao, false, "vendas.metas.ver"},
	{CreditoEstourado, "Cliente acima do limite de crédito", "Uma venda liberada excedeu o limite do cliente. Desativado por padrão", "Estoque e vendas", CatVendas, ImpAtencao, false, "cadastros.clientes.ver"},
	{EstoqueMinimo, "Estoque abaixo do mínimo", "Uma vez por cruzamento, por loja", "Estoque e vendas", CatEstoque, ImpAtencao, false, "itens.produtos.ver"},
	{ContagemCiclica, "Contagem cíclica sugerida", "Uma vez por semana e por loja com a contagem cíclica ativada", "Estoque e vendas", CatEstoque, ImpInfo, false, "estoque.contagens.gerir"},
	{OrcamentoParado, "Orçamento para retomar", "Orçamento seu sem resposta há dias ou perto da validade. A rotina é ativada em Vendas › Configurações de vendas › Configurações; nada é enviado ao cliente", "Estoque e vendas", CatVendas, ImpInfo, false, "vendas.orcamentos.ver"},
	{ConversaAtendente, "Conversa precisa de atendente", "A IA do WhatsApp passou uma conversa para uma pessoa: reclamação, negociação, pagamento ou dúvida que ela não soube responder", "Estoque e vendas", CatVendas, ImpAtencao, false, "conversas.responder"},
	{ArquivosConversas, "Arquivos das conversas", "O espaço dos arquivos que os clientes mandam pelo WhatsApp está acabando, ou um número excedeu o limite diário", "Estoque e vendas", CatVendas, ImpAtencao, false, "conversas.responder"},
	{PropostaVista, "Cliente abriu a proposta", "A primeira vez que o cliente abre o link de um orçamento seu (se o rastreio do link estiver ativado)", "Estoque e vendas", CatVendas, ImpInfo, false, "vendas.orcamentos.ver"},
	{Devolucao, "Devolução registrada", "Troca ou devolução de venda", "Estoque e vendas", CatVendas, ImpInfo, false, "vendas.devolucoes.ver"},
	{ValeVencendo, "Vale-compra vencendo", "Vales com saldo que vencem em até 7 dias, uma vez por vale. Só para quem pode prorrogar o vale", "Estoque e vendas", CatVendas, ImpAtencao, false, "vendas.vales.editar"},
	{AprovacaoPedida, "Aprovação pedida", "Compra, pagamento ou venda acima da alçada aguardando o aprovador", "Aprovações", CatCompras, ImpAtencao, false, "alcada.aprovar"},
	{AprovacaoDecidida, "Aprovação decidida", "Resposta ao pedido de aprovação que você fez", "Aprovações", CatCompras, ImpInfo, false, "alcada.ver|alcada.solicitar|alcada.aprovar"},
	{McpPedida, "Agente de IA pede aprovação", "Um agente (MCP) solicita salvar dados e aguarda aprovação", "Aprovações", CatSistema, ImpAtencao, false, "mcp.aprovar"},
	{McpDecidida, "Pedido do agente decidido", "Aprovado, rejeitado, expirado ou recusado na execução: o que o agente que você conectou pediu", "Aprovações", CatSistema, ImpInfo, false, "config.chaves_api|mcp.aprovacoes.ver|mcp.aprovar"},
}

// Avisos devolve o catálogo de tipos de aviso.
func Avisos() []TipoAviso { return slices.Clone(avisos) }

func aviso(chave string) (TipoAviso, bool) {
	for _, a := range avisos {
		if a.Chave == chave {
			return a, true
		}
	}
	return TipoAviso{}, false
}

// pode diz se as permissões do principal liberam alguma das alternativas de perm («a|b»).
func pode(p authctx.Principal, perm string) bool {
	if perm == "" {
		return true // aviso de todas as pessoas da empresa (comunicado)
	}
	for i := 0; i < len(perm); {
		j := i
		for j < len(perm) && perm[j] != '|' {
			j++
		}
		if p.Can(perm[i:j]) {
			return true
		}
		i = j + 1
	}
	return false
}

// classeDoAviso: os avisos cujo título ou texto é um dado de campo sensível (PERM-17) só chegam a quem vê o campo.
var classeDoAviso = map[string]string{CustoSubiu: acesso.ClasseCusto, CreditoEstourado: acesso.ClasseCredito}

// veCampo diz se o principal vê o campo que o texto do aviso traz.
func veCampo(p authctx.Principal, chave string) bool {
	c := classeDoAviso[chave]
	return c == "" || acesso.ModoCampoDe(p, c) == acesso.CampoVer
}

// alcanca diz se o aviso chega a uma pessoa fora da sessão dela (p vem de acesso.PrincipalDaPessoa): a ação e, nos avisos de
// classeDoAviso, o campo. As restrições de campo só são lidas para esses avisos.
func alcanca(ctx context.Context, tx pgx.Tx, p authctx.Principal, chave, perm string) (bool, error) {
	if !pode(p, perm) {
		return false, nil
	}
	if classeDoAviso[chave] == "" {
		return true, nil
	}
	var err error
	p.Campos, err = acesso.CamposDaPessoa(ctx, tx, p, p.UserID, time.Now())
	return err == nil && veCampo(p, chave), err
}

// visiveis são os tipos de aviso que o principal pode ver.
func visiveis(p authctx.Principal) []string {
	out := []string{}
	for _, a := range avisos {
		if pode(p, a.Permissao) && veCampo(p, a.Chave) {
			out = append(out, a.Chave)
		}
	}
	if pode(p, "integracoes.ver") {
		out = append(out, IntegracaoSugerida)
	}
	return out
}
