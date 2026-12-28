package relatorios

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"nitrous/api/internal/platform/apperr"
)

// TEST-119: a validação da receita do relatório personalizado (`validarDef`), as colunas que a execução pede
// (`colunasPedidas`, `resolverColunas`) e a condição de situação da nota (`condicaoSituacaoNota`). Sem banco: a fonte é um
// `Def` montado à mão, com uma coluna de custo e outra de lucro (só aparecem a quem tem relatorios.custos.ver).

func fonteValidar() *Def {
	return &Def{Info: RelatorioInfo{
		ID: "vendas", OrdemPadrao: "data",
		Colunas: colunasDe([]colunaDef{
			{"data", "Data", TipoData, "data", true, false},
			{"loja", "Loja", TipoTexto, "lower(loja)", true, false},
			{"valor", "Valor", TipoDinheiro, "valor", true, false},
			{"qtd", "Quantidade", TipoNumero, "qtd", false, false},
			{"custo", "Custo", TipoDinheiro, "custo", true, true},
			{"lucro", "Lucro", TipoDinheiro, "lucro", false, true},
			{"situacao", "Situação", TipoSelo, "", false, false},
		}),
		Filtros: filtrosDe([]filtroDef{
			{"de", "De", TipoData, nil}, {"ate", "Até", TipoData, nil},
			{"tipo", "Tipo", TipoEscolha, []RelatorioOpcao{{"entrada", "Entrada"}, {"saida", "Saída"}}},
		}),
	}}
}

func camposDoErro(t *testing.T, err error) map[string]string {
	t.Helper()
	var ae *apperr.Error
	if !errors.As(err, &ae) || ae.Kind != apperr.KindInvalid {
		t.Fatalf("esperava erro de validação, veio %v", err)
	}
	return ae.Fields
}

func TestValidarDefAceitaReceitaBoaENormaliza(t *testing.T) {
	def := DefPersonalizado{
		Fonte: "vendas", Colunas: []string{" loja ", "valor", "valor", "", "qtd"}, Agrupar: []string{"loja"},
		Agregacoes: map[string]string{"valor": "media", "qtd": "contagem", "data": ""}, Periodo: "mes_atual", Visual: "grafico",
		Filtros:  map[string]string{"de": "2026-01-01", "ate": "2026-01-31", "tipo": "saida"},
		Formulas: []FormulaPersonalizada{{ID: "f1", Titulo: "Média", Expressao: "[valor]/[qtd_linhas]"}, {ID: "f2", Titulo: "Dobro", Expressao: "[f1]*2", Tipo: "dinheiro"}},
	}
	// «data» com agregação vazia: a coluna é de data, não numérica; o motor ignora, a validação recusa (só numéricas têm agregação)
	if _, err := validarDef(def, fonteValidar(), false); err == nil || camposDoErro(t, err)["agregacoes"] == "" {
		t.Fatalf("agregação em coluna de data devia ser recusada: %v", err)
	}
	delete(def.Agregacoes, "data")
	got, err := validarDef(def, fonteValidar(), false)
	if err != nil {
		t.Fatalf("receita boa recusada: %v", err)
	}
	if !igualTextos(got.Colunas, []string{"loja", "valor", "qtd"}) {
		t.Errorf("colunas normalizadas: %v (sem espaço, vazio nem repetida)", got.Colunas)
	}
}

