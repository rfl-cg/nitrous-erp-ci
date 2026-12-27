package condicoes

import (
	"fmt"
	"strings"
	"testing"

	"nitrous/api/internal/platform/apperr"
)

// TEST-113: o que a tela mostra na simulação (simular) e o que a validação recusa (montar). Sem banco e sem relógio:
// a emissão entra por parâmetro.

func parcelaEntrada(base string, dias, meses int, pct string) ParcelaCondicaoEntrada {
	return ParcelaCondicaoEntrada{Base: base, Dias: dias, Meses: meses, Percentual: pct}
}

func TestSimularTrintaSessentaNoventaComResto(t *testing.T) {
	c := Cond{Parcelas: []ParcelaCond{emissao(30, "33.33"), emissao(60, "33.33"), emissao(90, "33.34")}}
	// 100,01 não divide em centavos: as duas primeiras levam 33,33 e a última leva o resto.
	s := simular(c, d("100.01"), data("2026-12-01"))
	if !s.Valida || !s.Conferido || s.Mensagem != "" {
		t.Fatalf("esperava simulação válida e conferida: %+v", s)
	}
	if s.Total != "100.01" || s.SomaPct != "100.00" || s.Emissao != "2026-12-01" {
		t.Fatalf("cabeçalho: total %s, soma %s, emissão %s", s.Total, s.SomaPct, s.Emissao)
	}
	valores := []string{"33.33", "33.33", "33.35"}
	venc := []string{"2026-12-31", "2027-01-30", "2027-03-01"}
	if len(s.Parcelas) != 3 {
		t.Fatalf("parcelas: %d", len(s.Parcelas))
	}
	for i, p := range s.Parcelas {
		if p.Numero != i+1 || p.Valor != valores[i] || p.Vencimento != venc[i] {
			t.Errorf("parcela %d: %+v, esperava %s em %s", i+1, p, valores[i], venc[i])
		}
		if p.DescontoPct != nil || p.DescontoAte != nil || p.MovidoDe != nil {
			t.Errorf("parcela %d: sem desconto nem ajuste, mas veio %+v", i+1, p)
		}
	}
	if s.CondicaoID != nil {
		t.Errorf("simular puro não conhece o id da condição: %v", s.CondicaoID)
	}
}

func TestSimularComDescontoPreencheDescontoPctEAte(t *testing.T) {
	c := Cond{
		DescontoPct: d("5"), DescontoDias: 3, DescontoParcelas: DescTodas,
		Parcelas: []ParcelaCond{emissao(0, "50"), emissao(30, "50")},
	}
	s := simular(c, d("200"), data("2026-12-01"))
	if !s.Valida || len(s.Parcelas) != 2 {
		t.Fatalf("simulação: %+v", s)
	}
	// «todas» não inclui o que vence na própria emissão: não há o que antecipar.
	if p := s.Parcelas[0]; p.DescontoPct != nil || p.DescontoAte != nil {
		t.Errorf("parcela à vista não ganha desconto: %+v", p)
	}
	p := s.Parcelas[1]
	if p.DescontoPct == nil || *p.DescontoPct != "5.00" || p.DescontoAte == nil || *p.DescontoAte != "2026-12-28" {
		t.Fatalf("desconto da 2ª parcela: %+v", p)
	}
}

func TestSimularVencimentoMovidoParaDiaUtilPreencheMovidoDe(t *testing.T) {
	c := Cond{Ajuste: AjusteProximoDiaUtil, Parcelas: []ParcelaCond{emissao(60, "100")}}
	s := simular(c, d("100"), data("2026-12-01")) // 60 dias = sábado 30/01/2027
	if !s.Valida || len(s.Parcelas) != 1 {
		t.Fatalf("simulação: %+v", s)
	}
	p := s.Parcelas[0]
	if p.Vencimento != "2027-02-01" || p.MovidoDe == nil || *p.MovidoDe != "2027-01-30" {
		t.Fatalf("vencimento %s, movido de %v", p.Vencimento, p.MovidoDe)
	}
}

func TestSimularCondicaoInvalidaDevolveMensagemEValidaFalso(t *testing.T) {
	casos := []struct {
		nome, total string
		cond        Cond
		msg, soma   string
	}{
		{"sem parcelas", "100", Cond{}, "A condição não tem parcelas.", "0.00"},
		{"total pequeno demais", "0.01", Cond{Parcelas: []ParcelaCond{emissao(0, "50"), emissao(30, "50")}}, "O total é pequeno demais para dividir nesta condição: uma parcela ficaria sem valor.", "100.00"},
	}
	for _, c := range casos {
		s := simular(c.cond, d(c.total), data("2026-12-01"))
		if s.Valida || s.Conferido || s.Mensagem != c.msg || s.SomaPct != c.soma {
			t.Errorf("%s: %+v", c.nome, s)
		}
		if s.Parcelas == nil || len(s.Parcelas) != 0 {
			t.Errorf("%s: parcelas deveria ser lista vazia (o JSON mostra []), veio %#v", c.nome, s.Parcelas)
		}
	}
}

