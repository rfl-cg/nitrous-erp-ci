package ibscbs

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/shopspring/decimal"
)

// Testes dourados: as entradas são os JSON da própria calculadora da Receita (testdata/receita, MIT) e os valores esperados
// são os das asserções dos testes de integração dela (src/test/java/.../calculoscorretos/cbsibs). Mesma entrada, mesma saída.

type entradaReceita struct {
	Data      string `json:"dataHoraEmissao"`
	UF        string `json:"uf"`
	Municipio int    `json:"municipio"`
	Itens     []struct {
		NCM      string          `json:"ncm"`
		NBS      string          `json:"nbs"`
		CST      string          `json:"cst"`
		CClass   string          `json:"cClassTrib"`
		Base     decimal.Decimal `json:"baseCalculo"`
		Qtd      decimal.Decimal `json:"quantidade"`
		Nominais *struct {
			CBS, IBSUF, IBSMun *decimal.Decimal
		} `json:"-"`
		RawNominais map[string]json.RawMessage `json:"aliquotasNominais"`
	} `json:"itens"`
}

func carregarEntrada(t *testing.T, arq string) (Contexto, Item) {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "receita", arq))
	if err != nil {
		t.Fatal(err)
	}
	var e entradaReceita
	if err := json.Unmarshal(b, &e); err != nil {
		t.Fatal(err)
	}
	i := e.Itens[0]
	it := Item{Numero: 1, CST: i.CST, CClassTrib: i.CClass, NCM: i.NCM, NBS: i.NBS, Base: i.Base, Quantidade: i.Qtd}
	if i.RawNominais != nil {
		n := &AliquotasNominais{}
		pega := func(k string) *decimal.Decimal {
			var d decimal.Decimal
			if raw, ok := i.RawNominais[k]; ok {
				if err := json.Unmarshal(raw, &d); err != nil {
					t.Fatal(err)
				}
				return &d
			}
			return nil
		}
		n.CBS, n.IBSUF, n.IBSMun = pega("cbs"), pega("ibsEstadual"), pega("ibsMunicipal")
		it.Aliquotas = n
	}
	return Contexto{Data: e.Data[:10], UF: e.UF, Municipio: e.Municipio}, it
}

type esperado struct {
	arq        string
	base       string // vBC do IBS/CBS (a base do item com o IS, quando há)
	pCBS, vCBS string
	pUF, vUF   string
	pMun, vMun string
	red        [3]string // pRedAliq por tributo (CBS, UF, Mun); vazio = sem gRed
	efet       [3]string // pAliqEfet por tributo
}

