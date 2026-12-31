package relatorios

import (
	"context"
	"fmt"
	"nitrous/api/internal/cadastros"
	"nitrous/api/internal/platform/acessolog"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/aprovacao"
	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/anexo"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/planilha"
)

// TetoPadrao é o máximo de linhas de uma exportação: acima disso o usuário precisa filtrar.
const TetoPadrao = 50000

const (
	tempoLimite  = 30 * time.Second
	porPaginaMax = 500
)

type Service struct {
	db       *db.DB
	catalogo []*Def
	// Teto é o máximo de linhas que a exportação aceita (os testes o reduzem).
	Teto int
	// calculos guarda por poucos segundos o resultado dos relatórios personalizados (paginação sem recalcular).
	calculos cacheCalculos
}

func NewService(d *db.DB) *Service {
	return &Service{db: d, catalogo: catalogoPadrao(), Teto: TetoPadrao}
}

// Registrar acrescenta um relatório ao catálogo (usado na montagem e nos testes).
func (s *Service) Registrar(d *Def) { s.catalogo = append(s.catalogo, d) }

// Pedido é o que o usuário pede a um relatório: o mesmo para HTTP e MCP.
type Pedido struct {
	MotivoExportacao string
	pedirAprovacao   bool
	impressao        bool
	Filtros          map[string]string
	Colunas          []string // ids; vazio = as colunas padrão
	Sort             string   // id da coluna; vazio = a ordem padrão
	Order            string   // asc ou desc
	Page             int
	PerPage          int
	Teto             int  // limite de linhas deste pedido, abaixo do teto do serviço (o relatório agendado usa um menor); 0 = o do serviço
	tela             bool // pedido da tela (não exportação): o aviso de excesso de linhas é outro
}

type RelatorioBloco struct {
	GruposRecolhiveis []string          `json:"grupos_recolhiveis,omitempty" doc:"Classificações com descendentes"`
	Titulo            string            `json:"titulo" doc:"Nome da aba, quando o relatório tem mais de uma (ex.: Lançamentos, Totais por entidade)"`
	Colunas           []RelatorioColuna `json:"colunas"`
	Linhas            [][]string        `json:"linhas" doc:"Uma lista de células por linha, na ordem de colunas"`
	ColunaProduto     string            `json:"coluna_produto,omitempty" doc:"Id da coluna que nomeia o produto; a tela mostra a foto ao lado"`
	Fotos             []string          `json:"fotos,omitempty" doc:"Foto principal do produto de cada linha, na ordem de linhas (e de cada grupo, em grupos); vazio = sem foto"`
}

type RelatorioResultado struct {
	Inativos      *RelatorioInativosResumo `json:"inativos,omitempty" required:"false"`
	AcoesInativos []RelatorioInativoAcao   `json:"acoes_inativos,omitempty" required:"false" doc:"Ações dos clientes inativos na mesma ordem das linhas"`
	AcoesCusto    []RelatorioCustoAcao     `json:"acoes_custo,omitempty" required:"false" doc:"Custo que subiu e Custo defasado: o que «Atualizar custo» precisa, na mesma ordem das linhas"`
	Pagamentos    []RelatorioCartao        `json:"pagamentos"`
	Impostos      []RelatorioCartao        `json:"impostos" doc:"Bloco Impostos dos relatórios fiscais"`
	ID            string                   `json:"id"`
	Titulo        string                   `json:"titulo"`
	Cartoes       []RelatorioCartao        `json:"cartoes"`
	Blocos        []RelatorioBloco         `json:"blocos"`
	// Grupos vem só nos relatórios agrupados (itens vendidos); neles o bloco fica sem linhas e total conta os grupos.
	Grupos []RelatorioGrupo `json:"grupos"`
	// Grafico vem só na Curva ABC.
	Grafico *RelatorioGrafico `json:"grafico,omitempty"`
	Total   int               `json:"total" doc:"Linhas do filtro (ou grupos, nos relatórios agrupados), somando as páginas"`
	Page    int               `json:"page"`
	PerPage int               `json:"per_page"`
	Filtros map[string]string `json:"filtros_aplicados"`
	// Aviso é um texto de atenção do relatório (ex.: Estoque numa data com saldo gravado diferente do razão).
	Aviso string `json:"aviso,omitempty" required:"false" doc:"Texto de atenção do relatório; vazio quando não há"`
	// ImpressaoControlada (PRINT-02): a empresa pede motivo, aprovação ou identificação para o que sai; a tela pede autorização antes de imprimir.
	ImpressaoControlada bool `json:"impressao_controlada,omitempty" required:"false" doc:"A impressão exige autorização prévia (GET /relatorios/{id}/impressao)"`
}