// Soma de percentuais diferente de 100: simular não recusa por conta própria, quem responde é Gerar. O teste fixa a resposta.
func TestSimularSomaDePercentuaisDiferenteDeCem(t *testing.T) {
	casos := []struct {
		nome string
		pcts []string
		soma string
	}{
		{"falta", []string{"50", "40"}, "90.00"},
		{"passa", []string{"60", "60"}, "120.00"},
		{"quase cem", []string{"50", "49.99"}, "99.99"},
	}
	for _, c := range casos {
		var ps []ParcelaCond
		for i, p := range c.pcts {
			ps = append(ps, emissao(30*(i+1), p))
		}
		s := simular(Cond{Parcelas: ps}, d("100"), data("2026-12-01"))
		quer := fmt.Sprintf("Os percentuais da condição somam %s %%, e devem totalizar 100 %%.", c.soma)
		if s.Valida || s.Conferido || s.Mensagem != quer || s.SomaPct != c.soma || len(s.Parcelas) != 0 {
			t.Errorf("%s: %+v", c.nome, s)
		}
	}
}

func TestSimularTotalZeroOuNegativoNaoParcela(t *testing.T) {
	c := Cond{Parcelas: []ParcelaCond{emissao(0, "100")}}
	for _, v := range []string{"0", "-1"} {
		s := simular(c, d(v), data("2026-12-01"))
		if s.Valida || !strings.Contains(s.Mensagem, "maior que zero") {
			t.Errorf("total %s: %+v", v, s)
		}
	}
}

// --- montar ---

func entradaFeliz() CondicaoEntrada {
	return CondicaoEntrada{Nome: "30/60", Parcelas: []ParcelaCondicaoEntrada{parcelaEntrada("", 30, 0, "50"), parcelaEntrada(BaseFimMes, 15, 0, "50")}}
}

func rodarMontar(in CondicaoEntrada, fechar bool) (rascunho, apperr.Fields) {
	f := apperr.Fields{}
	r := montar(f, in, fechar)
	return r, f
}

func TestMontarCasoFeliz(t *testing.T) {
	in := entradaFeliz()
	in.Nome = "  30/60 dias  "
	in.Observacao = "  à vista não vale  "
	r, f := rodarMontar(in, true)
	if len(f) != 0 {
		t.Fatalf("erros no caso feliz: %v", f)
	}
	if r.Nome != "30/60 dias" || r.Observacao != "à vista não vale" || r.Cond.Nome != r.Nome {
		t.Errorf("nome/observação aparados: %q %q %q", r.Nome, r.Observacao, r.Cond.Nome)
	}
	if r.DescontoParcelas != DescTodas || r.Cond.Ajuste != AjusteManter || !r.DescontoPct.IsZero() {
		t.Errorf("padrões: desconto_parcelas %q, ajuste %q, desconto %s", r.DescontoParcelas, r.Cond.Ajuste, r.DescontoPct)
	}
	if len(r.Cond.Parcelas) != 2 || r.Cond.Parcelas[0].Base != BaseEmissao || r.Cond.Parcelas[1].Base != BaseFimMes || r.Cond.Parcelas[1].Numero != 2 {
		t.Errorf("parcelas: %+v", r.Cond.Parcelas)
	}
}

func TestMontarDiaFixoSemMesesVaiParaOMesSeguinte(t *testing.T) {
	in := CondicaoEntrada{Nome: "todo dia 10", Parcelas: []ParcelaCondicaoEntrada{parcelaEntrada(BaseDiaFixo, 10, 0, "100")}}
	r, f := rodarMontar(in, true)
	if len(f) != 0 || r.Cond.Parcelas[0].Meses != 1 {
		t.Fatalf("meses %d, erros %v", r.Cond.Parcelas[0].Meses, f)
	}
}