func TestDouradosRegimeGeralDaReceita(t *testing.T) {
	r := refTeste(t)
	casos := []esperado{
		// Teste_000001_1 (2026, tributação integral): CBS 0,9% e IBS UF 0,1% de referência.
		{arq: "Teste_000001_1.json", base: "200.00", pCBS: "0.90", vCBS: "1.80", pUF: "0.10", vUF: "0.20", pMun: "0.00", vMun: "0.00"},
		// Teste_000001_2 (2027, alíquotas nominais, base 247,30 = 200 + IS 47,30).
		{arq: "Teste_000001_2.json", base: "247.30", pCBS: "8.40", vCBS: "20.77", pUF: "0.05", vUF: "0.12", pMun: "0.05", vMun: "0.12"},
		// Teste_000001_5 (2028).
		{arq: "Teste_000001_5.json", base: "200.00", pCBS: "8.40", vCBS: "16.80", pUF: "0.05", vUF: "0.10", pMun: "0.05", vMun: "0.10"},
		// Teste_000001_6 (2028, base 210,54 = 200 + IS 10,54).
		{arq: "Teste_000001_6.json", base: "210.54", pCBS: "8.40", vCBS: "17.69", pUF: "0.05", vUF: "0.11", pMun: "0.05", vMun: "0.11"},
		// Teste_011002_1 (2026, alíquotas uniformes reduzidas em 60%).
		{arq: "Teste_011002_1.json", base: "200.00", pCBS: "0.90", vCBS: "0.72", pUF: "0.10", vUF: "0.08", pMun: "0.00", vMun: "0.00",
			red: [3]string{"60", "60", "60"}, efet: [3]string{"0.36", "0.04", "0.00"}},
		// Teste_200002_1 (2026, alíquota zero): 100% de redução.
		{arq: "Teste_200002_1.json", base: "200.00", pCBS: "0.90", vCBS: "0.00", pUF: "0.10", vUF: "0.00", pMun: "0.00", vMun: "0.00",
			red: [3]string{"100", "100", "100"}, efet: [3]string{"0.00", "0.00", "0.00"}},
		// Teste_200002_2 (2027).
		{arq: "Teste_200002_2.json", base: "247.30", pCBS: "8.40", vCBS: "0.00", pUF: "0.05", vUF: "0.00", pMun: "0.05", vMun: "0.00",
			red: [3]string{"100", "100", "100"}, efet: [3]string{"0.00", "0.00", "0.00"}},
		// Teste_200032_1 (2026, redução de 60%).
		{arq: "Teste_200032_1.json", base: "200.00", pCBS: "0.90", vCBS: "0.72", pUF: "0.10", vUF: "0.08", pMun: "0.00", vMun: "0.00",
			red: [3]string{"60", "60", "60"}, efet: [3]string{"0.36", "0.04", "0.00"}},
		// Teste_200032_2 (2027, redução de 60%, base 247,30).
		{arq: "Teste_200032_2.json", base: "247.30", pCBS: "8.40", vCBS: "8.31", pUF: "0.05", vUF: "0.05", pMun: "0.05", vMun: "0.05",
			red: [3]string{"60", "60", "60"}, efet: [3]string{"3.36", "0.02", "0.02"}},
	}
	for _, c := range casos {
		t.Run(c.arq, func(t *testing.T) {
			ctx, it := carregarEntrada(t, c.arq)
			if it.Base.Equal(decimal.NewFromInt(200)) && c.base != "200.00" {
				it.Base = decimal.RequireFromString(c.base) // base com o IS somado, como a Receita deriva
			}
			res := r.CalcularItem(ctx, it)
			if res.Estado != Calculado || !res.TemGrupo() {
				t.Fatalf("estado %s %+v", res.Estado, res.Erros)
			}
			confere := func(nome string, got decimal.Decimal, quer string) {
				t.Helper()
				if !got.Equal(decimal.RequireFromString(quer)) {
					t.Errorf("%s = %s, quer %s", nome, got, quer)
				}
			}
			confere("vBC", res.VBC, c.base)
			confere("pCBS", res.CBS.Aliquota, c.pCBS)
			confere("vCBS", res.CBS.Valor, c.vCBS)
			confere("pIBSUF", res.IBSUF.Aliquota, c.pUF)
			confere("vIBSUF", res.IBSUF.Valor, c.vUF)
			confere("pIBSMun", res.IBSMun.Aliquota, c.pMun)
			confere("vIBSMun", res.IBSMun.Valor, c.vMun)
			confere("vIBS", res.VIBS, decimal.RequireFromString(c.vUF).Add(decimal.RequireFromString(c.vMun)).String())
			for i, tr := range []*TributoItem{res.CBS, res.IBSUF, res.IBSMun} {
				if c.red[i] == "" {
					if tr.Reducao != nil {
						t.Errorf("tributo %d não devia ter gRed: %+v", i, tr.Reducao)
					}
					continue
				}
				if tr.Reducao == nil {
					t.Fatalf("tributo %d sem gRed", i)
				}
				confere("pRedAliq", tr.Reducao.PRedAliq, c.red[i])
				confere("pAliqEfet", tr.Reducao.PAliqEfet, c.efet[i])
			}
		})
	}
}