// RelatorioGrupo é um cartão recolhível da lista agrupada: o cliente ou a venda, o resumo e as linhas nas colunas do bloco.
type RelatorioGrupo struct {
	Titulo     string     `json:"titulo"`
	Subtitulo  string     `json:"subtitulo"`
	Itens      int        `json:"itens"`
	Quantidade string     `json:"quantidade"`
	Total      string     `json:"total"`
	Linhas     [][]string `json:"linhas"`
	Fotos      []string   `json:"fotos,omitempty" doc:"Foto principal do produto de cada linha do grupo; vazio = sem foto"`
}

func (s *Service) achar(id string) (*Def, error) {
	for _, d := range s.catalogo {
		if d.Info.ID == id {
			return d, nil
		}
	}
	return nil, apperr.NotFound("Relatório")
}

// comDinamicas devolve o relatório com as colunas e filtros que dependem dos dados da empresa (ex.: uma por tabela de preço).
func (s *Service) comDinamicas(ctx context.Context, d *Def) (*Def, error) {
	if !temColunasDaEmpresa(d) {
		return d, nil
	}
	var out *Def
	err := s.db.Tx(ctx, func(tx pgx.Tx) (err error) {
		out, err = colunasDaEmpresa(ctx, tx, d)
		return err
	})
	return out, err
}

func temColunasDaEmpresa(d *Def) bool {
	return d.Info.ID == "logs" || d.Dinamicas != nil || len(d.Extras) > 0
}

// colunasDaEmpresa devolve uma cópia do relatório completada na transação do chamador.
func colunasDaEmpresa(ctx context.Context, tx pgx.Tx, d *Def) (*Def, error) {
	c := *d
	c.Info.Colunas, c.Info.Filtros = slices.Clone(d.Info.Colunas), slices.Clone(d.Info.Filtros)
	if d.Info.ID == "logs" {
		rows, err := tx.Query(ctx, "SELECT id::text,nome FROM users ORDER BY nome,id")
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		opcoes := []RelatorioOpcao{}
		for rows.Next() {
			var o RelatorioOpcao
			if err := rows.Scan(&o.Valor, &o.Rotulo); err != nil {
				return nil, err
			}
			opcoes = append(opcoes, o)
		}
		for i := range c.Info.Filtros {
			if c.Info.Filtros[i].ID == "usuario_id" {
				c.Info.Filtros[i].Opcoes = opcoes
			}
		}
		return &c, rows.Err()
	}
	if d.Dinamicas != nil {
		extra, err := d.Dinamicas(ctx, tx)
		if err != nil {
			return nil, err
		}
		c.Info.Colunas = append(c.Info.Colunas, extra...)
	}
	return &c, comExtras(ctx, tx, &c)
}

func pode(ctx context.Context, d *Def) bool {
	for _, p := range d.Perms {
		permitido := false
		for _, alternativa := range strings.Split(p, "|") {
			permitido = permitido || perms.Has(ctx, alternativa)
		}
		if !permitido {
			return false
		}
	}
	return true
}

func exigir(ctx context.Context, d *Def) error {
	for _, p := range d.Perms {
		if err := perms.Require(ctx, p); err != nil {
			return err
		}
	}
	return nil
}

// colunasVisiveis tira as colunas de custo de quem não tem relatorios.custos.ver e as de classe oculta para a pessoa (PERM-17).
func colunasVisiveis(cols []RelatorioColuna, verCustos bool, campos map[string]string) []RelatorioColuna {
	out := make([]RelatorioColuna, 0, len(cols))
	for _, c := range cols {
		if (!c.Custo || verCustos) && campos[acesso.ClasseDaColuna(c.ID)] != acesso.CampoOcultar && !(c.ValorCompra && acesso.CustoOcultoEm(campos)) {
			c.Ordenavel = c.Ordem != ""
			out = append(out, c)
		}
	}
	return out
}

