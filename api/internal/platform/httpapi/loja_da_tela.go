package httpapi

import (
	"net/http"
	"strings"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"
)

// TROCA-LOJA-63: um formulário pertence à loja em que foi aberto. A tela manda essa loja em toda gravação e, se a sessão já está em
// outra (troca no topo, outra aba, renovação do token), a gravação é recusada antes de qualquer escrita. Sem o cabeçalho (chave de
// API, MCP, integrações, webhooks, aba aberta antes desta versão) nada muda.
const (
	// CabecalhoLoja é a loja em que a tela que grava foi aberta.
	CabecalhoLoja = "X-Nitrous-Loja"
	// CodigoLojaMudou é o fim do `type` do problema: o cliente da API o reconhece e pergunta à pessoa.
	CodigoLojaMudou = "loja-mudou"
	// MsgLojaMudou é o detalhe do 409.
	MsgLojaMudou = "A loja foi alterada depois da abertura desta tela. Nada foi salvo. Volte à loja desta tela e salve novamente."
)

// daEmpresa são as áreas cujas gravações nunca usam a loja da sessão: cadastros, itens, ajustes da empresa e da própria conta. Vale o
// primeiro trecho do caminho. Área nova fica de fora, e portanto protegida, até alguém conferir que nada nela lê `Principal.LojaID`.
var daEmpresa = map[string]bool{
	"auth": true, "publico": true, "plataforma": true, "contador": true, "oauth": true, "teste": true,
	"eu": true, "meu-perfil": true, "notificacoes": true, "comunicados": true, "suporte": true, "telegram": true, "google": true,
	"clientes": true, "fornecedores": true, "transportadoras": true, "funcionarios": true, "carteira": true, "anexos": true,
	"produtos": true, "servicos": true, "itens": true, "grupos-produtos": true, "unidades": true, "grades": true,
	"tabelas-preco": true, "promocoes": true, "reajustes-preco": true, "precos-concorrentes": true, "modelos-etiqueta": true,
	"campos-extras": true, "tipos-contato": true, "tipos-endereco": true,
	"usuarios": true, "grupos": true, "grupos-acesso": true, "acesso": true, "equipes": true, "delegacoes": true, "grupo-economico": true,
	"lojas": true, "config": true, "configuracoes": true, "webhooks": true, "integracoes": true, "onboarding": true, "primeiro-acesso": true,
	// opções auxiliares da empresa (tabelas sem loja_id)
	"centros-custo": true, "situacoes-pedido": true, "situacoes-compra": true, "canais-venda": true, "motivos-perda": true,
	"motivos-perda-estoque": true, "modelos-email": true, "mensagens-venda": true,
}

// o que, apesar do prefixo, usa a loja da sessão: a numeração e a fidelidade são de cada loja, e o reajuste acha a compra na loja ativa.
var daLojaApesarDaArea = []string{"/config/numeracoes", "/clientes/{id}/fidelidade/", "/reajustes-preco"}

// daEmpresaNoCaminho: partes de uma área de loja que são da empresa ou da conta. No assistente, a conversa e os comandos gravam pela loja.
var daEmpresaNoCaminho = []string{
	"/ia/config", "/ia/memoria", "/ia/recursos", "/ia/mensagens/",
	"/financeiro/formas-pagamento", "/financeiro/condicoes-pagamento", "/financeiro/plano-contas", "/financeiro/categorias-dre",
	"/financeiro/situacoes", "/financeiro/modelos-email",
}

// soCalcula: POST que só lê (prévia, simulação, cálculo) e não grava nada; as telas o repetem enquanto a pessoa digita.
var soCalcula = []string{"/previa", "/previa/exportar", "/simulacao", "/simular", "/simulacao-item", "/calcular"}

// SoLeitura são POSTs que só leem (imprimir, ler um arquivo, cotar, sugerir), conferidos um a um no service: não gravam nada da loja,
// não consomem aprovação e o resultado não vem da loja da sessão. O que calcula pela loja (frete, pré-checagem, relatório montado)
// recebe a loja do formulário no pedido. O máximo que anotam é a trilha (auditoria, consumo da IA, saúde da integração).
var SoLeitura = map[string]bool{
	"/campo/prospeccoes/ler-fachada": true, "/campo/visita-ditada": true,
	"/canais/pedidos/separacao": true, "/canais/pedidos/separacao/pdf": true,
	"/compras-produtos/{id}/recebimentos/conferir": true, "/financeiro/contas-a-pagar/ler-codigo": true,
	"/fiscal/homologacao/pre-checagem": true, "/fiscal/ibscbs/explicar": true,
	"/fiscal/nfce/danfes/pdf": true, "/fiscal/nfe/danfes/pdf": true, "/fiscal/nfse/danfse/pdf": true,
	"/fiscal/nfe/{id}/diagnostico-locais": true, "/fiscal/nfe/{id}/disponibilidade-svc": true,
	"/ia/transcrever": true, "/relatorios-personalizados/gerar": true,
	"/rotas-visita/sugerir-ordem": true, "/vendas/frete/cotar": true,
}

// gravaPelaLoja diz se a gravação nesta rota pode depender da loja da sessão.
func gravaPelaLoja(path string) bool {
	if SoLeitura[path] {
		return false
	}
	// o pedido de aprovação de exportação é gravado com a loja, seja qual for a área
	if strings.HasSuffix(path, "/aprovacao") {
		return true
	}
	for _, p := range daLojaApesarDaArea {
		if strings.HasPrefix(path, p) {
			return true
		}
	}
	for _, p := range soCalcula {
		if strings.HasSuffix(path, p) {
			return false
		}
	}
	for _, p := range daEmpresaNoCaminho {
		if strings.HasPrefix(path, p) {
			return false
		}
	}
	area, _, _ := strings.Cut(strings.TrimPrefix(path, "/"), "/")
	return !daEmpresa[area]
}

// lojaMudou responde o 409 quando a gravação veio de uma tela aberta em outra loja. true = já respondeu.
func lojaMudou(ctx huma.Context, op *huma.Operation, sessao uuid.UUID) bool {
	tela := ctx.Header(CabecalhoLoja)
	if tela == "" || sessao == uuid.Nil || op.Method == http.MethodGet || op.Method == http.MethodHead || !gravaPelaLoja(op.Path) {
		return false
	}
	if id, err := uuid.Parse(tela); err == nil && id == sessao {
		return false
	}
	escreverProblema(ctx, &huma.ErrorModel{Status: http.StatusConflict, Title: http.StatusText(http.StatusConflict), Detail: MsgLojaMudou, Type: "/problemas/" + CodigoLojaMudou})
	return true
}