// Exemplo de docs/exemplos.md da Receita (27/03/2027): serviço de educação com redução de 60% (NBS 122011200, cClassTrib 200028).
func TestExemploDocsReceitaEducacao(t *testing.T) {
	r := refTeste(t)
	n := func(s string) *decimal.Decimal { d := decimal.RequireFromString(s); return &d }
	res := r.CalcularItem(Contexto{Data: "2027-03-10", UF: "RS", Municipio: 4314902}, Item{Numero: 3, NBS: "122011200", CST: "200", CClassTrib: "200028",
		Base: decimal.RequireFromString("1200"), Quantidade: decimal.NewFromInt(1), Aliquotas: &AliquotasNominais{CBS: n("8.8"), IBSUF: n("0.05"), IBSMun: n("0.05")}})
	if res.Estado != Calculado {
		t.Fatalf("%s %+v", res.Estado, res.Erros)
	}
	quer := map[string]string{"vIBSUF": "0.24", "vIBSMun": "0.24", "vIBS": "0.48", "vCBS": "42.24", "pAliqEfetUF": "0.02", "pAliqEfetCBS": "3.52"}
	got := map[string]string{"vIBSUF": res.IBSUF.Valor.String(), "vIBSMun": res.IBSMun.Valor.String(), "vIBS": res.VIBS.String(), "vCBS": res.CBS.Valor.String(),
		"pAliqEfetUF": res.IBSUF.Reducao.PAliqEfet.String(), "pAliqEfetCBS": res.CBS.Reducao.PAliqEfet.String()}
	for k, v := range quer {
		if !decimal.RequireFromString(got[k]).Equal(decimal.RequireFromString(v)) {
			t.Errorf("%s = %s, quer %s", k, got[k], v)
		}
	}
	// Item 4 do mesmo exemplo: NCM 02013000 não vinculada ao cClassTrib 200035 (REG-011).
	e := r.CalcularItem(Contexto{Data: "2027-03-10", UF: "RS", Municipio: 4314902}, Item{Numero: 4, NCM: "02013000", CST: "200", CClassTrib: "200035",
		Base: decimal.NewFromInt(80), Quantidade: decimal.NewFromInt(1), Aliquotas: &AliquotasNominais{CBS: n("8.8"), IBSUF: n("0.05"), IBSMun: n("0.05")}})
	if e.Estado != InconsistenciaEntrada || len(e.Erros) == 0 || e.Erros[0].Codigo != "REG-011" {
		t.Fatalf("esperava REG-011: %s %+v", e.Estado, e.Erros)
	}
}

// Base unificada: exemplo de docs/exemplos.md (2027, NF-e, bem): baseRG 870, baseIS 840, baseSN 1060 e avisos de PIS/COFINS.
func TestBaseUnificadaExemploDaReceita(t *testing.T) {
	c := ComponentesBase{"vProd": d("1000"), "vFrete": d("50"), "vSeg": d("20"), "vOutro": d("10"), "vDesc": d("50"), "vIS": d("30"),
		"vPIS": d("9.25"), "vCOFINS": d("46.25"), "vICMS": d("180"), "vFCP": d("10")}
	b, err := CalcularBaseUnificada(c, 2027, NaturezaBem, 55)
	if err != nil {
		t.Fatal(err)
	}
	if !b.RG.Equal(d("870")) || !b.IS.Equal(d("840")) || !b.SN.Equal(d("1060")) || len(b.Avisos) != 2 {
		t.Fatalf("bases %s/%s/%s, avisos %v", b.RG, b.IS, b.SN, b.Avisos)
	}
	// Em 2026 PIS e COFINS ainda saem da base do regime geral.
	b26, _ := CalcularBaseUnificada(c, 2026, NaturezaBem, 55)
	// vIS só entra a partir de 2027: 1000+50+20+10−50−9,25−46,25−180−10 = 784,50.
	if !b26.RG.Equal(d("784.5")) {
		t.Fatalf("base 2026 = %s, quer 784.5", b26.RG)
	}
	if _, err := CalcularBaseUnificada(c, 2027, NaturezaBem, 57); err == nil {
		t.Fatal("modelo 57 devia ser recusado")
	}
}