func TestMontarMensagensDeNomeDescontoEAjuste(t *testing.T) {
	casos := []struct {
		nome   string
		mexe   func(*CondicaoEntrada)
		campo  string
		msg    string
		fechar bool
	}{
		{"nome vazio", func(in *CondicaoEntrada) { in.Nome = "" }, "nome", "Informe o nome da condição.", true},
		{"nome só de espaços", func(in *CondicaoEntrada) { in.Nome = "   " }, "nome", "Informe o nome da condição.", true},
		{"nome com 81 letras", func(in *CondicaoEntrada) { in.Nome = strings.Repeat("é", 81) }, "nome", "O nome deve ter no máximo 80 caracteres.", true},
		{"desconto negativo", func(in *CondicaoEntrada) { in.DescontoPct = "-1" }, "desconto_pct", "O desconto vai de 0 a menos de 100 %, com até 2 casas decimais.", true},
		{"desconto 100", func(in *CondicaoEntrada) { in.DescontoPct = "100" }, "desconto_pct", "O desconto vai de 0 a menos de 100 %, com até 2 casas decimais.", true},
		{"desconto 3 casas", func(in *CondicaoEntrada) { in.DescontoPct = "5.001" }, "desconto_pct", "O desconto vai de 0 a menos de 100 %, com até 2 casas decimais.", true},
		{"desconto texto", func(in *CondicaoEntrada) { in.DescontoPct = "abc" }, "desconto_pct", "Número inválido.", true},
		{"desconto dias negativo", func(in *CondicaoEntrada) { in.DescontoDias = -1 }, "desconto_dias", "Informe de 0 a 365 dias.", true},
		{"desconto dias 366", func(in *CondicaoEntrada) { in.DescontoDias = 366 }, "desconto_dias", "Informe de 0 a 365 dias.", true},
		{"desconto parcelas desconhecido", func(in *CondicaoEntrada) { in.DescontoParcelas = "algumas" }, "desconto_parcelas", "Escolha todas as parcelas ou só as marcadas.", true},
		{"marcadas sem nenhuma marcada", func(in *CondicaoEntrada) { in.DescontoPct, in.DescontoParcelas = "5", DescMarcadas }, "desconto_parcelas", "Marque as parcelas que têm o desconto, ou escolha todas.", true},
		{"ajuste desconhecido", func(in *CondicaoEntrada) { in.AjusteVencimento = "adiar" }, "ajuste_vencimento", "Escolha manter, próximo dia útil ou dia útil anterior.", true},
	}
	for _, c := range casos {
		in := entradaFeliz()
		c.mexe(&in)
		_, f := rodarMontar(in, c.fechar)
		if f[c.campo] != c.msg || len(f) != 1 {
			t.Errorf("%s: %v, esperava só %s = %q", c.nome, f, c.campo, c.msg)
		}
	}
}

func TestMontarLimitesQueValem(t *testing.T) {
	casos := []struct {
		nome string
		mexe func(*CondicaoEntrada)
	}{
		{"nome com 80 letras", func(in *CondicaoEntrada) { in.Nome = strings.Repeat("é", 80) }},
		{"desconto 0", func(in *CondicaoEntrada) { in.DescontoPct = "0" }},
		{"desconto 99,99", func(in *CondicaoEntrada) { in.DescontoPct = "99,99" }},
		{"desconto dias 365", func(in *CondicaoEntrada) { in.DescontoDias = 365 }},
		{"ajuste dia útil anterior", func(in *CondicaoEntrada) { in.AjusteVencimento = AjusteDiaUtilAnterior }},
		{"marcadas com uma marcada", func(in *CondicaoEntrada) {
			in.DescontoPct, in.DescontoParcelas = "5", DescMarcadas
			in.Parcelas[0].ComDesconto = true
		}},
	}
	for _, c := range casos {
		in := entradaFeliz()
		c.mexe(&in)
		if _, f := rodarMontar(in, true); len(f) != 0 {
			t.Errorf("%s: não devia recusar: %v", c.nome, f)
		}
	}
}

