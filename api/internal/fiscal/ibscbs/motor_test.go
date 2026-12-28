package ibscbs

import (
	"strings"
	"testing"
)

var ctxBA = Contexto{Data: "2026-11-23", UF: "BA", Municipio: 2927408, Modelo: 55}

func calc(t *testing.T, ctx Contexto, it Item) ResultadoItem {
	t.Helper()
	return refTeste(t).CalcularItem(ctx, it)
}

func TestMotorIntegral2026(t *testing.T) {
	res := calc(t, ctxBA, Item{CST: "000", CClassTrib: "000001", NCM: "22021000", Base: d("100"), Quantidade: d("1")})
	if res.Estado != Calculado || res.CBS.Valor.String() != "0.9" || res.IBSUF.Valor.String() != "0.1" || !res.IBSMun.Valor.IsZero() || res.VIBS.String() != "0.1" {
		t.Fatalf("%+v", res)
	}
	m := res.CBS.Memoria
	if !strings.Contains(m, "Tributação integral") || !strings.Contains(m, "R$ 100,00") || !strings.Contains(m, "0,90%") || strings.Contains(m, "[") {
		t.Fatalf("memória de cálculo: %q", m)
	}
}

// O arredondamento é HALF_EVEN (NBR 5891): meio vai para o par. O motor antigo (shopspring Round) arredondava para longe do zero.
func TestMotorArredondamentoHalfEven(t *testing.T) {
	for _, c := range [][2]string{{"5", "0.00"}, {"15", "0.02"}, {"25", "0.02"}, {"35", "0.04"}} {
		res := calc(t, ctxBA, Item{CST: "000", CClassTrib: "000001", NCM: "22021000", Base: d(c[0]), Quantidade: d("1")})
		if got := res.IBSUF.Valor; !got.Equal(d(c[1])) {
			t.Errorf("IBS UF de %s (0,1%%) = %s, quer %s", c[0], got, c[1])
		}
	}
}

func TestMotorDiferimento510001(t *testing.T) {
	res := calc(t, ctxBA, Item{CST: "510", CClassTrib: "510001", NCM: "22021000", Base: d("100"), Quantidade: d("1")})
	if res.Estado != Calculado {
		t.Fatalf("%+v", res.Erros)
	}
	df := res.CBS.Diferimento
	if df == nil || !df.PDif.Equal(d("100")) || !df.VDif.Equal(d("0.90")) || !res.CBS.Valor.IsZero() || !res.CBS.Calculado.Equal(d("0.90")) {
		t.Fatalf("diferimento da CBS: %+v calculado %s devido %s", df, res.CBS.Calculado, res.CBS.Valor)
	}
	if res.IBSUF.Diferimento == nil || !res.IBSUF.Diferimento.VDif.Equal(d("0.10")) || !res.IBSUF.Valor.IsZero() {
		t.Fatalf("diferimento do IBS UF: %+v", res.IBSUF)
	}
}

func TestMotorReducaoTotalEAnexoDeNCM(t *testing.T) {
	ok := calc(t, ctxBA, Item{CST: "200", CClassTrib: "200003", NCM: "10063021", Base: d("100"), Quantidade: d("1")})
	if ok.Estado != Calculado || !ok.CBS.Valor.IsZero() || ok.CBS.Reducao == nil || !ok.CBS.Reducao.PRedAliq.Equal(d("100")) {
		t.Fatalf("arroz: %+v", ok)
	}
	ruim := calc(t, ctxBA, Item{CST: "200", CClassTrib: "200003", NCM: "22021000", Base: d("100"), Quantidade: d("1")})
	if ruim.Estado != InconsistenciaEntrada || ruim.Erros[0].Codigo != "REG-011" {
		t.Fatalf("refrigerante no cClassTrib do arroz: %+v", ruim)
	}
	curto := calc(t, ctxBA, Item{CST: "200", CClassTrib: "200003", NCM: "1006", Base: d("100"), Quantidade: d("1")})
	if curto.Estado != InconsistenciaEntrada || curto.Erros[0].Codigo != "REG-015" {
		t.Fatalf("NCM incompleto: %+v", curto)
	}
}