func TestBaseNFSe(t *testing.T) {
	// Legado da Receita (Teste_NfseService_CalcularBaseCalculo): 1000 − 50 − (20+10) − ISS 80 − PIS 16,50 − COFINS 76 = 747,50 em 2026.
	b, err := CalcularBaseNFSe(EntradaBaseNFSe{Ano: 2026, VServ: d("1000"), VDescIncond: d("50"), AjustesIBSCBS: d("30"), VISSQN: d("80"), VPIS: d("16.5"), VCOFINS: d("76")})
	if err != nil || !b.Equal(d("747.50")) {
		t.Fatalf("2026: %s %v", b, err)
	}
	// 2027: PIS/COFINS saem; o ISS ainda sai até 2032.
	b, err = CalcularBaseNFSe(EntradaBaseNFSe{Ano: 2027, VServ: d("1000"), VDescIncond: d("50"), AjustesIBSCBS: d("30"), VISSQN: d("80"), VPIS: d("16.5"), VCOFINS: d("76")})
	if err != nil || !b.Equal(d("840")) {
		t.Fatalf("2027: %s %v", b, err)
	}
	// 2033: nem o ISS.
	b, _ = CalcularBaseNFSe(EntradaBaseNFSe{Ano: 2033, VServ: d("1000"), VISSQN: d("80")})
	if !b.Equal(d("1000")) {
		t.Fatalf("2033: %s", b)
	}
	// E1534: ajustes iguais ao serviço.
	if _, err := CalcularBaseNFSe(EntradaBaseNFSe{Ano: 2026, VServ: d("100"), AjustesIBSCBS: d("100")}); err == nil {
		t.Fatal("E1534 esperado")
	}
}

// A partir de 2027 o mesmo cClassTrib aparece em duas linhas (CBS/IBS e Imposto Seletivo); só vale a da CBS, como na Receita
// (buscarClassificacaoTributaria junta a situação ao tributo). 000005 e 000006 tinham a linha do IS primeiro por id e davam REG-006.
// Só o caso 000001 repete uma entrada da Receita (Teste_000001_5: NCM 09024000, base 200, CBS 8,4%, IBS UF/Mun 0,05% → vCBS 16,80, 0,10, 0,10).
// Para 000005, 000006 e 200001 a Receita não tem teste dourado: as mesmas alíquotas e a mesma base são NOSSA entrada e os valores esperados são
// a conta do próprio motor (base × alíquota, ou zero na redução de 100%); servem para provar que a linha escolhida é a da CBS, não para conferir a Receita.
func TestClassificacaoDuplicadaDe2027(t *testing.T) {
	r := refTeste(t)
	n := func(s string) *decimal.Decimal { d := decimal.RequireFromString(s); return &d }
	nominais := &AliquotasNominais{CBS: n("8.4"), IBSUF: n("0.05"), IBSMun: n("0.05")}
	casos := []struct {
		nome, cst, classe, ncm string
		modelo                 int
		vCBS, vUF, vMun        string
	}{
		// Teste_000001_5 da Receita (a única entrada dela aqui): tributação integral, 200 × 8,4% = 16,80; 200 × 0,05% = 0,10.
		{"000001 (Teste_000001_5; linha da CBS já era a primeira)", "000", "000001", "09024000", 0, "16.80", "0.10", "0.10"},
		// Sem teste dourado da Receita (nossa entrada): a linha do IS vinha antes e a escolha errada dava REG-006.
		{"000005 EAC na NF-e (linha do IS vinha antes)", "000", "000005", "22021000", 55, "16.80", "0.10", "0.10"},
		{"000006 NFS-e (linha do IS vinha antes)", "000", "000006", "22021000", 91, "16.80", "0.10", "0.10"},
		// Alíquota zero: 100% de redução, o mesmo mecanismo de Teste_200002_2 (que é o 200002; o 200001 é nossa entrada).
		{"200001 (linha da CBS já era a primeira)", "200", "200001", "22021000", 0, "0.00", "0.00", "0.00"},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			res := r.CalcularItem(Contexto{Data: "2027-03-10", UF: "BA", Municipio: 2927408, Modelo: c.modelo},
				Item{Numero: 1, CST: c.cst, CClassTrib: c.classe, NCM: c.ncm, Base: decimal.NewFromInt(200), Quantidade: decimal.NewFromInt(1), Aliquotas: nominais})
			if res.Estado != Calculado || !res.TemGrupo() {
				t.Fatalf("estado %s %+v", res.Estado, res.Erros)
			}
			if res.CBS.Valor.StringFixed(2) != c.vCBS || res.IBSUF.Valor.StringFixed(2) != c.vUF || res.IBSMun.Valor.StringFixed(2) != c.vMun {
				t.Errorf("vCBS %s vIBSUF %s vIBSMun %s, quer %s %s %s", res.CBS.Valor, res.IBSUF.Valor, res.IBSMun.Valor, c.vCBS, c.vUF, c.vMun)
			}
			cl := r.ClassificacaoPorCodigo(c.classe, "2027-03-10")
			if cl == nil || !r.situacaoLigada(cl.SituacaoID, TributoCBS, "2027-03-10") {
				t.Errorf("ClassificacaoPorCodigo devia devolver a linha da CBS: %+v", cl)
			}
		})
	}
	// CST que só existe na linha do IS não casa com a da CBS: o erro continua sendo o da situação (REG-006 quando a classe é da CBS e o CST é outro).
	res := r.CalcularItem(Contexto{Data: "2027-03-10", UF: "BA", Modelo: 55}, Item{Numero: 1, CST: "200", CClassTrib: "000005", Base: decimal.NewFromInt(200), Quantidade: decimal.NewFromInt(1), Aliquotas: nominais})
	if res.Estado != InconsistenciaEntrada || len(res.Erros) == 0 || res.Erros[0].Codigo != "REG-006" {
		t.Fatalf("esperava REG-006: %s %+v", res.Estado, res.Erros)
	}
}