// Catalogo devolve só os relatórios que o usuário pode ver, sem as colunas de custo se ele não puder vê-las.
func (s *Service) Catalogo(ctx context.Context) ([]RelatorioInfo, error) {
	if _, err := perms.Principal(ctx); err != nil {
		return nil, err
	}
	ver := perms.PodeVerCustos(ctx)
	out := []RelatorioInfo{}
	var defs []*Def
	// uma transação para o catálogo inteiro (e os campos extras lidos uma vez), não uma por relatório
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		ctx := cadastros.ComCacheExtras(ctx)
		for _, d := range s.catalogo {
			if !pode(ctx, d) || !abertoAoSuporte(ctx, d.Info.ID) {
				continue
			}
			if temColunasDaEmpresa(d) {
				var err error
				if d, err = colunasDaEmpresa(ctx, tx, d); err != nil {
					return err
				}
			}
			defs = append(defs, d)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	for _, d := range defs {
		info := d.Info
		info.Colunas = colunasVisiveis(info.Colunas, ver, authctx.Atual(ctx).Campos)
		// listas nunca são null no contrato: copia os filtros e dá [] às opções que o relatório não declarou
		filtros := make([]RelatorioFiltro, 0, len(info.Filtros)+1)
		for _, f := range info.Filtros {
			if f.Opcoes == nil {
				f.Opcoes = []RelatorioOpcao{}
			}
			filtros = append(filtros, f)
		}
		info.Filtros = filtros
		if d.AceitaLoja {
			info.Filtros = append([]RelatorioFiltro{{ID: "loja_id", Rotulo: "Loja", Tipo: TipoTexto, Opcoes: []RelatorioOpcao{}}}, info.Filtros...)
		}
		out = append(out, info)
	}
	return out, nil
}

func resolverColunas(d *Def, pedidas []string, verCustos bool, campos ...map[string]string) ([]RelatorioColuna, error) {
	todas := colunasVisiveis(d.Info.Colunas, verCustos, restricoes(campos))
	if len(pedidas) == 0 {
		var padrao []RelatorioColuna
		for _, c := range todas {
			if c.Padrao {
				padrao = append(padrao, c)
			}
		}
		return padrao, nil
	}
	var out []RelatorioColuna
	for _, id := range pedidas {
		id = strings.TrimSpace(id)
		if id == "" {
			continue
		}
		i := slices.IndexFunc(todas, func(c RelatorioColuna) bool { return c.ID == id })
		if i < 0 {
			return nil, apperr.Invalid(map[string]string{"colunas": "Coluna desconhecida: " + id + "."})
		}
		if !slices.ContainsFunc(out, func(c RelatorioColuna) bool { return c.ID == id }) {
			out = append(out, todas[i])
		}
	}
	if len(out) == 0 {
		return nil, apperr.Invalid(map[string]string{"colunas": "Escolha ao menos uma coluna."})
	}
	return out, nil
}

func ordemSQL(d *Def, sort string, verCustos bool, restr ...map[string]string) (string, error) {
	campos := restricoes(restr)
	visiveis := colunasVisiveis(d.Info.Colunas, verCustos, campos)
	// PERM-17: ordenar pelo que se vê só mascarado revelaria a ordem dos valores
	visiveis = slices.DeleteFunc(visiveis, func(c RelatorioColuna) bool { return campos[acesso.ClasseDaColuna(c.ID)] != "" })
	if sort == "" {
		sort = d.Info.OrdemPadrao
		// a ordem padrão pode ser coluna de custo: sem a permissão, cai na primeira coluna visível que ordena
		if !slices.ContainsFunc(visiveis, func(c RelatorioColuna) bool { return c.ID == sort && c.Ordem != "" }) {
			if i := slices.IndexFunc(visiveis, func(c RelatorioColuna) bool { return c.Ordem != "" }); i >= 0 {
				sort = visiveis[i].ID
			}
		}
	}
	for _, c := range visiveis {
		if c.ID == sort && c.Ordem != "" {
			return c.Ordem, nil
		}
	}
	return "", apperr.Invalid(map[string]string{"sort": "Este relatório não ordena por " + sort + "."})
}

type consultado struct {
	d       *Def
	colunas []RelatorioColuna
	saida   Saida
	filtros map[string]string
}

// consultar valida o pedido e roda o relatório numa transação (RLS) com tempo limite.
// Na exportação não há página: vai até o teto de linhas.
func (s *Service) consultar(ctx context.Context, id string, p Pedido, exportar bool) (consultado, error) {
	d, err := s.achar(id)
	if err != nil {
		return consultado{}, err
	}
	if err := exigir(ctx, d); err != nil {
		return consultado{}, err
	}
	if !abertoAoSuporte(ctx, id) {
		return consultado{}, apperr.ForbiddenCode("suporte-somente-leitura", "Este relatório não está disponível ao acesso de suporte.")
	}
	if d, err = s.comDinamicas(ctx, d); err != nil {
		return consultado{}, err
	}
	ver := perms.PodeVerCustos(ctx)
	filtros, err := validarFiltros(d, p.Filtros)
	if err != nil {
		return consultado{}, err
	}
	if d.PeriodoMes && filtros["de"] == "" && filtros["ate"] == "" {
		hoje := br.HojeData()
		filtros["de"] = hoje.Format("2006-01") + "-01"
		filtros["ate"] = br.FimMes(hoje).Format("2006-01-02")
	}
	// «Ordenar por» do filtro vale como a coluna de ordenação, se o pedido não trouxer uma.
	if v := filtros["ordenar_por"]; v != "" && p.Sort == "" {
		p.Sort = v
	}
	campos := authctx.Atual(ctx).Campos
	if err := recusarFiltroProtegido(campos, filtros); err != nil {
		return consultado{}, err
	}
	cols, err := resolverColunas(d, p.Colunas, ver, campos)
	if err != nil {
		return consultado{}, err
	}
	if id == "logs" && (exportar || len(p.Colunas) == 0) {
		cols = comChavesDoLog(d, cols)
	}
	if id == "comissoes-produtos" || id == "comissoes-servicos" {
		if filtros["comissao_percentual"] == "sim" {
			if filtros["comissao_valor"] == "nao" {
				cols = slices.DeleteFunc(cols, func(c RelatorioColuna) bool { return c.ID == "comissao" })
			}
			for _, col := range d.Info.Colunas {
				if col.ID == "percentual" && !slices.ContainsFunc(cols, func(c RelatorioColuna) bool { return c.ID == "percentual" }) {
					cols = append(cols, col)
				}
			}
		}
	}
	if id == "comissao-financeira" && filtros["exibir_comissao_bruta"] == "sim" {
		for _, col := range d.Info.Colunas {
			if col.ID == "bruta" && !slices.ContainsFunc(cols, func(c RelatorioColuna) bool { return c.ID == "bruta" }) {
				cols = append(cols, col)
			}
		}
	}
	if id == "vendas" && filtros["exibir_canal"] == "sim" && !slices.ContainsFunc(cols, func(c RelatorioColuna) bool { return c.ID == "canal" }) {
		for _, col := range d.Info.Colunas {
			if col.ID == "canal" {
				cols = append(cols, col)
			}
		}
	}
	if id == "estoque" { // EST-05: numa data passada não há preço de venda histórico, então as colunas de preço saem
		if _, passada, _ := fimDoDiaPassado(filtros["posicao_em"]); passada {
			cols = semColunasPreco(cols)
		}
	}
	ordem, err := ordemSQL(d, p.Sort, ver, campos)
	if err != nil {
		return consultado{}, err
	}
	if p.Order != "" && p.Order != "asc" && p.Order != "desc" {
		return consultado{}, apperr.Invalid(map[string]string{"order": "Use asc ou desc."})
	}
	desc := p.Order == "desc"
	if p.Order == "" {
		desc = d.Info.OrdemDesc
	}
	c := Consulta{F: filtros, Colunas: cols, OrdemSQL: ordem, Desc: desc, VerCustos: ver, Extras: d.extras}
	if exportar {
		c.Limite, c.Exportar = s.tetoDe(p), true
	} else {
		if p.PerPage <= 0 {
			p.PerPage = 25
		}
		if p.PerPage > porPaginaMax {
			return consultado{}, apperr.Invalid(map[string]string{"per_page": fmt.Sprintf("O máximo é %d por página.", porPaginaMax)})
		}
		if p.Page <= 0 {
			p.Page = 1
		}
		c.Limite, c.Offset = p.PerPage, (p.Page-1)*p.PerPage //janela:ok motor de relatórios: único lugar que calcula o Offset da Consulta (teto por relatório)
	}
	ctx, cancel := context.WithTimeout(ctx, tempoLimite)
	defer cancel()
	var out Saida
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SET LOCAL statement_timeout = '30s'"); err != nil {
			return err
		}
		if d.AceitaLoja {
			c.Lojas, c.LojasFiltrar, err = resolverLojas(ctx, tx, filtros)
			if err != nil {
				return err
			}
		}
		if out, err = d.Run(ctx, tx, c); err != nil {
			return err
		}
		if exportar || d.ColunaProduto == "" { // arquivo não leva foto
			return nil
		}
		return fotosDasLinhas(ctx, tx, d.ChaveProduto, &out)
	})
	if err != nil {
		return consultado{}, err
	}
	if exportar && out.Total > s.tetoDe(p) && p.impressao {
		return consultado{}, apperr.InvalidMsg(fmt.Sprintf("O relatório tem %d linhas e o máximo para imprimir é %d. Filtre por período ou por outro campo e tente novamente.", out.Total, s.tetoDe(p)))
	}
	if exportar && out.Total > s.tetoDe(p) && p.tela {
		return consultado{}, apperr.InvalidMsg(fmt.Sprintf("Refine os filtros: o relatório tem mais de %s linhas.", br.MilharInt(s.tetoDe(p))))
	}
	if exportar && out.Total > s.tetoDe(p) {
		return consultado{}, apperr.InvalidMsg(fmt.Sprintf("O relatório tem %d linhas e o máximo para exportar é %d. Filtre por período ou por outro campo e tente novamente.", out.Total, s.tetoDe(p)))
	}
	protegerLinhas(campos, out.Linhas)
	for _, g := range out.Grupos {
		protegerLinhas(campos, g.Linhas)
	}
	for _, e := range out.Extras {
		protegerLinhas(campos, e.Linhas)
	}
	semValorDeCompra(campos, d.Info.Colunas, &out)
	cartoes := make([]RelatorioCartao, 0, len(out.Cartoes))
	for _, ct := range out.Cartoes {
		if !ct.Custo || ver {
			cartoes = append(cartoes, ct)
		}
	}
	out.Cartoes = cartoes
	// o relatório pode renomear colunas conforme os filtros (ex.: as faixas do aging)
	if len(out.Titulos) > 0 {
		cols = slices.Clone(cols)
		for i := range cols {
			if t, ok := out.Titulos[cols[i].ID]; ok {
				cols[i].Titulo = t
			}
		}
	}
	return consultado{d: d, colunas: cols, saida: out, filtros: filtros}, nil
}

