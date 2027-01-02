// Package perms é o catálogo de permissões e a checagem usada pelos services (vale para API e MCP).
package perms

import (
	"context"
	"log/slog"
	"slices"
	"strings"
	"sync/atomic"

	"github.com/google/uuid"

	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/authctx"
)

type ModuloPermissoes struct {
	Modulo string      `json:"modulo"`
	Itens  []Permissao `json:"itens"`
}
type Permissao struct {
	Chave string `json:"chave"`
	Nome  string `json:"nome"`
}

func acoes(prefixo, nome string, extras ...string) []Permissao {
	it := []Permissao{
		{prefixo + ".ver", "Ver " + nome},
		{prefixo + ".criar", "Criar " + nome},
		{prefixo + ".editar", "Editar " + nome},
		{prefixo + ".excluir", "Excluir " + nome},
	}
	for _, e := range extras {
		if e == "exportar" {
			it = append(it, Permissao{prefixo + ".imprimir", "Imprimir " + nome})
		}
		it = append(it, Permissao{prefixo + "." + e, map[string]string{"importar": "Importar ", "exportar": "Exportar "}[e] + nome})
	}
	return it
}

var Catalogo = []ModuloPermissoes{
	{"Cadastros", concat(
		acoes("cadastros.clientes", "clientes", "importar", "exportar"),
		acoes("cadastros.fornecedores", "fornecedores", "importar", "exportar"),
		acoes("cadastros.transportadoras", "transportadoras", "exportar"),
		acoes("cadastros.funcionarios", "funcionários"),
		acoes("cadastros.auxiliares", "opções auxiliares"),
		[]Permissao{{"cadastros.mesclar", "Mesclar cadastros duplicados (une dois cadastros em um; não pode ser desfeito)"}},
		[]Permissao{
			{"cadastros.carteira.ver", "Ver a carteira e os territórios: regiões, fila de clientes sem vendedor e histórico de transferências"},
			{"cadastros.carteira.editar", "Criar, editar e excluir regiões da carteira (cidade, bairro ou faixa de CEP, com o vendedor de cada uma)"},
			{"cadastros.carteira.transferir", "Transferir a carteira de um vendedor para outro (transfere as oportunidades abertas e a parte da meta do mês; a comissão dos pedidos feitos permanece com quem vendeu)"},
		},
		[]Permissao{{"cadastros.privacidade", "Privacidade (LGPD): relatório de dados do titular e anonimização de cadastro (não pode ser desfeito)"}},
	)},
	{"Itens", concat(
		acoes("itens.produtos", "produtos", "importar", "exportar"),
		acoes("itens.servicos", "serviços", "importar", "exportar"),
		acoes("itens.auxiliares", "opções auxiliares de itens"),
		acoes("itens.promocoes", "promoções e cupons de venda"),
	)},
	{"Estoque", concat(
		[]Permissao{{"estoque.movimentacoes.ver", "Ver movimentações de estoque"}},
		[]Permissao{{"estoque.ajustes.ver", "Ver ajustes de estoque"}, {"estoque.ajustes.criar", "Fazer ajustes de estoque"}, {"estoque.ajustes.zerar", "Zerar o estoque da loja"}},
		[]Permissao{{"estoque.transferencias.ver", "Ver transferências"}, {"estoque.transferencias.criar", "Transferir estoque entre lojas"}},
		acoes("estoque.cotacoes", "cotações", "exportar"),
		acoes("estoque.compras", "compras", "importar", "exportar"),
		[]Permissao{{"estoque.compras.devolver", "Devolver mercadoria de uma compra ao fornecedor"}},
		[]Permissao{{"estoque.custo.reavaliar", "Reavaliar o custo médio de um produto numa loja (com motivo)"}},
		[]Permissao{
			{"estoque.contagens.ver", "Ver as contagens de estoque e a proposta de ajuste (com o saldo do sistema)"},
			{"estoque.contagens.contar", "Contar estoque com o leitor (contagem cega: não vê o saldo do sistema)"},
			{"estoque.contagens.gerir", "Abrir, recontar, fechar, cancelar e desfazer contagens de estoque"},
			{"estoque.contagens.aprovar", "Aprovar divergências elevadas de uma contagem de estoque (somente usuário conectado)"},
		},
		acoes("estoque.auxiliares", "opções auxiliares de estoque"),
	)},
	{"Vendas", concat(
		acoes("vendas.orcamentos", "orçamentos", "importar", "exportar"),
		acoes("vendas.vendas", "vendas", "importar", "exportar"),
		[]Permissao{{"vendas.devolucoes.ver", "Ver trocas e devoluções"}, {"vendas.devolucoes.criar", "Registrar trocas e devoluções"}},
		[]Permissao{{"vendas.vendas.abaixo_custo", "Vender abaixo do custo sem o código de gerente (quando a empresa bloqueia)"}},
		[]Permissao{{"vendas.vales.ver", "Ver vale-compras"}, {"vendas.vales.criar", "Emitir vale-compras"}, {"vendas.vales.editar", "Cancelar e prorrogar vale-compras"}},
		[]Permissao{{"vendas.flex.ver", "Ver o saldo flex e o extrato de todos os vendedores (cada um vê o próprio)"}, {"vendas.flex.gerir", "Ativar o saldo flex, definir a verba e ajustar o saldo dos vendedores (somente usuário conectado)"}, {"vendas.comissoes.ver", "Ver o relatório de comissões (só a própria comissão)"}, {"vendas.comissoes.todos", "Ver as comissões de todos os vendedores"}, {"vendas.comissoes.fechar", "Fechar as comissões de um período (gera a conta a pagar de cada vendedor) e desfazer o fechamento"}},
		[]Permissao{{"vendas.metas.ver", "Ver as metas de venda e o progresso (sem «Ver comissões de todos» nem «Editar metas», apenas as metas do próprio funcionário)"}, {"vendas.metas.editar", "Cadastrar e editar as metas de venda"}},
		[]Permissao{{"vendas.entregas.ver", "Ver as entregas (cargas, paradas e provas)"}, {"vendas.entregas.criar", "Montar a carga de entrega e separar os itens"}, {"vendas.entregas.editar", "Entregar: registrar chegada, entrega, falha e recebimento na porta (só nas próprias cargas)"}, {"vendas.entregas.excluir", "Cancelar cargas, desfazer entregas e operar cargas de outro entregador"}, {"vendas.entregas.veiculos", "Cadastrar, editar e remover os veículos das entregas (sem as outras opções auxiliares de Vendas)"}, {"vendas.entregas.avisos", "Ativar e editar os avisos ao cliente das entregas (sem as outras opções auxiliares de Vendas)"}},
		acoes("vendas.auxiliares", "opções auxiliares de vendas"),
	)},
	{"Agenda", []Permissao{
		{"agenda.ver", "Usar a própria agenda: ver os itens e as camadas do sistema que o grupo permite"},
		{"agenda.editar", "Criar, editar, concluir e excluir os próprios compromissos, tarefas, lembretes e retornos"},
		{"agenda.equipe.ver", "Ver a agenda das outras pessoas (item privado aparece como «Ocupado»)"},
		{"agenda.atribuir", "Atribuir tarefa e convidar pessoas da empresa para um compromisso"},
	}},
	{"Comunicados", []Permissao{
		{"comunicados.ver_todos", "Ver os comunicados publicados e quem já leu e confirmou"},
		{"comunicados.publicar", "Publicar e arquivar comunicados para a equipe (receber comunicados não exige permissão)"},
	}},
	{"Prospecção", []Permissao{
		{"prospeccao.ver", "Ver a prospecção coletiva nas lojas da empresa"},
		{"prospeccao.editar", "Cadastrar prospecção, registrar visitas e marcar sem interesse"},
	}},
	{"Rotas de visita", []Permissao{
		{"rotas.visitar", "Fazer a própria rota de visitas e o check-in por GPS (Modo vendedor)"},
		{"rotas.ver", "Ver as rotas de visita, o cumprimento e as visitas contestadas de todos os vendedores"},
		{"rotas.editar", "Montar rotas de visita, marcar o ponto dos clientes, definir o raio e decidir as visitas contestadas"},
	}},
	{"Financeiro", concat(
		acoes("financeiro.pagar", "contas a pagar", "exportar"),
		acoes("financeiro.receber", "contas a receber", "exportar"),
		[]Permissao{{"financeiro.baixar", "Dar baixa e estornar baixas de lançamentos"}, {"financeiro.relatorios.ver", "Ver a DRE gerencial e o fluxo de caixa"}},
		[]Permissao{{"financeiro.orcamento.ver", "Ver o orçamento de despesas e o relatório Orçado e realizado"}, {"financeiro.orcamento.editar", "Definir o orçamento de despesas por categoria, mês e loja"}, {"financeiro.orcamento.excecao", "Lançar conta a pagar que estoura um orçamento em «parar», informando o motivo"}},
		acoes("financeiro.auxiliares", "opções auxiliares do financeiro"),
		acoes("financeiro.boletos", "boletos bancários", "importar", "exportar"), // exportar = remessa, importar = retorno
		acoes("financeiro.cheques", "cheques recebidos"),                         // editar = depositar, compensar, devolver e repassar (também exige financeiro.baixar)
		[]Permissao{{"financeiro.bancos.api.ver", "Ver a conexão das contas bancárias com o banco por API (sem credenciais)"}, {"financeiro.bancos.api.configurar", "Conectar contas bancárias ao banco por API: enviar credenciais e certificado, testar e registrar o aviso de pagamentos"}},
	)},
	{"Fiscal", concat(
		acoes("fiscal.notas", "notas fiscais (NF-e e NFC-e)", "exportar"),
		acoes("fiscal.compras", "notas de compras", "importar"),
		acoes("fiscal.nfse", "notas de serviços (NFS-e)", "exportar"),
		[]Permissao{{"fiscal.nfse.emitir", "Emitir, consultar e cancelar NFS-e"}},
		acoes("fiscal.auxiliares", "opções auxiliares do fiscal (naturezas, tributações e configurações)"),
		[]Permissao{{"fiscal.notas.emitir", "Emitir notas fiscais na SEFAZ e enviar cartas de correção"}, {"fiscal.notas.cancelar", "Cancelar notas fiscais e inutilizar numeração"}},
		[]Permissao{{"fiscal.mdfe.ver", "Ver os MDF-e (manifestos de carga) e os veículos do manifesto"}, {"fiscal.mdfe.emitir", "Emitir, consultar e encerrar MDF-e, incluir condutor e cadastrar veículos do manifesto"}, {"fiscal.mdfe.cancelar", "Cancelar MDF-e"}},
		[]Permissao{{"fiscal.certificado.ver", "Ver a situação do certificado digital"}, {"fiscal.certificado.editar", "Enviar e remover o certificado digital"}},
		[]Permissao{{"fiscal.pacote_contador", "Gerar, baixar e enviar o pacote do contador (XML das notas do mês) e ativar o envio automático"}, {"fiscal.pacote_contador.ver", "Ver o histórico do pacote do contador (sem gerar, baixar nem enviar)"}},
	)},
	{"Preços dos concorrentes", concat(
		acoes("precos.concorrentes", "preços dos concorrentes"),
		[]Permissao{{"precos.concorrentes.config", "Definir o teto diário de gasto de IA do monitor de preços"}},
	)},
	{"Marketing", []Permissao{
		{"marketing.campanhas.ver", "Ver campanhas de marketing"},
		{"marketing.campanhas.editar", "Editar campanhas de marketing"},
		{"marketing.promocoes.ver", "Ver promoções e públicos"},
		{"marketing.promocoes.editar", "Editar promoções e públicos"},
		{"marketing.promocoes.enviar", "Enviar promoções"},
		{"marketing.bloqueios.ver", "Ver descadastros e bloqueios de promoções"},
		{"marketing.bloqueios.editar", "Gerenciar bloqueios de promoções"},
		{"marketing.fidelidade.ver", "Ver o programa de pontos e o saldo e extrato de pontos dos clientes"},
		{"marketing.fidelidade.editar", "Ativar e ajustar o programa de pontos de cada loja"},
		{"marketing.fidelidade.resgatar", "Trocar pontos de fidelidade por vale-compra"},
	}},
	{"Relatórios", []Permissao{
		{"relatorios.cadastros.ver", "Ver os relatórios de cadastros"},
		{"relatorios.vendas.ver", "Ver os relatórios de vendas"},
		{"relatorios.estoque.ver", "Ver os relatórios de estoque"},
		{"relatorios.financeiro.ver", "Ver os relatórios financeiros"},
		{"relatorios.fiscal.ver", "Ver os relatórios fiscais"},
		{"relatorios.logs.ver", "Ver os logs do sistema (administrador)"},
		{"relatorios.custos.ver", "Ver custo, lucro e margem nos relatórios"},
		{"relatorios.personalizados.editar", "Criar, alterar e compartilhar relatórios personalizados (o dado segue as permissões da fonte)"},
	}},
	{"Inteligência artificial", []Permissao{
		{"ia.usar", "Usar o assistente de IA (perguntar e consultar)"},
		{"ia.agir", "Deixar o assistente de IA propor ações (criar conta, orçamento, cadastro…) para você confirmar"},
		{"ia.ver", "Ver o gasto de IA e as ações propostas (consulta feita por agentes MCP)"},
	}},
	{"Configurações", []Permissao{
		{"config.gerais", "Gerenciar configurações gerais"},
		{"visoes.compartilhar", "Compartilhar com a equipe as visões salvas das listas (filtros, colunas e ordem)"},
		{"config.lojas", "Gerenciar lojas"},
		{"config.empresa", "Gerenciar dados da empresa"},
		{"config.grupos", "Gerenciar grupos de acesso"},
		{"config.equipes", "Gerenciar as equipes: árvore, supervisores e integrantes (quem o usuário alcança no escopo «equipe»)"},
		{"config.equipes.ver", "Ver as equipes, os supervisores e os integrantes (consulta feita por agentes MCP)"},
		{"usuarios.sessoes", "Ver e encerrar as sessões e aparelhos de outros usuários da empresa (com motivo)"},
		{"config.avisos", "Gerenciar avisos por e-mail"},
		{"config.seguranca", "Ver os alertas de segurança e escolher quais a empresa recebe e quem os recebe"},
		{"config.registros.ver", "Consultar a central de registros da empresa"},
		{"config.chaves_api", "Gerenciar chaves de API (MCP)"},
		{"config.empresa", "Alterar a marca da empresa (logomarca)"},
		{"config.numeracoes", "Escolher como as lojas compartilham a numeração dos documentos"},
		{"config.email", "Configurar o servidor de e-mail (SMTP) da empresa"},
		{"config.eventos", "Ver os eventos do sistema e o estado das entregas"},
		{"config.webhooks", "Gerenciar os webhooks de saída (cadastro, segredo, histórico e reenvio)"},
		{"config.canais", "Configurar os canais de mensagem (WhatsApp e Telegram), o consentimento dos contatos e ver a fila de envio"},
		{"config.canais.ver", "Ver a fila de envio, os canais (sem credenciais) e o histórico de consentimento (consulta feita por agentes MCP)"},
		{"conversas.ver", "Ver a caixa de conversas dos canais de mensagem (WhatsApp dos clientes)"},
		{"conversas.responder", "Responder, marcar como lida, arquivar conversas dos canais de mensagem e excluir os arquivos recebidos"},
		{"config.cobranca", "Configurar multa, juros e a régua de cobrança das lojas"},
		{"config.satisfacao", "Configurar a pesquisa de satisfação pós-venda (NPS)"},
		{"config.ia", "Definir o teto diário de gasto com IA e ativar ou desativar o assistente"},
		{"config.fechamento", "Definir a data de fechamento de período (vendas, compras, financeiro e estoque)"},
		{"config.fechamento.excecao", "Liberar exceções ao fechamento de período"},
		{"config.contabilidade", "Convidar e gerenciar o contador (portal da Contabilidade): escopos, revogação e reabertura de período"},
		{"config.alcada", "Definir a alçada de compra e de pagamento (valor a partir do qual é preciso aprovação)"},
		{"alcada.ver", "Ver as aprovações de compra e de pagamento"},
		{"alcada.solicitar", "Pedir a aprovação de uma compra ou de um pagamento acima da alçada"},
		{"alcada.aprovar", "Aprovar ou rejeitar compras e pagamentos acima da alçada (somente usuário conectado)"},
		{"config.mcp", "Definir o que os agentes de IA (MCP) podem fazer automaticamente, o que pede aprovação e em quanto tempo o pedido expira"},
		{"mcp.aprovacoes.ver", "Ver os pedidos de escrita dos agentes de IA (MCP) e o histórico"},
		{"mcp.aprovar", "Aprovar ou rejeitar as gravações solicitadas pelos agentes de IA (MCP) (somente usuário conectado)"},
	}},
	{"Canais de venda", []Permissao{
		{"canais.ver", "Ver as contas de canais de venda (Mercado Livre, Shopee, Magalu, Amazon) e a atividade delas"},
		{"canais.configurar", "Conectar e desconectar contas de canais de venda"},
		{"canais.sincronizar", "Forçar a sincronização de uma conta de canal de venda"},
		{"canais.anuncios.ver", "Ver os anúncios dos canais de venda, o vínculo com os produtos e o estado do estoque e do preço"},
		{"canais.anuncios.editar", "Importar anúncios, vincular a produtos, pausar a sincronização e reenviar estoque e preço aos canais"},
		{"canais.anuncios.publicar", "Publicar produtos como anúncios novos nos canais de venda (categoria, atributos, fotos, preço e estoque)"},
		{"canais.pedidos.ver", "Ver os pedidos importados dos canais de venda, as pendências e a situação da NF-e de cada um"},
		{"canais.repasses.ver", "Ver as tarifas e os repasses dos pedidos dos canais de venda"},
		{"canais.repasses.conciliar", "Importar o relatório de liberações do Mercado Pago, consultar os repasses da Shopee e conciliar os repasses dos canais com o extrato"},
		{"canais.pedidos.faturar", "Emitir a NF-e dos pedidos dos canais de venda (em lote) e enviá-la ao canal"},
		{"canais.pedidos.etiquetar", "Gerar as etiquetas de envio dos pedidos dos canais de venda em lote e marcá-las como impressas"},
		{"canais.perguntas.ver", "Ver as perguntas dos compradores e as mensagens pós-venda dos canais de venda e as respostas rápidas"},
		{"canais.perguntas.responder", "Responder perguntas e mensagens dos compradores pelo Nitrous e cadastrar respostas rápidas"},
	}},
	{"Integrações", []Permissao{
		{"integracoes.ver", "Ver a Central de integrações: o estado de cada integração da empresa e a atividade (não mostra credenciais)"},
		{"integracoes.configurar", "Conectar, testar e desconectar integrações na Central (as que já têm tela própria pedem também a permissão do módulo delas)"},
		{"integracoes.mercadopago.cobrar", "Gerar e cancelar links de pagamento do Mercado Pago (Pix e cartão) nas contas a receber"},
		{"integracoes.mercadopago.repasses", "Escolher a conta bancária dos repasses do Mercado Pago e importar o relatório de liberações para a conciliação"},
	}},
	{"Migração de dados", []Permissao{
		{"migracao.executar", "Migrar dados do GestãoClick por planilha"},
		{"migracao.ver", "Ver a conferência da migração do GestãoClick (totais, diferenças e erros; sem executar nada)"},
	}},
}

