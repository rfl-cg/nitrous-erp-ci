package httpapi

import (
	"context"

	"nitrous/api/internal/platform/authctx"
)

// Acesso de suporte (CD-17): o dono da plataforma abre a conta de uma empresa só para consulta. A regra fica aqui, num lugar só, e
// NEGA POR PADRÃO: passa apenas o GET cuja operação está na lista abaixo (e o POST que encerra o próprio acesso). Rota nova, seja de
// escrita ou de leitura, nasce fechada; para abri-la, inclua o operationID depois de conferir que ela não grava, não chama serviço
// externo, não baixa arquivo e que a limpeza de suporte_ocultar.go cobre o que ela devolve.

const (
	// CodigoSuporte é o tipo do problema (RFC 9457) das recusas do acesso de suporte.
	CodigoSuporte = "suporte-somente-leitura"
	// MsgSuporteEscrita é a recusa de qualquer mudança.
	MsgSuporteEscrita = "Acesso de suporte: somente leitura. Nada foi alterado."
	// MsgSuporteBusca recusa a busca por dado pessoal.
	MsgSuporteBusca = "Acesso de suporte: não é possível buscar por CPF, telefone, e-mail nem por texto oculto."
	// MsgSuporteLeitura é a recusa de uma consulta que não é aberta ao suporte.
	MsgSuporteLeitura = "Esta informação não está disponível ao acesso de suporte."
	// OperacaoEncerrarSuporte é a única operação que não é GET e que a sessão de suporte pode chamar.
	OperacaoEncerrarSuporte = "encerrar-acesso-suporte"
)

// batidasDaCasca são as perguntas que a tela repete sozinha (sessão, sino, avisos): não entram na contagem de consultas que a
// empresa vê. A sessão continua sendo conferida em cada uma.
var batidasDaCasca = conjunto("me", "contar-notificacoes-nao-lidas", "listar-avisos-plataforma")

// SuportePermite diz se a sessão de suporte pode chamar a operação.
func SuportePermite(metodo, operationID string) bool {
	if metodo == "GET" || metodo == "HEAD" {
		return leiturasDeSuporte[operationID]
	}
	return metodo == "POST" && operationID == OperacaoEncerrarSuporte
}

// LeiturasDeSuporte devolve as consultas abertas ao suporte (o teste confere que todas existem).
func LeiturasDeSuporte() []string {
	out := make([]string, 0, len(leiturasDeSuporte))
	for id := range leiturasDeSuporte {
		out = append(out, id)
	}
	return out
}

var leiturasDeSuporte = conjunto(
	// a casca do ERP
	"me", "obter-meu-acesso", "meus-limites", "meus-campos-protegidos", "ler-minhas-preferencias-ui", "listar-visoes-lista",
	"contar-notificacoes-nao-lidas", "listar-avisos-plataforma", "listar-recursos-plataforma", "conta-plano", "conta-servicos", "listar-lojas", "gestao-lojas",
	"obter-logo-loja", "aliquotas-loja", "listar-permissoes", "listar-campos-extras", "ler-onboarding",
	"status-dados-exemplo", "estado-emergencia",
	// relatórios: só os operacionais (lista fechada no módulo). O painel fica fora: os quadros trazem custo, margem e pessoas
	"listar-relatorios", "gerar-relatorio",
	// cadastros (o que é pessoal sai mascarado ou oculto, em suporte_ocultar.go)
	"listar-clientes", "obter-clientes", "resumo-clientes", "listar-fornecedores", "obter-fornecedores",
	"resumo-fornecedores", "listar-transportadoras", "obter-transportadoras", "resumo-transportadoras", "listar-funcionarios",
	"listar/tipos-contato", "listar/tipos-endereco", "listar-grupos-acesso",
	// itens e estoque. Fechados (só custo, códigos que valem dinheiro ou dispensáveis): compras, cotações, ajustes, contagens,
	// transferências, reposição, lotes, vales, cupons, contas fixas, transferências entre contas e a conta da venda
	"listar-produtos", "obter-produtos", "resumo-produtos", "listar-tags-produto", "listar-tags-do-produto", "listar-embalagens-produto",
	"listar-alternativos-produto", "listar-movimentacoes-estoque", "movimentacoes-produto", "listar-servicos", "obter-servicos",
	"resumo-servicos", "listar-grupos-produtos", "listar-unidades", "listar-grades", "listar-tabelas-preco",
	"listar-regras-preco", "resolver-preco", "listar-promocoes", "obter-promocao",
	"obter-config-estoque",
	"listar-motivos-perda-estoque",
	"listar-situacoes-compra",
	// vendas
	"listar-orcamentos", "obter-orcamento", "listar-vendas", "obter-venda", "devolucoes-da-venda", "item-para-venda",
	"listar-devolucoes", "obter-devolucao", "listar-situacoes-pedido", "obter-config-vendas",
	"obter-numeracao-vendas", "listar-canais-venda", "listar-motivos-perda", "listar-metas-venda",
	// financeiro
	"listar-contas-a-pagar", "obter-conta-a-pagar", "listar-contas-a-receber", "obter-conta-a-receber", "listar-contas-bancarias",
	"obter-conta-bancaria", "listar-formas-pagamento", "listar-formas-financeiro",
	"listar-plano-contas", "listar-categorias-dre", "listar-centros-custo", "listar-situacoes-financeiro", "obter-config-financeiro",
	"resumo-financeiro", "fluxo-de-caixa", "listar-condicoes-pagamento",
	"ver-condicao-pagamento",
	// fiscal (sem XML, DANFE nem certificado; «obter-config-fiscal» fica de fora porque grava a linha padrão da loja ao ler)
	"listar-nfe", "obter-nfe", "conferir-nfe", "listar-nfce", "obter-nfce", "conferir-nfce", "listar-nfse", "obter-nfse",
	"obter-config-nfse", "divergencias-fiscais", "listar-naturezas", "obter-natureza", "listar-tributacoes",
	"obter-tributacao", "explicar-rejeicao-sefaz", "estado-homologacao",
	// configurações sem segredo
	"obter-config-gerais", "obter-numeracoes", "obter-numeracao", "obter-fechamento-periodo", "obter-config-suporte",
)

func registrarLeituraDeSuporte(ctx context.Context, s *authctx.SessaoSuporte, operacao, caminho string) error {
	if batidasDaCasca[operacao] {
		return nil
	}
	return s.Registrar(ctx, operacao, caminho)
}

func conjunto(ids ...string) map[string]bool {
	m := make(map[string]bool, len(ids))
	for _, id := range ids {
		m[id] = true
	}
	return m
}