func TestValidarDefColunasEPermissaoDeCusto(t *testing.T) {
	src := fonteValidar()
	casos := []struct {
		nome       string
		def        DefPersonalizado
		ver        bool
		campo, msg string // msg vazia: sem erro
	}{
		{"custo sem permissão", DefPersonalizado{Colunas: []string{"valor", "custo"}}, false, "colunas", "Custo, lucro e margem exigem a permissão de ver custos: Custo."},
		{"lucro sem permissão", DefPersonalizado{Colunas: []string{"lucro"}}, false, "colunas", "Custo, lucro e margem exigem a permissão de ver custos: Lucro."},
		{"custo com permissão", DefPersonalizado{Colunas: []string{"valor", "custo", "lucro"}}, true, "", ""},
		{"coluna desconhecida", DefPersonalizado{Colunas: []string{"valor", "xyz"}}, true, "colunas", "Coluna desconhecida: xyz."},
		{"agrupar por custo sem permissão", DefPersonalizado{Colunas: []string{"valor"}, Agrupar: []string{"custo"}}, false, "agrupar", "Custo, lucro e margem exigem a permissão de ver custos: Custo."},
		{"agrupar por desconhecida", DefPersonalizado{Colunas: []string{"valor"}, Agrupar: []string{"nada"}}, true, "agrupar", "Coluna desconhecida: nada."},
		{"três agrupamentos", DefPersonalizado{Colunas: []string{"valor"}, Agrupar: []string{"loja", "data", "qtd"}}, true, "agrupar", "Agrupe por no máximo dois campos."},
		{"agrupamento repetido", DefPersonalizado{Colunas: []string{"valor"}, Agrupar: []string{"loja", "loja"}}, true, "agrupar", "Escolha dois campos diferentes."},
		{"nenhuma coluna", DefPersonalizado{}, true, "colunas", "Escolha ao menos uma coluna."},
		{"só colunas desconhecidas", DefPersonalizado{Colunas: []string{"xyz"}}, true, "colunas", "Coluna desconhecida: xyz."},
		{"só pivot, sem colunas", DefPersonalizado{Pivot: &PivotPersonalizado{Data: "data", Medida: "valor"}}, true, "", ""},
		{"só fórmula, sem colunas", DefPersonalizado{Formulas: []FormulaPersonalizada{{ID: "f1", Titulo: "Um", Expressao: "[valor]*2"}}}, true, "", ""},
		{"período inválido", DefPersonalizado{Colunas: []string{"valor"}, Periodo: "semana"}, true, "periodo", "Período inválido."},
		{"período relativo vale", DefPersonalizado{Colunas: []string{"valor"}, Periodo: "ultimos_30"}, true, "", ""},
		{"visual inválido", DefPersonalizado{Colunas: []string{"valor"}, Visual: "pizza"}, true, "visual", "Use tabela ou grafico."},
		{"filtro agrupar", DefPersonalizado{Colunas: []string{"valor"}, Filtros: map[string]string{"agrupar": "x"}}, true, "filtros", "Este filtro não se aplica a relatório personalizado: agrupar."},
		{"filtro detalhado", DefPersonalizado{Colunas: []string{"valor"}, Filtros: map[string]string{"detalhado": "1"}}, true, "filtros", "Este filtro não se aplica a relatório personalizado: detalhado."},
	}
	for _, c := range casos {
		_, err := validarDef(c.def, src, c.ver)
		if c.msg == "" {
			if err != nil {
				t.Errorf("%s: erro inesperado %v", c.nome, err)
			}
			continue
		}
		if got := camposDoErro(t, err)[c.campo]; got != c.msg {
			t.Errorf("%s: %s = %q, esperava %q", c.nome, c.campo, got, c.msg)
		}
	}
}

func TestValidarDefLimiteDeColunas(t *testing.T) {
	cols := make([]string, maxItensDef+1)
	for i := range cols {
		cols[i] = fmt.Sprintf("c%d", i)
	}
	_, err := validarDef(DefPersonalizado{Colunas: cols}, fonteValidar(), true)
	if got := camposDoErro(t, err)["colunas"]; got != fmt.Sprintf("Escolha no máximo %d colunas.", maxItensDef) {
		t.Errorf("colunas = %q", got)
	}
}