// init entrega o catálogo ao motor de acesso (que não importa o perms: o perms é a fachada sobre ele).
func init() {
	mods := make([]acesso.Modulo, 0, len(Catalogo))
	for _, m := range Catalogo {
		am := acesso.Modulo{Nome: m.Modulo, Acoes: make([]acesso.AcaoInfo, 0, len(m.Itens))}
		for _, it := range m.Itens {
			am.Acoes = append(am.Acoes, acesso.NovaAcao(it.Chave, it.Nome, m.Modulo))
		}
		mods = append(mods, am)
	}
	acesso.DefinirCatalogo(mods)
}

func concat(xs ...[]Permissao) []Permissao {
	var out []Permissao
	for _, x := range xs {
		out = append(out, x...)
	}
	return out
}

// Escopos de chave de API (MCP) convertidos em permissões.
var Escopos = map[string][]string{
	// CON-06: automação aberta (Zapier, Make, n8n): só assinar gatilhos (webhooks) nas rotas /automacao. Sem acesso a dados do ERP.
	"automacao": {"config.webhooks"},
	"mcp:read":  {"config.equipes.ver", "migracao.ver", "cadastros.carteira.ver", "agenda.ver", "agenda.equipe.ver", "ia.ver", "marketing.promocoes.ver", "marketing.bloqueios.ver", "cadastros.privacidade", "marketing.fidelidade.ver", "vendas.flex.ver", "cadastros.clientes.ver", "cadastros.fornecedores.ver", "cadastros.transportadoras.ver", "cadastros.auxiliares.ver", "itens.produtos.ver", "itens.servicos.ver", "itens.auxiliares.ver", "itens.promocoes.ver", "estoque.movimentacoes.ver", "estoque.ajustes.ver", "estoque.transferencias.ver", "estoque.cotacoes.ver", "estoque.compras.ver", "estoque.auxiliares.ver", "vendas.orcamentos.ver", "vendas.vendas.ver", "vendas.auxiliares.ver", "financeiro.pagar.ver", "financeiro.receber.ver", "financeiro.auxiliares.ver", "fiscal.notas.ver", "fiscal.mdfe.ver", "fiscal.compras.ver", "fiscal.nfse.ver", "fiscal.auxiliares.ver", "fiscal.pacote_contador.ver", "financeiro.relatorios.ver", "financeiro.orcamento.ver", "vendas.devolucoes.ver", "vendas.vales.ver", "financeiro.boletos.ver", "financeiro.cheques.ver", "vendas.comissoes.ver", "vendas.metas.ver", "rotas.ver", "vendas.entregas.ver", "config.eventos", "config.canais.ver", "conversas.ver", "alcada.ver", "relatorios.cadastros.ver", "relatorios.vendas.ver", "relatorios.estoque.ver", "relatorios.financeiro.ver", "relatorios.fiscal.ver", "marketing.campanhas.ver", "estoque.contagens.ver", "prospeccao.ver", "precos.concorrentes.ver", "canais.ver", "canais.anuncios.ver", "canais.pedidos.ver", "integracoes.ver", "canais.perguntas.ver", "canais.repasses.ver"},
	"mcp:write": {"cadastros.carteira.editar", "cadastros.carteira.transferir", "comunicados.publicar", "conversas.responder", "agenda.editar", "agenda.atribuir", "relatorios.personalizados.editar", "vendas.entregas.criar", "vendas.entregas.excluir", "vendas.entregas.veiculos", "vendas.entregas.avisos", "marketing.promocoes.enviar", "marketing.promocoes.editar", "marketing.bloqueios.editar", "config.lojas", "config.avisos", "fiscal.notas.criar", "fiscal.auxiliares.criar", "fiscal.compras.importar", "fiscal.compras.editar", "estoque.compras.importar", "cadastros.clientes.criar", "cadastros.clientes.editar", "cadastros.fornecedores.criar", "cadastros.fornecedores.editar", "cadastros.transportadoras.criar", "cadastros.transportadoras.editar", "cadastros.mesclar", "itens.produtos.criar", "itens.produtos.editar", "itens.servicos.criar", "itens.servicos.editar", "estoque.ajustes.criar", "estoque.transferencias.criar", "estoque.cotacoes.criar", "estoque.compras.criar", "estoque.compras.editar", "estoque.compras.devolver", "alcada.solicitar", "financeiro.pagar.criar", "financeiro.receber.criar", "financeiro.baixar", "financeiro.orcamento.editar", "estoque.custo.reavaliar", "vendas.orcamentos.criar", "vendas.orcamentos.editar", "vendas.vendas.criar", "vendas.vendas.editar", "vendas.devolucoes.criar", "fiscal.nfse.criar", "fiscal.nfse.editar", "fiscal.nfse.emitir", "fiscal.notas.emitir", "fiscal.notas.cancelar", "fiscal.mdfe.emitir", "fiscal.pacote_contador", "rotas.visitar", "rotas.editar", "migracao.executar", "marketing.campanhas.editar", "estoque.contagens.contar", "estoque.contagens.gerir", "prospeccao.editar", "precos.concorrentes.criar", "canais.sincronizar", "canais.anuncios.editar", "canais.anuncios.publicar", "canais.pedidos.faturar", "canais.pedidos.etiquetar", "integracoes.mercadopago.cobrar", "canais.perguntas.responder", "canais.repasses.conciliar", "financeiro.cheques.criar", "financeiro.cheques.editar"},
}

