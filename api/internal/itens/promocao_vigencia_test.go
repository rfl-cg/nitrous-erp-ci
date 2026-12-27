package itens

import (
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"nitrous/api/internal/platform/br"
)

// TEST-112: a situação de uma promoção (vigente, agendada, encerrada, inativa) e o texto curto que a descreve. A data de «hoje»
// vem por parâmetro (AAAA-MM-DD, Brasília), nunca do relógio.

func dia(t *testing.T, s string) *time.Time {
	t.Helper()
	d, err := time.Parse("2006-01-02", s)
	if err != nil {
		t.Fatal(err)
	}
	return &d
}

func TestSituacaoVigencia(t *testing.T) {
	hoje := "2026-12-15"
	casos := []struct {
		nome     string
		ativo    bool
		ini, fim *time.Time
		quer     string
	}{
		{"sem datas e ativa", true, nil, nil, "vigente"},
		{"inativa sem datas", false, nil, nil, "inativa"},
		{"inativa ganha de data vencida", false, nil, dia(t, "2026-01-01"), "inativa"},
		{"inativa ganha de data futura", false, dia(t, "2027-01-01"), nil, "inativa"},
		{"começa amanhã", true, dia(t, "2026-12-16"), nil, "agendada"},
		{"começa hoje (borda)", true, dia(t, "2026-12-15"), nil, "vigente"},
		{"começou ontem", true, dia(t, "2026-12-14"), nil, "vigente"},
		{"termina ontem", true, nil, dia(t, "2026-12-14"), "encerrada"},
		{"termina hoje (borda, ainda vale)", true, nil, dia(t, "2026-12-15"), "vigente"},
		{"termina amanhã", true, nil, dia(t, "2026-12-16"), "vigente"},
		{"começa e termina hoje", true, dia(t, "2026-12-15"), dia(t, "2026-12-15"), "vigente"},
		{"dentro da janela", true, dia(t, "2026-12-01"), dia(t, "2026-12-31"), "vigente"},
		{"janela já passada", true, dia(t, "2026-11-01"), dia(t, "2026-11-30"), "encerrada"},
		{"janela futura", true, dia(t, "2027-01-01"), dia(t, "2027-01-31"), "agendada"},
		{"início depois do fim (janela torta): agendada ganha", true, dia(t, "2026-12-20"), dia(t, "2026-12-10"), "agendada"},
	}
	for _, c := range casos {
		if got := situacaoVigencia(c.ativo, c.ini, c.fim, hoje); got != c.quer {
			t.Errorf("%s: %q, queria %q", c.nome, got, c.quer)
		}
	}
	if got := situacaoVigencia(true, nil, dia(t, "2026-12-31"), "2027-01-01"); got != "encerrada" {
		t.Errorf("virada de ano: %q", got)
	}
	if got := situacaoVigencia(true, dia(t, "2027-01-01"), nil, "2026-12-31"); got != "agendada" {
		t.Errorf("véspera da virada: %q", got)
	}
}

// A data da promoção vem da coluna date; o fuso do valor não pode mudar o dia que se compara.
func TestSituacaoVigenciaUsaODiaDaData(t *testing.T) {
	tarde := time.Date(2026, 12, 15, 23, 59, 59, 0, time.UTC)
	cedo := time.Date(2026, 12, 15, 0, 0, 0, 0, time.UTC)
	hoje := br.DataEm(time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)) // 15/12 em Brasília
	if got := situacaoVigencia(true, &cedo, &tarde, hoje); got != "vigente" {
		t.Errorf("início 00:00 e fim 23:59 de hoje: %q", got)
	}
	// 04:00 UTC de 16/12 é 01:00 de 16/12 em Brasília: o fim de 15/12 já passou
	amanha := br.DataEm(time.Date(2026, 12, 16, 4, 0, 0, 0, time.UTC))
	if got := situacaoVigencia(true, nil, &tarde, amanha); got != "encerrada" {
		t.Errorf("fim 15/12 e hoje %s: %q", amanha, got)
	}
}

func TestResumoPromocao(t *testing.T) {
	casos := []struct {
		nome string
		p    Promocao
		quer string
	}{
		{"percentual inteiro", Promocao{Tipo: "percentual", Valor: "20"}, "20% de desconto"},
		{"percentual com casas: sem zeros à direita", Promocao{Tipo: "percentual", Valor: "12.5000"}, "12.5% de desconto"},
		{"percentual com vírgula", Promocao{Tipo: "percentual", Valor: "7,5"}, "7.5% de desconto"},
		{"preço fixo", Promocao{Tipo: "preco_fixo", Valor: "9.9"}, "Preço de R$ 9,90"},
		{"preço fixo com milhar", Promocao{Tipo: "preco_fixo", Valor: "1234.5"}, "Preço de R$ 1234,50"},
		{"preço fixo ilegível vira zero", Promocao{Tipo: "preco_fixo", Valor: "abc"}, "Preço de R$ 0,00"},
		{"leve 3 pague 2", Promocao{Tipo: "leve_n_pague_m", LeveN: 3, PagueM: 2}, "Leve 3 pague 2"},
		{"leve sem números", Promocao{Tipo: "leve_n_pague_m"}, "Leve 0 pague 0"},
		{"combo", Promocao{Tipo: "combo", Valor: "49.9"}, "Combo por R$ 49,90"},
		{"tipo desconhecido cai em combo", Promocao{Tipo: "outro", Valor: "10"}, "Combo por R$ 10,00"},
		{"valor vazio", Promocao{Tipo: "combo"}, "Combo por R$ 0,00"},
	}
	for _, c := range casos {
		if got := resumoPromocao(c.p); got != c.quer {
			t.Errorf("%s: %q, queria %q", c.nome, got, c.quer)
		}
	}
}

