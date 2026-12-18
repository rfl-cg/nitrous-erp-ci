package relatorios

import (
	"math"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/financeiro"
)

// Análise de despesas (LX-14e): as contas desta página não leem o banco. Recebem as despesas já montadas sobre os fatos da
// DRE (financeiro.Despesas) e devolvem o Pareto, as despesas recorrentes e as fora do padrão.

const (
	// recorrenciaJanela é a janela das recorrentes (meses) e recorrenciaMinimo, em quantos deles o gasto precisa aparecer.
	recorrenciaJanela = 6
	recorrenciaMinimo = 3
	// recorrenciaTolerancia é a diferença aceita entre valores do mesmo gasto (±10%).
	recorrenciaTolerancia = "0.10"
	// foraPadraoMeses é o histórico de cada conta do plano e foraPadraoMinimo, o mínimo de lançamentos para haver padrão.
	foraPadraoMeses  = 12
	foraPadraoMinimo = 6
	// foraPadraoDesvios: vale como fora do padrão o que passa da média mais este tanto de desvios-padrão.
	foraPadraoDesvios = 2
)

// ocorrencia é um gasto (um lançamento, ou uma baixa no caixa) já somando as linhas do rateio.
type ocorrencia struct {
	lancamento uuid.UUID
	data       time.Time
	valor      decimal.Decimal
	chave      string // fornecedor, ou a descrição quando o lançamento não tem fornecedor
	fornecedor string
	descricao  string
	plano      string
	planoID    uuid.UUID
}

// sufixoParcela tira o número da parcela do fim da descrição («Internet 3/12», «Internet - 03»), para a mesma conta cair numa chave só.
var sufixoParcela = regexp.MustCompile(`[\s\-–]*\(?\d+(/\d+)?\)?$`)

func chaveFornecedor(d financeiro.Despesa) string {
	if d.FornecedorID != nil {
		return d.FornecedorID.String()
	}
	desc := strings.ToLower(strings.TrimSpace(d.Descricao))
	if semParcela := strings.TrimSpace(sufixoParcela.ReplaceAllString(desc, "")); semParcela != "" {
		desc = semParcela
	}
	return "d:" + desc
}

// ocorrencias junta as linhas do rateio de um mesmo lançamento e data. Com `porPlano`, o plano de contas também separa as
// ocorrências (fora do padrão compara contas do plano); sem ele, o gasto inteiro vale como um (recorrentes; o plano é o da primeira linha).
func ocorrencias(ds []financeiro.Despesa, porPlano bool) []ocorrencia {
	type k struct {
		l     uuid.UUID
		d     time.Time
		plano uuid.UUID
	}
	idx := map[k]int{}
	var out []ocorrencia
	for _, d := range ds {
		key := k{l: d.LancamentoID, d: d.Data}
		if porPlano {
			key.plano = d.PlanoID
		}
		if i, ok := idx[key]; ok {
			out[i].valor = out[i].valor.Add(d.Valor)
			continue
		}
		idx[key] = len(out)
		o := ocorrencia{lancamento: d.LancamentoID, data: d.Data, valor: d.Valor, chave: chaveFornecedor(d), fornecedor: d.Fornecedor, descricao: d.Descricao, plano: d.Plano, planoID: d.PlanoID}
		out = append(out, o)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if !out[i].data.Equal(out[j].data) {
			return out[i].data.Before(out[j].data)
		}
		return out[i].lancamento.String() < out[j].lancamento.String()
	})
	return out
}

// ---------- Pareto ----------

// DespesaParetoLinha é uma linha do Pareto: o item, o valor, a parte do total e a porcentagem acumulada do ranking.
type DespesaParetoLinha struct {
	Posicao     int    `json:"posicao"`
	Item        string `json:"item" doc:"Conta do plano, fornecedor ou centro de custo, conforme o agrupamento"`
	Valor       string `json:"valor"`
	Lancamentos int    `json:"lancamentos"`
	Porcentagem string `json:"porcentagem" doc:"Parte do total das despesas (0 a 100)"`
	Acumulada   string `json:"acumulada" doc:"Porcentagem acumulada do ranking (0 a 100)"`
	Classe      string `json:"classe" enum:"A,B,C" doc:"A até 80% do total, B até 95%, C o resto (ClasseCurva, a mesma regra da curva ABC)"`
}

