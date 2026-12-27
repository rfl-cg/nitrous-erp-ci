package relatorios

import (
	"cmp"
	"context"
	"slices"
	"strconv"
	"strings"

	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/num"
)

// Motor dos relatórios personalizados (R-14). Recebe as linhas que o relatório de origem já gerou (com as permissões e o
// custo de quem pede) e só calcula: agrupar, subtotais, tabela dinâmica por mês e fórmulas. Nada aqui lê o banco.

// Tipos de linha do resultado.
const (
	LinhaDado     = "dado"
	LinhaSubtotal = "subtotal"
	LinhaTotal    = "total"
)

// ColunaPersonalizada é uma coluna do resultado.
type ColunaPersonalizada struct {
	ID     string `json:"id"`
	Titulo string `json:"titulo"`
	Tipo   string `json:"tipo" enum:"texto,data,numero,dinheiro,percentual,selo"`
}

type entradaMotor struct {
	ctx      context.Context // limite de tempo do cálculo (CPU), além do timeout do SQL; nil = sem limite
	err      error
	passos   int
	def      DefPersonalizado
	fonte    []RelatorioColuna // colunas da fonte visíveis a quem pede
	linhas   []map[string]string
	formulas []formulaPronta
}

type formulaPronta struct {
	def FormulaPersonalizada
	f   *Formula
}

type saidaMotor struct {
	colunas []ColunaPersonalizada
	linhas  [][]string
	tipos   []string
	grafico []PontoPersonalizado
	// mesesOmitidos: meses mais antigos que o pivô não mostra como coluna (ROB-126); o Total os soma.
	mesesOmitidos int
}

func ehNumerica(tipo string) bool { return tipo == TipoDinheiro || tipo == TipoNumero }

// lerNumero lê um valor de célula do catálogo («1234.56», às vezes «1.234,56»); vazio ou texto = sem valor.
func lerNumero(s string) (decimal.Decimal, bool) {
	s = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(s), "%"))
	if s == "" {
		return decimal.Zero, false
	}
	return num.Texto(s) // «1234.56» e «1.234,56» (DUP-248); milhar mal posto, como «1.2,3», não é número
}

func fmtNumero(d decimal.Decimal, tipo string) string {
	if tipo == "contagem" {
		return d.StringFixed(0)
	}
	return d.StringFixed(2)
}

// acumulador soma os valores de uma coluna conforme a agregação.
type acumulador struct {
	agg      string
	soma     decimal.Decimal
	n        int
	min, max decimal.Decimal
}

func (a *acumulador) add(v decimal.Decimal) {
	if a.n == 0 || v.LessThan(a.min) {
		a.min = v
	}
	if a.n == 0 || v.GreaterThan(a.max) {
		a.max = v
	}
	a.soma = a.soma.Add(v)
	a.n++
}

// addCelula é o critério único de «o que entra na conta» (ROB-127): só célula com valor. Linha sem número na coluna
// fica de fora de soma, média, mínimo, máximo e contagem, tanto no relatório agrupado (agregar) quanto na tabela dinâmica
// (pivot). Para contar linhas, use a medida qtd_linhas.
func (a *acumulador) addCelula(v decimal.Decimal, ok bool) {
	if ok {
		a.add(v)
	}
}

func (a *acumulador) resultado(linhas int) (decimal.Decimal, bool) {
	switch a.agg {
	case "contagem":
		return decimal.NewFromInt(int64(a.n)), true
	case "media":
		if a.n == 0 {
			return decimal.Zero, false
		}
		return a.soma.DivRound(decimal.NewFromInt(int64(a.n)), 8), true
	case "min":
		return a.min, a.n > 0
	case "max":
		return a.max, a.n > 0
	}
	return a.soma, true
}

func aggDe(def DefPersonalizado, col string) string {
	if a := def.Agregacoes[col]; a != "" {
		return a
	}
	return "soma"
}

