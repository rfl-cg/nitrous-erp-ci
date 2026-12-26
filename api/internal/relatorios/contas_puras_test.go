package relatorios

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/apperr"
)

// TEST-113: as contas puras dos relatórios (faixas do aging, alíquotas do preço, acumulador do relatório personalizado,
// resumo da carteira). Sem banco e sem relógio: o que depende de «hoje» entra por parâmetro ou não é afirmado.

func campoDoErro(t *testing.T, err error) map[string]string {
	t.Helper()
	var ae *apperr.Error
	if !errors.As(err, &ae) {
		t.Fatalf("esperava apperr.Error, veio %v", err)
	}
	if ae.Kind != apperr.KindInvalid {
		t.Fatalf("esperava erro de entrada inválida, veio %v", ae.Kind)
	}
	return ae.Fields
}

func dec(s string) decimal.Decimal { return decimal.RequireFromString(s) }

// --- agingLimites ---

func TestAgingLimitesLeOsFormatosAceitos(t *testing.T) {
	casos := []struct {
		nome, entrada string
		quer          [4]int
	}{
		{"vazio vira o padrão", "", [4]int{30, 60, 90, 120}},
		{"só espaços vira o padrão", "   ", [4]int{30, 60, 90, 120}},
		{"vírgulas", "30,60,90,120", [4]int{30, 60, 90, 120}},
		{"ponto e vírgula", "30;60;90;120", [4]int{30, 60, 90, 120}},
		{"espaços", "30 60 90 120", [4]int{30, 60, 90, 120}},
		{"vírgula com espaço", "30, 60, 90, 120", [4]int{30, 60, 90, 120}},
		{"separadores misturados e repetidos", "10,,20;; 30 40", [4]int{10, 20, 30, 40}},
		{"limites do intervalo", "1,2,3,3650", [4]int{1, 2, 3, 3650}},
	}
	for _, c := range casos {
		got, err := agingLimites(c.entrada)
		if err != nil || got != c.quer {
			t.Errorf("%s: %v, %v (esperava %v)", c.nome, got, err, c.quer)
		}
	}
}

func TestAgingLimitesRecusaOQueNaoFecha(t *testing.T) {
	casos := []struct{ nome, entrada string }{
		{"limite repetido", "30,60,60,120"},
		{"decrescente", "120,90,60,30"},
		{"primeiro zero", "0,30,60,90"},
		{"negativo", "-1,30,60,90"},
		{"acima de 3650", "30,60,90,3651"},
		{"menos de 4", "30,60,90"},
		{"mais de 4", "30,60,90,120,150"},
		{"texto", "a,b,c,d"},
		{"número com fração", "30.5,60,90,120"},
		{"um texto no meio", "30,60,x,120"},
	}
	for _, c := range casos {
		_, err := agingLimites(c.entrada)
		if err == nil {
			t.Errorf("%s: %q devia ser recusado", c.nome, c.entrada)
			continue
		}
		if f := campoDoErro(t, err); f["faixas"] == "" {
			t.Errorf("%s: o erro devia ser do campo faixas: %v", c.nome, f)
		}
	}
}

// --- agingValidar ---

func TestAgingValidarCasoFeliz(t *testing.T) {
	id := uuid.NewString()
	p, err := agingValidar(AgingEntrada{Lado: AgingPagar, DataBase: "2026-12-01", Criterio: "emissao", Faixas: "10 20 30 40", PessoaID: id, PlanoContaID: id})
	if err != nil {
		t.Fatal(err)
	}
	if p.lado != AgingPagar || p.dataBase != "2026-12-01" || p.criterio != "emissao" || p.limites != [4]int{10, 20, 30, 40} || p.pessoa != id || p.plano != id {
		t.Fatalf("parâmetros: %+v", p)
	}
}

func TestAgingValidarPadroes(t *testing.T) {
	p, err := agingValidar(AgingEntrada{Lado: AgingReceber, DataBase: "2026-12-01"})
	if err != nil {
		t.Fatal(err)
	}
	if p.criterio != "vencimento" || p.limites != [4]int{30, 60, 90, 120} {
		t.Fatalf("padrões: critério %q, limites %v", p.criterio, p.limites)
	}
	// Sem data-base vale «hoje» (relógio do pacote br): só confere que veio uma data válida, sem fixar o dia.
	p, err = agingValidar(AgingEntrada{Lado: AgingReceber})
	if err != nil || len(p.dataBase) != len("2026-12-01") {
		t.Fatalf("data-base vazia: %q, %v", p.dataBase, err)
	}
}