// msgLogin é a resposta 401 de quem chega sem principal; o texto tem uma definição só, no motor de acesso (acesso.MsgSemLogin),
// que o perms.Require repete pela fachada. Fora disso só o middleware (platform/httpapi).
const msgLogin = acesso.MsgSemLogin

// Principal devolve o principal do contexto; sem ele, 401 «Faça login para continuar.». É o jeito de os services terem
// o Principal na mão sem repetir o `authctx.From` + erro (DUP-136).
func Principal(ctx context.Context) (authctx.Principal, error) {
	p, ok := authctx.From(ctx)
	if !ok {
		return p, apperr.Unauthorized(msgLogin)
	}
	return p, nil
}

// PrincipalUsuario é o Principal para quem exige uma pessoa por trás: sem principal ou sem UserID, 401 (o mesmo texto).
func PrincipalUsuario(ctx context.Context) (authctx.Principal, error) {
	p, err := Principal(ctx)
	if err == nil && p.UserID == uuid.Nil {
		err = apperr.Unauthorized(msgLogin)
	}
	return p, err
}

// Dono devolve o principal e a pessoa dona do que ele vê: a de LojasDe (o criador da chave de API) se houver, senão o
// UserID. Sem nenhuma das duas, 403 com `quando` (ex.: «A agenda é de quem está logado.»); sem principal, 401.
func Dono(ctx context.Context, quando string) (authctx.Principal, uuid.UUID, error) {
	p, err := Principal(ctx)
	if err != nil {
		return p, uuid.Nil, err
	}
	dono := p.LojasDe
	if dono == uuid.Nil {
		dono = p.UserID
	}
	if dono == uuid.Nil {
		return p, dono, apperr.Forbidden(quando)
	}
	return p, dono, nil
}

