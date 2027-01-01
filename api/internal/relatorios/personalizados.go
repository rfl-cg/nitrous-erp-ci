package relatorios

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/texto"
)

// Relatórios personalizados (R-14). Um relatório salvo é uma «receita» sobre um relatório do catálogo (a fonte): quais
// colunas, filtros, agrupamento, tabela dinâmica por mês, fórmulas e totais. Quem abre roda a fonte com as próprias
// permissões (e o custo só com relatorios.custos.ver) e o motor (personalizados_motor.go) só calcula sobre as linhas.
// Nenhuma parte da receita vira SQL ou código: os filtros passam pela validação da fonte e as fórmulas pelo avaliador próprio.

// PermPersonalizados é a permissão de salvar, alterar e compartilhar relatórios personalizados.
// maxItensDef limita colunas de uma receita e grupos de compartilhamento.
const maxItensDef = 50

// tempoMotor é o prazo do cálculo em memória (o SQL tem o próprio timeout).
const tempoMotor = 20 * time.Second

const PermPersonalizados = "relatorios.personalizados.editar"

// fontesPersonalizadas são os relatórios do catálogo que servem de fonte (a mesma regra de acesso e de custo de cada um).
var fontesPersonalizadas = []string{"vendas", "itens-vendidos", "compras", "contas-a-receber", "contas-a-pagar", "estoque", "clientes"}

// FormulaPersonalizada é uma coluna calculada: Expressao usa colunas numéricas entre colchetes, ex.: ([valor]-[custo])/[valor]*100.
type FormulaPersonalizada struct {
	ID        string `json:"id" pattern:"^f[0-9]{1,2}$" doc:"f1, f2… (outras fórmulas podem usar apenas as anteriores)"`
	Titulo    string `json:"titulo" minLength:"1" maxLength:"40" jsonschema:"título da coluna calculada (até 40 caracteres)"`
	Expressao string `json:"expressao" maxLength:"300" doc:"Números, [coluna], + - * /, parênteses e abs, round, min, max, media. Divisão por zero dá célula vazia"`
	Tipo      string `json:"tipo,omitempty" enum:"numero,dinheiro,percentual" required:"false" jsonschema:"Formato do resultado. Valores: numero, dinheiro, percentual; vazio: numero"`
}

// PivotPersonalizado põe os meses de uma coluna de data como colunas do resultado.
type PivotPersonalizado struct {
	Data      string `json:"data" doc:"Coluna de data da fonte; cada mês corresponde a uma coluna"`
	Medida    string `json:"medida" doc:"Coluna numérica da fonte (ou id de uma fórmula) somada em cada mês" jsonschema:"Coluna numérica da fonte ou id de uma fórmula; qtd_linhas conta as linhas (ignora a agregação)"`
	Agregacao string `json:"agregacao,omitempty" enum:"soma,media,contagem" required:"false" jsonschema:"Como somar cada mês. Valores: soma, media, contagem; vazio: soma"`
}

// DefPersonalizado é a receita do relatório.
type DefPersonalizado struct {
	Fonte      string                 `json:"fonte" doc:"Id do relatório do catálogo usado como fonte (veja as fontes)"`
	Colunas    []string               `json:"colunas" maxItems:"100" doc:"Colunas da fonte, na ordem"`
	Filtros    map[string]string      `json:"filtros,omitempty" required:"false" doc:"Filtros da fonte, por id"`
	Periodo    string                 `json:"periodo,omitempty" enum:"fixo,mes_atual,mes_anterior,ultimos_30,ano_atual" required:"false" doc:"Período. Valores: fixo, mes_atual, mes_anterior, ultimos_30, ano_atual. Nos relativos, de e ate são substituídos a cada abertura (fixo usa os filtros)"`
	Agrupar    []string               `json:"agrupar,omitempty" maxItems:"100" required:"false" doc:"Até dois campos; com dois, há subtotal do primeiro"`
	Agregacoes map[string]string      `json:"agregacoes,omitempty" required:"false" doc:"Por coluna numérica: soma (padrão), media, contagem, min ou max"`
	TotalGeral bool                   `json:"total_geral,omitempty" required:"false" jsonschema:"true acrescenta a linha de total geral"`
	Formulas   []FormulaPersonalizada `json:"formulas,omitempty" maxItems:"200" required:"false" jsonschema:"colunas calculadas a partir das colunas da fonte"`
	Pivot      *PivotPersonalizado    `json:"pivot,omitempty" required:"false" jsonschema:"se informado, abre uma coluna por mês (relatório cruzado)"`
	OrdenarPor string                 `json:"ordenar_por,omitempty" required:"false" doc:"Id de uma coluna do resultado"`
	Desc       bool                   `json:"desc,omitempty" required:"false" jsonschema:"true ordena do maior para o menor; false, do menor para o maior"`
	Visual     string                 `json:"visual,omitempty" enum:"tabela,grafico" required:"false" jsonschema:"Valores: tabela, grafico; vazio: tabela"`
}

// PersonalizadoEntrada é o que se grava.
type PersonalizadoEntrada struct {
	Nome         string           `json:"nome" minLength:"1" maxLength:"80"`
	Visibilidade string           `json:"visibilidade" enum:"eu,todos,grupos" doc:"eu: apenas o dono; todos: quem tem acesso à fonte; grupos: os grupos de acesso escolhidos (que tenham acesso à fonte)"`
	Grupos       []string         `json:"grupos,omitempty" maxItems:"500" required:"false" doc:"Ids dos grupos de acesso, quando visibilidade=grupos"`
	Definicao    DefPersonalizado `json:"definicao"`
}