// O Imposto Seletivo existe a partir de 2027 e a incidência é a existência do registro de alíquota, como existeIncidenciaImpostoSeletivo da Receita:
// ad valorem por NCM (87032100, automóveis) OU ad rem por NCM (cigarros, 24021000/24022000/24029000: R$ 21,30 por mil unidades, 2027-01-01 a 2033-12-31).
func TestImpostoSeletivoAplicavel(t *testing.T) {
	r := refTeste(t)
	for _, c := range []struct {
		ncm, data string
		quer      bool
	}{
		{"24021000", "2027-01-01", true},
		{"24021000", "2026-12-31", false},
		{"24022000", "2027-01-01", true}, // só ad rem
		{"24022000", "2033-12-31", true},
		{"24022000", "2026-12-31", false},
		{"24029000", "2027-06-01", true},
		{"24029000", "2034-01-01", false}, // o ad rem acaba em 2033-12-31
		{"87032100", "2028-01-01", true},
		{"09024000", "2027-06-01", false},
		{"2402", "2027-06-01", false},     // só NCM completo (8 dígitos)
		{"24021999", "2027-06-01", false}, // 8 dígitos, mas não existe em rtc_ncm
		{"", "2027-06-01", false},
	} {
		if got := r.ImpostoSeletivoAplicavel(c.ncm, c.data); got != c.quer {
			t.Errorf("IS aplicável a %s em %s = %v, quer %v", c.ncm, c.data, got, c.quer)
		}
	}
	// A base 1.7.2 não tem NBS com IS (a V0053 tirou o do concurso de prognóstico): nenhum serviço cai aqui.
	if r.ImpostoSeletivoNBS("125080000", "2027-06-01") {
		t.Error("a base 1.7.2 não tem NBS sujeito ao IS")
	}
}