// linhaCalculada guarda os números de uma linha agregada (ou de uma linha crua) para as fórmulas.
type linhaCalculada struct {
	vals map[string]decimal.Decimal
	tem  map[string]bool
}

func (e *entradaMotor) tipoFonte(id string) string {
	for _, c := range e.fonte {
		if c.ID == id {
			return c.Tipo
		}
	}
	return TipoTexto
}

func (e *entradaMotor) tituloFonte(id string) string {
	for _, c := range e.fonte {
		if c.ID == id {
			return c.Titulo
		}
	}
	return id
}

// numeros lê as colunas numéricas de uma linha da fonte.
func (e *entradaMotor) numeros(l map[string]string) linhaCalculada {
	r := linhaCalculada{vals: map[string]decimal.Decimal{}, tem: map[string]bool{}}
	for _, c := range e.fonte {
		if !ehNumerica(c.Tipo) {
			continue
		}
		if v, ok := lerNumero(l[c.ID]); ok {
			r.vals[c.ID], r.tem[c.ID] = v, true
		}
	}
	r.vals["qtd_linhas"], r.tem["qtd_linhas"] = decimal.NewFromInt(1), true
	return r
}

func (e *entradaMotor) aplicarFormulas(r *linhaCalculada) {
	for _, f := range e.formulas {
		if v, ok := f.f.Avaliar(r.vals, r.tem); ok {
			r.vals[f.def.ID], r.tem[f.def.ID] = v.Round(2), true
		}
	}
}

func tipoDaFormula(f FormulaPersonalizada) string {
	if f.Tipo == "" {
		return TipoNumero
	}
	return f.Tipo
}

func celulaFormula(r linhaCalculada, f FormulaPersonalizada) string {
	if !r.tem[f.ID] {
		return ""
	}
	return r.vals[f.ID].StringFixed(2)
}

// agregar resume um conjunto de linhas: uma coluna numérica por vez, na agregação da definição.
func (e *entradaMotor) agregar(linhas []map[string]string, cols []string) linhaCalculada {
	r := linhaCalculada{vals: map[string]decimal.Decimal{}, tem: map[string]bool{}}
	for _, id := range cols {
		a := &acumulador{agg: aggDe(e.def, id)}
		for _, l := range linhas {
			a.addCelula(lerNumero(l[id]))
		}
		if v, ok := a.resultado(len(linhas)); ok {
			r.vals[id], r.tem[id] = v, true
		}
	}
	r.vals["qtd_linhas"], r.tem["qtd_linhas"] = decimal.NewFromInt(int64(len(linhas))), true
	e.aplicarFormulas(&r)
	return r
}

func (e *entradaMotor) colunasNumericasSelecionadas(excluir []string) []string {
	var out []string
	for _, id := range e.def.Colunas {
		if ehNumerica(e.tipoFonte(id)) && !slices.Contains(excluir, id) {
			out = append(out, id)
		}
	}
	return out
}

// vivo conta um passo de trabalho e confere o prazo de tempos em tempos; depois que estoura, o cálculo para.
func (e *entradaMotor) vivo() bool {
	if e.err != nil {
		return false
	}
	e.passos++
	if e.ctx != nil && e.passos%512 == 0 {
		if err := e.ctx.Err(); err != nil {
			e.err = apperr.InvalidMsg("O relatório demorou demais para calcular. Refine os filtros ou reduza os agrupamentos.")
			return false
		}
	}
	return true
}

func (e *entradaMotor) executar() saidaMotor {
	switch {
	case e.def.Pivot != nil:
		return e.pivot()
	case len(e.def.Agrupar) > 0:
		return e.agrupado()
	}
	return e.plano()
}

// celula: dinheiro sai com duas casas (a fonte pode trazer mais); o resto, como a fonte entregou.
func (e *entradaMotor) celula(l map[string]string, id string) string {
	v := l[id]
	if e.tipoFonte(id) == TipoDinheiro {
		if d, ok := lerNumero(v); ok {
			return d.StringFixed(2)
		}
	}
	return v
}