// RelatorioPersonalizado é um relatório salvo.
type RelatorioPersonalizado struct {
	ID            string           `json:"id"`
	Nome          string           `json:"nome"`
	Fonte         string           `json:"fonte"`
	FonteTitulo   string           `json:"fonte_titulo"`
	Visibilidade  string           `json:"visibilidade" enum:"eu,todos,grupos"`
	Grupos        []string         `json:"grupos"`
	GruposNomes   []string         `json:"grupos_nomes"`
	CriadoPorNome string           `json:"criado_por_nome"`
	Meu           bool             `json:"meu" doc:"O usuário é o dono (apenas o dono altera e exclui)"`
	AtualizadoEm  string           `json:"atualizado_em"`
	Definicao     DefPersonalizado `json:"definicao"`
}

// GraficoPersonalizado são as barras do primeiro agrupamento.
type GraficoPersonalizado struct {
	Titulo string               `json:"titulo"`
	Pontos []PontoPersonalizado `json:"pontos" doc:"Do maior para o menor, no máximo 15"`
}

// ResultadoPersonalizado é o relatório gerado.
type ResultadoPersonalizado struct {
	ID            string                `json:"id" doc:"Vazio quando a receita ainda não foi salva"`
	Nome          string                `json:"nome"`
	Fonte         string                `json:"fonte"`
	FonteTitulo   string                `json:"fonte_titulo"`
	Colunas       []ColunaPersonalizada `json:"colunas"`
	Linhas        [][]string            `json:"linhas"`
	TiposLinha    []string              `json:"tipos_linha" doc:"dado, subtotal ou total, uma por linha"`
	Total         int                   `json:"total" doc:"Linhas do resultado (sem a de total geral), somando as páginas"`
	Page          int                   `json:"page"`
	PerPage       int                   `json:"per_page"`
	Pivot         bool                  `json:"pivot"`
	Grafico       *GraficoPersonalizado `json:"grafico,omitempty" required:"false"`
	Ocultas       []string              `json:"colunas_ocultas" doc:"Colunas solicitadas que a permissão do usuário não permite exibir (custo, lucro, margem)"`
	Filtros       map[string]string     `json:"filtros_aplicados"`
	MesesOmitidos int                   `json:"meses_omitidos,omitempty" required:"false" doc:"Pivô com mais de 60 meses: quantos dos mais antigos ficaram fora das colunas (a coluna Total soma todos)"`
	// ImpressaoControlada (PRINT-02): a empresa pede motivo, aprovação ou identificação para o que sai; a tela pede autorização antes de imprimir.
	ImpressaoControlada bool `json:"impressao_controlada,omitempty" required:"false" doc:"A impressão exige autorização prévia (POST /relatorios-personalizados/impressao)"`
}

// FonteColuna é uma coluna que uma fonte oferece.
type FonteColuna struct {
	ID        string `json:"id"`
	Titulo    string `json:"titulo"`
	Tipo      string `json:"tipo" enum:"texto,data,numero,dinheiro,selo"`
	Bloqueada bool   `json:"bloqueada" doc:"Custo, lucro ou margem: o usuário não tem relatorios.custos.ver"`
	Padrao    bool   `json:"padrao" doc:"Marcada por padrão ao criar um relatório nesta fonte"`
}

// FontePersonalizada é um relatório do catálogo que pode ser a fonte.
type FontePersonalizada struct {
	ID      string            `json:"id"`
	Titulo  string            `json:"titulo"`
	Grupo   string            `json:"grupo"`
	Colunas []FonteColuna     `json:"colunas"`
	Filtros []RelatorioFiltro `json:"filtros"`
}

var idFormula = regexp.MustCompile(`^f[0-9]{1,2}$`)

func (s *Service) fontePermitida(ctx context.Context, id string) (*Def, error) {
	if !slices.Contains(fontesPersonalizadas, id) {
		return nil, apperr.Invalid(map[string]string{"fonte": "Fonte desconhecida."})
	}
	d, err := s.achar(id)
	if err != nil {
		return nil, err
	}
	if err := exigir(ctx, d); err != nil {
		return nil, err
	}
	return s.comDinamicas(ctx, d)
}

// Fontes lista as fontes a que o usuário tem acesso, com as colunas (as de custo marcadas como bloqueadas sem a permissão).
func (s *Service) Fontes(ctx context.Context) ([]FontePersonalizada, error) {
	if _, err := perms.Principal(ctx); err != nil {
		return nil, err
	}
	ver := perms.PodeVerCustos(ctx)
	out := []FontePersonalizada{}
	for _, id := range fontesPersonalizadas {
		d, err := s.achar(id)
		if err != nil || !pode(ctx, d) {
			continue
		}
		if d, err = s.comDinamicas(ctx, d); err != nil {
			return nil, err
		}
		f := FontePersonalizada{ID: id, Titulo: d.Info.Titulo, Grupo: d.Info.Grupo, Colunas: []FonteColuna{}, Filtros: []RelatorioFiltro{}}
		for _, c := range d.Info.Colunas {
			bloqueada := c.Custo && !ver || c.ValorCompra && acesso.CustoOculto(ctx)
			f.Colunas = append(f.Colunas, FonteColuna{ID: c.ID, Titulo: c.Titulo, Tipo: c.Tipo, Bloqueada: bloqueada, Padrao: c.Padrao && !bloqueada})
		}
		for _, fl := range d.Info.Filtros {
			if fl.ID == "agrupar" || fl.ID == "detalhado" || fl.ID == "exibir_canal" {
				continue
			}
			if fl.Opcoes == nil {
				fl.Opcoes = []RelatorioOpcao{}
			}
			f.Filtros = append(f.Filtros, fl)
		}
		if d.AceitaLoja {
			f.Filtros = append([]RelatorioFiltro{{ID: "loja_id", Rotulo: "Loja", Tipo: TipoTexto, Opcoes: []RelatorioOpcao{}}}, f.Filtros...)
		}
		out = append(out, f)
	}
	return out, nil
}

func colunaPorID(cols []RelatorioColuna, id string) (RelatorioColuna, bool) {
	i := slices.IndexFunc(cols, func(c RelatorioColuna) bool { return c.ID == id })
	if i < 0 {
		return RelatorioColuna{}, false
	}
	return cols[i], true
}

