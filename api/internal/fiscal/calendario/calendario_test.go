package calendario

import (
	"strings"
	"testing"
)

func datas(os []Ocorrencia, regra string) []string {
	var out []string
	for _, o := range os {
		if o.Regra == regra {
			out = append(out, o.Data)
		}
	}
	return out
}

// Toda regra tem fonte oficial, norma e data de conferência (04/12/2026), regime, regra de ajuste e dia válido.
func TestTodaRegraTemFonte(t *testing.T) {
	ids := map[string]bool{}
	for _, r := range Tabela {
		if ids[r.ID] {
			t.Errorf("regra repetida: %s", r.ID)
		}
		ids[r.ID] = true
		if !strings.HasPrefix(r.Fonte.URL, "https://www.planalto.gov.br/") && !strings.HasPrefix(r.Fonte.URL, "https://www8.receita.fazenda.gov.br/") &&
			!strings.HasPrefix(r.Fonte.URL, "https://www.gov.br/receitafederal/") && !strings.HasPrefix(r.Fonte.URL, "http://sped.rfb.gov.br/") &&
			!strings.HasPrefix(r.Fonte.URL, "https://www.sefaz.ba.gov.br/") {
			t.Errorf("%s: fonte não oficial: %q", r.ID, r.Fonte.URL)
		}
		if r.Fonte.Norma == "" || r.Fonte.Conferido != "2026-12-04" {
			t.Errorf("%s: falta norma ou data de conferência: %+v", r.ID, r.Fonte)
		}
		if r.ForaDeDiaUtil != Antecipa && r.ForaDeDiaUtil != Prorroga {
			t.Errorf("%s: regra de fim de semana inválida %q", r.ID, r.ForaDeDiaUtil)
		}
		if r.Dia < 0 || r.Dia > 28 || len(r.Regimes) == 0 || r.Titulo == "" {
			t.Errorf("%s: dados inválidos", r.ID)
		}
	}
}

// DAS de 20/12/2026 (domingo): prorroga para segunda, 21/12 (regra gravada: sem expediente, próximo dia útil). Competência de novembro.
func TestDASDomingoProrroga(t *testing.T) {
	os := Calcular(RegimeSimples, "", "BA", "2026-12-01", "2026-12-31")
	var das *Ocorrencia
	for i := range os {
		if os[i].Regra == "das_simples" {
			das = &os[i]
		}
	}
	if das == nil || das.Nominal != "2026-12-20" || das.Data != "2026-12-21" || !das.Ajustada || das.Competencia != "2026-11" {
		t.Fatalf("DAS: %+v", das)
	}
}

// PIS/Cofins antecipa: 25/12/2026 é Natal (sexta); o dia útil anterior é quinta, 24/12. 25/10/2026 é domingo: vai para sexta, 23/10.
func TestPISCofinsAntecipa(t *testing.T) {
	os := Calcular(RegimeNormal, "", "BA", "2026-10-01", "2026-12-31")
	got := datas(os, "pis_cofins")
	want := []string{"2026-10-23", "2026-11-25", "2026-12-24"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("PIS/Cofins: %v, quer %v", got, want)
	}
}

// IRPJ: último dia útil do mês (31/10/2026 é sábado: 30/10; 30/11 segunda; 31/12 quinta).
func TestIRPJUltimoDiaUtil(t *testing.T) {
	got := datas(Calcular(RegimeNormal, "", "BA", "2026-10-01", "2026-12-31"), "irpj")
	want := []string{"2026-10-30", "2026-11-30", "2026-12-31"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("IRPJ: %v, quer %v", got, want)
	}
}

// O Simples não vê as obrigações do regime normal (PIS/Cofins, IRPJ) e o regime normal não vê o DAS.
func TestRegimesNaoSeMisturam(t *testing.T) {
	for _, o := range Calcular(RegimeSimples, "", "BA", "2026-01-01", "2026-12-31") {
		if o.Regra != "das_simples" {
			t.Errorf("Simples viu %s", o.Regra)
		}
	}
	for _, o := range Calcular(RegimeNormal, "", "BA", "2026-01-01", "2026-12-31") {
		if o.Regra == "das_simples" {
			t.Errorf("regime normal viu o DAS")
		}
	}
	if Calcular("", "", "BA", "2026-01-01", "2026-12-31") != nil || Calcular(RegimeNormal, "", "BA", "2026-12-31", "2026-01-01") != nil {
		t.Error("regime vazio ou intervalo invertido deve voltar vazio")
	}
	if RegimeDoCRT(1) != RegimeSimples || RegimeDoCRT(2) != RegimeSimples || RegimeDoCRT(3) != RegimeNormal || RegimeDoCRT(4) != "" {
		t.Error("RegimeDoCRT")
	}
}

