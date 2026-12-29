package painel

import (
	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/relatorios"
)

// Formatos de dados dos widgets (o campo dados da resposta). Valores em dinheiro e quantidades vão como texto.

type PainelPonto struct {
	X string `json:"x"`
	Y string `json:"y"`
}

type PainelKPI struct {
	Inativos       *relatorios.RelatorioInativosResumo `json:"inativos,omitempty"`
	Venda          string                              `json:"venda,omitempty"`
	Custo          string                              `json:"custo,omitempty"`
	Formato        string                              `json:"formato" enum:"dinheiro,numero,percentual"`
	Valor          string                              `json:"valor"`
	Anterior       string                              `json:"anterior,omitempty"`
	VariacaoPct    string                              `json:"variacao_pct,omitempty"`
	MargemPct      string                              `json:"margem_pct,omitempty" doc:"Campo legado: markup (lucro ÷ custo), em %"`
	MarkupPct      string                              `json:"markup_pct,omitempty" doc:"Lucro ÷ custo, em %"`
	MargemVendaPct string                              `json:"margem_venda_pct,omitempty" doc:"Lucro ÷ vendas, em %"`
	Detalhe        string                              `json:"detalhe,omitempty"`
	Componentes    []PainelComponenteKPI               `json:"componentes,omitempty"`
	Serie          []PainelPonto                       `json:"serie,omitempty"`
}

type PainelComponenteKPI struct {
	Detalhe string `json:"detalhe,omitempty"`
	Rota    string `json:"rota,omitempty"`
	Rotulo  string `json:"rotulo"`
	Valor   string `json:"valor"`
}

type PainelPontoSerie struct {
	ID       string `json:"id,omitempty"`
	X        string `json:"x"`
	Rotulo   string `json:"rotulo"`
	Valor    string `json:"valor"`
	Anterior string `json:"anterior,omitempty"`
}

type PainelSerie struct {
	Formato      string             `json:"formato"`
	Agrupamento  string             `json:"agrupamento" enum:"dia,mes,dia_semana,loja"`
	Pontos       []PainelPontoSerie `json:"pontos"`
	TotalPeriodo string             `json:"total,omitempty"`
}

type PainelItemRanking struct {
	ID         string `json:"id,omitempty"`
	Rotulo     string `json:"rotulo"`
	Valor      string `json:"valor"`
	Anterior   string `json:"anterior,omitempty"`
	Secundario string `json:"secundario,omitempty"`
	// FotoID e item só vêm no ranking de produtos.
	FotoID *uuid.UUID `json:"foto_id,omitempty" doc:"Foto principal do produto (ranking de produtos)"`
	item   uuid.UUID
}

type PainelRanking struct {
	Formato string              `json:"formato"`
	Itens   []PainelItemRanking `json:"itens"`
	Total   string              `json:"total,omitempty"`
	Aviso   string              `json:"aviso,omitempty" doc:"Linha de destaque sob a lista (ex.: despesas fora do padrão)"`
}

type PainelEtapaFunil struct {
	ID         string `json:"id" enum:"orcamento,venda,paga"`
	Rotulo     string `json:"rotulo"`
	Quantidade int    `json:"quantidade"`
	Valor      string `json:"valor"`
}

type PainelContagem struct {
	Quantidade int    `json:"quantidade"`
	Valor      string `json:"valor"`
}

type PainelFunil struct {
	Etapas    []PainelEtapaFunil `json:"etapas"`
	Recusados PainelContagem     `json:"recusados" doc:"Orçamentos recusados ou cancelados (não convertidos em venda)"`
	Vencidos  PainelContagem     `json:"vencidos" doc:"Orçamentos abertos com a validade vencida"`
}

type PainelDiaFluxo struct {
	Data     string `json:"data"`
	Entradas string `json:"entradas"`
	Saidas   string `json:"saidas"`
	Saldo    string `json:"saldo"`
}

type PainelFluxo struct {
	SaldoInicial string           `json:"saldo_inicial"`
	Dias         []PainelDiaFluxo `json:"dias"`
}

type PainelItemLista struct {
	ID        string `json:"id,omitempty"`
	Titulo    string `json:"titulo"`
	Subtitulo string `json:"subtitulo,omitempty"`
	Valor     string `json:"valor,omitempty"`
	Data      string `json:"data,omitempty"`
	Situacao  string `json:"situacao,omitempty"`
	// FotoID só vem nas listas de produto (alerta de estoque).
	FotoID *uuid.UUID `json:"foto_id,omitempty" doc:"Foto principal do produto (lista de produtos)"`
}

type PainelLista struct {
	Itens []PainelItemLista `json:"itens"`
	Total int               `json:"total"`
	Soma  string            `json:"soma,omitempty"`
	// Contadores do widget «Agenda de hoje» (omitidos nos demais).
	Atrasados int `json:"atrasados,omitempty"`
	Tarefas   int `json:"tarefas,omitempty"`
	Retornos  int `json:"retornos,omitempty"`
}

type PainelCadastros struct {
	Clientes     *int `json:"clientes,omitempty"`
	Fornecedores *int `json:"fornecedores,omitempty"`
	Funcionarios *int `json:"funcionarios,omitempty"`
}

type PainelAtalho struct {
	ID     string `json:"id"`
	Rotulo string `json:"rotulo"`
	Rota   string `json:"rota"`
}

type PainelAtalhos struct {
	Atalhos []PainelAtalho `json:"atalhos"`
}

// vazio é o dado de um widget sem nada para mostrar (ex.: vendedor sem funcionário ligado).
func vazio(formato string) any {
	switch formato {
	case FormatoKPI:
		return PainelKPI{Formato: "numero", Valor: "0"}
	case FormatoSerie:
		return PainelSerie{Formato: "dinheiro", Agrupamento: "dia", Pontos: []PainelPontoSerie{}}
	case FormatoRanking:
		return PainelRanking{Formato: "dinheiro", Itens: []PainelItemRanking{}}
	case FormatoFunil:
		z := PainelContagem{Valor: "0.00"}
		return PainelFunil{Etapas: []PainelEtapaFunil{{ID: "orcamento", Rotulo: "Orçamentos", Valor: "0.00"}, {ID: "venda", Rotulo: "Vendas", Valor: "0.00"}, {ID: "paga", Rotulo: "Pagas", Valor: "0.00"}}, Recusados: z, Vencidos: z}
	case FormatoLista:
		return PainelLista{Itens: []PainelItemLista{}}
	case FormatoMetas:
		return PainelMetas{Linhas: []PainelMetaLinha{}}
	}
	return map[string]any{}
}

// variacao devolve a variação percentual (uma casa) de valor sobre anterior; vazio se não há base de comparação.
func variacao(valor, anterior decimal.Decimal) string { return relatorios.VariacaoPct(valor, anterior) }

func s2(d decimal.Decimal) string { return num.S2(d) }