func celulas(cols []RelatorioColuna, linhas []map[string]string) [][]string {
	out := make([][]string, len(linhas))
	for i, l := range linhas {
		row := make([]string, len(cols))
		for j, c := range cols {
			row[j] = l[c.ID]
		}
		out[i] = row
	}
	return out
}

// fotosDasLinhas põe em cada linha da página a foto do produto dela (chave oculta «_foto»), numa consulta só.
func fotosDasLinhas(ctx context.Context, tx pgx.Tx, chave string, saida *Saida) error {
	type linhaFoto struct {
		l    map[string]string
		foto *uuid.UUID
	}
	linhas := []linhaFoto{}
	for _, l := range saida.Linhas {
		linhas = append(linhas, linhaFoto{l: l})
	}
	for _, g := range saida.Grupos {
		for _, l := range g.Linhas {
			linhas = append(linhas, linhaFoto{l: l})
		}
	}
	if err := anexo.PreencherFotos(ctx, tx, linhas, func(x *linhaFoto) (uuid.UUID, **uuid.UUID) {
		id, _ := uuid.Parse(x.l[chave]) // linha sem item (ex.: total) fica sem foto
		return id, &x.foto
	}); err != nil {
		return err
	}
	for _, x := range linhas {
		if x.foto != nil {
			x.l["_foto"] = x.foto.String()
		}
	}
	return nil
}