func TestMontarMensagensDasParcelas(t *testing.T) {
	maisDeCento := make([]ParcelaCondicaoEntrada, MaxParcelas+1)
	for i := range maisDeCento {
		maisDeCento[i] = parcelaEntrada(BaseEmissao, 1, 0, "1")
	}
	casos := []struct {
		nome     string
		parcelas []ParcelaCondicaoEntrada
		campo    string
		msg      string
	}{
		{"nenhuma parcela", nil, "parcelas", "A condição precisa de pelo menos uma parcela."},
		{"parcelas demais", maisDeCento, "parcelas", fmt.Sprintf("O máximo é %d parcelas.", MaxParcelas)},
		{"dias negativos", []ParcelaCondicaoEntrada{parcelaEntrada(BaseEmissao, -1, 0, "100")}, "parcelas.0.dias", "Informe de 0 a 365 dias."},
		{"dias 366 no fim do mês", []ParcelaCondicaoEntrada{parcelaEntrada(BaseFimMes, 366, 0, "100")}, "parcelas.0.dias", "Informe de 0 a 365 dias."},
		{"meses fora do dia fixo", []ParcelaCondicaoEntrada{parcelaEntrada(BaseEmissao, 30, 2, "100")}, "parcelas.0.meses", "Os meses só valem para o dia fixo do mês."},
		{"dia fixo 0", []ParcelaCondicaoEntrada{parcelaEntrada(BaseDiaFixo, 0, 1, "100")}, "parcelas.0.dias", "Informe o dia do mês, de 1 a 31."},
		{"dia fixo 32", []ParcelaCondicaoEntrada{parcelaEntrada(BaseDiaFixo, 32, 1, "100")}, "parcelas.0.dias", "Informe o dia do mês, de 1 a 31."},
		{"dia fixo 25 meses", []ParcelaCondicaoEntrada{parcelaEntrada(BaseDiaFixo, 10, 25, "100")}, "parcelas.0.meses", "Informe de 1 a 24 meses depois da emissão."},
		{"dia fixo meses negativos", []ParcelaCondicaoEntrada{parcelaEntrada(BaseDiaFixo, 10, -1, "100")}, "parcelas.0.meses", "Informe de 1 a 24 meses depois da emissão."},
		{"base desconhecida", []ParcelaCondicaoEntrada{parcelaEntrada("quinzena", 10, 0, "100")}, "parcelas.0.base", "Escolha emissão, fim do mês ou dia fixo do mês."},
		{"percentual zero", []ParcelaCondicaoEntrada{parcelaEntrada(BaseEmissao, 0, 0, "0")}, "parcelas.0.percentual", "O percentual vai de 0,01 a 100, com até 2 casas decimais."},
		{"percentual acima de 100", []ParcelaCondicaoEntrada{parcelaEntrada(BaseEmissao, 0, 0, "100.01")}, "parcelas.0.percentual", "O percentual vai de 0,01 a 100, com até 2 casas decimais."},
		{"percentual com 3 casas", []ParcelaCondicaoEntrada{parcelaEntrada(BaseEmissao, 0, 0, "33.333")}, "parcelas.0.percentual", "O percentual vai de 0,01 a 100, com até 2 casas decimais."},
		{"percentual texto", []ParcelaCondicaoEntrada{parcelaEntrada(BaseEmissao, 0, 0, "x")}, "parcelas.0.percentual", "Número inválido."},
	}
	for _, c := range casos {
		in := entradaFeliz()
		in.Parcelas = c.parcelas
		_, f := rodarMontar(in, false)
		if f[c.campo] != c.msg {
			t.Errorf("%s: %v, esperava %s = %q", c.nome, f, c.campo, c.msg)
		}
	}
}

func TestMontarSomaDosPercentuaisSoValeAoFechar(t *testing.T) {
	casos := []struct {
		nome string
		pcts [2]string
		msg  string
	}{
		{"falta", [2]string{"50", "40"}, "Os percentuais somam 90.00 %. Faltam 10.00 % para totalizar 100 %."},
		{"passa", [2]string{"60", "55.5"}, "Os percentuais somam 115.50 %. Excedem 100 % em 15.50 %."},
	}
	for _, c := range casos {
		in := entradaFeliz()
		in.Parcelas[0].Percentual, in.Parcelas[1].Percentual = c.pcts[0], c.pcts[1]
		if _, f := rodarMontar(in, true); f["parcelas"] != c.msg {
			t.Errorf("%s ao gravar: %v", c.nome, f)
		}
		// Simular passa fechar = false: a soma errada não é erro de entrada; quem responde é Gerar (teste acima).
		if _, f := rodarMontar(in, false); len(f) != 0 {
			t.Errorf("%s ao simular: não devia recusar, veio %v", c.nome, f)
		}
	}
}

func TestMontarSemFecharNaoExigeMarcadas(t *testing.T) {
	in := entradaFeliz()
	in.DescontoPct, in.DescontoParcelas = "5", DescMarcadas
	if _, f := rodarMontar(in, false); len(f) != 0 {
		t.Fatalf("simular não exige parcela marcada: %v", f)
	}
}

func TestMontarErroDeUmCampoNaoEscondeOsOutros(t *testing.T) {
	in := CondicaoEntrada{Nome: "", DescontoPct: "100", DescontoDias: 400, AjusteVencimento: "x"}
	_, f := rodarMontar(in, true)
	for _, campo := range []string{"nome", "desconto_pct", "desconto_dias", "ajuste_vencimento", "parcelas"} {
		if f[campo] == "" {
			t.Errorf("faltou o erro de %s: %v", campo, f)
		}
	}
}
