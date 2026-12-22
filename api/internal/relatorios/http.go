package relatorios

import (
	"context"
	"net/http"
	"strings"

	"github.com/danielgtaylor/huma/v2"

	"nitrous/api/internal/platform/httpapi"
)

// RelatorioParams são os filtros e a paginação de um relatório (o mesmo desenho das listas). Um relatório só aceita
// os filtros que declara; os outros dão 422.
type RelatorioParams struct {
	Mes                 string `query:"mes"`
	Marca               string `query:"marca"`
	Modelo              string `query:"modelo"`
	ID                  string `path:"id" doc:"Id do relatório, como mostra o catálogo (ex.: clientes)"`
	Colunas             string `query:"colunas" doc:"Ids das colunas separados por vírgula (padrão: as marcadas por padrão)"`
	Sort                string `query:"sort" doc:"Id da coluna de ordenação"`
	Order               string `query:"order" enum:"asc,desc" doc:"Direção da ordenação (padrão: a do relatório, em geral asc)"`
	ComissaoPercentual  string `query:"comissao_percentual"`
	ComissaoValor       string `query:"comissao_valor"`
	ExibirComissaoBruta string `query:"exibir_comissao_bruta"`
	RegraLiberacao      string `query:"regra_liberacao"`
	SituacaoComissao    string `query:"situacao_comissao"`
	UsuarioID           string `query:"usuario_id" doc:"Logs: usuário responsável"`
	Acao                string `query:"acao" doc:"Logs: ação exata"`
	Resultado           string `query:"resultado" doc:"Sobra por pedido: prejuizo, sem_custo ou estimado"`
	Natureza            string `query:"natureza" doc:"NF-e: natureza da operação (trecho do nome)"`
	DataBase            string `query:"data_base" doc:"Aging e Projeções: data de referência AAAA-MM-DD (padrão hoje)"`
	Criterio            string `query:"criterio" doc:"Aging: contar os dias por vencimento (padrão) ou emissao"`
	Faixas              string `query:"faixas" doc:"Aging: quatro limites crescentes em dias (padrão 30,60,90,120)"`

	AltaMinima           string `query:"alta_minima" doc:"Custo que subiu: alta mínima do custo da última compra sobre o cadastrado, em % (padrão 5)"`
	DiasDefasado         string `query:"dias_defasado" doc:"Custo defasado: dias sem atualizar o custo (padrão 90)"`
	DiasRuptura          string `query:"dias_ruptura" doc:"Giro do estoque: janela, em dias, da venda que caracteriza a ruptura (padrão 30)"`
	VendasPct            string `query:"vendas_pct" doc:"Projeções, «E se»: quanto as vendas mudam, em % (−100 a 500; padrão 0)"`
	DespesasPct          string `query:"despesas_pct" doc:"Projeções, «E se»: quanto as despesas mudam, em % (−100 a 500; padrão 0)"`
	CustosFixos          string `query:"custos_fixos" doc:"Projeções: custos fixos por mês, em reais (vazio = a média das despesas recorrentes)"`
	DiasInativo          string `query:"dias_inativo" doc:"Dias sem comprar (clientes inativos)"`
	DiasParado           string `query:"dias_parado" doc:"Estoque parado e Giro do estoque: dias sem vender (padrão 90)"`
	MinimoCompras        string `query:"minimo_compras" doc:"Mínimo de compras no histórico (clientes inativos)"`
	LojaID               string `query:"loja_id" doc:"Id da loja ou \"todas\" (só nos relatórios que aceitam loja)"`
	De                   string `query:"de" doc:"Data inicial AAAA-MM-DD"`
	Ate                  string `query:"ate" doc:"Data final AAAA-MM-DD"`
	Tipo                 string `query:"tipo"`
	Nome                 string `query:"nome"`
	Telefone             string `query:"telefone"`
	Email                string `query:"email"`
	Cidade               string `query:"cidade"`
	UF                   string `query:"uf"`
	Bairro               string `query:"bairro"`
	Ativo                string `query:"ativo"`
	Situacao             string `query:"situacao"`
	SitFin               string `query:"situacao_financeira"`
	ClienteID            string `query:"cliente_id"`
	SituacaoID           string `query:"situacao_id"`
	CanalID              string `query:"canal_id"`
	MotivoPerdaID        string `query:"motivo_perda_id"`
	MotivoPerdaEstoqueID string `query:"motivo_perda_estoque_id"`
	ItemID               string `query:"item_id"`
	ServicoID            string `query:"servico_id"`
	FormaID              string `query:"forma_id"`
	TransportadoraID     string `query:"transportadora_id"`
	CentroCustoID        string `query:"centro_custo_id"`
	EntregaDe            string `query:"entrega_de"`
	EntregaAte           string `query:"entrega_ate"`
	ConsiderarFrete      string `query:"considerar_frete"`
	ConsiderarDevolucoes string `query:"considerar_devolucoes"`
	Detalhado            string `query:"detalhado"`
	ExibirCanal          string `query:"exibir_canal"`
	VendedorID           string `query:"vendedor_id"`
	GrupoID              string `query:"grupo_id"`
	FornecedorID         string `query:"fornecedor_id"`
	Agrupar              string `query:"agrupar" doc:"Itens vendidos: cliente ou venda"`
	PlanoContaID         string `query:"plano_conta_id" doc:"Relatórios financeiros: conta do plano de contas"`
	ContaBancariaID      string `query:"conta_bancaria_id" doc:"Relatórios financeiros"`
	CompetenciaDe        string `query:"competencia_de" doc:"Relatórios financeiros: competência inicial AAAA-MM-DD"`
	CompetenciaAte       string `query:"competencia_ate" doc:"Relatórios financeiros: competência final AAAA-MM-DD"`
	ValorDe              string `query:"valor_de" doc:"Relatórios financeiros: valor total mínimo"`
	ValorAte             string `query:"valor_ate" doc:"Relatórios financeiros: valor total máximo"`
	Descricao            string `query:"descricao" doc:"Relatórios financeiros: texto da descrição"`
	Movimentacao         string `query:"movimentacao" doc:"Extrato: pagamentos ou recebimentos"`
	Entidade             string `query:"entidade" doc:"Relatórios financeiros: cliente, fornecedor, transportadora, funcionario ou outros"`
	ExibirTransferencias string `query:"exibir_transferencias" doc:"Relatórios financeiros: sim ou nao (padrão nao)"`
	SaldoAnterior        string `query:"saldo_anterior" doc:"Extrato: sim soma o saldo anterior ao saldo"`
	Codigo               string `query:"codigo" doc:"Relatórios de estoque: código interno ou de barras do produto"`
	PosicaoEm            string `query:"posicao_em" doc:"Relatório Estoque: saldo e custo no fim deste dia (AAAA-MM-DD), reconstruídos do razão de movimentos. Vazio ou hoje = saldo atual. Não combina com situacao_estoque"`
	SituacaoEstoque      string `query:"situacao_estoque" doc:"Relatórios de estoque: abaixo_minimo, zerado, negativo, acima_maximo, com_estoque, sem_estoque, minimo_alcancado ou maximo_alcancado"`
	Numero               string `query:"numero" doc:"Cotações: número da cotação"`
	Classe               string `query:"classe" doc:"Curva ABC: A, B ou C (mostra só as linhas dessa classe)"`
	Comparar             string `query:"comparar" doc:"Comparar lojas: anterior (padrão), ano_passado ou nenhum"`
	Base                 string `query:"base" doc:"Despesas (Pareto, recorrentes, fora do padrão): caixa (data da baixa, padrão) ou competencia"`
	OrdenarPor           string `query:"ordenar_por" doc:"Clientes que mais compram: valor_total ou quantidade (vale quando sort não vem)"`
	Ano                  string `query:"ano" doc:"Orçado × realizado: ano do orçamento (AAAA); vazio = ano atual"`
	TagID                string `query:"tag_id" doc:"Relatórios de itens e estoque: id da tag do produto"`
	AcimaLimite          string `query:"acima_limite" doc:"Crédito dos clientes: sim mostra só quem passou do limite"`
	AcimaPercentual      string `query:"acima_percentual" doc:"Crédito dos clientes: só quem usa mais que este % do limite"`
	SemLimite            string `query:"sem_limite" doc:"Crédito dos clientes: sim mostra só quem não tem limite definido"`
	Loja                 string `query:"loja" doc:"Orçado × realizado: geral (orçamento de todas as lojas) ou o id de uma loja"`
}