const (
	porPlano      = "plano"
	porFornecedor = "fornecedor"
	porCentro     = "centro"
)

var opcoesAgruparDespesas = []RelatorioOpcao{{porPlano, "Plano de contas"}, {porFornecedor, "Fornecedor"}, {porCentro, "Centro de custo"}}

// paretoDespesas agrupa as despesas e ordena do maior para o menor, com a curva de 80/20. A classe segue a da curva ABC:
// ClasseCurva (80% e 95%). O que fica negativo ou zerado (créditos, estornos) sai da curva e volta em `fora`.
func paretoDespesas(ds []financeiro.Despesa, por string) (linhas []DespesaParetoLinha, total, fora decimal.Decimal) {
	type soma struct {
		rotulo string
		valor  decimal.Decimal
		n      map[uuid.UUID]struct{}
	}
	grupos := map[string]*soma{}
	for _, d := range ds {
		chave, rotulo := "", ""
		switch por {
		case porFornecedor:
			if d.FornecedorID != nil {
				chave, rotulo = d.FornecedorID.String(), d.Fornecedor
			}
			if rotulo == "" {
				rotulo = "(sem fornecedor)"
			}
		case porCentro:
			if d.CentroID != nil {
				chave, rotulo = d.CentroID.String(), d.Centro
			}
			if rotulo == "" {
				rotulo = "(sem centro de custo)"
			}
		default:
			chave, rotulo = d.PlanoID.String(), d.Plano
		}
		g := grupos[chave]
		if g == nil {
			g = &soma{rotulo: rotulo, n: map[uuid.UUID]struct{}{}}
			grupos[chave] = g
		}
		g.valor = g.valor.Add(d.Valor)
		g.n[d.LancamentoID] = struct{}{}
	}
	itens := make([]*soma, 0, len(grupos))
	for _, g := range grupos {
		if g.valor.IsPositive() {
			itens = append(itens, g)
			total = total.Add(g.valor)
		} else {
			fora = fora.Add(g.valor) // créditos e estornos que deixam o item negativo ou zerado: não entram na curva
		}
	}
	sort.Slice(itens, func(i, j int) bool {
		if !itens[i].valor.Equal(itens[j].valor) {
			return itens[i].valor.GreaterThan(itens[j].valor)
		}
		return strings.ToLower(itens[i].rotulo) < strings.ToLower(itens[j].rotulo)
	})
	cem, acum := decimal.NewFromInt(100), decimal.Zero
	for i, g := range itens {
		acum = acum.Add(g.valor)
		classe := ClasseCurva(i+1, acum, total)
		linhas = append(linhas, DespesaParetoLinha{Posicao: i + 1, Item: g.rotulo, Valor: g.valor.StringFixed(2), Lancamentos: len(g.n),
			Porcentagem: g.valor.Mul(cem).Div(total).Round(2).StringFixed(2), Acumulada: acum.Mul(cem).Div(total).Round(2).StringFixed(2), Classe: classe})
	}
	return linhas, total, fora
}

// ---------- Recorrentes ----------

// DespesaRecorrente é um gasto que se repete: o mesmo fornecedor, valor parecido (±10%) em ao menos 3 dos últimos 6 meses.
type DespesaRecorrente struct {
	Fornecedor  string `json:"fornecedor" doc:"Fornecedor; sem fornecedor, a descrição do lançamento"`
	Plano       string `json:"plano" doc:"Conta do plano de contas da última ocorrência"`
	MediaMensal string `json:"media_mensal" doc:"Média do valor nos meses em que apareceu"`
	UltimoValor string `json:"ultimo_valor"`
	Meses       int    `json:"meses" doc:"Em quantos dos últimos 6 meses apareceu"`
	UltimaData  string `json:"ultima_data"`
	ProximaData string `json:"proxima_data" doc:"Um mês depois da última ocorrência, no mesmo dia (ou no último dia do mês)"`
}

func primeiroDiaMes(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, time.UTC)
}

func ultimoDiaMes(t time.Time) time.Time { return primeiroDiaMes(t).AddDate(0, 1, -1) }

func indiceMesAbs(t time.Time) int { return t.Year()*12 + int(t.Month()) }