func (e *entradaMotor) colunaFonte(id string) ColunaPersonalizada {
	return ColunaPersonalizada{ID: id, Titulo: e.tituloFonte(id), Tipo: e.tipoFonte(id)}
}

func (e *entradaMotor) colunasFormulas() []ColunaPersonalizada {
	var out []ColunaPersonalizada
	for _, f := range e.formulas {
		out = append(out, ColunaPersonalizada{ID: f.def.ID, Titulo: f.def.Titulo, Tipo: tipoDaFormula(f.def)})
	}
	return out
}

// plano: uma linha do resultado para cada linha da fonte.
func (e *entradaMotor) plano() saidaMotor {
	var s saidaMotor
	for _, id := range e.def.Colunas {
		s.colunas = append(s.colunas, e.colunaFonte(id))
	}
	s.colunas = append(s.colunas, e.colunasFormulas()...)
	for _, l := range e.linhas {
		r := e.numeros(l)
		e.aplicarFormulas(&r)
		row := make([]string, 0, len(s.colunas))
		for _, id := range e.def.Colunas {
			row = append(row, e.celula(l, id))
		}
		for _, f := range e.formulas {
			row = append(row, celulaFormula(r, f.def))
		}
		s.linhas = append(s.linhas, row)
		s.tipos = append(s.tipos, LinhaDado)
	}
	e.ordenarPlano(&s)
	if e.def.TotalGeral && len(e.linhas) > 0 {
		num := e.colunasNumericasSelecionadas(nil)
		t := e.agregar(e.linhas, num)
		row := make([]string, len(s.colunas))
		for i, c := range s.colunas {
			switch {
			case i == 0:
				row[i] = "Total"
			case t.tem[c.ID] && slices.Contains(num, c.ID):
				row[i] = fmtNumero(t.vals[c.ID], aggTipo(e.def, c.ID))
			case t.tem[c.ID] && e.ehFormula(c.ID):
				row[i] = t.vals[c.ID].StringFixed(2)
			}
		}
		s.linhas = append(s.linhas, row)
		s.tipos = append(s.tipos, LinhaTotal)
	}
	return s
}

func aggTipo(def DefPersonalizado, col string) string {
	if aggDe(def, col) == "contagem" {
		return "contagem"
	}
	return ""
}

func (e *entradaMotor) ehFormula(id string) bool {
	return slices.ContainsFunc(e.formulas, func(f formulaPronta) bool { return f.def.ID == id })
}

func compararCelulas(a, b string, tipo string) int {
	if ehNumerica(tipo) || tipo == "percentual" {
		x, ok1 := lerNumero(a)
		y, ok2 := lerNumero(b)
		switch {
		case ok1 && ok2:
			return x.Cmp(y)
		case ok1:
			return -1
		case ok2:
			return 1
		}
		return 0
	}
	return br.CompararTexto(a, b)
}

func (e *entradaMotor) ordenarPlano(s *saidaMotor) {
	if e.def.OrdenarPor == "" {
		return
	}
	i := slices.IndexFunc(s.colunas, func(c ColunaPersonalizada) bool { return c.ID == e.def.OrdenarPor })
	if i < 0 {
		return
	}
	idx := make([]int, len(s.linhas))
	for k := range idx {
		idx[k] = k
	}
	slices.SortStableFunc(idx, func(a, b int) int {
		c := compararCelulas(s.linhas[a][i], s.linhas[b][i], s.colunas[i].Tipo)
		if e.def.Desc {
			return -c
		}
		return c
	})
	linhas := make([][]string, len(idx))
	for k, j := range idx {
		linhas[k] = s.linhas[j]
	}
	s.linhas = linhas
}

