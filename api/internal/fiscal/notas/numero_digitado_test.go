package notas

import (
	"slices"
	"strings"
	"testing"

	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/numtest"
)

// DUP-121b/c (regra 11): leitores antigos, com a troca de vírgula à mão, mantidos só aqui para provar que tudo o que eles
// aceitavam continua com o mesmo valor. A única diferença esperada além do milhar com ponto é a notação científica («1e3»).

func decCampoAntigo(f apperr.Fields, campo, s string, negativo bool) decimal.Decimal {
	s = strings.ReplaceAll(strings.TrimSpace(s), ",", ".")
	if s == "" {
		return decimal.Zero
	}
	d, err := decimal.NewFromString(s)
	if err != nil {
		f.Add(campo, "Número inválido.")
		return decimal.Zero
	}
	if d.IsNegative() && !negativo {
		f.Add(campo, "Não pode ser negativo.")
	}
	return d
}

func validaPctAntigo(v string) bool { // ValidarRegra: percentual de 0 a 100
	d, err := decimal.NewFromString(strings.ReplaceAll(strings.TrimSpace(v), ",", "."))
	return !(err != nil || d.IsNegative() || d.GreaterThan(decimal.NewFromInt(100)))
}

func validaST(r *RetencaoST) bool { return r.valida() }

func validaSTAntigo(r *RetencaoST) bool {
	for i, s := range []string{r.Base, r.Aliquota, r.Valor, r.Substituto} {
		v, err := decimal.NewFromString(strings.ReplaceAll(strings.TrimSpace(s), ",", "."))
		if err != nil || v.IsNegative() || (i == 1 && v.GreaterThan(decimal.NewFromInt(100))) {
			return false
		}
	}
	return true
}

func aliquotaSNAntigo(f apperr.Fields, campo string, v *string) {
	*v = strings.ReplaceAll(strings.TrimSpace(*v), ",", ".")
	if *v == "" {
		return
	}
	if d, err := decimal.NewFromString(*v); err != nil || d.IsNegative() || d.GreaterThan(decimal.NewFromInt(100)) {
		f.Add(campo, "Informe a alíquota em pontos percentuais, de 0 a 100.")
	} else if !d.Equal(d.Round(casasAliquotaPGDAS)) {
		f.Add(campo, msgCasasAliquotaPGDAS)
	}
}

// Diferenças esperadas entre o antigo e o novo, por texto: o antigo recusava o milhar com ponto («1.234,56»); o novo o aceita.
// A notação científica («1e3») e o texto com mais de 30 caracteres eram aceitos e passam a ser recusados (ninguém digita; mesma
// decisão do DUP-121, registrada no PENDENCIAS). O terceiro retorno é só o «1e1» do teste de percentual.
func esperadaDiferenca(in string) (milhar, cientifica bool) {
	return in == "1.234,56", strings.ContainsAny(in, "eE") || in == numtest.Longa
}

func TestDecCampo_AntigoXNovo(t *testing.T) {
	entradas := append([]string{"99999999999", "999999999999.9999"}, numtest.Entradas...)
	for _, negativo := range []bool{false, true} {
		for _, in := range entradas {
			fa, fn := apperr.Fields{}, apperr.Fields{}
			va, vn := decCampoAntigo(fa, "x", in, negativo), num.DecCampo(fn, "x", in, negativo)
			milhar, cient := esperadaDiferenca(in)
			switch {
			case milhar:
				if len(fa) == 0 || fa["x"] != "Número inválido." || len(fn) != 0 || vn.String() != "1234.56" {
					t.Errorf("negativo=%v %q: antigo=%s %v; novo=%s %v; esperava recusado antes e 1234.56 agora", negativo, in, va, fa, vn, fn)
				}
			case cient:
				if len(fa) != 0 || len(fn) == 0 || fn["x"] != "Número inválido." {
					t.Errorf("negativo=%v %q: antigo=%s %v; novo=%s %v; esperava aceito antes e «Número inválido.» agora", negativo, in, va, fa, vn, fn)
				}
			default:
				if fa["x"] != fn["x"] || va.String() != vn.String() {
					t.Errorf("negativo=%v %q: antigo=%s %v, novo=%s %v: mudou", negativo, in, va, fa, vn, fn)
				}
			}
		}
	}
	// «1,234.56» e «1.234.56» continuam recusados, com a mesma mensagem.
	for _, in := range []string{"1,234.56", "1.234.56"} {
		f := apperr.Fields{}
		if num.DecCampo(f, "x", in, false); f["x"] != "Número inválido." {
			t.Errorf("num.DecCampo(%q) = %v, esperava Número inválido.", in, f)
		}
	}
	// Quantidade e valor unitário com mais de 4 casas (NF-e permite até 10 no valor unitário) seguem aceitos: Texto não limita casas.
	f := apperr.Fields{}
	if v := num.DecCampo(f, "x", "0,1234567891", false); len(f) != 0 || v.String() != "0.1234567891" {
		t.Errorf("casas: %s %v", v, f)
	}
}