// validarDef confere a receita contra a fonte e as permissões de quem salva. Devolve a receita normalizada.
func validarDef(def DefPersonalizado, src *Def, ver bool, restr ...map[string]string) (DefPersonalizado, error) {
	f := apperr.Fields{}
	visiveis := colunasVisiveis(src.Info.Colunas, ver, restricoes(restr))
	existe := func(id string) (RelatorioColuna, bool) { return colunaPorID(visiveis, id) }
	erroColuna := func(campo, id string) {
		if c, ok := colunaPorID(src.Info.Colunas, id); ok && c.Custo {
			f.Add(campo, "Custo, lucro e margem exigem a permissão de ver custos: "+c.Titulo+".")
		} else {
			f.Add(campo, "Coluna desconhecida: "+id+".")
		}
	}
	if len(def.Colunas) > maxItensDef {
		f.Add("colunas", fmt.Sprintf("Escolha no máximo %d colunas.", maxItensDef))
	}
	vistos := map[string]bool{}
	var cols []string
	for _, id := range def.Colunas {
		id = strings.TrimSpace(id)
		if id == "" || vistos[id] {
			continue
		}
		vistos[id] = true
		if _, ok := existe(id); !ok {
			erroColuna("colunas", id)
			continue
		}
		cols = append(cols, id)
	}
	def.Colunas = cols
	if len(def.Agrupar) > 2 {
		f.Add("agrupar", "Agrupe por no máximo dois campos.")
	}
	for _, id := range def.Agrupar {
		if _, ok := existe(id); !ok {
			erroColuna("agrupar", id)
		}
	}
	if len(def.Agrupar) == 2 && def.Agrupar[0] == def.Agrupar[1] {
		f.Add("agrupar", "Escolha dois campos diferentes.")
	}
	for id, a := range def.Agregacoes {
		c, ok := existe(id)
		if !ok || !ehNumerica(c.Tipo) {
			f.Add("agregacoes", "Só colunas numéricas têm agregação: "+id+".")
		}
		if !slices.Contains([]string{"soma", "media", "contagem", "min", "max"}, a) {
			f.Add("agregacoes", "Agregação inválida em "+id+".")
		}
	}
	if def.Periodo != "" && !slices.Contains([]string{"fixo", "mes_atual", "mes_anterior", "ultimos_30", "ano_atual"}, def.Periodo) {
		f.Add("periodo", "Período inválido.")
	}
	if def.Visual != "" && def.Visual != "tabela" && def.Visual != "grafico" {
		f.Add("visual", "Use tabela ou grafico.")
	}
	for k := range def.Filtros {
		if k == "agrupar" || k == "detalhado" {
			f.Add("filtros", "Este filtro não se aplica a relatório personalizado: "+k+".")
		}
	}
	if len(f) == 0 {
		if _, err := validarFiltros(src, def.Filtros); err != nil {
			return def, err
		}
	}
	// fórmulas: cada uma só enxerga colunas numéricas da fonte, qtd_linhas e as fórmulas anteriores
	if len(def.Formulas) > 10 {
		f.Add("formulas", "No máximo dez fórmulas.")
	}
	ids := map[string]bool{}
	for i, fm := range def.Formulas {
		campo := fmt.Sprintf("formulas[%d]", i)
		if !idFormula.MatchString(fm.ID) || ids[fm.ID] {
			f.Add(campo, "Id de fórmula inválido ou repetido: use f1, f2…")
			continue
		}
		if t := strings.TrimSpace(fm.Titulo); t == "" || len([]rune(t)) > 40 {
			f.Add(campo, "Informe um nome de até 40 caracteres para a coluna calculada.")
		}
		if fm.Tipo != "" && !slices.Contains([]string{"numero", "dinheiro", "percentual"}, fm.Tipo) {
			f.Add(campo, "Tipo de fórmula inválido.")
		}
		p, err := LerFormula(fm.Expressao)
		if err != nil {
			f.Add(campo, err.Error())
		} else {
			for _, r := range p.Refs() {
				c, ok := existe(r)
				switch {
				case r == "qtd_linhas" || ids[r]:
				case ok && ehNumerica(c.Tipo):
				case ok:
					f.Add(campo, "A coluna «"+c.Titulo+"» não é numérica.")
				default:
					erroColuna(campo, r)
				}
			}
		}
		ids[fm.ID] = true
	}
	if p := def.Pivot; p != nil {
		if c, ok := existe(p.Data); !ok || c.Tipo != TipoData {
			f.Add("pivot", "A coluna dos meses precisa ser uma data da fonte.")
		}
		if c, ok := existe(p.Medida); !(ok && ehNumerica(c.Tipo)) && !ids[p.Medida] && p.Medida != "qtd_linhas" {
			f.Add("pivot", "A medida da tabela dinâmica precisa ser uma coluna numérica, uma fórmula ou a quantidade de linhas.")
		}
		if p.Agregacao != "" && !slices.Contains([]string{"soma", "media", "contagem"}, p.Agregacao) {
			f.Add("pivot", "Agregação inválida na tabela dinâmica.")
		}
	}
	if len(def.Colunas) == 0 && len(def.Formulas) == 0 && def.Pivot == nil {
		f.Add("colunas", "Escolha ao menos uma coluna.")
	}
	if len(f) > 0 {
		return def, apperr.Invalid(f)
	}
	return def, nil
}

// colunasPedidas são as colunas da fonte que a execução precisa buscar.
func colunasPedidas(def DefPersonalizado, src *Def, ver bool, restr ...map[string]string) []string {
	var out []string
	add := func(id string) {
		if id != "" && id != "qtd_linhas" && !slices.Contains(out, id) {
			if _, ok := colunaPorID(colunasVisiveis(src.Info.Colunas, ver, restricoes(restr)), id); ok {
				out = append(out, id)
			}
		}
	}
	for _, id := range def.Colunas {
		add(id)
	}
	for _, id := range def.Agrupar {
		add(id)
	}
	if def.Pivot != nil {
		add(def.Pivot.Data)
		add(def.Pivot.Medida)
	}
	for _, fm := range def.Formulas {
		if p, err := LerFormula(fm.Expressao); err == nil {
			for _, r := range p.Refs() {
				add(r)
			}
		}
	}
	return out
}