func TestValidarDefAgregacoes(t *testing.T) {
	src := fonteValidar()
	for _, agg := range []string{"soma", "media", "contagem", "min", "max"} {
		if _, err := validarDef(DefPersonalizado{Colunas: []string{"valor"}, Agregacoes: map[string]string{"valor": agg}}, src, false); err != nil {
			t.Errorf("%s recusada: %v", agg, err)
		}
	}
	casos := []struct {
		nome string
		agg  map[string]string
		ver  bool
		msg  string
	}{
		{"agregação desconhecida", map[string]string{"valor": "mediana"}, true, "Agregação inválida em valor."},
		{"agregação vazia", map[string]string{"valor": ""}, true, "Agregação inválida em valor."},
		{"coluna de texto", map[string]string{"loja": "soma"}, true, "Só colunas numéricas têm agregação: loja."},
		{"coluna de data", map[string]string{"data": "min"}, true, "Só colunas numéricas têm agregação: data."},
		{"coluna que não existe", map[string]string{"xyz": "soma"}, true, "Só colunas numéricas têm agregação: xyz."},
		{"custo sem permissão", map[string]string{"custo": "soma"}, false, "Só colunas numéricas têm agregação: custo."},
	}
	for _, c := range casos {
		_, err := validarDef(DefPersonalizado{Colunas: []string{"valor"}, Agregacoes: c.agg}, src, c.ver)
		if got := camposDoErro(t, err)["agregacoes"]; got != c.msg {
			t.Errorf("%s: %q, esperava %q", c.nome, got, c.msg)
		}
	}
}

func TestValidarDefFiltrosDaFonte(t *testing.T) {
	src := fonteValidar()
	base := DefPersonalizado{Colunas: []string{"valor"}}
	casos := []struct {
		nome   string
		filtro map[string]string
		campo  string // vazio: aceito
	}{
		{"datas e escolha válidas", map[string]string{"de": "2026-01-01", "ate": "2026-02-01", "tipo": "entrada"}, ""},
		{"filtro vazio é ignorado", map[string]string{"tipo": "  "}, ""},
		{"data inválida", map[string]string{"de": "31/02/2026"}, "de"},
		{"escolha fora das opções", map[string]string{"tipo": "outro"}, "tipo"},
		{"filtro que a fonte não tem", map[string]string{"nada": "1"}, "nada"},
		{"período invertido", map[string]string{"de": "2026-03-01", "ate": "2026-02-01"}, "ate"},
	}
	for _, c := range casos {
		d := base
		d.Filtros = c.filtro
		_, err := validarDef(d, src, false)
		if c.campo == "" {
			if err != nil {
				t.Errorf("%s: %v", c.nome, err)
			}
			continue
		}
		if camposDoErro(t, err)[c.campo] == "" {
			t.Errorf("%s: sem erro em %s: %v", c.nome, c.campo, err)
		}
	}
	// com erro de receita, os filtros nem são conferidos: só o erro da receita volta
	d := DefPersonalizado{Colunas: []string{"xyz"}, Filtros: map[string]string{"de": "lixo"}}
	_, err := validarDef(d, src, false)
	if f := camposDoErro(t, err); f["colunas"] == "" || f["de"] != "" {
		t.Errorf("campos %v", f)
	}
}