// fotos devolve a foto de cada linha, na ordem delas ("" = sem foto); nil quando a coluna do produto não está na tela.
func fotos(coluna string, linhas []map[string]string) []string {
	if coluna == "" {
		return nil
	}
	out := make([]string, len(linhas))
	for i, l := range linhas {
		out[i] = l["_foto"]
	}
	return out
}

// O limite inclui a primeira página e se aplica também às receitas personalizadas. Devolve se a impressão da tela precisa de
// autorização (PRINT-02).
func (s *Service) conferirPagina(ctx context.Context, total, pagina, tamanho int) (bool, error) {
	var cfg aprovacao.ConfigSaida
	if err := s.db.Tx(ctx, func(tx pgx.Tx) (e error) { cfg, e = aprovacao.PoliticaDaTela(ctx, tx, "relatorios"); return }); err != nil {
		return false, err
	}
	if limite := cfg.AprovarAcima; limite != nil && total > *limite && pagina > *limite/tamanho {
		return false, apperr.ConflictCode(aprovacao.CodigoNecessaria, fmt.Sprintf("A tela mostra até %d linhas deste relatório. Para consultar mais, exporte mediante a aprovação de outro usuário.", *limite))
	}
	return cfg.Controla(), nil
}

// Gerar roda o relatório e devolve a página pedida.
func (s *Service) Gerar(ctx context.Context, id string, p Pedido) (RelatorioResultado, error) {
	r, err := s.consultar(ctx, id, p, false)
	if err != nil {
		return RelatorioResultado{}, err
	}
	if p.Page <= 0 {
		p.Page = 1
	}
	if p.PerPage <= 0 {
		p.PerPage = 25
	}
	controlada, err := s.conferirPagina(ctx, r.saida.Total, p.Page, p.PerPage)
	if err != nil {
		return RelatorioResultado{}, err
	}
	colunaProduto := ""
	if slices.ContainsFunc(r.colunas, func(c RelatorioColuna) bool { return c.ID == r.d.ColunaProduto }) {
		colunaProduto = r.d.ColunaProduto
	}
	grupos := make([]RelatorioGrupo, len(r.saida.Grupos))
	for i, g := range r.saida.Grupos {
		grupos[i] = RelatorioGrupo{Titulo: g.Titulo, Subtitulo: g.Subtitulo, Itens: g.Itens, Quantidade: g.Quantidade, Total: g.Total, Linhas: celulas(r.colunas, g.Linhas), Fotos: fotos(colunaProduto, g.Linhas)}
	}
	blocos := []RelatorioBloco{{Titulo: r.saida.TituloLinhas, Colunas: r.colunas, Linhas: celulas(r.colunas, r.saida.Linhas), ColunaProduto: colunaProduto, Fotos: fotos(colunaProduto, r.saida.Linhas)}}
	if id == "plano-de-contas" {
		for _, l := range r.saida.Linhas {
			if l["tem_filhos"] == "true" {
				blocos[0].GruposRecolhiveis = append(blocos[0].GruposRecolhiveis, l["classificacao"])
			}
		}
	}
	for _, e := range r.saida.Extras {
		blocos = append(blocos, RelatorioBloco{Titulo: e.Titulo, Colunas: e.Colunas, Linhas: celulas(e.Colunas, e.Linhas)})
	}
	var acoes []RelatorioInativoAcao
	if r.saida.Inativos != nil {
		for _, l := range r.saida.Linhas {
			acoes = append(acoes, RelatorioInativoAcao{ClienteID: l["cliente_id"], Celular: l["celular"]})
		}
	}

	var acoesCusto []RelatorioCustoAcao
	if r.saida.AcoesCusto {
		acoesCusto = acoesCustoDe(r.saida.Linhas)
	}

	return RelatorioResultado{
		AcoesCusto: acoesCusto, Grupos: grupos, Pagamentos: r.saida.Pagamentos, Impostos: r.saida.Impostos, ID: r.d.Info.ID, Titulo: r.d.Info.Titulo, Cartoes: r.saida.Cartoes,
		Blocos: blocos, Grafico: r.saida.Grafico, Inativos: r.saida.Inativos, AcoesInativos: acoes,
		Total: r.saida.Total, Page: p.Page, PerPage: p.PerPage, Filtros: r.filtros, Aviso: r.saida.Aviso, ImpressaoControlada: controlada,
	}, nil
}