func periodoRelativo(p string) (de, ate string, ok bool) {
	return PeriodoRelativoEm(p, br.HojeData())
}

// PeriodoRelativoEm resolve um período relativo (mes_atual, mes_anterior, ultimos_30, ano_atual, ontem, ultimos_7) para as datas de um
// «hoje» dado. O relatório agendado usa o mesmo vocabulário dos personalizados, com o relógio do agendador.
func PeriodoRelativoEm(p string, hoje time.Time) (de, ate string, ok bool) {
	const lay = br.LayoutData
	switch p {
	case "mes_atual":
		return br.InicioMesEm(hoje, time.UTC).Format(lay), br.FimMesEm(hoje, time.UTC).Format(lay), true
	case "mes_anterior":
		return br.InicioMesEm(hoje, time.UTC).AddDate(0, -1, 0).Format(lay), br.InicioMesEm(hoje, time.UTC).AddDate(0, 0, -1).Format(lay), true
	case "ultimos_30":
		return hoje.AddDate(0, 0, -29).Format(lay), hoje.Format(lay), true
	case "ultimos_7":
		return hoje.AddDate(0, 0, -6).Format(lay), hoje.Format(lay), true
	case "ontem":
		return hoje.AddDate(0, 0, -1).Format(lay), hoje.AddDate(0, 0, -1).Format(lay), true
	case "ano_atual":
		return fmt.Sprintf("%d-01-01", hoje.Year()), fmt.Sprintf("%d-12-31", hoje.Year()), true
	}
	return "", "", false
}

// executar roda a receita: a fonte (com as permissões de quem pede) e o motor.
func (s *Service) executar(ctx context.Context, def DefPersonalizado, nome, id string, pagina, porPagina int, completo bool) (ResultadoPersonalizado, error) {
	src, err := s.fontePermitida(ctx, def.Fonte)
	if err != nil {
		return ResultadoPersonalizado{}, err
	}
	ver, campos := perms.PodeVerCustos(ctx), authctx.Atual(ctx).Campos
	visiveis := colunasVisiveis(src.Info.Colunas, ver, campos)
	var ocultas []string
	oculta := func(id string) {
		if c, ok := colunaPorID(src.Info.Colunas, id); ok && !slices.Contains(ocultas, c.Titulo) {
			ocultas = append(ocultas, c.Titulo)
		}
	}
	// o que a permissão de quem abre não deixa ver sai da receita, com aviso (nunca vaza e nunca derruba o relatório)
	visivel := func(id string) bool { _, ok := colunaPorID(visiveis, id); return ok }
	var cols, agrupar []string
	for _, id := range def.Colunas {
		if visivel(id) {
			cols = append(cols, id)
		} else {
			oculta(id)
		}
	}
	for _, id := range def.Agrupar {
		if visivel(id) {
			agrupar = append(agrupar, id)
		} else {
			oculta(id)
		}
	}
	def.Colunas, def.Agrupar = cols, agrupar
	escondidas := map[string]bool{}
	var formulas []formulaPronta
	for _, fm := range def.Formulas {
		p, err := LerFormula(fm.Expressao)
		if err != nil {
			return ResultadoPersonalizado{}, apperr.InvalidMsg("Fórmula inválida: " + fm.Titulo)
		}
		bloqueada := false
		for _, r := range p.Refs() {
			if r != "qtd_linhas" && (escondidas[r] || !visivel(r) && !slices.ContainsFunc(def.Formulas, func(x FormulaPersonalizada) bool { return x.ID == r })) {
				bloqueada = true
				oculta(r)
			}
		}
		if bloqueada {
			escondidas[fm.ID] = true
			if !slices.Contains(ocultas, fm.Titulo) {
				ocultas = append(ocultas, fm.Titulo)
			}
			continue
		}
		formulas = append(formulas, formulaPronta{fm, p})
	}
	if pv := def.Pivot; pv != nil && (!visivel(pv.Data) || !visivel(pv.Medida) && escondidas[pv.Medida] || pv.Medida != "qtd_linhas" && !visivel(pv.Medida) && !slices.ContainsFunc(formulas, func(x formulaPronta) bool { return x.def.ID == pv.Medida })) {
		oculta(pv.Data)
		oculta(pv.Medida)
		def.Pivot = nil
	}
	def.Formulas = nil
	for _, fp := range formulas {
		def.Formulas = append(def.Formulas, fp.def)
	}
	filtros := map[string]string{}
	for k, v := range def.Filtros {
		filtros[k] = v
	}
	if de, ate, ok := periodoRelativo(def.Periodo); ok && slices.ContainsFunc(src.Info.Filtros, func(f RelatorioFiltro) bool { return f.ID == "de" }) {
		filtros["de"], filtros["ate"] = de, ate
	}
	res := ResultadoPersonalizado{ID: id, Nome: nome, Fonte: def.Fonte, FonteTitulo: src.Info.Titulo, Colunas: []ColunaPersonalizada{}, Linhas: [][]string{}, TiposLinha: []string{}, Ocultas: ocultas, Page: 1, PerPage: porPagina}
	if res.Ocultas == nil {
		res.Ocultas = []string{}
	}
	pedidas := colunasPedidas(def, src, ver, campos)
	if len(pedidas) == 0 {
		res.Filtros = filtros
		return res, nil
	}
	m := entradaMotor{def: def, fonte: visiveis, formulas: formulas}
	chave := chaveCalculo(ctx, def, filtros, ver, completo)
	var out saidaMotor
	if c, ok := s.calculos.pegar(chave); ok {
		res.Filtros, out = c.filtros, c.out
	} else {
		r, err := s.consultar(ctx, def.Fonte, Pedido{Filtros: filtros, Colunas: pedidas, tela: !completo}, true)
		if err != nil {
			return ResultadoPersonalizado{}, err
		}
		cctx, cancel := context.WithTimeout(ctx, tempoMotor)
		defer cancel()
		m.ctx, m.linhas = cctx, r.saida.Linhas
		out = m.executar()
		if m.err != nil {
			return ResultadoPersonalizado{}, m.err
		}
		res.Filtros = r.filtros
		s.calculos.guardar(chave, calculoPronto{filtros: r.filtros, out: out})
	}
	res.Colunas, res.Pivot, res.MesesOmitidos = out.colunas, def.Pivot != nil, out.mesesOmitidos
	linhas, tipos := out.linhas, out.tipos
	n := 0
	for _, t := range tipos {
		if t != LinhaTotal {
			n++
		}
	}
	res.Total = n
	if len(out.grafico) > 0 && len(def.Agrupar) > 0 || len(out.grafico) > 0 && def.Pivot != nil {
		titulo := "Total por " + strings.ToLower(m.tituloFonte(firstOr(def.Agrupar)))
		if len(def.Agrupar) == 0 {
			titulo = "Total"
		}
		res.Grafico = &GraficoPersonalizado{Titulo: titulo, Pontos: out.grafico}
	}
	if !completo {
		if porPagina <= 0 {
			porPagina = 100
		}
		if pagina <= 0 {
			pagina = 1
		}
		controlada, err := s.conferirPagina(ctx, res.Total, pagina, porPagina)
		if err != nil {
			return ResultadoPersonalizado{}, err
		}
		res.ImpressaoControlada = controlada
		res.Page, res.PerPage = pagina, porPagina
		var dados [][]string
		var tt []string
		var total []string
		for i, l := range linhas {
			if tipos[i] == LinhaTotal {
				total = l
				continue
			}
			dados = append(dados, l)
			tt = append(tt, tipos[i])
		}
		ini := (pagina - 1) * porPagina //janela:ok fatia em memória das linhas calculadas, não é SQL
		if ini > len(dados) {
			ini = len(dados)
		}
		fim := min(ini+porPagina, len(dados))
		linhas, tipos = dados[ini:fim], tt[ini:fim]
		if total != nil {
			linhas, tipos = append(slices.Clone(linhas), total), append(slices.Clone(tipos), LinhaTotal)
		}
	}
	if linhas != nil {
		res.Linhas = linhas
	}
	if tipos != nil {
		res.TiposLinha = tipos
	}
	return res, nil
}

