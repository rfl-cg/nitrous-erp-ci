// Package relatorios é o módulo Relatórios: um service e um catálogo, em que cada relatório declara permissão, filtros,
// colunas e a consulta que o gera. O runner só lê; HTTP e MCP chamam o mesmo service.
package relatorios

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/db"
)

// Grupos do hub (a ordem é a do menu).
const (
	GrupoCadastros  = "cadastros"
	GrupoVendas     = "vendas"
	GrupoEstoque    = "estoque"
	GrupoFinanceiro = "financeiro"
	GrupoFiscal     = "fiscal"
	GrupoLogs       = "logs"
)

// Tipos de filtro e de coluna (o web escolhe o campo e o alinhamento por eles).
const (
	TipoTexto    = "texto"
	TipoData     = "data"
	TipoNumero   = "numero"
	TipoDinheiro = "dinheiro"
	TipoSelo     = "selo"
	TipoEscolha  = "escolha"
	TipoPessoa   = "vendedor" // id de funcionário: o web mostra a lista de vendedores
)

// custosVer é a permissão de custo, lucro e margem: sem ela a API omite os campos (não só a tela).
const PermCustos = "relatorios.custos.ver"

type RelatorioOpcao struct {
	Valor  string `json:"valor"`
	Rotulo string `json:"rotulo"`
}

type RelatorioFiltro struct {
	ID     string           `json:"id" doc:"Nome do parâmetro de busca, ex.: de, ate, tipo"`
	Rotulo string           `json:"rotulo"`
	Tipo   string           `json:"tipo" enum:"texto,data,escolha,vendedor"`
	Opcoes []RelatorioOpcao `json:"opcoes" doc:"Valores aceitos quando o tipo é escolha"`
}

type RelatorioColuna struct {
	ID        string `json:"id"`
	Titulo    string `json:"titulo"`
	Tipo      string `json:"tipo" enum:"texto,data,numero,dinheiro,selo"`
	Padrao    bool   `json:"padrao" doc:"Marcada por padrão em Gerenciar colunas"`
	Ordenavel bool   `json:"ordenavel" doc:"A coluna aceita ordenação (parâmetro sort)"`
	// Ordem é a expressão SQL do ORDER BY; vazia = a coluna não ordena. Nunca vai à resposta.
	Ordem string `json:"-"`
	// Custo marca colunas de custo, lucro ou margem: só aparecem para quem tem relatorios.custos.ver.
	Custo bool `json:"-"`
	// ValorCompra marca o dinheiro de compra, que revela o custo: some só para quem tem o campo «custo» oculto (custo-58).
	ValorCompra bool `json:"-"`
}

type RelatorioCartao struct {
	Rotulo  string `json:"rotulo"`
	Valor   string `json:"valor"`
	Detalhe string `json:"detalhe,omitempty"`
	Tipo    string `json:"tipo,omitempty" enum:"dinheiro,numero" doc:"Como mostrar o valor (vazio: texto)"`
	// Percentual (0 a 100, duas casas) faz o web desenhar um anel no cartão (Curva ABC).
	Percentual string `json:"percentual,omitempty" doc:"Porcentagem do cartão (0 a 100), desenhada como anel"`
	Custo      bool   `json:"-"`
	// ValorCompra como na coluna.
	ValorCompra bool `json:"-"`
}

// RelatorioInfo é o que o catálogo mostra de cada relatório.
type RelatorioInfo struct {
	ID          string            `json:"id"`
	Grupo       string            `json:"grupo" enum:"cadastros,vendas,estoque,financeiro,fiscal,logs"`
	Titulo      string            `json:"titulo"`
	Descricao   string            `json:"descricao"`
	Filtros     []RelatorioFiltro `json:"filtros"`
	Colunas     []RelatorioColuna `json:"colunas"`
	OrdemPadrao string            `json:"ordem_padrao" doc:"id da coluna da ordenação padrão"`
	OrdemDesc   bool              `json:"ordem_desc" doc:"A ordenação padrão é decrescente"`
	AbreGerado  bool              `json:"abre_gerado" doc:"Gera ao abrir, sem esperar o botão Gerar"`
}

// Consulta é o pedido já validado que chega ao runner.
type Consulta struct {
	F         map[string]string // filtros informados (só os que o relatório aceita, já conferidos)
	Colunas   []RelatorioColuna // colunas escolhidas, na ordem
	OrdemSQL  string            // expressão do ORDER BY já validada (sem a direção)
	Desc      bool
	Limite    int
	Offset    int
	VerCustos bool
	// Exportar: o runner só confere o total; se passar de Limite (o teto) devolve logo após o count, sem buscar as linhas.
	Exportar     bool
	Lojas        []uuid.UUID // lojas permitidas, quando o relatório aceita loja_id
	LojasFiltrar bool
	Extras       []campoExtraRel // campos extras do relatório (colunas e filtro)
}