func TestValidarDefFormulas(t *testing.T) {
	src := fonteValidar()
	fm := func(id, titulo, expr string) FormulaPersonalizada {
		return FormulaPersonalizada{ID: id, Titulo: titulo, Expressao: expr}
	}
	casos := []struct {
		nome     string
		formulas []FormulaPersonalizada
		ver      bool
		msg      string // erro esperado em formulas[idx]; vazio: aceito
		idx      int
	}{
		{"fórmula boa", []FormulaPersonalizada{fm("f1", "Lucro", "[valor]*[qtd]"), fm("f2", "Dobro", "[f1]*2+[qtd_linhas]")}, false, "", 0},
		{"id fora do padrão", []FormulaPersonalizada{fm("x1", "A", "1")}, false, "Id de fórmula inválido ou repetido: use f1, f2…", 0},
		{"id repetido", []FormulaPersonalizada{fm("f1", "A", "1"), fm("f1", "B", "2")}, false, "Id de fórmula inválido ou repetido: use f1, f2…", 1},
		{"título vazio", []FormulaPersonalizada{fm("f1", "  ", "1")}, false, "Informe um nome de até 40 caracteres para a coluna calculada.", 0},
		{"título de 41 letras", []FormulaPersonalizada{fm("f1", strings.Repeat("é", 41), "1")}, false, "Informe um nome de até 40 caracteres para a coluna calculada.", 0},
		{"título de 40 letras", []FormulaPersonalizada{fm("f1", strings.Repeat("é", 40), "1")}, false, "", 0},
		{"tipo inválido", []FormulaPersonalizada{{ID: "f1", Titulo: "A", Expressao: "1", Tipo: "texto"}}, false, "Tipo de fórmula inválido.", 0},
		{"expressão com erro de sintaxe", []FormulaPersonalizada{fm("f1", "A", "1+")}, false, "", 0}, // a mensagem vem do leitor: só conferimos que há erro
		{"coluna que não é número", []FormulaPersonalizada{fm("f1", "A", "[loja]+1")}, false, "A coluna «Loja» não é numérica.", 0},
		{"coluna que não existe", []FormulaPersonalizada{fm("f1", "A", "[zzz]+1")}, false, "Coluna desconhecida: zzz.", 0},
		{"custo sem permissão", []FormulaPersonalizada{fm("f1", "A", "[valor]-[custo]")}, false, "Custo, lucro e margem exigem a permissão de ver custos: Custo.", 0},
		{"custo com permissão", []FormulaPersonalizada{fm("f1", "A", "[valor]-[custo]")}, true, "", 0},
		// ciclo: cada fórmula só enxerga as anteriores, então a que se cita ou cita uma posterior não é reconhecida
		{"fórmula que cita a si mesma", []FormulaPersonalizada{fm("f1", "A", "[f1]+1")}, false, "Coluna desconhecida: f1.", 0},
		{"fórmula que cita a posterior", []FormulaPersonalizada{fm("f1", "A", "[f2]+1"), fm("f2", "B", "[f1]+1")}, false, "Coluna desconhecida: f2.", 0},
	}
	for _, c := range casos {
		_, err := validarDef(DefPersonalizado{Colunas: []string{"valor"}, Formulas: c.formulas}, src, c.ver)
		campo := fmt.Sprintf("formulas[%d]", c.idx)
		switch {
		case c.nome == "expressão com erro de sintaxe":
			if camposDoErro(t, err)[campo] == "" {
				t.Errorf("%s: sem erro em %s", c.nome, campo)
			}
		case c.msg == "":
			if err != nil {
				t.Errorf("%s: %v", c.nome, err)
			}
		default:
			if got := camposDoErro(t, err)[campo]; got != c.msg {
				t.Errorf("%s: %s = %q, esperava %q", c.nome, campo, got, c.msg)
			}
		}
	}
	// mais de dez fórmulas
	var muitas []FormulaPersonalizada
	for i := 1; i <= 11; i++ {
		muitas = append(muitas, fm(fmt.Sprintf("f%d", i), "A", "1"))
	}
	_, err := validarDef(DefPersonalizado{Colunas: []string{"valor"}, Formulas: muitas}, src, false)
	if got := camposDoErro(t, err)["formulas"]; got != "No máximo dez fórmulas." {
		t.Errorf("formulas = %q", got)
	}
}