func TestValidacaoPercentualRegra_AntigoXNovo(t *testing.T) {
	for _, in := range append([]string{"99,99", "100,0001", "1e1"}, numtest.Entradas...) {
		f := apperr.Fields{}
		r := regra("00", "01")
		r.ICMS.Aliquota = in
		ValidarRegra(f, "r", &r)
		recusou := f["r.icms.aliquota"] != ""
		velho := strings.TrimSpace(in) == "" || validaPctAntigo(in)
		milhar, cient := esperadaDiferenca(in)
		switch {
		case milhar: // 1234,56 > 100: recusado pelos dois, agora pelo limite e não pelo formato
			if velho || !recusou {
				t.Errorf("%q: antigo aceita=%v, novo recusou=%v", in, velho, recusou)
			}
		case cient: // «1e1» (= 10) e o texto longo eram aceitos; «1e3» (= 1000) já era recusado pelo limite
			if velho != (in == "1e1" || in == numtest.Longa) || !recusou {
				t.Errorf("%q: antigo aceita=%v, novo recusou=%v", in, velho, recusou)
			}
		default:
			if velho == recusou {
				t.Errorf("%q: antigo aceita=%v, novo recusou=%v", in, velho, recusou)
			}
		}
		if recusou && f["r.icms.aliquota"] != "Use um percentual entre 0 e 100." {
			t.Errorf("%q: mensagem %q", in, f["r.icms.aliquota"])
		}
	}
}

func TestRetencaoST_ValidadorECalculoLeemIgual(t *testing.T) {
	for _, in := range append([]string{"12345678,90", "1e1"}, numtest.Entradas...) {
		r := &RetencaoST{Base: in, Aliquota: "18", Valor: "0", Substituto: "0"}
		novo, velho := validaST(r), validaSTAntigo(r)
		milhar, cient := esperadaDiferenca(in)
		switch {
		case milhar:
			if velho || !novo {
				t.Errorf("%q: antigo=%v novo=%v; esperava recusado antes e aceito agora", in, velho, novo)
			}
		case cient:
			if !velho || novo {
				t.Errorf("%q: antigo=%v novo=%v; esperava aceito antes e recusado agora", in, velho, novo)
			}
		case strings.TrimSpace(in) == "": // base vazia é «não informada» e a validação recusa nos dois
			if velho || novo {
				t.Errorf("%q: antigo=%v novo=%v", in, velho, novo)
			}
		default:
			if velho != novo {
				t.Errorf("%q: antigo=%v novo=%v", in, velho, novo)
			}
		}
		if !novo {
			continue
		}
		// o que o validador aceitou o cálculo lê com o mesmo valor: nunca zero por formato
		e := entrada(3, regra("60", "49"))
		e.RetencaoST = r
		out := CalcularItem(e)
		want, _ := num.Texto(in)
		if len(out.BloqueiosEmissao) != 0 || out.ICMS.BaseSTRetida != num.S2(want) {
			t.Errorf("%q: BaseSTRetida=%q bloqueios=%v, esperava %q", in, out.ICMS.BaseSTRetida, out.BloqueiosEmissao, num.S2(want))
		}
	}
	e := entrada(3, regra("60", "49"))
	e.RetencaoST = &RetencaoST{Base: "1.234,56", Aliquota: "18,5", Valor: "228,39", Substituto: "0,00"}
	if out := CalcularItem(e); len(out.BloqueiosEmissao) != 0 || out.ICMS.BaseSTRetida != "1234.56" || out.ICMS.AliquotaST != "18.5000" || out.ICMS.ValorSTRetido != "228.39" || out.ICMS.ValorSubstituto != "0.00" {
		t.Fatalf("«1.234,56» validado e calculado: %+v", out.ICMS)
	}
	for _, ruim := range []string{"1.234.56", "1,234.56"} {
		e.RetencaoST = &RetencaoST{Base: ruim, Aliquota: "18", Valor: "0", Substituto: "0"}
		if out := CalcularItem(e); len(out.BloqueiosEmissao) == 0 {
			t.Errorf("%q devia bloquear a emissão nos dois lados", ruim)
		}
	}
}

