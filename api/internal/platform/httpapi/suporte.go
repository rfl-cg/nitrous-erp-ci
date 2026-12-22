package httpapi

import "net/http"

// Acesso de suporte (CD-17): o dono da plataforma abre a conta de uma empresa só para consulta. A regra fica aqui, num lugar só, e
// NEGA POR PADRÃO: passa apenas o GET cuja operação está na lista abaixo (e o POST que encerra o próprio acesso). Rota nova, seja de
// escrita ou de leitura, nasce fechada; para abri-la, inclua o operationID depois de conferir que ela não grava, não chama serviço
// externo, não baixa arquivo e não devolve segredo nem conteúdo pessoal fora dos campos marcados com `sensivel` (que saem mascarados).

const (
	// CodigoSuporte é o tipo do problema (RFC 9457) das recusas do acesso de suporte.
	CodigoSuporte = "suporte-somente-leitura"
	// MsgSuporteEscrita é a recusa de qualquer mudança.
	MsgSuporteEscrita = "Acesso de suporte: somente leitura. Nada foi alterado."
	// MsgSuporteLeitura é a recusa de uma consulta que não é aberta ao suporte.
	MsgSuporteLeitura = "Esta informação não é aberta ao acesso de suporte."
	// OperacaoEncerrarSuporte é a única operação que não é GET e que a sessão de suporte pode chamar.
	OperacaoEncerrarSuporte = "encerrar-acesso-suporte"
)

// SuportePermite diz se a sessão de suporte pode chamar a operação.
func SuportePermite(metodo, operationID string) bool {
	if metodo == http.MethodGet || metodo == http.MethodHead {
		return leiturasDeSuporte[operationID]
	}
	return metodo == http.MethodPost && operationID == OperacaoEncerrarSuporte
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
	"contar-notificacoes-nao-lidas", "listar-avisos-plataforma", "listar-recursos-plataforma", "conta-plano", "listar-lojas", "gestao-lojas",
	"obter-logo-loja", "obter-dados-empresa", "aliquotas-loja", "listar-permissoes", "listar-campos-extras", "ler-onboarding",
	"status-dados-exemplo", "estado-emergencia",
	// painel e relatórios (os relatórios escondem as colunas sensíveis pelas mesmas classes)
	"catalogo-painel", "inicial-painel", "implantacao-painel", "listar-painel-layouts", "modelos-painel",
	"listar-relatorios", "gerar-relatorio",
	// cadastros (CPF, contato, conta e Pix saem mascarados)
	"listar-clientes", "obter-clientes", "resumo-clientes", "duplicados-clientes", "listar-fornecedores", "obter-fornecedores",
	"resumo-fornecedores", "listar-transportadoras", "obter-transportadoras", "resumo-transportadoras", "listar-funcionarios",
	"listar/tipos-contato", "listar/tipos-endereco", "listar-grupos-acesso",
	// itens e estoque
	"listar-produtos", "obter-produtos", "resumo-produtos", "listar-tags-produto", "listar-tags-do-produto", "listar-embalagens-produto",
	"listar-alternativos-produto", "movimentacoes-produto", "historico-valores-produtos", "listar-servicos", "obter-servicos",
	"resumo-servicos", "historico-valores-servicos", "listar-grupos-produtos", "listar-unidades", "listar-grades", "listar-tabelas-preco",
	"listar-regras-preco", "resolver-preco", "listar-promocoes", "obter-promocao", "listar-cupons", "listar-ajustes", "obter-ajuste",
	"listar-transferencias", "obter-transferencia", "listar-a-caminho", "obter-config-estoque", "sugestao-reposicao", "listar-lotes-estoque",
	"listar-custos-estoque", "obter-custo-produto", "listar-contagens", "ver-contagem", "listar-motivos-perda-estoque",
	"listar-compras-produtos", "obter-compra-produtos", "listar-compras-servicos", "obter-compra-servicos", "listar-a-chegar",
	"listar-cotacoes", "obter-cotacao", "listar-situacoes-compra",
	// vendas
	"listar-orcamentos", "obter-orcamento", "listar-vendas", "obter-venda", "conta-da-venda", "devolucoes-da-venda", "item-para-venda",
	"listar-devolucoes", "obter-devolucao", "listar-vales", "obter-vale", "listar-situacoes-pedido", "obter-config-vendas",
	"obter-numeracao-vendas", "listar-canais-venda", "listar-motivos-perda", "listar-metas-venda", "relatorio-comissoes",
	// financeiro
	"listar-contas-a-pagar", "obter-conta-a-pagar", "listar-contas-a-receber", "obter-conta-a-receber", "listar-contas-bancarias",
	"obter-conta-bancaria", "listar-contas-fixas", "obter-conta-fixa", "listar-formas-pagamento", "listar-formas-financeiro",
	"listar-plano-contas", "listar-categorias-dre", "listar-centros-custo", "listar-situacoes-financeiro", "obter-config-financeiro",
	"resumo-financeiro", "fluxo-de-caixa", "dre-gerencial", "listar-transferencias-contas", "listar-condicoes-pagamento",
	"ver-condicao-pagamento",
	// fiscal (sem XML, DANFE nem certificado; «obter-config-fiscal» fica de fora porque grava a linha padrão da loja ao ler)
	"listar-nfe", "obter-nfe", "conferir-nfe", "listar-nfce", "obter-nfce", "conferir-nfce", "listar-nfse", "obter-nfse",
	"obter-config-nfse", "divergencias-fiscais", "listar-naturezas", "obter-natureza", "listar-tributacoes",
	"obter-tributacao", "explicar-rejeicao-sefaz", "estado-homologacao",
	// configurações sem segredo
	"obter-config-gerais", "obter-numeracoes", "obter-numeracao", "obter-fechamento-periodo", "obter-config-suporte",
)

func conjunto(ids ...string) map[string]bool {
	m := make(map[string]bool, len(ids))
	for _, id := range ids {
		m[id] = true
	}
	return m
}