// Require garante que o principal do contexto tem a permissão ("a|b" = qualquer uma delas).
// Fachada do motor de acesso (platform/acesso): mesma assinatura e mesmas mensagens de sempre.
func Require(ctx context.Context, perm string) error {
	err := acesso.ExigirQualquer(ctx, perm)
	if err == nil && !semPlano(ctx) {
		if f := aoExigir.Load(); f != nil {
			avisar(ctx, *f, perm)
		}
		err = foraDoPlano(authctx.Atual(ctx).ForaDoPlano, perm)
	}
	return err
}

// CodigoServicoNaoContratado é o tipo do problema da recusa por serviço fora do plano (SAAS-03).
const CodigoServicoNaoContratado = "servico-nao-contratado"

// foraDoPlano recusa o pedido quando todas as alternativas são do mesmo serviço não contratado (havendo uma livre, passa). Só memória.
func foraDoPlano(bloqueadas map[string]string, perm string) error {
	if len(bloqueadas) == 0 {
		return nil
	}
	nome := ""
	for alt, resto, mais := "", perm, true; mais; {
		alt, resto, mais = strings.Cut(resto, "|")
		n := bloqueadas[alt]
		if n == "" || (nome != "" && n != nome) {
			return nil
		}
		nome = n
	}
	return apperr.ForbiddenCode(CodigoServicoNaoContratado,
		"O serviço «"+nome+"» não está incluído no plano da empresa. Os dados continuam disponíveis para consulta.")
}