func TestMotorSemGrupoDeValores(t *testing.T) {
	res := calc(t, ctxBA, Item{CST: "410", CClassTrib: "410001", NCM: "22021000", Base: d("100"), Quantidade: d("1")})
	if res.Estado != Calculado || res.TemGrupo() || res.CST != "410" {
		t.Fatalf("imunidade não gera grupo de valores: %+v", res)
	}
}

func TestMotorValidacoesDaEntrada(t *testing.T) {
	casos := []struct {
		nome string
		ctx  Contexto
		it   Item
		cod  string
		est  Estado
	}{
		{"cClassTrib inexistente", ctxBA, Item{CST: "000", CClassTrib: "999999", Base: d("1")}, "REG-005", InconsistenciaEntrada},
		{"CST inexistente", ctxBA, Item{CST: "777", CClassTrib: "000001", Base: d("1")}, "REG-004", InconsistenciaEntrada},
		{"CST não é o do cClassTrib", ctxBA, Item{CST: "200", CClassTrib: "000001", Base: d("1")}, "REG-006", InconsistenciaEntrada},
		{"cClassTrib sem vínculo com a NF-e", ctxBA, Item{CST: "400", CClassTrib: "400001", Base: d("1")}, "REG-029", InconsistenciaEntrada},
		{"modelo desconhecido", Contexto{Data: "2026-11-23", UF: "BA", Modelo: 1}, Item{CST: "000", CClassTrib: "000001", Base: d("1")}, "REG-028", InconsistenciaEntrada},
		{"sem data", Contexto{UF: "BA"}, Item{CST: "000", CClassTrib: "000001", Base: d("1")}, "REG-021", InconsistenciaEntrada},
		{"alíquota nominal antes de 2027", ctxBA, Item{CST: "000", CClassTrib: "000001", Base: d("1"), Aliquotas: &AliquotasNominais{CBS: pd("1")}}, "REG-036", InconsistenciaEntrada},
		{"sem alíquota nominal em 2027", Contexto{Data: "2027-01-15", UF: "BA", Modelo: 55}, Item{CST: "000", CClassTrib: "000001", Base: d("1")}, "REG-037", InconsistenciaEntrada},
		{"suspensão com tributação regular", ctxBA, Item{CST: "550", CClassTrib: "550001", Base: d("1"), CSTReg: "000", CClassTribReg: "000001"}, "REG-NI-001", NaoImplementado},
		{"monofasia", ctxBA, Item{CST: "620", CClassTrib: "620001", NCM: "27101259", Base: d("1")}, "REG-NI-003", NaoImplementado},
	}
	for _, c := range casos {
		res := calc(t, c.ctx, c.it)
		if res.Estado != c.est || len(res.Erros) == 0 || res.Erros[0].Codigo != c.cod {
			t.Errorf("%s: estado %s erros %+v, quer %s %s", c.nome, res.Estado, res.Erros, c.est, c.cod)
		}
	}
}

func TestMotorTotais(t *testing.T) {
	r := refTeste(t)
	out := r.Calcular(ctxBA, []Item{
		{Numero: 1, CST: "000", CClassTrib: "000001", NCM: "22021000", Base: d("200"), Quantidade: d("1")},
		{Numero: 2, CST: "510", CClassTrib: "510001", NCM: "22021000", Base: d("100"), Quantidade: d("1")},
		{Numero: 3, CST: "000", CClassTrib: "999999", Base: d("500")}, // com erro: fora dos totais
	})
	t1 := out.Totais
	if !t1.VBCIBSCBS.Equal(d("300")) || !t1.VCBS.Equal(d("1.80")) || !t1.VIBSUF.Equal(d("0.20")) || !t1.VIBS.Equal(d("0.20")) || !t1.VDifCBS.Equal(d("0.90")) || !t1.VDifIBSUF.Equal(d("0.10")) {
		t.Fatalf("totais: %+v", t1)
	}
	if out.Itens[2].Estado != InconsistenciaEntrada {
		t.Fatal("o item 3 devia ter erro")
	}
}