// chaveGrupo junta os valores dos campos de agrupamento (um valor vazio vira «(sem valor)»).
func (e *entradaMotor) valorChave(l map[string]string, id string) string {
	v := strings.TrimSpace(l[id])
	if v == "" {
		return "(sem valor)"
	}
	if e.tipoFonte(id) == TipoData && len(v) >= 10 {
		return v[:10]
	}
	return v
}

type grupoMotor struct {
	chaves []string
	linhas []map[string]string
}

// compararChaves ordena dois grupos pelos campos de agrupamento, do `de` até antes do `ate`: a ordem de compararCelulas,
// desempatada pelo texto original (br.CompararNome). «João» e «Joao» são grupos diferentes (separar); se empatassem, as
// linhas deles se intercalavam pelo 2º campo e o subtotal do 1º saía repetido (ROB-153).
func (e *entradaMotor) compararChaves(keys, a, b []string, de, ate int) int {
	for k := de; k < ate; k++ {
		if c := cmp.Or(compararCelulas(a[k], b[k], e.tipoFonte(keys[k])), br.CompararNome(a[k], b[k])); c != 0 {
			return c
		}
	}
	return 0
}

// compararOrdem é a ordenação pedida pela pessoa entre duas linhas de grupo, pela coluna i. Numa coluna de agrupamento
// (i < nChaves), os nomes que só diferem no acento ou na caixa também acompanham o sentido pedido.
func (e *entradaMotor) compararOrdem(cols []ColunaPersonalizada, a, b []string, i, nChaves int) int {
	c := compararCelulas(a[i], b[i], cols[i].Tipo)
	if c == 0 && i < nChaves {
		c = br.CompararNome(a[i], b[i])
	}
	if e.def.Desc {
		return -c
	}
	return c
}

func (e *entradaMotor) separar(keys []string) []*grupoMotor {
	idx := map[string]*grupoMotor{}
	var ordem []*grupoMotor
	for _, l := range e.linhas {
		if !e.vivo() {
			break
		}
		ch := make([]string, len(keys))
		for i, k := range keys {
			ch[i] = e.valorChave(l, k)
		}
		k := strings.Join(ch, "\x00")
		g := idx[k]
		if g == nil {
			g = &grupoMotor{chaves: ch}
			idx[k] = g
			ordem = append(ordem, g)
		}
		g.linhas = append(g.linhas, l)
	}
	return ordem
}