// aoExigir é o gancho opcional avisado depois de cada Require aceito (SAAS-02: a liberação de serviços observa o uso). Só observa: não
// devolve nada, não muda a resposta e um pânico nele é contido.
var aoExigir atomic.Pointer[func(context.Context, string)]

// AoExigir liga (nil desliga) o gancho. A função roda no caminho de toda requisição: não pode esperar o banco.
func AoExigir(f func(ctx context.Context, perm string)) {
	if f == nil {
		aoExigir.Store(nil)
		return
	}
	aoExigir.Store(&f)
}

func avisar(ctx context.Context, f func(context.Context, string), perm string) {
	defer func() {
		if r := recover(); r != nil {
			slog.ErrorContext(ctx, "perms: gancho do Require", "panic", r)
		}
	}()
	f(ctx, perm)
}

// ExigirImpressao (PERM-18b, §13.5) barra a impressão de um documento interno ou fiscal do recurso («vendas.vendas»,
// «financeiro.pagar»…). «<recurso>.imprimir» nasce igual ao «.ver»: só bloqueia com o módulo em «ativo» e uma negação explícita,
// então quem imprime hoje continua imprimindo até a empresa mexer. Enviar ao cliente não passa por aqui.
func ExigirImpressao(ctx context.Context, recurso string) error {
	if acesso.ImpressaoNegada(authctx.Atual(ctx), recurso+".imprimir") {
		return apperr.Forbidden("Você não tem permissão para imprimir este documento.")
	}
	return nil
}