func firstOr(l []string) string {
	if len(l) > 0 {
		return l[0]
	}
	return ""
}

// GerarDef roda uma receita ainda não salva (a prévia do montador).
func (s *Service) GerarDef(ctx context.Context, e PersonalizadoEntrada, pagina, porPagina int) (ResultadoPersonalizado, error) {
	src, err := s.fontePermitida(ctx, e.Definicao.Fonte)
	if err != nil {
		return ResultadoPersonalizado{}, err
	}
	def, err := validarDef(e.Definicao, src, perms.PodeVerCustos(ctx), authctx.Atual(ctx).Campos)
	if err != nil {
		return ResultadoPersonalizado{}, err
	}
	return s.executar(ctx, def, e.Nome, "", pagina, porPagina, false)
}

// --- gravação ---

type donoPersonalizado struct {
	userID uuid.UUID
	nome   string
}

func quemSou(ctx context.Context) (donoPersonalizado, error) {
	p, err := perms.Principal(ctx)
	if err != nil {
		return donoPersonalizado{}, err
	}
	id := p.UserID
	if id == uuid.Nil {
		id = p.LojasDe
	}
	if id == uuid.Nil {
		return donoPersonalizado{}, apperr.Forbidden("Esta chave não está vinculada a um usuário.")
	}
	return donoPersonalizado{id, p.Nome}, nil
}

const colunasRP = `r.id, r.nome, r.fonte, r.definicao, r.visibilidade, r.criado_por, r.criado_por_nome, r.updated_at,
 coalesce((SELECT array_agg(g.grupo_id::text ORDER BY ga.nome) FROM relatorios_personalizados_grupos g JOIN grupos_acesso ga ON ga.id=g.grupo_id WHERE g.relatorio_id=r.id), '{}'),
 coalesce((SELECT array_agg(ga.nome ORDER BY ga.nome) FROM relatorios_personalizados_grupos g JOIN grupos_acesso ga ON ga.id=g.grupo_id WHERE g.relatorio_id=r.id), '{}')`

func (s *Service) lerRP(ctx context.Context, row pgx.Row, eu uuid.UUID) (RelatorioPersonalizado, error) {
	var r RelatorioPersonalizado
	var raw []byte
	var dono uuid.UUID
	var up time.Time
	var id uuid.UUID
	if err := row.Scan(&id, &r.Nome, &r.Fonte, &raw, &r.Visibilidade, &dono, &r.CriadoPorNome, &up, &r.Grupos, &r.GruposNomes); err != nil {
		return r, err
	}
	r.ID, r.Meu, r.AtualizadoEm = id.String(), dono == eu, up.UTC().Format(time.RFC3339)
	if err := json.Unmarshal(raw, &r.Definicao); err != nil {
		return r, err
	}
	if r.Grupos == nil {
		r.Grupos = []string{}
	}
	if d, err := s.achar(r.Fonte); err == nil {
		r.FonteTitulo = d.Info.Titulo
	}
	return r, nil
}

// visivelPara diz se o relatório salvo aparece para o usuário (dono, todos, ou grupo dele) e se ele passa na fonte.
func (s *Service) visivelPara(ctx context.Context, r RelatorioPersonalizado, grupo string) bool {
	if d, err := s.achar(r.Fonte); err != nil || !pode(ctx, d) {
		return false
	}
	return r.Meu || r.Visibilidade == "todos" || r.Visibilidade == "grupos" && slices.Contains(r.Grupos, grupo)
}