func (e *entradaMotor) agrupado() saidaMotor {
	var s saidaMotor
	keys := e.def.Agrupar
	num := e.colunasNumericasSelecionadas(keys)
	for _, k := range keys {
		s.colunas = append(s.colunas, e.colunaFonte(k))
	}
	for _, id := range num {
		c := e.colunaFonte(id)
		if aggDe(e.def, id) == "contagem" {
			c.Tipo = TipoNumero
		}
		s.colunas = append(s.colunas, c)
	}
	s.colunas = append(s.colunas, ColunaPersonalizada{ID: "qtd_linhas", Titulo: "Linhas", Tipo: TipoNumero})
	s.colunas = append(s.colunas, e.colunasFormulas()...)

	linha := func(chaves []string, r linhaCalculada, rotuloUltima string) []string {
		row := make([]string, len(s.colunas))
		for i := range keys {
			if i < len(chaves) {
				row[i] = chaves[i]
			}
		}
		if rotuloUltima != "" {
			row[len(keys)-1] = rotuloUltima
		}
		for i, c := range s.colunas[len(keys):] {
			if r.tem[c.ID] {
				t := ""
				if c.ID == "qtd_linhas" || slices.Contains(num, c.ID) && aggDe(e.def, c.ID) == "contagem" {
					t = "contagem"
				}
				row[len(keys)+i] = fmtNumero(r.vals[c.ID], t)
			}
		}
		return row
	}
	grupos := e.separar(keys)
	ordemCol := slices.IndexFunc(s.colunas, func(c ColunaPersonalizada) bool { return c.ID == e.def.OrdenarPor })
	type lg struct {
		g    *grupoMotor
		calc linhaCalculada
		row  []string
	}
	todos := make([]lg, len(grupos))
	for i, g := range grupos {
		if !e.vivo() {
			return s
		}
		r := e.agregar(g.linhas, num)
		todos[i] = lg{g, r, linha(g.chaves, r, "")}
	}
	// linhas de cada 1ª chave, montadas uma vez (os subtotais não varrem todos os grupos de novo)
	porPrimeira := map[string][]map[string]string{}
	if len(keys) == 2 {
		for _, x := range grupos {
			porPrimeira[x.chaves[0]] = append(porPrimeira[x.chaves[0]], x.linhas...)
		}
	}
	cmpChave := func(a, b lg, de, ate int) int { return e.compararChaves(keys, a.g.chaves, b.g.chaves, de, ate) }
	cmpOrdem := func(a, b lg) int {
		if ordemCol < 0 {
			return 0
		}
		return e.compararOrdem(s.colunas, a.row, b.row, ordemCol, len(keys))
	}
	slices.SortStableFunc(todos, func(a, b lg) int {
		if len(keys) == 2 {
			// ROB-155: ordenando pela própria 1ª coluna de agrupamento, o 1º nível segue o sentido pedido (crescente ou decrescente);
			// os subtotais continuam juntos porque compararOrdem desempata pelo texto, como compararChaves.
			if ordemCol == 0 {
				if c := cmpOrdem(a, b); c != 0 {
					return c
				}
				return cmpChave(a, b, 1, 2)
			}
			if c := cmpChave(a, b, 0, 1); c != 0 {
				return c
			}
			if c := cmpOrdem(a, b); c != 0 {
				return c
			}
			return cmpChave(a, b, 1, 2)
		}
		if c := cmpOrdem(a, b); c != 0 {
			return c
		}
		return cmpChave(a, b, 0, 1)
	})
	porChave := map[string]decimal.Decimal{}
	var rotulos []string
	for i := 0; i < len(todos); i++ {
		g := todos[i]
		s.linhas = append(s.linhas, g.row)
		s.tipos = append(s.tipos, LinhaDado)
		if len(keys) == 1 {
			rotulos = append(rotulos, g.g.chaves[0])
			if v, ok := valorGrafico(s.colunas[len(keys):], g.row[len(keys):]); ok {
				porChave[g.g.chaves[0]] = v
			}
			continue
		}
		fim := i+1 == len(todos) || todos[i+1].g.chaves[0] != g.g.chaves[0]
		if fim {
			if !e.vivo() {
				return s
			}
			r := e.agregar(porPrimeira[g.g.chaves[0]], num)
			sub := linha([]string{g.g.chaves[0]}, r, "Subtotal")
			s.linhas = append(s.linhas, sub)
			s.tipos = append(s.tipos, LinhaSubtotal)
			rotulos = append(rotulos, g.g.chaves[0])
			if v, ok := valorGrafico(s.colunas[len(keys):], sub[len(keys):]); ok {
				porChave[g.g.chaves[0]] = v
			}
		}
	}
	if e.def.TotalGeral && len(e.linhas) > 0 {
		r := e.agregar(e.linhas, num)
		s.linhas = append(s.linhas, linha([]string{"Total"}, r, ""))
		s.tipos = append(s.tipos, LinhaTotal)
	}
	s.grafico = pontosGrafico(rotulos, porChave)
	return s
}

// valorGrafico é o valor da primeira coluna numérica (a medida do gráfico); sem nenhuma, a quantidade de linhas. Quem chama
// passa só as colunas depois das de agrupamento: agrupando por número ou dinheiro, a chave não é a medida (ROB-153).
func valorGrafico(cols []ColunaPersonalizada, row []string) (decimal.Decimal, bool) {
	for i, c := range cols {
		if (c.Tipo == TipoDinheiro || c.Tipo == TipoNumero) && c.ID != "qtd_linhas" {
			return lerNumero(row[i])
		}
	}
	for i, c := range cols {
		if c.ID == "qtd_linhas" {
			return lerNumero(row[i])
		}
	}
	return decimal.Zero, false
}