// PodeConceder diz se o usuário do contexto tem todas as permissões listadas: ninguém dá a outro (nem a si)
// permissão que não tem. "*" só quem tem "*"; "cadastros.*" só quem tem "cadastros.*" ou "*".
func PodeConceder(ctx context.Context, concedidas []string) bool {
	return acesso.TemTodas(ctx, concedidas)
}

// ExigirAdministradorNoNavegador: só quem administra a empresa («*»), numa sessão do navegador (canal da API web, nunca o MCP). Chave de
// API, OAuth do MCP e o contador nunca passam. msg é o texto da recusa.
func ExigirAdministradorNoNavegador(ctx context.Context, msg string) (authctx.Principal, error) {
	p, err := PrincipalUsuario(ctx)
	if err != nil {
		return p, err
	}
	if p.Tipo != "usuario" || (p.Canal != "" && p.Canal != "api") || !slices.Contains(p.Perms, "*") {
		return p, apperr.Forbidden(msg)
	}
	return p, nil
}

// Has diz se o usuário do contexto tem a permissão (sem gerar erro).
func Has(ctx context.Context, perm string) bool {
	return acesso.Pode(ctx, acesso.Acao(perm))
}

// PodeVerCustos libera as colunas de custo dos relatórios.
func PodeVerCustos(ctx context.Context) bool {
	if p, ok := authctx.From(ctx); ok && (p.SemCustos || acesso.CustoOcultoEm(p.Campos)) {
		return false
	}
	return Has(ctx, "relatorios.custos.ver")
}

// VerCustoItem é a única exceção à regra "custo, lucro e margem só com relatorios.custos.ver" (Rafael, 16/11/2026):
// a leitura e a gravação do cadastro do item (a tela de edição) também mostram o custo a quem tem itens.produtos.editar,
// porque essa pessoa edita o valor. Qualquer outro lugar (vendas, painel, extrato de estoque, tabelas de preço,
// relatórios, MCP, exportações) usa só PodeVerCustos.
const VerCustoItem = "relatorios.custos.ver|itens.produtos.editar"

// PodeVerCustoItem vale só para a leitura e a gravação do cadastro do item; veja VerCustoItem.
func PodeVerCustoItem(ctx context.Context) bool {
	return !acesso.CustoOculto(ctx) && acesso.PodeAcao(ctx, VerCustoItem)
}