// O cálculo lê os percentuais da regra com o mesmo leitor do validador: «12,5», «12.5» e « 12,5 » dão o mesmo imposto, e o que o
// validador recusa por formato («1,234.56») não vira um valor mil vezes menor.
func TestCalculoLeOPercentualComoOValidador(t *testing.T) {
	valor := func(aliq string) string {
		r := regra("00", "01")
		r.ICMS.Aliquota = aliq
		return CalcularItem(entrada(3, r)).ICMS.Valor
	}
	for _, aliq := range []string{"12,5", "12.5", " 12,5 "} {
		if got := valor(aliq); got != "11.25" {
			t.Errorf("alíquota %q: ICMS %s, esperava 11.25", aliq, got)
		}
	}
	if got := valor("1,234.5"); got != "0.00" {
		t.Errorf("«1,234.5» devia valer zero no cálculo (o validador a recusa), veio %s", got)
	}
}

func TestAliquotaSN_AntigoXNovo(t *testing.T) {
	for _, in := range append([]string{"99,9999", "100,0001", "5,12345", "5,1234", "1e1"}, numtest.Entradas...) {
		fa, fn := apperr.Fields{}, apperr.Fields{}
		va, vn := in, in
		aliquotaSNAntigo(fa, "x", &va)
		validarAliquotaSN(fn, "x", &vn)
		milhar, cient := esperadaDiferenca(in)
		switch {
		case milhar: // 1234,56 > 100: antes recusado por formato, agora pelo limite, com a mesma mensagem
			if fa["x"] == "" || fn["x"] != fa["x"] {
				t.Errorf("%q: antigo=%v novo=%v", in, fa, fn)
			}
		case cient:
			// «1e1» era aceito; o texto longo já era recusado (mais de 4 casas), só muda a mensagem
			if (len(fa) != 0) != (in != "1e1") || len(fn) == 0 {
				t.Errorf("%q: antigo=%v novo=%v", in, fa, fn)
			}
		default:
			if fa["x"] != fn["x"] || (len(fa) == 0 && va != vn) { // com erro o texto não é gravado
				t.Errorf("%q: antigo=%q %v, novo=%q %v", in, va, fa, vn, fn)
			}
		}
	}
	v := "1.234,56"
	if f := (apperr.Fields{}); true {
		if validarAliquotaSN(f, "x", &v); f["x"] != "Informe a alíquota em pontos percentuais, de 0 a 100." || v != "1234.56" {
			t.Errorf("1.234,56 → %q %v", v, f)
		}
	}
}

// Redução do DIFAL/FCP digitada com vírgula ou milhar: o validador de calcularDIFAL e a leitura da redução usam o mesmo leitor.
func TestDIFALReducao_ValidadorECalculoLeemIgual(t *testing.T) {
	calcula := func(red string) *resultadoDIFAL {
		rg := regra("00", "01")
		rg.ICMS.PartilhaInterestadual = true
		rg.ICMS.Aliquota, rg.ICMS.AliquotaDestino, rg.ICMS.AliquotaFCP = "12", "20.5", "2"
		rg.ICMS.BeneficioDIFAL = &BeneficioDIFAL{FundamentoLegal: "Benefício confirmado nas UFs", ReducaoDestino: red, ReducaoFCP: red}
		e := entrada(3, rg)
		e.Interestadual, e.ConsumidorFinal, e.NaoContribuinte = true, true, true
		r := CalcularItem(e)
		return &resultadoDIFAL{r.DIFAL, r.BloqueiosEmissao}
	}
	ponto := calcula("12.5")
	if ponto.DIFAL == nil || len(ponto.Bloqueios) != 0 {
		t.Fatalf("12.5: %+v", ponto)
	}
	for _, in := range []string{"12,5", " 12,5 "} {
		if got := calcula(in); got.DIFAL == nil || *got.DIFAL != *ponto.DIFAL {
			t.Errorf("%q: %+v, esperava o mesmo cálculo de 12.5", in, got)
		}
	}
	// redução de 30 caracteres: 100 − x tem 32 e não pode passar pelo texto (o limite de 30 zeraria a redução em silêncio)
	longa := "0,0000000000000000000000000001"
	if got := calcula(longa); got.DIFAL == nil || *got.DIFAL != *calcula("0").DIFAL {
		t.Errorf("redução de 30 caracteres: %+v", got)
	}
	for _, in := range []string{"1.234,56", "1.234.56", "1,234.56", "101", "-1", "abc"} {
		if got := calcula(in); got.DIFAL != nil || len(got.Bloqueios) == 0 || !strings.Contains(got.Bloqueios[0], "percentual entre 0 e 100") {
			t.Errorf("%q devia bloquear pelo percentual entre 0 e 100: %+v", in, got)
		}
	}
}