func (p RelatorioParams) pedido() Pedido {
	f := map[string]string{"alta_minima": p.AltaMinima, "dias_defasado": p.DiasDefasado, "dias_inativo": p.DiasInativo, "minimo_compras": p.MinimoCompras, "cliente_id": p.ClienteID, "situacao_id": p.SituacaoID, "canal_id": p.CanalID, "motivo_perda_id": p.MotivoPerdaID, "motivo_perda_estoque_id": p.MotivoPerdaEstoqueID, "item_id": p.ItemID, "servico_id": p.ServicoID, "forma_id": p.FormaID, "transportadora_id": p.TransportadoraID, "centro_custo_id": p.CentroCustoID, "entrega_de": p.EntregaDe, "entrega_ate": p.EntregaAte, "considerar_frete": p.ConsiderarFrete, "considerar_devolucoes": p.ConsiderarDevolucoes, "detalhado": p.Detalhado, "exibir_canal": p.ExibirCanal, "loja_id": p.LojaID, "de": p.De, "ate": p.Ate, "tipo": p.Tipo, "nome": p.Nome, "telefone": p.Telefone, "email": p.Email,
		"cidade": p.Cidade, "uf": p.UF, "bairro": p.Bairro, "ativo": p.Ativo, "situacao": p.Situacao, "situacao_financeira": p.SitFin, "vendedor_id": p.VendedorID, "grupo_id": p.GrupoID, "fornecedor_id": p.FornecedorID, "agrupar": p.Agrupar, "plano_conta_id": p.PlanoContaID, "conta_bancaria_id": p.ContaBancariaID, "competencia_de": p.CompetenciaDe, "competencia_ate": p.CompetenciaAte, "valor_de": p.ValorDe, "valor_ate": p.ValorAte, "descricao": p.Descricao, "movimentacao": p.Movimentacao, "entidade": p.Entidade, "exibir_transferencias": p.ExibirTransferencias, "saldo_anterior": p.SaldoAnterior, "codigo": p.Codigo, "situacao_estoque": p.SituacaoEstoque, "posicao_em": p.PosicaoEm, "numero": p.Numero, "classe": p.Classe, "ordenar_por": p.OrdenarPor, "mes": p.Mes, "marca": p.Marca, "modelo": p.Modelo, "comissao_percentual": p.ComissaoPercentual, "comissao_valor": p.ComissaoValor, "exibir_comissao_bruta": p.ExibirComissaoBruta, "regra_liberacao": p.RegraLiberacao, "situacao_comissao": p.SituacaoComissao, "usuario_id": p.UsuarioID, "acao": p.Acao, "resultado": p.Resultado, "natureza": p.Natureza, "dias_parado": p.DiasParado, "data_base": p.DataBase, "criterio": p.Criterio, "faixas": p.Faixas, "ano": p.Ano, "loja": p.Loja, "tag_id": p.TagID, "acima_limite": p.AcimaLimite, "acima_percentual": p.AcimaPercentual, "sem_limite": p.SemLimite, "base": p.Base, "comparar": p.Comparar, "dias_ruptura": p.DiasRuptura, "vendas_pct": p.VendasPct, "despesas_pct": p.DespesasPct, "custos_fixos": p.CustosFixos}
	var cols []string
	if strings.TrimSpace(p.Colunas) != "" {
		cols = strings.Split(p.Colunas, ",")
	}
	return Pedido{Filtros: f, Colunas: cols, Sort: p.Sort, Order: p.Order}
}