// Saida é o que o runner devolve; as linhas vêm por id de coluna e o service as ordena.
type Saida struct {
	Inativos *RelatorioInativosResumo
	// AcoesCusto liga a lista de ações «Atualizar custo» (LX-14d): uma por linha, montada pelo service.
	AcoesCusto bool
	Cartoes    []RelatorioCartao
	Pagamentos []RelatorioCartao
	// Impostos é o bloco «Impostos» dos relatórios fiscais (soma dos impostos destacados nas notas do filtro).
	Impostos []RelatorioCartao
	Linhas   []map[string]string
	// Grupos é a lista agrupada (itens vendidos); com ela, Linhas fica vazia e Total conta os grupos.
	Grupos []GrupoSaida
	Total  int
	// Aviso é um texto de atenção mostrado sobre o resultado (Estoque em data: saldo gravado diferente do razão).
	Aviso string
	// TituloLinhas nomeia a aba das Linhas quando há Extras (ex.: «Lançamentos»).
	TituloLinhas string
	// Extras são abas a mais, com as próprias colunas (ex.: «Totais por entidade»); não paginam nem exportam.
	Extras []BlocoSaida
	// Titulos troca o título de colunas pelo id (as faixas do aging mudam com o filtro).
	Titulos map[string]string
	// Grafico é o gráfico de Pareto da Curva ABC; nos outros relatórios fica vazio.
	Grafico *RelatorioGrafico
}

// RelatorioGrafico é um gráfico de barras com a linha de porcentagem acumulada (Curva ABC).
type RelatorioGrafico struct {
	Titulo    string           `json:"titulo"`
	Subtitulo string           `json:"subtitulo"`
	Pontos    []RelatorioPonto `json:"pontos" doc:"Do maior para o menor, no máximo 15"`
}

type RelatorioPonto struct {
	Rotulo    string `json:"rotulo"`
	Valor     string `json:"valor" doc:"Valor total do item"`
	Acumulado string `json:"acumulado" doc:"Porcentagem acumulada do ranking (0 a 100)"`
	Classe    string `json:"classe" enum:"A,B,C"`
}

// BlocoSaida é uma aba a mais do relatório.
type BlocoSaida struct {
	Titulo  string
	Colunas []RelatorioColuna
	Linhas  []map[string]string
}

// GrupoSaida é um grupo de linhas (um cliente ou uma venda) com o resumo do cabeçalho.
type GrupoSaida struct {
	Titulo     string
	Subtitulo  string
	Itens      int
	Quantidade string
	Total      string
	Linhas     []map[string]string
}

type Runner func(ctx context.Context, tx pgx.Tx, c Consulta) (Saida, error)

// Def é um relatório do catálogo.
type Def struct {
	Info RelatorioInfo
	// Perms são todas exigidas (a do relatório e a do dado de origem).
	Perms []string
	// AceitaLoja liga o filtro loja_id (conferido contra as lojas do usuário, S-04).
	AceitaLoja bool
	LojaPadrao string // loja_id quando o filtro não é informado
	// PeriodoMes abre o relatório no mês atual quando o filtro de período vem vazio.
	PeriodoMes bool
	Run        Runner
	// Dinamicas acrescenta colunas que dependem dos dados da empresa (ex.: uma por tabela de preço), lidas sob RLS.
	Dinamicas func(ctx context.Context, tx pgx.Tx) ([]RelatorioColuna, error)
	// Extras são as entidades dos campos extras que viram colunas e filtro (extras.go).
	Extras []string
	// ColunaProduto é a coluna que nomeia o produto da linha, e ChaveProduto a chave da linha com o id dele: a tela mostra a
	// foto ao lado (fotosDasLinhas). Vazio = a linha não é de um produto. PDF, CSV e planilha não mudam.
	ColunaProduto, ChaveProduto string
	extras                      []campoExtraRel // os da empresa, preenchidos por comDinamicas na cópia do pedido
}

func catalogoPadrao() []*Def {
	return []*Def{clientes(), clientesInativos(), carteiraEmRisco(), creditoClientes(), relatorioVendas(), sobraPorPedido(), produtosVendidos(), itensVendidos(), servicosPrestados(), contasPagar(), contasReceber(), agingRelatorio(AgingReceber), agingRelatorio(AgingPagar), extrato(), posicaoEstoque(), movimentacoesEstoque(), cotacoesRelatorio(), clientesMaisCompram(), curvaABCProdutos(), curvaABCClientes(), clientesRFM(), quemDeveComprar(), cadastroPessoa("fornecedores", "Fornecedores", "fornecedor"), cadastroPessoa("transportadoras", "Transportadoras", "transportadora"), funcionariosRelatorio(), itensCadastro(false), itensCadastro(true), aniversariantes(), relatorioCompras(), produtosComprados(), servicosContratados(), relatorioComissoes("produto"), relatorioComissoes("servico"), relatorioComissoes("financeira"), planoContasRelatorio(), centrosRelatorio(), bancosRelatorio(), devolucoesRelatorio(), produtosDevolvidos(), orcamentosRelatorio(), perdasEstoque(), integridadeEstoque(), idadeEstoque(), estoqueParado(), logsSistema(), relatorioNFe(), relatorioNFCe(), crmFunil(), crmGanhosPerdas(), crmPipeline(), crmPrevisao(), crmVisitasSemVenda(), crmProdutividadeCampo(), orcadoRealizado(), custoQueSubiu(), custoDefasado(), despesasPareto(), despesasRecorrentes(), despesasForaPadrao(), compararLojas(), giroEstoque(), relatorioSatisfacao(), projecoes()}
}

// SQLJanela é o « LIMIT n OFFSET m » da página pedida (Limite e Offset já vêm conferidos do service).
func (c Consulta) SQLJanela() string { return db.LimiteOffset(c.Limite, c.Offset) }

// Direcao é a palavra do ORDER BY pedida («DESC» ou «ASC»), a única que entra no SQL do relatório (DUP-170).
func (c Consulta) Direcao() string { return db.Direcao(c.Desc) }