func TestValidarDefPivot(t *testing.T) {
	src := fonteValidar()
	f1 := FormulaPersonalizada{ID: "f1", Titulo: "Dobro", Expressao: "[valor]*2"}
	casos := []struct {
		nome    string
		pivot   *PivotPersonalizado
		formula bool
		ver     bool
		ok      bool
	}{
		{"boa", &PivotPersonalizado{Data: "data", Medida: "valor"}, false, false, true},
		{"agregação média", &PivotPersonalizado{Data: "data", Medida: "valor", Agregacao: "media"}, false, false, true},
		{"agregação contagem", &PivotPersonalizado{Data: "data", Medida: "qtd", Agregacao: "contagem"}, false, false, true},
		{"medida é fórmula", &PivotPersonalizado{Data: "data", Medida: "f1"}, true, false, true},
		{"medida é a quantidade de linhas", &PivotPersonalizado{Data: "data", Medida: "qtd_linhas", Agregacao: "contagem"}, false, false, true},
		{"medida fórmula que não existe", &PivotPersonalizado{Data: "data", Medida: "f2"}, true, false, false},
		{"mês numa coluna que não é data", &PivotPersonalizado{Data: "loja", Medida: "valor"}, false, false, false},
		{"mês numa coluna que não existe", &PivotPersonalizado{Data: "xyz", Medida: "valor"}, false, false, false},
		{"medida de texto", &PivotPersonalizado{Data: "data", Medida: "loja"}, false, false, false},
		{"medida de custo sem permissão", &PivotPersonalizado{Data: "data", Medida: "custo"}, false, false, false},
		{"medida de custo com permissão", &PivotPersonalizado{Data: "data", Medida: "custo"}, false, true, true},
		{"agregação min não vale no pivô", &PivotPersonalizado{Data: "data", Medida: "valor", Agregacao: "min"}, false, false, false},
		{"agregação desconhecida", &PivotPersonalizado{Data: "data", Medida: "valor", Agregacao: "x"}, false, false, false},
	}
	for _, c := range casos {
		d := DefPersonalizado{Colunas: []string{"loja"}, Pivot: c.pivot}
		if c.formula {
			d.Formulas = []FormulaPersonalizada{f1}
		}
		_, err := validarDef(d, src, c.ver)
		if c.ok != (err == nil) {
			t.Errorf("%s: ok=%v, erro %v", c.nome, c.ok, err)
		}
		if !c.ok && err != nil && camposDoErro(t, err)["pivot"] == "" {
			t.Errorf("%s: o erro devia estar no campo pivot: %v", c.nome, err)
		}
	}
}

func TestColunasPedidas(t *testing.T) {
	src := fonteValidar()
	def := DefPersonalizado{
		Colunas: []string{"valor", "custo", "loja"}, Agrupar: []string{"loja", "data"}, Pivot: &PivotPersonalizado{Data: "data", Medida: "qtd"},
		Formulas: []FormulaPersonalizada{
			{ID: "f1", Titulo: "A", Expressao: "[valor]-[custo]"}, {ID: "f2", Titulo: "B", Expressao: "[f1]*[qtd_linhas]+[lucro]"},
			{ID: "f3", Titulo: "Quebrada", Expressao: "1+"}, // não lê: ignorada, sem derrubar as outras
		},
	}
	// com permissão: a ordem é colunas, agrupar, pivô, referências das fórmulas; sem repetir; f1 e qtd_linhas não são colunas da fonte
	if got, quer := colunasPedidas(def, src, true), []string{"valor", "custo", "loja", "data", "qtd", "lucro"}; !igualTextos(got, quer) {
		t.Errorf("com custos: %v, esperava %v", got, quer)
	}
	// sem permissão, as colunas de custo e lucro nunca são pedidas à fonte
	if got, quer := colunasPedidas(def, src, false), []string{"valor", "loja", "data", "qtd"}; !igualTextos(got, quer) {
		t.Errorf("sem custos: %v, esperava %v", got, quer)
	}
	// medida de fórmula e coluna desconhecida: não entram
	def = DefPersonalizado{Colunas: []string{"nada", "valor"}, Pivot: &PivotPersonalizado{Data: "data", Medida: "f1"}, Formulas: []FormulaPersonalizada{{ID: "f1", Titulo: "A", Expressao: "[valor]*2"}}}
	if got, quer := colunasPedidas(def, src, false), []string{"valor", "data"}; !igualTextos(got, quer) {
		t.Errorf("%v, esperava %v", got, quer)
	}
	if got := colunasPedidas(DefPersonalizado{}, src, true); len(got) != 0 {
		t.Errorf("receita vazia pede %v", got)
	}
}