func TestAgingValidarOPrimeiroCampoErradoEhODoErro(t *testing.T) {
	ruim := uuid.NewString() + "x"
	// Cada linha erra o campo do caso e todos os seguintes: o erro é sempre o do primeiro (ROB-78).
	casos := []struct {
		nome  string
		in    AgingEntrada
		campo string
	}{
		{"lado vazio", AgingEntrada{Lado: "", DataBase: "ontem", Criterio: "x", Faixas: "1", PessoaID: ruim, PlanoContaID: ruim}, "lado"},
		{"lado errado", AgingEntrada{Lado: "pagarr", DataBase: "ontem", Criterio: "x", Faixas: "1", PessoaID: ruim, PlanoContaID: ruim}, "lado"},
		{"data inválida", AgingEntrada{Lado: AgingReceber, DataBase: "2026-13-45", Criterio: "x", Faixas: "1", PessoaID: ruim, PlanoContaID: ruim}, "data_base"},
		{"data com barras", AgingEntrada{Lado: AgingReceber, DataBase: "01/12/2026"}, "data_base"},
		{"critério", AgingEntrada{Lado: AgingReceber, DataBase: "2026-12-01", Criterio: "pagamento", Faixas: "1", PessoaID: ruim, PlanoContaID: ruim}, "criterio"},
		{"faixas", AgingEntrada{Lado: AgingReceber, DataBase: "2026-12-01", Faixas: "1,2", PessoaID: ruim, PlanoContaID: ruim}, "faixas"},
		{"pessoa antes do plano", AgingEntrada{Lado: AgingReceber, DataBase: "2026-12-01", PessoaID: ruim, PlanoContaID: ruim}, "pessoa_id"},
		{"só o plano", AgingEntrada{Lado: AgingReceber, DataBase: "2026-12-01", PlanoContaID: ruim}, "plano_conta_id"},
	}
	for _, c := range casos {
		_, err := agingValidar(c.in)
		if err == nil {
			t.Errorf("%s: devia recusar", c.nome)
			continue
		}
		f := campoDoErro(t, err)
		if len(f) != 1 || f[c.campo] == "" {
			t.Errorf("%s: esperava só o campo %s, veio %v", c.nome, c.campo, f)
		}
	}
}

// --- validarAliquotas / totalAliquotas / somaPercentuais ---

func aliq(nome, pct, base string) AliquotaLoja {
	return AliquotaLoja{Nome: nome, Percentual: pct, Base: base}
}

func TestValidarAliquotasPercentuais(t *testing.T) {
	casos := []struct {
		nome string
		pct  string
		ok   bool
	}{
		{"zero", "0", true},
		{"60", "60", true},
		{"60 com duas casas", "60.00", true},
		{"59,99 com vírgula", "59,99", true},
		{"60,01 passa do teto", "60,01", false},
		{"61", "61", false},
		{"menos 1", "-1", false},
		{"menos 0,01", "-0.01", false},
		{"três casas", "5.001", false},
		{"texto", "cinco", false},
	}
	for _, c := range casos {
		_, _, err := validarAliquotas([]AliquotaLoja{aliq("ICMS", c.pct, "")})
		if (err == nil) != c.ok {
			t.Errorf("%s (%q): erro = %v, esperava ok = %v", c.nome, c.pct, err, c.ok)
			continue
		}
		if err != nil {
			if f := campoDoErro(t, err); f["itens.0.percentual"] == "" {
				t.Errorf("%s: o erro devia ser de itens.0.percentual: %v", c.nome, f)
			}
		}
	}
}

func TestValidarAliquotasSomaAbaixoDeNoventa(t *testing.T) {
	casos := []struct {
		nome string
		pcts []string
		ok   bool
	}{
		{"89,99", []string{"60", "29.99"}, true},
		{"90 exato", []string{"60", "30"}, false},
		{"acima de 90", []string{"60", "30", "0.01"}, false},
	}
	for _, c := range casos {
		var itens []AliquotaLoja
		for i, p := range c.pcts {
			itens = append(itens, aliq(fmt.Sprintf("imp%d", i), p, ""))
		}
		_, soma, err := validarAliquotas(itens)
		if (err == nil) != c.ok {
			t.Errorf("%s: erro = %v, esperava ok = %v", c.nome, err, c.ok)
		}
		if !c.ok {
			if f := campoDoErro(t, err); f["itens"] != "A soma das alíquotas precisa ficar abaixo de 90%." {
				t.Errorf("%s: %v", c.nome, f)
			}
		}
		if c.nome == "89,99" && !soma.Equal(dec("89.99")) {
			t.Errorf("soma devolvida: %s", soma)
		}
	}
}