// ImpostoSeletivoNBS espelha existeNbsAdValorem: NBS (9 dígitos) que existe, prefixo na vigência, sem exceção vigente. Dados sintéticos, porque a
// base atual da Receita não tem NBS com IS.
func TestImpostoSeletivoNBSLogica(t *testing.T) {
	r := &Referencia{
		nbsExiste:     map[string]bool{"125080000": true, "125080100": true, "109999999": true},
		isServicos:    []isProduto{{ID: 7, NCM: "1250800", Vig: Vig{Ini: "2027-01-01"}}},
		isServicosExc: []isExcecao{{ProdutoID: 7, NCM: "125080100", Vig: Vig{Ini: "2027-01-01"}}},
	}
	for _, c := range []struct {
		nbs, data string
		quer      bool
	}{
		{"125080000", "2027-01-01", true},
		{"125080000", "2026-12-31", false}, // antes de 2027
		{"125080100", "2027-06-01", false}, // exceção vigente
		{"109999999", "2027-06-01", false}, // fora do prefixo
		{"125080200", "2027-06-01", false}, // não existe em rtc_nbs
		{"1250800", "2027-06-01", false},   // só NBS completo (9 dígitos)
	} {
		if got := r.ImpostoSeletivoNBS(c.nbs, c.data); got != c.quer {
			t.Errorf("IS no NBS %s em %s = %v, quer %v", c.nbs, c.data, got, c.quer)
		}
	}
}

// classificacaoVigente exige, como a query da Receita, o cClassTrib, a situação, o vínculo situação-tributo e o tributo vigentes.
func TestClassificacaoVigenteExigeSituacaoETributo(t *testing.T) {
	cl := &Classificacao{ID: 1, Codigo: "000001", SituacaoID: 10, Vig: Vig{Ini: "2026-01-01"}}
	mk := func(sit Vig, vinc Vig, trib Vig) *Referencia {
		return &Referencia{
			Situacoes:   map[int]*Situacao{10: {ID: 10, Vig: sit}},
			classPorCod: map[string][]*Classificacao{"000001": {cl}},
			tributoSit:  []vinculo{{A: 10, B: TributoCBS, Vig: vinc}},
			tributoVig:  map[int]Vig{TributoCBS: trib},
		}
	}
	ok, ate := Vig{Ini: "2026-01-01"}, Vig{Ini: "2026-01-01", Fim: "2026-12-31"}
	const d = "2027-03-10"
	if mk(ok, ok, ok).classificacaoVigente("000001", d, 0) == nil {
		t.Fatal("tudo vigente devia achar")
	}
	for nome, r := range map[string]*Referencia{"situação vencida": mk(ate, ok, ok), "vínculo vencido": mk(ok, ate, ok), "tributo vencido": mk(ok, ok, ate)} {
		if r.classificacaoVigente("000001", d, 0) != nil {
			t.Errorf("%s: não devia achar a classificação", nome)
		}
	}
}

// Teste_510002_1 da Receita está @Disabled e o cClassTrib 510002 só existe na carga antiga (B0001): a V0011 o trocou por 510001. Por isso
// a mesma entrada, 2026 com CST 510, é recusada com REG-005 aqui e a Receita não a roda. Com 510001 (diferimento) o cálculo segue a regra do tratamento.
func TestDiferimento510(t *testing.T) {
	r := refTeste(t)
	ctx, it := carregarEntrada(t, "Teste_510002_1.json")
	if e := r.CalcularItem(ctx, it); e.Estado != InconsistenciaEntrada || len(e.Erros) == 0 || e.Erros[0].Codigo != "REG-005" {
		t.Fatalf("510002 não existe na base vigente: %s %+v", e.Estado, e.Erros)
	}
	it.CClassTrib = "510001"
	it.NCM = "27160000" // energia elétrica, o anexo do 510001
	res := r.CalcularItem(ctx, it)
	if res.Estado != Calculado || res.CBS == nil || res.CBS.Diferimento == nil {
		t.Fatalf("510001: %s %+v", res.Estado, res.Erros)
	}
	// pCBS 0,9% × 200 = 1,80 calculado e todo diferido (pDif 100): vCBS devido 0,00, como a Receita esperava de 510002.
	if !res.CBS.Aliquota.Equal(d("0.9")) || !res.CBS.Valor.IsZero() || !res.CBS.Diferimento.PDif.Equal(d("100")) || !res.CBS.Diferimento.VDif.Equal(d("1.8")) || !res.IBSUF.Aliquota.Equal(d("0.1")) {
		t.Errorf("CBS %s/%s dif %+v, UF %s", res.CBS.Aliquota, res.CBS.Valor, res.CBS.Diferimento, res.IBSUF.Aliquota)
	}
}