// maisUmMes devolve o mesmo dia do mês seguinte, ou o último dia dele (31/01 -> 28/02).
func maisUmMes(t time.Time) time.Time {
	prox := primeiroDiaMes(t).AddDate(0, 1, 0)
	if ult := ultimoDiaMes(prox); t.Day() > ult.Day() {
		return ult
	}
	return time.Date(prox.Year(), prox.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
}

// recorrentesDespesas procura gastos repetidos nos 6 meses até o mês de `ref`, contados até o dia `ref` (nada depois dele).
// Por fornecedor, agrupa os gastos cujo valor está a ±10% de um valor de referência (a âncora; vale a que reúne mais meses)
// e vale o grupo que aparece em 3 meses ou mais. Um fornecedor pode ter mais de um gasto recorrente (ex.: aluguel e condomínio).
// Com menos de 3 meses de histórico não há nenhum.
func recorrentesDespesas(ds []financeiro.Despesa, ref time.Time) []DespesaRecorrente {
	ini := primeiroDiaMes(ref).AddDate(0, -(recorrenciaJanela - 1), 0)
	porFornecedor := map[string][]ocorrencia{}
	var ordem []string
	for _, o := range ocorrencias(ds, false) {
		if o.data.Before(ini) || o.data.After(ref) || !o.valor.IsPositive() {
			continue
		}
		if _, ok := porFornecedor[o.chave]; !ok {
			ordem = append(ordem, o.chave)
		}
		porFornecedor[o.chave] = append(porFornecedor[o.chave], o)
	}
	var out []DespesaRecorrente
	for _, chave := range ordem {
		resto := porFornecedor[chave]
		for len(resto) >= recorrenciaMinimo {
			melhor, meses := melhorGrupoRecorrente(resto)
			if meses < recorrenciaMinimo {
				break
			}
			out = append(out, montarRecorrente(melhor, meses))
			dentro := map[uuid.UUID]map[time.Time]bool{}
			for _, o := range melhor {
				if dentro[o.lancamento] == nil {
					dentro[o.lancamento] = map[time.Time]bool{}
				}
				dentro[o.lancamento][o.data] = true
			}
			var sobra []ocorrencia
			for _, o := range resto {
				if !dentro[o.lancamento][o.data] {
					sobra = append(sobra, o)
				}
			}
			resto = sobra
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := decimal.RequireFromString(out[i].MediaMensal), decimal.RequireFromString(out[j].MediaMensal)
		if !a.Equal(b) {
			return a.GreaterThan(b)
		}
		return strings.ToLower(out[i].Fornecedor) < strings.ToLower(out[j].Fornecedor)
	})
	return out
}

// melhorGrupoRecorrente acha, entre as âncoras, o grupo (valores a ±10% da âncora) com mais meses distintos; empata pelo maior
// número de ocorrências. Ordena por valor e anda com uma janela [âncora×0,9; âncora×1,1] que só avança (O(n log n)).
func melhorGrupoRecorrente(os []ocorrencia) (melhor []ocorrencia, melhorMeses int) {
	v := slices.Clone(os)
	sort.SliceStable(v, func(i, j int) bool { return v[i].valor.LessThan(v[j].valor) })
	tol := decimal.RequireFromString(recorrenciaTolerancia)
	um := decimal.NewFromInt(1)
	meses := map[int]int{} // mês -> ocorrências na janela
	lo, hi := 0, 0         // a janela é v[lo:hi]
	for _, ancora := range v {
		min, max := ancora.valor.Mul(um.Sub(tol)), ancora.valor.Mul(um.Add(tol))
		for hi < len(v) && !v[hi].valor.GreaterThan(max) {
			meses[indiceMesAbs(v[hi].data)]++
			hi++
		}
		for lo < hi && v[lo].valor.LessThan(min) {
			m := indiceMesAbs(v[lo].data)
			if meses[m]--; meses[m] == 0 {
				delete(meses, m)
			}
			lo++
		}
		if len(meses) > melhorMeses || (len(meses) == melhorMeses && hi-lo > len(melhor)) {
			melhor, melhorMeses = slices.Clone(v[lo:hi]), len(meses)
		}
	}
	return melhor, melhorMeses
}

func montarRecorrente(grupo []ocorrencia, meses int) DespesaRecorrente {
	total, ultimo := decimal.Zero, grupo[0]
	for _, o := range grupo {
		total = total.Add(o.valor)
		if !o.data.Before(ultimo.data) {
			ultimo = o
		}
	}
	nome := ultimo.fornecedor
	if nome == "" {
		nome = ultimo.descricao
	}
	if nome == "" {
		nome = "(sem fornecedor)"
	}
	return DespesaRecorrente{Fornecedor: nome, MediaMensal: total.Div(decimal.NewFromInt(int64(meses))).Round(2).StringFixed(2), UltimoValor: ultimo.valor.StringFixed(2),
		Plano: ultimo.plano, Meses: meses, UltimaData: ultimo.data.Format("2006-01-02"), ProximaData: maisUmMes(ultimo.data).Format("2006-01-02")}
}

// ---------- Fora do padrão ----------

// DespesaForaPadrao é um lançamento acima da média (dos outros lançamentos da conta) mais 2 desvios-padrão, nos 12 meses até o fim do período.
type DespesaForaPadrao struct {
	Data       string `json:"data"`
	Plano      string `json:"plano"`
	Fornecedor string `json:"fornecedor"`
	Descricao  string `json:"descricao"`
	Valor      string `json:"valor"`
	Media      string `json:"media" doc:"Média dos outros lançamentos da conta nos 12 meses"`
	Desvio     string `json:"desvio" doc:"Desvio-padrão dos outros lançamentos da conta nos 12 meses"`
	Limite     string `json:"limite" doc:"Média dos outros lançamentos mais 2 desvios: o que passa disto está fora do padrão"`
	Vezes      string `json:"vezes" doc:"Quantas vezes a média"`
}

// foraDoPadrao compara, por conta do plano, cada lançamento de [de, ate] com a média e o desvio-padrão (amostral) dos OUTROS
// lançamentos da conta nos 12 meses até `ate` (o próprio valor fica de fora, senão ele puxa a média e o desvio e quase nunca
// passa do limite). A conta precisa de ao menos 6 lançamentos no histórico. A comparação usa o limite sem arredondar. Se os
// outros são todos iguais (desvio zero), só marca o que passa de 10% acima da média.
func foraDoPadrao(ds []financeiro.Despesa, de, ate time.Time) []DespesaForaPadrao {
	ini := primeiroDiaMes(ate).AddDate(0, -(foraPadraoMeses - 1), 0)
	porConta := map[uuid.UUID][]ocorrencia{}
	var contas []uuid.UUID
	for _, o := range ocorrencias(ds, true) {
		if o.data.Before(ini) || o.data.After(ate) || !o.valor.IsPositive() {
			continue
		}
		if _, ok := porConta[o.planoID]; !ok {
			contas = append(contas, o.planoID)
		}
		porConta[o.planoID] = append(porConta[o.planoID], o)
	}
	var out []DespesaForaPadrao
	for _, conta := range contas {
		os := porConta[conta]
		if len(os) < foraPadraoMinimo {
			continue
		}
		var soma, somaQuad float64
		for _, o := range os {
			v, _ := o.valor.Float64()
			soma += v
			somaQuad += v * v
		}
		n := float64(len(os) - 1) // os outros
		for _, o := range os {
			if o.data.Before(de) {
				continue
			}
			v, _ := o.valor.Float64()
			media := (soma - v) / n
			var1 := (somaQuad - v*v - n*media*media) / (n - 1)
			if var1 < 0 {
				var1 = 0
			}
			desvio := math.Sqrt(var1)
			limite := media + foraPadraoDesvios*desvio
			if desvio < 0.005 { // os outros são iguais
				limite = media * (1 + 0.10)
			}
			if v <= limite {
				continue
			}
			m := decimal.NewFromFloat(media)
			out = append(out, DespesaForaPadrao{Data: o.data.Format("2006-01-02"), Plano: o.plano, Fornecedor: o.fornecedor, Descricao: o.descricao, Valor: o.valor.StringFixed(2),
				Media: m.StringFixed(2), Desvio: decimal.NewFromFloat(desvio).StringFixed(2), Limite: decimal.NewFromFloat(limite).StringFixed(2), Vezes: o.valor.Div(m).Round(1).StringFixed(1)})
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := decimal.RequireFromString(out[i].Valor), decimal.RequireFromString(out[j].Valor)
		if !a.Equal(b) {
			return a.GreaterThan(b)
		}
		return out[i].Data < out[j].Data
	})
	return out
}