func (s *Service) tetoDe(p Pedido) int {
	if p.Teto > 0 && p.Teto < s.Teto {
		return p.Teto
	}
	return s.Teto
}

// Tabela é o relatório já em colunas e linhas de texto, com as colunas que a pessoa pode ver (sem custo, se ela não pode vê-lo).
// Exportação, relatório agendado e e-mail usam a mesma tabela, então os arquivos sempre batem com a tela.
type Tabela struct {
	origem    string
	Titulo    string     // título que aparece no PDF
	Aba       string     // nome da aba do XLSX (até 31 caracteres)
	Arquivo   string     // nome do arquivo, sem a extensão
	Cabecalho []string   // títulos das colunas
	Linhas    [][]string // uma lista de células por linha
	Periodo   string     // texto livre sob o título do PDF (ex.: «01/12/2026 a 31/12/2026»)
	// SemColunas: o envio agendado tirou do arquivo colunas salvas que o perfil de quem recebe não mostra.
	SemColunas bool
}

// Codificar gera o arquivo no formato pedido (xlsx, csv ou pdf) e devolve também o nome com a extensão.
func (t Tabela) Codificar(formato string) ([]byte, string, error) {
	switch formato {
	case "csv":
		b, err := planilha.ToCSV(t.Cabecalho, t.Linhas)
		return b, t.Arquivo + ".csv", err
	case "xlsx":
		b, err := planilha.XLSXComOrigem(t.Aba, t.Cabecalho, t.Linhas, t.origem)
		return b, t.Arquivo + ".xlsx", err
	case "pdf":
		b, err := planilha.PDFComOrigem(t.Titulo, t.Periodo, t.Cabecalho, t.Linhas, t.origem)
		return b, t.Arquivo + ".pdf", err
	}
	return nil, "", apperr.Invalid(map[string]string{"formato": "Use xlsx, csv ou pdf."})
}