func TestValidarAliquotasNomeBaseELimiteDeItens(t *testing.T) {
	if _, _, err := validarAliquotas([]AliquotaLoja{aliq(strings.Repeat("é", 40), "1", "")}); err != nil {
		t.Errorf("nome de 40 letras devia passar: %v", err)
	}
	for _, nome := range []string{"", "   ", strings.Repeat("é", 41)} {
		_, _, err := validarAliquotas([]AliquotaLoja{aliq(nome, "1", "")})
		if err == nil {
			t.Errorf("nome %q devia ser recusado", nome)
			continue
		}
		if f := campoDoErro(t, err); f["itens.0.nome"] != "Informe o nome (até 40 letras)." {
			t.Errorf("nome %q: %v", nome, f)
		}
	}
	_, _, err := validarAliquotas([]AliquotaLoja{aliq("ICMS", "1", "total")})
	if f := campoDoErro(t, err); f["itens.0.base"] != "Use preco ou agregado." {
		t.Errorf("base inválida: %v", f)
	}
	var seis, sete []AliquotaLoja
	for i := 0; i < maxAliquotas; i++ {
		seis = append(seis, aliq(fmt.Sprintf("imp%d", i), "1", ""))
	}
	sete = append(seis, aliq("a mais", "1", ""))
	if _, _, err := validarAliquotas(seis); err != nil {
		t.Errorf("%d alíquotas é o limite e devia passar: %v", maxAliquotas, err)
	}
	_, _, err = validarAliquotas(sete)
	if f := campoDoErro(t, err); f["itens"] != fmt.Sprintf("No máximo %d alíquotas por loja.", maxAliquotas) {
		t.Errorf("sete alíquotas: %v", f)
	}
}

func TestValidarAliquotasNormaliza(t *testing.T) {
	novos, soma, err := validarAliquotas([]AliquotaLoja{aliq("  ICMS ", "12", ""), aliq("DAS", "4,5", "agregado")})
	if err != nil {
		t.Fatal(err)
	}
	quer := []AliquotaLoja{{Nome: "ICMS", Percentual: "12.00", Base: "preco"}, {Nome: "DAS", Percentual: "4.50", Base: "agregado"}}
	if len(novos) != 2 || novos[0] != quer[0] || novos[1] != quer[1] || !soma.Equal(dec("16.5")) {
		t.Fatalf("normalizado: %+v, soma %s", novos, soma)
	}
	// Lista vazia é válida (loja sem alíquotas).
	if novos, soma, err = validarAliquotas(nil); err != nil || len(novos) != 0 || !soma.IsZero() {
		t.Fatalf("lista vazia: %+v %s %v", novos, soma, err)
	}
}

// Comportamento de hoje, não decisão: percentual vazio é lido como 0 e a linha é aceita (num.Dec devolve zero para vazio).
func TestValidarAliquotasPercentualVazioViraZeroHoje(t *testing.T) {
	novos, _, err := validarAliquotas([]AliquotaLoja{aliq("ICMS", "", "")})
	if err != nil || len(novos) != 1 || novos[0].Percentual != "0.00" {
		t.Fatalf("hoje o vazio vira 0,00: %+v %v", novos, err)
	}
}

func TestTotalAliquotasESomaPercentuais(t *testing.T) {
	itens := []AliquotaLoja{aliq("ICMS", "12.50", "preco"), aliq("DAS", "4,5", ""), aliq("Crédito", "3", "agregado"), aliq("Lixo", "x", "agregado")}
	if got := totalAliquotas(itens); !got.Equal(dec("20")) {
		t.Errorf("total: %s (o texto inválido conta como 0)", got)
	}
	if got := totalAliquotas(nil); !got.IsZero() {
		t.Errorf("total vazio: %s", got)
	}
	pp, pa := somaPercentuais(itens)
	if !pp.Equal(dec("17")) || !pa.Equal(dec("3")) {
		t.Errorf("sobre o preço %s, sobre o agregado %s", pp, pa)
	}
	// Base que não é «agregado» (inclusive a inválida) incide sobre o preço.
	pp, pa = somaPercentuais([]AliquotaLoja{aliq("A", "10", "qualquer")})
	if !pp.Equal(dec("10")) || !pa.IsZero() {
		t.Errorf("base desconhecida: %s %s", pp, pa)
	}
}