func meuGrupo(ctx context.Context, tx pgx.Tx, eu uuid.UUID) (string, error) {
	var g string
	err := tx.QueryRow(ctx, `SELECT grupo_id::text FROM users WHERE id=$1`, eu).Scan(&g)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	return g, err
}

// ListarPersonalizados devolve os relatórios salvos que o usuário pode abrir: os dele e os compartilhados com ele.
func (s *Service) ListarPersonalizados(ctx context.Context) ([]RelatorioPersonalizado, error) {
	eu, err := quemSou(ctx)
	if err != nil {
		return nil, err
	}
	out := []RelatorioPersonalizado{}
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		grupo, err := meuGrupo(ctx, tx, eu.userID)
		if err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT `+colunasRP+` FROM relatorios_personalizados r ORDER BY lower(r.nome), r.id`)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			r, err := s.lerRP(ctx, rows, eu.userID)
			if err != nil {
				return err
			}
			if s.visivelPara(ctx, r, grupo) {
				out = append(out, r)
			}
		}
		return rows.Err()
	})
	return out, err
}

func (s *Service) buscarRP(ctx context.Context, tx pgx.Tx, eu donoPersonalizado, id uuid.UUID) (RelatorioPersonalizado, error) {
	grupo, err := meuGrupo(ctx, tx, eu.userID)
	if err != nil {
		return RelatorioPersonalizado{}, err
	}
	r, err := s.lerRP(ctx, tx.QueryRow(ctx, `SELECT `+colunasRP+` FROM relatorios_personalizados r WHERE r.id=$1`, id), eu.userID)
	if errors.Is(err, pgx.ErrNoRows) || err == nil && !s.visivelPara(ctx, r, grupo) {
		return RelatorioPersonalizado{}, apperr.NotFound("Relatório personalizado")
	}
	return r, err
}

func (s *Service) ObterPersonalizado(ctx context.Context, id uuid.UUID) (RelatorioPersonalizado, error) {
	eu, err := quemSou(ctx)
	if err != nil {
		return RelatorioPersonalizado{}, err
	}
	var r RelatorioPersonalizado
	err = s.db.Tx(ctx, func(tx pgx.Tx) (e error) { r, e = s.buscarRP(ctx, tx, eu, id); return })
	return r, err
}

// GerarPersonalizado abre um relatório salvo (leitura): roda a fonte com as permissões de quem abre.
func (s *Service) GerarPersonalizado(ctx context.Context, id uuid.UUID, pagina, porPagina int) (ResultadoPersonalizado, error) {
	r, err := s.ObterPersonalizado(ctx, id)
	if err != nil {
		return ResultadoPersonalizado{}, err
	}
	return s.executar(ctx, r.Definicao, r.Nome, r.ID, pagina, porPagina, false)
}

func (s *Service) normalizar(ctx context.Context, e PersonalizadoEntrada) (PersonalizadoEntrada, []uuid.UUID, error) {
	if err := perms.Require(ctx, PermPersonalizados); err != nil {
		return e, nil, err
	}
	e.Nome = strings.TrimSpace(e.Nome)
	f := apperr.Fields{}
	if !texto.CabeLista(f, "grupos", len(e.Grupos), texto.MaxOpcoes, "A lista de grupos") {
		return e, nil, f.Err()
	}
	if e.Nome == "" || len([]rune(e.Nome)) > 80 {
		f.Add("nome", "Informe um nome de até 80 caracteres para o relatório.")
	}
	if !slices.Contains([]string{"eu", "todos", "grupos"}, e.Visibilidade) {
		f.Add("visibilidade", "Use eu, todos ou grupos.")
	}
	src, err := s.fontePermitida(ctx, e.Definicao.Fonte)
	if err != nil {
		return e, nil, err
	}
	def, err := validarDef(e.Definicao, src, perms.PodeVerCustos(ctx), authctx.Atual(ctx).Campos)
	var grupos []uuid.UUID
	if e.Visibilidade == "grupos" {
		for _, g := range e.Grupos {
			id, perr := uuid.Parse(g)
			if perr != nil {
				f.Add("grupos", "Id de grupo inválido.")
				continue
			}
			if !slices.Contains(grupos, id) {
				grupos = append(grupos, id)
			}
		}
		if len(grupos) > maxItensDef {
			f.Add("grupos", fmt.Sprintf("Compartilhe com no máximo %d grupos.", maxItensDef))
		}
		if len(grupos) == 0 && len(f) == 0 {
			f.Add("grupos", "Escolha ao menos um grupo.")
		}
	}
	if len(f) > 0 {
		return e, nil, apperr.Invalid(f)
	}
	if err != nil {
		return e, nil, err
	}
	e.Definicao = def
	return e, grupos, nil
}

func (s *Service) gravarGrupos(ctx context.Context, tx pgx.Tx, id uuid.UUID, grupos []uuid.UUID) error {
	if _, err := tx.Exec(ctx, `DELETE FROM relatorios_personalizados_grupos WHERE relatorio_id=$1`, id); err != nil {
		return err
	}
	for _, g := range grupos {
		existe, err := db.ExistemTodos(ctx, tx, db.GruposAcesso, []uuid.UUID{g})
		if err != nil {
			return err
		}
		if !existe {
			return apperr.Invalid(map[string]string{"grupos": "Grupo de acesso inexistente."})
		}
		if _, err := tx.Exec(ctx, `INSERT INTO relatorios_personalizados_grupos (relatorio_id, grupo_id) VALUES ($1,$2)`, id, g); err != nil {
			return err
		}
	}
	return nil
}

// CriarPersonalizado salva um relatório novo (o usuário vira o dono).
func (s *Service) CriarPersonalizado(ctx context.Context, e PersonalizadoEntrada) (RelatorioPersonalizado, error) {
	eu, err := quemSou(ctx)
	if err != nil {
		return RelatorioPersonalizado{}, err
	}
	e, grupos, err := s.normalizar(ctx, e)
	if err != nil {
		return RelatorioPersonalizado{}, err
	}
	raw, _ := json.Marshal(e.Definicao)
	var out RelatorioPersonalizado
	err = s.db.Tx(ctx, func(tx pgx.Tx) (err error) {
		defer func() {
			if err == nil {
				err = audit.Log(ctx, tx, "relatorio_personalizado", uuid.MustParse(out.ID), "criado", nil)
			}
		}()
		var id uuid.UUID
		if err := tx.QueryRow(ctx, `INSERT INTO relatorios_personalizados (nome, fonte, definicao, visibilidade, criado_por, criado_por_nome) VALUES ($1,$2,$3,$4,$5,$6) RETURNING id`,
			e.Nome, e.Definicao.Fonte, raw, e.Visibilidade, eu.userID, eu.nome).Scan(&id); err != nil {
			return db.UnicaEmConflito(err, "Você já tem um relatório personalizado com este nome.")
		}
		if err := s.gravarGrupos(ctx, tx, id, grupos); err != nil {
			return err
		}
		out, err = s.buscarRP(ctx, tx, eu, id)
		return err
	})
	return out, err
}

// AtualizarPersonalizado altera um relatório do próprio usuário.
func (s *Service) AtualizarPersonalizado(ctx context.Context, id uuid.UUID, e PersonalizadoEntrada) (RelatorioPersonalizado, error) {
	eu, err := quemSou(ctx)
	if err != nil {
		return RelatorioPersonalizado{}, err
	}
	e, grupos, err := s.normalizar(ctx, e)
	if err != nil {
		return RelatorioPersonalizado{}, err
	}
	raw, _ := json.Marshal(e.Definicao)
	var out RelatorioPersonalizado
	err = s.db.Tx(ctx, func(tx pgx.Tx) (err error) {
		retrato, err := audit.Retratar(ctx, tx, `SELECT r.*, (SELECT array_agg(g::text ORDER BY g::text) FROM relatorios_personalizados_grupos g WHERE g.relatorio_id = r.id) AS grupos FROM relatorios_personalizados r WHERE id = $1`, id)
		if err != nil {
			return err
		}
		defer func() {
			if err == nil && retrato.Mudou(ctx, &err) {
				err = audit.Log(ctx, tx, "relatorio_personalizado", id, "atualizado", nil)
			}
		}()
		atual, err := s.buscarRP(ctx, tx, eu, id)
		if err != nil {
			return err
		}
		if !atual.Meu {
			return apperr.Forbidden("Somente o autor do relatório pode alterá-lo. Duplique-o para criar a sua própria versão.")
		}
		if _, err := tx.Exec(ctx, `UPDATE relatorios_personalizados SET nome=$2, fonte=$3, definicao=$4, visibilidade=$5, updated_at=now() WHERE id=$1`,
			id, e.Nome, e.Definicao.Fonte, raw, e.Visibilidade); err != nil {
			return db.UnicaEmConflito(err, "Você já tem um relatório personalizado com este nome.")
		}
		if err := s.gravarGrupos(ctx, tx, id, grupos); err != nil {
			return err
		}
		out, err = s.buscarRP(ctx, tx, eu, id)
		return err
	})
	return out, err
}

// ExcluirPersonalizado apaga um relatório do próprio usuário.
func (s *Service) ExcluirPersonalizado(ctx context.Context, id uuid.UUID) error {
	eu, err := quemSou(ctx)
	if err != nil {
		return err
	}
	if err := perms.Require(ctx, PermPersonalizados); err != nil {
		return err
	}
	return s.db.Tx(ctx, func(tx pgx.Tx) (err error) {
		defer func() {
			if err == nil {
				err = audit.Log(ctx, tx, "relatorio_personalizado", id, "excluido", nil)
			}
		}()
		atual, err := s.buscarRP(ctx, tx, eu, id)
		if err != nil {
			return err
		}
		if !atual.Meu {
			return apperr.Forbidden("Somente o autor do relatório pode excluí-lo.")
		}
		_, err = tx.Exec(ctx, `DELETE FROM relatorios_personalizados WHERE id=$1`, id)
		return err
	})
}

// DuplicarPersonalizado copia um relatório que o usuário vê para o nome dele, só para ele.
func (s *Service) DuplicarPersonalizado(ctx context.Context, id uuid.UUID) (RelatorioPersonalizado, error) {
	if err := perms.Require(ctx, PermPersonalizados); err != nil {
		return RelatorioPersonalizado{}, err
	}
	r, err := s.ObterPersonalizado(ctx, id)
	if err != nil {
		return RelatorioPersonalizado{}, err
	}
	nome := r.Nome
	if len([]rune(nome)) > 70 {
		nome = string([]rune(nome)[:70])
	}
	for i := 1; i <= 20; i++ {
		sufixo := " (cópia)"
		if i > 1 {
			sufixo = fmt.Sprintf(" (cópia %d)", i)
		}
		out, err := s.CriarPersonalizado(ctx, PersonalizadoEntrada{Nome: nome + sufixo, Visibilidade: "eu", Definicao: r.Definicao})
		var ae *apperr.Error
		if errors.As(err, &ae) && ae.Kind == apperr.KindConflict {
			continue
		}
		return out, err
	}
	return RelatorioPersonalizado{}, apperr.Conflict("O limite de cópias deste relatório foi atingido.")
}

// ExportarPersonalizado gera o CSV ou o XLSX com o mesmo resultado da tela (sem paginação, até o teto da fonte).
func (s *Service) ExportarPersonalizado(ctx context.Context, id uuid.UUID, formato string, p Pedido) ([]byte, string, error) {
	if formato != "csv" && formato != "xlsx" {
		return nil, "", apperr.Invalid(map[string]string{"formato": "Use xlsx ou csv."})
	}
	r, err := s.ObterPersonalizado(ctx, id)
	if err != nil {
		return nil, "", err
	}
	return s.exportarDef(ctx, r.Definicao, r.Nome, formato, p)
}

// ExportarDef exporta uma receita que ainda não foi salva.
func (s *Service) ExportarDef(ctx context.Context, e PersonalizadoEntrada, formato string, p Pedido) ([]byte, string, error) {
	if formato != "csv" && formato != "xlsx" {
		return nil, "", apperr.Invalid(map[string]string{"formato": "Use xlsx ou csv."})
	}
	def, err := s.validarEntrada(ctx, e.Definicao)
	if err != nil {
		return nil, "", err
	}
	return s.exportarDef(ctx, def, e.Nome, formato, p)
}

// validarEntrada confere uma receita que veio de fora (fonte que a pessoa pode ver, colunas e custo) antes de rodá-la.
func (s *Service) validarEntrada(ctx context.Context, def DefPersonalizado) (DefPersonalizado, error) {
	src, err := s.fontePermitida(ctx, def.Fonte)
	if err != nil {
		return DefPersonalizado{}, err
	}
	return validarDef(def, src, perms.PodeVerCustos(ctx), authctx.Atual(ctx).Campos)
}

func (s *Service) exportarDef(ctx context.Context, def DefPersonalizado, nome, formato string, p Pedido) ([]byte, string, error) {
	t, err := s.tabelaDef(ctx, def, nome, p)
	if err != nil || p.pedirAprovacao {
		return nil, "", err
	}
	return s.codificarComTrilha(ctx, t, formato)
}

// tabelaDef roda a receita sem paginação (até o teto da fonte) e a devolve como Tabela.
func (s *Service) tabelaDef(ctx context.Context, def DefPersonalizado, nome string, p Pedido) (Tabela, error) {
	res, err := s.executar(ctx, def, nome, "", 1, 0, true)
	if err != nil {
		return Tabela{}, err
	}
	header := make([]string, len(res.Colunas))
	for i, c := range res.Colunas {
		header[i] = c.Titulo
		if c.Tipo == TipoData { // como nos relatórios prontos; o cálculo de exportação não vem do cache (chaveCalculo)
			formatarColuna(res.Linhas, i, br.DataBR)
		}
	}
	slug := br.SlugArquivo(nome)
	if slug == "" {
		slug = "relatorio"
	}
	aba := []rune(strings.Trim(strings.NewReplacer("[", " ", "]", " ", ":", " ", "*", " ", "?", " ", "/", " ", "\\", " ").Replace(nome), " '"))
	if len(aba) > 31 {
		aba = aba[:31]
	}
	if len(aba) == 0 {
		aba = []rune("Relatório")
	}
	return s.protegerSaida(ctx, p, Tabela{Titulo: nome, Aba: string(aba), Arquivo: "relatorio-personalizado-" + slug + "-" + br.Hoje(), Cabecalho: header, Linhas: res.Linhas, SemColunas: len(res.Ocultas) > 0})
}

// TabelaPersonalizada é a tabela do envio agendado de um relatório salvo, como o usuário do contexto (visibilidade, permissões e custo
// valem; veja envio.go). loja, quando informada, vale se a fonte filtra loja e a receita não escolheu uma (o envio agendado não tem «Loja
// atual» na tela).
func (s *Service) TabelaPersonalizada(ctx context.Context, id uuid.UUID, loja string) (Tabela, error) {
	r, err := s.ObterPersonalizado(ctx, id)
	if err != nil {
		return Tabela{}, err
	}
	def := r.Definicao
	if aceita, _ := s.FiltroDeLoja(def.Fonte); aceita && loja != "" && def.Filtros["loja_id"] == "" {
		filtros := map[string]string{"loja_id": loja}
		for k, v := range def.Filtros {
			if k != "loja_id" {
				filtros[k] = v
			}
		}
		def.Filtros = filtros
	}
	if err := s.conferirReceita(ctx, def); err != nil {
		return Tabela{}, err
	}
	t, err := s.tabelaDef(ctx, def, r.Nome, Pedido{})
	if err == nil && len(t.Cabecalho) == 0 {
		err = apperr.ConflictCode(CodigoDadoOculto, msgTudoOculto)
	}
	return t, err
}

// FiltroDeLoja diz como o relatório trata o `loja_id`: aceita = tem o filtro; atual = em branco quer dizer «Loja atual» (quem tem
// padrão próprio, como «todas», não depende da sessão).
func (s *Service) FiltroDeLoja(id string) (aceita, atual bool) {
	d, err := s.achar(id)
	if err != nil {
		return false, false
	}
	return d.AceitaLoja, d.AceitaLoja && d.LojaPadrao == ""
}

// FiltroDeLojaPersonalizado é o FiltroDeLoja pela fonte da receita; fixa é a loja que a própria receita escolheu.
func (s *Service) FiltroDeLojaPersonalizado(ctx context.Context, id uuid.UUID) (aceita, atual bool, fixa string, err error) {
	r, err := s.ObterPersonalizado(ctx, id)
	if err != nil {
		return false, false, "", err
	}
	aceita, atual = s.FiltroDeLoja(r.Definicao.Fonte)
	if aceita {
		fixa = strings.TrimSpace(r.Definicao.Filtros["loja_id"])
	}
	return aceita, atual, fixa, nil
}

// GrupoCompartilhar é um grupo de acesso que pode receber um relatório compartilhado.
type GrupoCompartilhar struct {
	ID   string `json:"id"`
	Nome string `json:"nome"`
}

// GruposParaCompartilhar lista os grupos de acesso da empresa (o acesso a dado continua valendo pela fonte).
func (s *Service) GruposParaCompartilhar(ctx context.Context) ([]GrupoCompartilhar, error) {
	if _, err := quemSou(ctx); err != nil {
		return nil, err
	}
	out := []GrupoCompartilhar{}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT id::text, nome FROM grupos_acesso ORDER BY lower(nome), id`)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var g GrupoCompartilhar
			if err := rows.Scan(&g.ID, &g.Nome); err != nil {
				return err
			}
			out = append(out, g)
		}
		return rows.Err()
	})
	return out, err
}