// A data vencida dentro do intervalo não duplica nem escapa nas bordas do mês (ajuste que atravessa a virada).
func TestIntervaloCurto(t *testing.T) {
	os := Calcular(RegimeNormal, "", "BA", "2026-12-24", "2026-12-24")
	if len(os) != 1 || os[0].Regra != "pis_cofins" {
		t.Fatalf("24/12: %+v", os)
	}
	if os := Calcular(RegimeNormal, "", "BA", "2026-12-25", "2026-12-25"); len(os) != 0 {
		t.Fatalf("25/12 (Natal) não é vencimento: %+v", os)
	}
}

// FIS-05: o Presumido paga IRPJ e CSLL só em jan, abr, jul e out (trimestre encerrado); o Real, todo mês; vazio, como antes (todo mês).
func TestIRPJeCSLLPorRegimeDeLucro(t *testing.T) {
	meses := func(lucro, regra string) string {
		var m []string
		for _, d := range datas(Calcular(RegimeNormal, lucro, "BA", "2026-01-01", "2026-12-31"), regra) {
			m = append(m, d[5:7])
		}
		return strings.Join(m, ",")
	}
	for _, regra := range []string{"irpj", "csll"} {
		if got := meses(LucroPresumido, regra); got != "01,04,07,10" {
			t.Errorf("%s presumido: %s", regra, got)
		}
		if got := meses(LucroReal, regra); got != "01,02,03,04,05,06,07,08,09,10,11,12" {
			t.Errorf("%s real: %s", regra, got)
		}
		if got := meses("", regra); got != meses(LucroReal, regra) {
			t.Errorf("%s sem regime informado deve ser mensal: %s", regra, got)
		}
	}
	// Fevereiro: Presumido não tem IRPJ; abril, tem (30/04/2026 é quinta). O Real tem em fevereiro (27/02, sexta; 28/02 é sábado).
	if got := datas(Calcular(RegimeNormal, LucroPresumido, "BA", "2026-02-01", "2026-02-28"), "irpj"); len(got) != 0 {
		t.Errorf("presumido em fevereiro: %v", got)
	}
	if got := datas(Calcular(RegimeNormal, LucroPresumido, "BA", "2026-04-01", "2026-04-30"), "irpj"); strings.Join(got, ",") != "2026-04-30" {
		t.Errorf("presumido em abril: %v", got)
	}
	if got := datas(Calcular(RegimeNormal, LucroReal, "BA", "2026-02-01", "2026-02-28"), "irpj"); strings.Join(got, ",") != "2026-02-27" {
		t.Errorf("real em fevereiro: %v", got)
	}
	// O resto do regime normal não muda com o regime de lucro; os textos acompanham o regime.
	if got := datas(Calcular(RegimeNormal, LucroPresumido, "BA", "2026-02-01", "2026-02-28"), "pis_cofins"); len(got) != 1 {
		t.Errorf("PIS/Cofins do presumido em fevereiro: %v", got)
	}
	for _, o := range Calcular(RegimeNormal, LucroPresumido, "BA", "2026-04-01", "2026-04-30") {
		if o.Regra == "csll" && o.Detalhe != detalheTrimestre {
			t.Errorf("detalhe presumido: %q", o.Detalhe)
		}
	}
	if !LucroValido("") || !LucroValido("real") || LucroValido("outro") {
		t.Error("LucroValido")
	}
}

// A CSLL grava a fonte com os três artigos (5, 6 e 28 da Lei 9.430) e a data da conferência.
func TestCSLLFonte(t *testing.T) {
	for _, r := range Tabela {
		if r.ID != "csll" {
			continue
		}
		if !strings.Contains(r.Fonte.URL, "planalto.gov.br") || !strings.Contains(r.Fonte.Norma, "28") || r.Fonte.Conferido != "2026-12-04" {
			t.Fatalf("fonte da CSLL: %+v", r.Fonte)
		}
		return
	}
	t.Fatal("regra csll ausente")
}

// V27-01: o PIS e a Cofins são extintos em 2027 — o último vencimento é o da competência 12/2026, em janeiro de 2027.
func TestPISCofinsAcabaEm2027(t *testing.T) {
	got := datas(Calcular(RegimeNormal, "", "BA", "2026-12-01", "2027-12-31"), "pis_cofins")
	want := []string{"2026-12-24", "2027-01-25"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("PIS/Cofins: %v, quer %v", got, want)
	}
}