func TestResolverNFSePeloNBS(t *testing.T) {
	r := refTeste(t)
	// NBS com uma só combinação vigente: resolve cIndOp, CST e cClassTrib.
	c, err := r.ResolverNFSe("101021200", "2026-11-23", "", "")
	if err != nil || len(c.IndicadorOperacao) != 6 || len(c.Classificacao) != 6 || len(c.CST) != 3 {
		t.Fatalf("NBS único: %+v %v", c, err)
	}
	// O cClassTrib encontrado é válido para a NFS-e (modelo 91) e calcula.
	res := r.CalcularItem(Contexto{Data: "2026-11-23", UF: "BA", Modelo: 91}, Item{CST: c.CST, CClassTrib: c.Classificacao, NBS: "101021200", Base: d("100"), Quantidade: d("1")})
	if res.Estado != Calculado && res.Estado != InconsistenciaEntrada {
		t.Fatalf("estado inesperado: %s", res.Estado)
	}
	// NBS com várias combinações: erro que lista as opções (o cIndOp depende da operação).
	if _, err := r.ResolverNFSe("101011100", "2026-11-23", "", ""); err == nil || !strings.Contains(err.Error(), "cIndOp") {
		t.Fatalf("NBS ambíguo devia explicar: %v", err)
	}
	if _, err := r.ResolverNFSe("999999999", "2026-11-23", "", ""); err == nil {
		t.Fatal("NBS sem vínculo devia falhar")
	}
}

// X-12b: NBS com várias combinações aceita só uma das válidas (cIndOp e cClassTrib juntos), na data da competência.
func TestEscolhaNFSeDasOpcoes(t *testing.T) {
	r := refTeste(t)
	const nbs, data = "101011100", "2026-11-23"
	op := r.OpcoesNFSe(nbs, data)
	if len(op) < 2 {
		t.Fatalf("o NBS %s devia ter mais de uma combinação: %+v", nbs, op)
	}
	for i := 1; i < len(op); i++ {
		if op[i-1].IndicadorOperacao > op[i].IndicadorOperacao || op[i].CST == "" || op[i].ClassificacaoDescricao == "" || op[i].TipoOperacao == "" {
			t.Fatalf("opções fora de ordem ou sem descrição: %+v", op)
		}
	}
	escolha := op[len(op)-1]
	c, err := r.ResolverNFSe(nbs, data, escolha.IndicadorOperacao, escolha.Classificacao)
	if err != nil || c != escolha {
		t.Fatalf("a escolha válida devia resolver: %+v %v", c, err)
	}
	// Cada metade sozinha, ou um par que não existe para o NBS, é recusado com a explicação.
	for _, par := range [][2]string{{escolha.IndicadorOperacao, ""}, {"", escolha.Classificacao}, {"999999", escolha.Classificacao}, {escolha.IndicadorOperacao, "999999"}} {
		if _, err := r.ResolverNFSe(nbs, data, par[0], par[1]); err == nil || !strings.Contains(err.Error(), "não se aplica ao NBS") {
			t.Errorf("par %v devia ser recusado: %v", par, err)
		}
	}
	// NBS de combinação única continua resolvendo sem escolha (regra 11), e a escolha precisa ser a própria combinação.
	u := r.OpcoesNFSe("101021200", data)
	if len(u) != 1 {
		t.Fatalf("NBS único: %+v", u)
	}
	if c, err := r.ResolverNFSe("101021200", data, u[0].IndicadorOperacao, u[0].Classificacao); err != nil || c != u[0] {
		t.Fatalf("a própria combinação devia valer: %+v %v", c, err)
	}
}