// semAba troca os caracteres que o Excel recusa no nome da aba («Despesas: Pareto» derrubava o arquivo).
var semAba = strings.NewReplacer(":", " -", "\\", "-", "/", "-", "?", "", "*", "", "[", "(", "]", ")")

// abaXLSX limita o título ao tamanho da aba do Excel.
func abaXLSX(titulo string) string {
	aba := []rune(semAba.Replace(titulo))
	if len(aba) > 31 {
		aba = aba[:31]
	}
	return string(aba)
}

// Tabela roda o relatório sem paginação (até o teto de linhas) com os filtros do pedido.
func (s *Service) Tabela(ctx context.Context, id string, p Pedido) (Tabela, error) {
	r, err := s.consultar(ctx, id, p, true)
	if err != nil {
		return Tabela{}, err
	}
	header := make([]string, len(r.colunas))
	for i, c := range r.colunas {
		header[i] = c.Titulo
	}
	linhas := celulas(r.colunas, r.saida.Linhas)
	// no arquivo, a data sai DD/MM/AAAA e o campo personalizado de número «1.234,5» (a tela formata sozinha)
	for j, c := range r.colunas {
		switch {
		case c.Tipo == TipoData:
			formatarColuna(linhas, j, br.DataBR)
		case c.Tipo == TipoNumero && strings.HasPrefix(c.ID, prefixoColunaExtra):
			formatarColuna(linhas, j, br.Numero)
		}
	}
	return s.protegerSaida(ctx, p, Tabela{Titulo: r.d.Info.Titulo, Aba: abaXLSX(r.d.Info.Titulo), Arquivo: "relatorio-" + r.d.Info.ID + "-" + br.Hoje(),
		Cabecalho: header, Linhas: linhas, Periodo: periodoDosFiltros(r.filtros)})
}

// formatarColuna reescreve a coluna j das linhas que vão para o arquivo (br.DataBR deixa como veio o que não é data).
func formatarColuna(linhas [][]string, j int, formatar func(string) string) {
	for i := range linhas {
		linhas[i][j] = formatar(linhas[i][j])
	}
}

// periodoDosFiltros escreve «de a até» quando o relatório tem período.
func periodoDosFiltros(f map[string]string) string {
	de, ate := f["de"], f["ate"]
	if de == "" || ate == "" {
		return ""
	}
	return br.DataBR(de) + " a " + br.DataBR(ate)
}

// Exportar gera o arquivo (xlsx ou csv) com as mesmas colunas e filtros, sem paginação e até o teto de linhas.
func (s *Service) Exportar(ctx context.Context, id string, p Pedido, formato string) ([]byte, string, error) {
	if formato != "csv" && formato != "xlsx" {
		return nil, "", apperr.Invalid(map[string]string{"formato": "Use xlsx ou csv."})
	}
	t, err := s.Tabela(ctx, id, p)
	if err != nil {
		return nil, "", err
	}
	return s.codificarComTrilha(ctx, t, formato)
}
func (s *Service) codificarComTrilha(ctx context.Context, t Tabela, formato string) ([]byte, string, error) {
	b, nome, err := t.Codificar(formato)
	if err != nil {
		return nil, "", err
	}
	if err = acessolog.Arquivo(ctx, s.db, "relatorios", "relatorios", formato, len(t.Linhas)); err != nil {
		return nil, "", err
	}
	return b, nome, nil
}