// --- acumulador ---

func somar(agg string, vs ...string) *acumulador {
	a := &acumulador{agg: agg}
	for _, v := range vs {
		a.add(dec(v))
	}
	return a
}

func TestAcumuladorAgregacoes(t *testing.T) {
	vs := []string{"5", "-3", "0", "10.50"}
	casos := []struct {
		agg, quer string
	}{
		{"soma", "12.5"},
		{"", "12.5"},
		{"qualquer coisa", "12.5"}, // agregação desconhecida cai na soma
		{"media", "3.125"},
		{"min", "-3"},
		{"max", "10.5"},
		{"contagem", "4"},
	}
	for _, c := range casos {
		got, ok := somar(c.agg, vs...).resultado(4)
		if !ok || !got.Equal(dec(c.quer)) {
			t.Errorf("%q: %s (ok=%v), esperava %s", c.agg, got, ok, c.quer)
		}
	}
}

func TestAcumuladorMinMaxComUmValorSoENegativos(t *testing.T) {
	// O primeiro valor entra como mínimo e máximo, mesmo sendo negativo ou zero (n == 0 decide, não o valor).
	for _, v := range []string{"-7", "0", "7"} {
		a := somar("min", v)
		mn, ok1 := a.resultado(1)
		mx, ok2 := somar("max", v).resultado(1)
		if !ok1 || !ok2 || !mn.Equal(dec(v)) || !mx.Equal(dec(v)) {
			t.Errorf("valor único %s: min %s max %s", v, mn, mx)
		}
	}
	if mx, _ := somar("max", "-5", "-9").resultado(2); !mx.Equal(dec("-5")) {
		t.Errorf("máximo de negativos: %s", mx)
	}
}

func TestAcumuladorVazioNaoDividePorZero(t *testing.T) {
	casos := []struct {
		agg     string
		quer    string
		querOk  bool
		porque  string
		linhas0 bool
	}{
		{"soma", "0", true, "soma de nada é 0", true},
		{"contagem", "0", true, "contagem de nada é 0", true},
		{"media", "0", false, "média sem valor não existe (sem divisão)", true},
		{"min", "0", false, "mínimo sem valor não existe", true},
		{"max", "0", false, "máximo sem valor não existe", true},
	}
	for _, c := range casos {
		for _, linhas := range []int{0, 3} { // o argumento «linhas» não muda o resultado
			got, ok := (&acumulador{agg: c.agg}).resultado(linhas)
			if ok != c.querOk || !got.Equal(dec(c.quer)) {
				t.Errorf("%s com linhas=%d: %s ok=%v (%s)", c.agg, linhas, got, ok, c.porque)
			}
		}
	}
}

func TestAcumuladorMediaArredondaEmOitoCasas(t *testing.T) {
	got, ok := somar("media", "1", "1", "2").resultado(3)
	if !ok || got.String() != "1.33333333" {
		t.Fatalf("média 4/3: %s ok=%v", got, ok)
	}
	got, _ = somar("media", "2", "2", "1").resultado(3)
	if got.String() != "1.66666667" {
		t.Fatalf("média 5/3: %s", got)
	}
}

// --- compararCelulas ---

func TestCompararCelulasNumericas(t *testing.T) {
	casos := []struct {
		nome, a, b, tipo string
		quer             int
	}{
		{"dinheiro: 10 maior que 9 (não é ordem de texto)", "10.00", "9.5", TipoDinheiro, 1},
		{"dinheiro: menor", "9.50", "10.00", TipoDinheiro, -1},
		{"dinheiro: formato brasileiro igual ao de ponto", "1.234,56", "1234.56", TipoDinheiro, 0},
		{"número", "2", "10", TipoNumero, -1},
		{"percentual com o sinal", "10%", "9%", "percentual", 1},
		{"negativos", "-5", "-10", TipoNumero, 1},
		{"vazio depois dos números (a vazio)", "", "5", TipoDinheiro, 1},
		{"vazio depois dos números (b vazio)", "5", "", TipoDinheiro, -1},
		{"dois vazios empatam", "", "", TipoDinheiro, 0},
		{"texto numa coluna numérica conta como vazio", "abc", "5", TipoNumero, 1},
		{"dois textos numa coluna numérica empatam", "abc", "xyz", TipoNumero, 0},
	}
	for _, c := range casos {
		if got := compararCelulas(c.a, c.b, c.tipo); got != c.quer {
			t.Errorf("%s: compararCelulas(%q, %q, %s) = %d, esperava %d", c.nome, c.a, c.b, c.tipo, got, c.quer)
		}
	}
}