// ---------- reajuste e regras de preço ----------

func TestLerResumoReajuste(t *testing.T) {
	for _, vazio := range [][]byte{nil, {}, []byte("  \n\t")} {
		a, p, l, err := lerResumoReajuste(vazio)
		if err != nil || a != 0 || p != 0 || l != nil {
			t.Errorf("resumo vazio %q: %d %d %v %v", vazio, a, p, l, err)
		}
	}
	a, p, l, err := lerResumoReajuste([]byte(`{}`))
	if err != nil || a != 0 || p != 0 || len(l) != 0 {
		t.Errorf("objeto vazio: %d %d %v %v", a, p, l, err)
	}
	a, p, l, err = lerResumoReajuste([]byte(`{"aplicados": 8}`))
	if err != nil || a != 8 || p != 0 || l != nil {
		t.Errorf("só aplicados: %d %d %v %v", a, p, l, err)
	}
	id := uuid.New()
	raw := `{"aplicados": 3, "pulados_total": 2, "pulados": [{"item_id":"` + id.String() + `","codigo":"A1","nome":"Café","motivo":"sem custo"}], "extra": true}`
	a, p, l, err = lerResumoReajuste([]byte(raw))
	if err != nil || a != 3 || p != 2 || len(l) != 1 {
		t.Fatalf("com pulados: %d %d %v %v", a, p, l, err)
	}
	if l[0] != (PuladoReajuste{ItemID: id, Codigo: "A1", Nome: "Café", Motivo: "sem custo"}) {
		t.Errorf("pulado = %+v", l[0])
	}
	// o total de pulados vem do contador, não do tamanho da lista (a lista pode vir cortada)
	_, p, l, _ = lerResumoReajuste([]byte(`{"pulados_total": 500, "pulados": []}`))
	if p != 500 || len(l) != 0 {
		t.Errorf("total independente da lista: %d %v", p, l)
	}
}

func TestLerResumoReajusteInvalidoNaoVazaOConteudo(t *testing.T) {
	for _, ruim := range []string{`{"aplicados": "Segredo da Silva"}`, `não é json de Fulano`, `{"aplicados": 1`, `[1,2]`} {
		a, p, l, err := lerResumoReajuste([]byte(ruim))
		if err == nil {
			t.Errorf("%s: sem erro (%d %d %v)", ruim, a, p, l)
			continue
		}
		if a != 0 || p != 0 || l != nil {
			t.Errorf("%s: devolveu dados junto do erro: %d %d %v", ruim, a, p, l)
		}
		if !strings.Contains(err.Error(), "reajuste.resumo") {
			t.Errorf("%s: o erro não diz a coluna: %v", ruim, err)
		}
		if strings.Contains(err.Error(), "Segredo") || strings.Contains(err.Error(), "Fulano") {
			t.Errorf("%s: o erro cita o conteúdo: %v", ruim, err)
		}
	}
}

func TestOrigemRegra(t *testing.T) {
	fim := time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC)
	casos := []struct {
		nome  string
		c     regraCand
		sigla string
		quer  string
	}{
		{"só a tabela", regraCand{nome: "Atacado"}, "UN", "Tabela Atacado"},
		{"quantidade mínima com unidade em minúscula", regraCand{nome: "Atacado", qtdMin: d("12")}, "UN", "Tabela Atacado · a partir de 12 un"},
		{"quantidade mínima sem unidade", regraCand{nome: "Atacado", qtdMin: d("12")}, "", "Tabela Atacado · a partir de 12"},
		{"quantidade com casas", regraCand{nome: "Granel", qtdMin: d("2.5000")}, "KG", "Tabela Granel · a partir de 2.5 kg"},
		{"quantidade zero não aparece", regraCand{nome: "Atacado", qtdMin: d("0")}, "UN", "Tabela Atacado"},
		{"fim sem quantidade", regraCand{nome: "Natal", fim: &fim}, "UN", "Tabela Natal · até 30/11"},
		{"quantidade e fim", regraCand{nome: "Atacado", qtdMin: d("12"), fim: &fim}, "cx", "Tabela Atacado · a partir de 12 cx · até 30/11"},
		{"fim em dia de um dígito", regraCand{nome: "Páscoa", fim: func() *time.Time { d := time.Date(2026, 4, 5, 0, 0, 0, 0, time.UTC); return &d }()}, "", "Tabela Páscoa · até 05/04"},
	}
	for _, c := range casos {
		if got := origemRegra(c.c, c.sigla); got != c.quer {
			t.Errorf("%s: %q, queria %q", c.nome, got, c.quer)
		}
	}
}