type resultadoDIFAL struct {
	DIFAL     *DIFALItem
	Bloqueios []string
}

// Regra gravada antes do validador (ou com texto que o leitor não lê: «1e1», mais de 30 caracteres) não vira zero em silêncio:
// o item sai bloqueado, com o campo no aviso.
func TestCalculoBloqueiaPercentualQueNaoELido(t *testing.T) {
	for _, ruim := range []string{"1e1", numtest.Longa, "abc", "1,234.5", "1.2,3"} {
		r := regra("00", "01")
		r.ICMS.Aliquota = ruim
		out := CalcularItem(entrada(3, r))
		want := "Regra fiscal com número inválido em icms.aliquota: revise o grupo de tributação."
		if !slices.Contains(out.BloqueiosEmissao, want) || !slices.Contains(out.Avisos, want) {
			t.Errorf("%q: bloqueios=%v avisos=%v", ruim, out.BloqueiosEmissao, out.Avisos)
		}
	}
	// outros grupos e campos: o nome do campo aparece
	r := regra("00", "01")
	r.PIS.Aliquota, r.TributosAprox = "1e1", "x"
	out := CalcularItem(entrada(3, r))
	if len(out.BloqueiosEmissao) != 2 || !strings.Contains(out.BloqueiosEmissao[0], "pis.aliquota") || !strings.Contains(out.BloqueiosEmissao[1], "tributos_aprox_pct") {
		t.Errorf("bloqueios: %v", out.BloqueiosEmissao)
	}
	// IBS/CBS só conta no regime normal; no Simples o cálculo não o lê
	r = regra("102", "49")
	r.IBSCBS.CBS.Aliquota = "1e1"
	if out := CalcularItem(entrada(1, r)); len(out.BloqueiosEmissao) != 0 {
		t.Errorf("Simples não lê IBS/CBS: %v", out.BloqueiosEmissao)
	}
	r = regra("00", "01")
	r.IBSCBS.CBS.Aliquota = "1e1"
	if out := CalcularItem(entrada(3, r)); len(out.BloqueiosEmissao) != 1 || !strings.Contains(out.BloqueiosEmissao[0], "ibscbs.cbs.aliquota") {
		t.Errorf("regime normal lê IBS/CBS: %v", out.BloqueiosEmissao)
	}
	// regra boa e vazios: nada bloqueia
	r = regra("00", "01")
	r.ICMS.Aliquota, r.ICMS.Reducao, r.PIS.Aliquota = "18", " ", "1.234,56"
	if out := CalcularItem(entrada(3, r)); slices.ContainsFunc(out.BloqueiosEmissao, func(m string) bool { return strings.Contains(m, "número inválido") }) {
		t.Errorf("regra legível bloqueou: %v", out.BloqueiosEmissao)
	}
}

// O milhar mal posto («1.2,3», «12.5,5», «000.,5») não vira outro valor: o validador e o cálculo o recusam.
func TestMilharMalPostoRecusado(t *testing.T) {
	for _, in := range numtest.MilharMalPosto {
		f := apperr.Fields{}
		r := regra("00", "01")
		r.ICMS.Aliquota = in
		ValidarRegra(f, "r", &r)
		if f["r.icms.aliquota"] == "" {
			t.Errorf("ValidarRegra aceitou %q", in)
		}
		if (&RetencaoST{Base: in, Aliquota: "1", Valor: "1", Substituto: "1"}).valida() {
			t.Errorf("RetencaoST aceitou %q", in)
		}
		fc := apperr.Fields{}
		num.DecCampo(fc, "x", in, false)
		if fc["x"] != "Número inválido." {
			t.Errorf("decCampo aceitou %q", in)
		}
	}
}