// PontoPersonalizado é uma barra do gráfico.
type PontoPersonalizado struct {
	Rotulo string `json:"rotulo"`
	Valor  string `json:"valor"`
}

func pontosGrafico(rotulos []string, v map[string]decimal.Decimal) []PontoPersonalizado {
	slices.SortStableFunc(rotulos, func(a, b string) int { return v[b].Cmp(v[a]) })
	var out []PontoPersonalizado
	for i, r := range rotulos {
		if i >= 15 {
			break
		}
		out = append(out, PontoPersonalizado{Rotulo: r, Valor: v[r].StringFixed(2)})
	}
	return out
}

var mesesAbrev = []string{"jan", "fev", "mar", "abr", "mai", "jun", "jul", "ago", "set", "out", "nov", "dez"}

func rotuloMes(ym string) string {
	if len(ym) == 7 {
		if m, err := strconv.Atoi(ym[5:]); err == nil && m >= 1 && m <= 12 {
			return mesesAbrev[m-1] + "/" + ym[:4]
		}
	}
	return ym
}

// pivot: os meses viram colunas; cada linha é um grupo do agrupamento (ou uma linha só, sem agrupamento).
// maxMesesPivot: teto de meses como coluna no pivô (ROB-126). Passando disso, os mais antigos saem das colunas,
// mas o Total continua somando todos; saidaMotor.mesesOmitidos avisa.
const maxMesesPivot = 60