func TestCompararCelulasTextoSemDiferenciarCaixa(t *testing.T) {
	casos := []struct {
		a, b string
		quer int
	}{
		{"abc", "ABD", -1},
		{"B", "a", 1},
		{"Loja", "loja", 0},
		{"", "a", -1},
		{"10", "9", -1}, // texto compara letra a letra: é o que a coluna de texto pede
	}
	for _, c := range casos {
		if got := compararCelulas(c.a, c.b, TipoTexto); got != c.quer {
			t.Errorf("compararCelulas(%q, %q, texto) = %d, esperava %d", c.a, c.b, got, c.quer)
		}
	}
}

// ROB-121 (era o defeito conhecido do TEST-113): a ordem de texto não olha acento nem caixa; «Álvaro» vem antes de «Zé».
func TestCompararCelulasAcentoEntraNaOrdemDoPortugues(t *testing.T) {
	if got := compararCelulas("Álvaro", "Zé", TipoTexto); got != -1 {
		t.Fatalf("«Álvaro» deve vir antes de «Zé» (-1); veio %d", got)
	}
	if got := compararCelulas("Zé", "Álvaro", TipoTexto); got != 1 {
		t.Fatalf("«Zé» deve vir depois de «Álvaro» (1); veio %d", got)
	}
	if got := compararCelulas("Ação", "acao", TipoTexto); got != 0 {
		t.Fatalf("só o acento difere: deve empatar (0); veio %d", got)
	}
}

// --- resumoCarteira / filtrarNivel ---

func itemCarteira(nivel, valor string) CarteiraItem {
	return CarteiraItem{ClienteID: uuid.New(), Nivel: nivel, ValorEmRisco: valor}
}

func TestResumoCarteiraContaPorNivelESomaOValor(t *testing.T) {
	l := []CarteiraItem{
		itemCarteira(NivelAtencao, "100.10"),
		itemCarteira(NivelAtencao, "50"),
		itemCarteira(NivelRisco, "1.015"),
		itemCarteira(NivelPerdido, "1000,50"),
		itemCarteira("", "7"), // nível desconhecido não entra na contagem, mas o valor entra
		itemCarteira(NivelPerdido, ""),
	}
	r := resumoCarteira(l)
	if r.Atencao != 2 || r.Risco != 1 || r.Perdido != 2 {
		t.Errorf("contagens: %+v", r)
	}
	if r.ValorEmRisco != "1158.62" {
		t.Errorf("valor em risco: %s", r.ValorEmRisco)
	}
	if v := resumoCarteira(nil); v.Atencao != 0 || v.Risco != 0 || v.Perdido != 0 || v.ValorEmRisco != "0.00" {
		t.Errorf("carteira vazia: %+v", v)
	}
}

func TestFiltrarNivel(t *testing.T) {
	l := []CarteiraItem{itemCarteira(NivelAtencao, "1"), itemCarteira(NivelRisco, "2"), itemCarteira(NivelAtencao, "3"), itemCarteira(NivelPerdido, "4")}
	if got := filtrarNivel(l, ""); len(got) != 4 {
		t.Errorf("nível vazio devolve tudo: %d", len(got))
	}
	got := filtrarNivel(l, NivelAtencao)
	if len(got) != 2 || got[0].ValorEmRisco != "1" || got[1].ValorEmRisco != "3" {
		t.Errorf("só atenção, na ordem de entrada: %+v", got)
	}
	// Nível que não existe (a validação de nivelValido recusa antes, na entrada): o filtro devolve lista vazia, não nula.
	if got = filtrarNivel(l, "critico"); got == nil || len(got) != 0 {
		t.Errorf("nível inválido: %#v", got)
	}
	if got = filtrarNivel(nil, NivelRisco); got == nil || len(got) != 0 {
		t.Errorf("lista nula com nível: %#v", got)
	}
	if !nivelValido("") || !nivelValido(NivelPerdido) || nivelValido("critico") {
		t.Errorf("nivelValido")
	}
}