func TestResolverColunas(t *testing.T) {
	d := fonteValidar()
	for i := range d.Info.Colunas { // padrão: loja, valor e custo
		d.Info.Colunas[i].Padrao = slices.Contains([]string{"loja", "valor", "custo"}, d.Info.Colunas[i].ID)
	}
	ids := func(cs []RelatorioColuna) []string {
		out := make([]string, len(cs))
		for i, c := range cs {
			out[i] = c.ID
		}
		return out
	}
	// sem pedido: as colunas padrão que a pessoa pode ver
	if got, err := resolverColunas(d, nil, true); err != nil || !igualTextos(ids(got), []string{"loja", "valor", "custo"}) {
		t.Errorf("padrão com custos: %v %v", ids(got), err)
	}
	if got, err := resolverColunas(d, nil, false); err != nil || !igualTextos(ids(got), []string{"loja", "valor"}) {
		t.Errorf("padrão sem custos: %v %v", ids(got), err)
	}
	// o pedido manda na ordem; espaço, vazio e repetição saem
	if got, err := resolverColunas(d, []string{" qtd ", "", "loja", "qtd"}, false); err != nil || !igualTextos(ids(got), []string{"qtd", "loja"}) {
		t.Errorf("pedido: %v %v", ids(got), err)
	}
	for nome, c := range map[string]struct {
		pedidas []string
		ver     bool
		campo   string
		msg     string
	}{
		"desconhecida":        {[]string{"loja", "xyz"}, true, "colunas", "Coluna desconhecida: xyz."},
		"custo sem permissão": {[]string{"custo"}, false, "colunas", "Coluna desconhecida: custo."},
		"só vazios e espaços": {[]string{"", "  "}, true, "colunas", "Escolha ao menos uma coluna."},
	} {
		_, err := resolverColunas(d, c.pedidas, c.ver)
		if got := camposDoErro(t, err)[c.campo]; got != c.msg {
			t.Errorf("%s: %q, esperava %q", nome, got, c.msg)
		}
	}
	if got, err := resolverColunas(d, []string{"custo"}, true); err != nil || !igualTextos(ids(got), []string{"custo"}) {
		t.Errorf("custo com permissão: %v %v", ids(got), err)
	}
}

func TestCondicaoSituacaoNota(t *testing.T) {
	casos := map[string]string{
		"": "n.status='autorizada'", "autorizada": "n.status='autorizada'", "todas": "",
		"rascunho": "n.status='rascunho'", "rejeitada": "n.status='rejeitada'", "denegada": "n.status='denegada'",
		"cancelada": "n.status='cancelada'", "inutilizada": "n.status='inutilizada'", "contingencia": "n.forma_emissao=9",
	}
	for v, quer := range casos {
		if got, err := condicaoSituacaoNota(v); err != nil || got != quer {
			t.Errorf("%q: %q %v, esperava %q", v, got, err, quer)
		}
	}
	got, err := condicaoSituacaoNota("corrigida")
	if err != nil || !strings.HasPrefix(got, "n.status='autorizada' AND EXISTS(") || !strings.Contains(got, "e.tipo='carta_correcao'") || !strings.Contains(got, "e.status='registrado'") {
		t.Errorf("corrigida: %q %v", got, err)
	}
	// o valor entra no SQL só dos casos conhecidos: nada que a pessoa digita vai para o texto da condição
	for _, v := range []string{"AUTORIZADA", "x", "autorizada'; DROP TABLE notas;--", " autorizada", "Em aberto"} {
		got, err := condicaoSituacaoNota(v)
		if got != "" || camposDoErro(t, err)["situacao"] != "Valor inválido para este filtro." {
			t.Errorf("%q devia ser recusado: %q %v", v, got, err)
		}
	}
	// toda opção que o filtro oferece na tela é aceita pela condição
	for _, o := range opcoesSituacaoNota {
		if _, err := condicaoSituacaoNota(o.Valor); err != nil {
			t.Errorf("opção %q do filtro recusada: %v", o.Valor, err)
		}
	}
}