const xlsxMime = "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"

func (s *Service) Register(api huma.API) {
	sec := httpapi.Bearer
	tag := []string{"Relatórios"}
	s.registrarAliquotas(api)
	s.registrarConta(api)
	s.registrarSimulacao(api)
	s.registrarPersonalizados(api)
	s.registrarCarteira(api)
	s.registrarRFM(api)
	huma.Register(api, huma.Operation{OperationID: "listar-relatorios", Method: http.MethodGet, Path: "/relatorios", Summary: "Catálogo dos relatórios que o usuário pode ver", Tags: tag, Security: sec},
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body []RelatorioInfo }, error) {
			l, err := s.Catalogo(ctx)
			return &struct{ Body []RelatorioInfo }{l}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "gerar-relatorio", Method: http.MethodGet, Path: "/relatorios/{id}", Summary: "Gerar um relatório (JSON, paginado)", Tags: tag, Security: sec},
		func(ctx context.Context, in *struct {
			RelatorioParams
			Page    int `query:"page" default:"1" minimum:"1"`
			PerPage int `query:"per_page" default:"25" minimum:"1" maximum:"500"`
		}) (*struct{ Body RelatorioResultado }, error) {
			p := in.pedido()
			p.Page, p.PerPage = in.Page, in.PerPage
			r, err := s.Gerar(ctx, in.ID, p)
			return &struct{ Body RelatorioResultado }{r}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "pedir-exportacao-relatorio", Method: "POST", Path: "/relatorios/{id}/aprovacao", Summary: "Solicitar autorização para exportar o relatório", Tags: tag, Security: sec, DefaultStatus: 204},
		func(ctx context.Context, in *struct {
			RelatorioParams
			Body struct {
				Motivo string `json:"motivo" minLength:"1" maxLength:"300"`
			}
		}) (*struct{}, error) {
			p := in.pedido()
			p.pedirAprovacao = true
			p.MotivoExportacao = in.Body.Motivo
			_, err := s.Tabela(ctx, in.ID, p)
			return nil, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "autorizar-impressao-relatorio", Method: http.MethodGet, Path: "/relatorios/{id}/impressao", Summary: "Autorizar a impressão pela tela (motivo, aprovação e identificação, como na exportação)", Tags: tag, Security: sec},
		func(ctx context.Context, in *struct {
			RelatorioParams
			Page    int    `query:"page" minimum:"1" doc:"Página que está na tela (só vale para um relatório acima do limite de linhas)"`
			PerPage int    `query:"per_page" minimum:"1" maximum:"500" doc:"Linhas por página da tela; sem ele, um relatório acima do limite não imprime"`
			Motivo  string `header:"X-Motivo-Exportacao" maxLength:"3605"`
		}) (*struct{ Body ImpressaoAutorizada }, error) {
			p := in.pedido()
			p.MotivoExportacao, p.Page, p.PerPage = in.Motivo, in.Page, in.PerPage
			r, err := s.AutorizarImpressao(ctx, in.ID, p)
			return &struct{ Body ImpressaoAutorizada }{r}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "exportar-relatorio", Method: http.MethodGet, Path: "/relatorios/{id}/exportar", Summary: "Exportar um relatório (xlsx ou csv, sem paginação, até 50 mil linhas)", Tags: tag, Security: sec},
		func(ctx context.Context, in *struct {
			RelatorioParams
			Motivo  string `header:"X-Motivo-Exportacao" maxLength:"3605"`
			Formato string `query:"formato" enum:"xlsx,csv" default:"xlsx"`
		}) (*httpapi.FileOutput, error) {
			p := in.pedido()
			p.MotivoExportacao = in.Motivo
			b, nome, err := s.Exportar(ctx, in.ID, p, in.Formato)
			if err != nil {
				return nil, httpapi.Err(ctx, err)
			}
			mime := xlsxMime
			if in.Formato == "csv" {
				mime = "text/csv; charset=utf-8"
			}
			return &httpapi.FileOutput{ContentType: mime, ContentDisposition: httpapi.Disposicao("attachment", nome), Body: b}, nil
		})
}