func (e *entradaMotor) pivot() saidaMotor {
	var s saidaMotor
	p := e.def.Pivot
	keys := e.def.Agrupar
	medida := p.Medida
	agg := p.Agregacao
	if agg == "" {
		agg = "soma"
	}
	if medida == "qtd_linhas" {
		agg = "contagem" // contar linhas não tem soma nem média: cada célula diz quantas são
	}
	valor := func(l map[string]string) (decimal.Decimal, bool) {
		if f := e.formulaPorID(medida); f != nil {
			r := e.numeros(l)
			e.aplicarFormulas(&r)
			return r.vals[medida], r.tem[medida]
		}
		if medida == "qtd_linhas" { // conta linhas: cada linha da fonte vale 1
			return decimal.NewFromInt(1), true
		}
		return lerNumero(l[medida])
	}
	tipoMedida := TipoNumero
	titulo := e.tituloFonte(medida)
	if medida == "qtd_linhas" { // não é coluna da fonte: sem isto o rótulo sairia o id
		titulo = "Quantidade de linhas"
	}
	if f := e.formulaPorID(medida); f != nil {
		tipoMedida, titulo = tipoDaFormula(f.def), f.def.Titulo
	} else if t := e.tipoFonte(medida); ehNumerica(t) {
		tipoMedida = t
	}
	if agg == "contagem" {
		tipoMedida = TipoNumero
	}
	meses := map[string]bool{}
	for _, l := range e.linhas {
		if m := mesDe(l[p.Data]); m != "" {
			meses[m] = true
		}
	}
	var cols []string
	for m := range meses {
		cols = append(cols, m)
	}
	slices.Sort(cols)
	if len(cols) > maxMesesPivot {
		s.mesesOmitidos = len(cols) - maxMesesPivot
		cols = cols[s.mesesOmitidos:]
	}
	for _, k := range keys {
		s.colunas = append(s.colunas, e.colunaFonte(k))
	}
	if len(keys) == 0 {
		s.colunas = append(s.colunas, ColunaPersonalizada{ID: "medida", Titulo: titulo, Tipo: TipoTexto})
	}
	for _, m := range cols {
		s.colunas = append(s.colunas, ColunaPersonalizada{ID: "m_" + m, Titulo: rotuloMes(m), Tipo: tipoMedida})
	}
	s.colunas = append(s.colunas, ColunaPersonalizada{ID: "total", Titulo: "Total", Tipo: tipoMedida})

	// na contagem, linhas sem nenhum valor preenchido valem 0 (como no agregar); nas outras, a célula fica em branco
	celula := func(a *acumulador) string {
		if a == nil || a.n == 0 && agg != "contagem" {
			return ""
		}
		v, ok := a.resultado(0)
		if !ok {
			return ""
		}
		return fmtNumero(v, aggTipoPivot(agg))
	}
	montar := func(rotulos []string, linhas []map[string]string) []string {
		row := make([]string, len(s.colunas))
		copy(row, rotulos)
		accM := map[string]*acumulador{}
		tot := &acumulador{agg: agg}
		for _, l := range linhas {
			m := mesDe(l[p.Data])
			v, ok := valor(l)
			if m != "" && (accM[m] != nil || slices.Contains(cols, m)) {
				if accM[m] == nil {
					accM[m] = &acumulador{agg: agg}
				}
				accM[m].addCelula(v, ok)
			}
			tot.addCelula(v, ok)
		}
		base := len(keys)
		if len(keys) == 0 {
			base = 1
		}
		for i, m := range cols {
			row[base+i] = celula(accM[m]) // mês sem nenhuma linha fica em branco
		}
		row[len(row)-1] = celula(tot)
		return row
	}
	if len(keys) == 0 {
		if len(e.linhas) > 0 {
			s.linhas = append(s.linhas, montar([]string{titulo}, e.linhas))
			s.tipos = append(s.tipos, LinhaDado)
		}
		return s
	}
	grupos := e.separar(keys)
	type lg struct {
		g   *grupoMotor
		row []string
	}
	todos := make([]lg, len(grupos))
	for i, g := range grupos {
		if !e.vivo() {
			return s
		}
		todos[i] = lg{g, montar(g.chaves, g.linhas)}
	}
	ordemCol := slices.IndexFunc(s.colunas, func(c ColunaPersonalizada) bool { return c.ID == e.def.OrdenarPor })
	slices.SortStableFunc(todos, func(a, b lg) int {
		if ordemCol >= 0 {
			if c := e.compararOrdem(s.colunas, a.row, b.row, ordemCol, len(keys)); c != 0 {
				return c
			}
		}
		return e.compararChaves(keys, a.g.chaves, b.g.chaves, 0, len(keys))
	})
	porChave := map[string]decimal.Decimal{}
	var rotulos []string
	for _, g := range todos {
		s.linhas = append(s.linhas, g.row)
		s.tipos = append(s.tipos, LinhaDado)
		r := strings.Join(g.g.chaves, " · ")
		rotulos = append(rotulos, r)
		if v, ok := lerNumero(g.row[len(g.row)-1]); ok {
			porChave[r] = v
		}
	}
	if e.def.TotalGeral && len(e.linhas) > 0 {
		row := montar(append([]string{"Total"}, make([]string, len(keys)-1)...), e.linhas)
		s.linhas = append(s.linhas, row)
		s.tipos = append(s.tipos, LinhaTotal)
	}
	s.grafico = pontosGrafico(rotulos, porChave)
	return s
}

func aggTipoPivot(agg string) string {
	if agg == "contagem" {
		return "contagem"
	}
	return ""
}

func (e *entradaMotor) formulaPorID(id string) *formulaPronta {
	for i := range e.formulas {
		if e.formulas[i].def.ID == id {
			return &e.formulas[i]
		}
	}
	return nil
}

func mesDe(v string) string {
	v = strings.TrimSpace(v)
	if len(v) >= 7 && v[4] == '-' {
		return v[:7]
	}
	return ""
}
