package marketing

import (
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/apperr"
)

// TEST-117: ROI das campanhas, promoções e compras; ordem da fila de envio; conferência do conteúdo antes de agendar.

func dec(s string) decimal.Decimal { return decimal.RequireFromString(s) }

func txt(p *string) string {
	if p == nil {
		return "<nil>"
	}
	return *p
}

func TestPercentualROI(t *testing.T) {
	casos := []struct {
		nome, valor, base, quer string
	}{
		{"lucro sobre custo", "50", "100", "50.00"},
		{"mais de 100 %", "250", "100", "250.00"},
		{"prejuízo dá ROI negativo", "-30", "100", "-30.00"},
		{"valor zero", "0", "100", "0.00"},
		{"arredonda em duas casas", "1", "3", "33.33"},
		{"arredonda para cima", "2", "3", "66.67"},
		{"base zero não divide", "50", "0", "<nil>"},
		{"base negativa não divide", "50", "-100", "<nil>"},
		{"os dois zero", "0", "0", "<nil>"},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			if got := txt(percentualROI(dec(c.valor), dec(c.base))); got != c.quer {
				t.Fatalf("percentualROI(%s, %s) = %s, queria %s", c.valor, c.base, got, c.quer)
			}
		})
	}
}

func TestLinhaROICampanhas(t *testing.T) {
	id := uuid.New()
	t.Run("tudo preenchido", func(t *testing.T) {
		l := linhaROI("campanhas", totaisROI{id: id, nome: "Natal", receita: dec("1000"), lucro: dec("400"), custo: dec("100"), vendas: 8})
		if l.ID != id || l.Nome != "Natal" || l.Receita != "1000.00" || l.Lucro != "400.00" || l.Investimento != "100.00" {
			t.Fatalf("totais %+v", l)
		}
		if txt(l.ROIPct) != "300.00" { // (lucro − custo) / custo
			t.Fatalf("ROI %s", txt(l.ROIPct))
		}
		if l.Vendas == nil || *l.Vendas != 8 || txt(l.TicketMedio) != "125.00" || txt(l.CustoPorVenda) != "12.50" {
			t.Fatalf("vendas %v ticket %s custo/venda %s", l.Vendas, txt(l.TicketMedio), txt(l.CustoPorVenda))
		}
		if l.Parcial || l.LucroAnterior != "" || l.Restante != "" || l.RecuperadoPct != nil || l.DiasRetorno != nil {
			t.Fatalf("campos de outros relatórios preenchidos: %+v", l)
		}
	})
	t.Run("custo zero não calcula ROI", func(t *testing.T) {
		l := linhaROI("campanhas", totaisROI{receita: dec("500"), lucro: dec("200"), vendas: 2})
		if l.ROIPct != nil {
			t.Fatalf("ROI com custo zero: %s", txt(l.ROIPct))
		}
		if txt(l.CustoPorVenda) != "0.00" {
			t.Fatalf("custo por venda %s", txt(l.CustoPorVenda))
		}
	})
	t.Run("lucro menor que o custo dá ROI negativo", func(t *testing.T) {
		l := linhaROI("campanhas", totaisROI{receita: dec("100"), lucro: dec("20"), custo: dec("80"), vendas: 1})
		if txt(l.ROIPct) != "-75.00" {
			t.Fatalf("ROI %s", txt(l.ROIPct))
		}
	})
	t.Run("sem vendas não há ticket nem custo por venda", func(t *testing.T) {
		l := linhaROI("campanhas", totaisROI{custo: dec("100")})
		if l.Vendas == nil || *l.Vendas != 0 || l.TicketMedio != nil || l.CustoPorVenda != nil {
			t.Fatalf("vendas %v ticket %s custo/venda %s", l.Vendas, txt(l.TicketMedio), txt(l.CustoPorVenda))
		}
		if txt(l.ROIPct) != "-100.00" {
			t.Fatalf("ROI %s", txt(l.ROIPct))
		}
	})
	t.Run("receita zero com vendas dá ticket zero", func(t *testing.T) {
		l := linhaROI("campanhas", totaisROI{custo: dec("90"), vendas: 3})
		if txt(l.TicketMedio) != "0.00" || txt(l.CustoPorVenda) != "30.00" {
			t.Fatalf("ticket %s custo/venda %s", txt(l.TicketMedio), txt(l.CustoPorVenda))
		}
	})
	t.Run("custo parcial (loja sem acesso) esconde ROI e custo por venda", func(t *testing.T) {
		l := linhaROI("campanhas", totaisROI{receita: dec("1000"), lucro: dec("400"), custo: dec("100"), vendas: 8, parcial: true})
		if !l.Parcial || l.ROIPct != nil || l.CustoPorVenda != nil {
			t.Fatalf("parcial: %+v", l)
		}
		if txt(l.TicketMedio) != "125.00" || l.Investimento != "100.00" {
			t.Fatalf("o ticket e o investimento parcial continuam: %+v", l)
		}
	})
	t.Run("arredonda o ticket em duas casas", func(t *testing.T) {
		l := linhaROI("campanhas", totaisROI{receita: dec("100"), custo: dec("10"), vendas: 3})
		if txt(l.TicketMedio) != "33.33" || txt(l.CustoPorVenda) != "3.33" {
			t.Fatalf("ticket %s custo/venda %s", txt(l.TicketMedio), txt(l.CustoPorVenda))
		}
	})
}

func TestLinhaROIPromocoes(t *testing.T) {
	t.Run("lucro extra sobre o investimento", func(t *testing.T) {
		l := linhaROI("promocoes", totaisROI{receita: dec("900"), lucro: dec("300"), lucroAnterior: dec("200"), custo: dec("50")})
		if l.LucroAnterior != "200.00" || l.LucroExtra != "100.00" || txt(l.ROIPct) != "200.00" {
			t.Fatalf("%+v ROI %s", l, txt(l.ROIPct))
		}
		if l.Vendas != nil || l.TicketMedio != nil || l.Parcial {
			t.Fatalf("campos de campanha em promoção: %+v", l)
		}
	})
	t.Run("lucro caiu: extra e ROI negativos", func(t *testing.T) {
		l := linhaROI("promocoes", totaisROI{lucro: dec("100"), lucroAnterior: dec("150"), custo: dec("25")})
		if l.LucroExtra != "-50.00" || txt(l.ROIPct) != "-200.00" {
			t.Fatalf("extra %s ROI %s", l.LucroExtra, txt(l.ROIPct))
		}
	})
	t.Run("custo zero não calcula ROI", func(t *testing.T) {
		l := linhaROI("promocoes", totaisROI{lucro: dec("100"), lucroAnterior: dec("50")})
		if l.ROIPct != nil || l.LucroExtra != "50.00" {
			t.Fatalf("%+v", l)
		}
	})
}

func TestLinhaROICompras(t *testing.T) {
	t.Run("compra ainda não recuperada: restante, % recuperado e dias para recuperar", func(t *testing.T) {
		// custo 100, vendeu 40 em 20 dias: faltam 60, no ritmo de 2 por dia = 30 dias
		l := linhaROI("compras", totaisROI{receita: dec("40"), lucro: dec("10"), custo: dec("100"), dias: 20})
		if l.Restante != "60.00" || txt(l.RecuperadoPct) != "40.00" || txt(l.ROIPct) != "10.00" || txt(l.DiasRetorno) != "30" {
			t.Fatalf("restante %s recuperado %s ROI %s dias %s", l.Restante, txt(l.RecuperadoPct), txt(l.ROIPct), txt(l.DiasRetorno))
		}
	})
	t.Run("dias para recuperar arredondam para cima", func(t *testing.T) {
		l := linhaROI("compras", totaisROI{receita: dec("70"), custo: dec("100"), dias: 30}) // 30 × 30/70 = 12,86
		if txt(l.DiasRetorno) != "13" {
			t.Fatalf("dias %s", txt(l.DiasRetorno))
		}
	})
	t.Run("já recuperada: restante zero e zero dias", func(t *testing.T) {
		l := linhaROI("compras", totaisROI{receita: dec("150"), lucro: dec("60"), custo: dec("100"), dias: 10})
		if l.Restante != "0.00" || txt(l.RecuperadoPct) != "150.00" || txt(l.DiasRetorno) != "0" {
			t.Fatalf("restante %s recuperado %s dias %s", l.Restante, txt(l.RecuperadoPct), txt(l.DiasRetorno))
		}
	})
	t.Run("custo zero: nada de % nem de dias para recuperar", func(t *testing.T) {
		l := linhaROI("compras", totaisROI{receita: dec("50"), lucro: dec("20"), dias: 10})
		if l.Restante != "0.00" || l.RecuperadoPct != nil || l.ROIPct != nil || l.DiasRetorno != nil {
			t.Fatalf("custo zero: %+v", l)
		}
	})
	t.Run("receita zero: sem previsão de dias (não divide)", func(t *testing.T) {
		l := linhaROI("compras", totaisROI{custo: dec("100"), dias: 15})
		if l.Restante != "100.00" || txt(l.RecuperadoPct) != "0.00" || l.DiasRetorno != nil {
			t.Fatalf("receita zero: restante %s recuperado %s dias %s", l.Restante, txt(l.RecuperadoPct), txt(l.DiasRetorno))
		}
	})
	t.Run("receita negativa (devolução maior que a venda): sem previsão de dias", func(t *testing.T) {
		l := linhaROI("compras", totaisROI{receita: dec("-10"), custo: dec("100"), dias: 15})
		if l.Restante != "110.00" || l.DiasRetorno != nil {
			t.Fatalf("restante %s dias %s", l.Restante, txt(l.DiasRetorno))
		}
	})
	t.Run("tipo desconhecido devolve só os totais", func(t *testing.T) {
		l := linhaROI("outro", totaisROI{receita: dec("10"), lucro: dec("5"), custo: dec("2")})
		if l.Receita != "10.00" || l.Lucro != "5.00" || l.Investimento != "2.00" || l.ROIPct != nil || l.Vendas != nil || l.Restante != "" {
			t.Fatalf("%+v", l)
		}
	})
}

func empresaN(n byte) uuid.UUID { var u uuid.UUID; u[0] = n; return u }

// baseDemanda é um instante fixo: a ordem da fila só compara os inícios entre si.
var baseDemanda = time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)

func TestCompararDemanda(t *testing.T) {
	base := baseDemanda
	a := demandaMarketing{Empresa: empresaN(1), Campanha: empresaN(10), Inicio: base, Pendentes: 1}
	b := demandaMarketing{Empresa: empresaN(2), Campanha: empresaN(11), Inicio: base, Pendentes: 1}
	ultima := func(n byte) *uuid.UUID { u := empresaN(n); return &u }

	t.Run("sem última enviada: menor empresa primeiro", func(t *testing.T) {
		if compararDemanda(a, b, nil) >= 0 || compararDemanda(b, a, nil) <= 0 {
			t.Fatal("a empresa 1 deve vir antes da 2")
		}
	})
	t.Run("empate total vale zero", func(t *testing.T) {
		if got := compararDemanda(a, a, nil); got != 0 {
			t.Fatalf("empate: %d", got)
		}
		if got := compararDemanda(a, a, ultima(1)); got != 0 {
			t.Fatalf("empate com última: %d", got)
		}
	})
	t.Run("a última enviada vai para o fim (rodízio)", func(t *testing.T) {
		// a empresa 1 acabou de enviar: a 2 passa na frente
		if compararDemanda(a, b, ultima(1)) <= 0 || compararDemanda(b, a, ultima(1)) >= 0 {
			t.Fatal("depois da empresa 1, a 2 deve vir primeiro")
		}
		// a empresa 2 acabou de enviar: o rodízio dá a volta e a 1 vem primeiro
		if compararDemanda(a, b, ultima(2)) >= 0 {
			t.Fatal("depois da empresa 2, a 1 deve vir primeiro")
		}
	})
	t.Run("empresa antes da última enviada fica depois das que vêm adiante", func(t *testing.T) {
		c := demandaMarketing{Empresa: empresaN(3), Pendentes: 1, Inicio: base}
		if compararDemanda(c, a, ultima(2)) >= 0 || compararDemanda(c, b, ultima(2)) >= 0 {
			t.Fatal("a empresa 3 (adiante da última) deve vir antes das empresas 1 e 2")
		}
	})
	t.Run("na mesma empresa, a prioritária vai na frente", func(t *testing.T) {
		normal := demandaMarketing{Empresa: empresaN(1), Campanha: empresaN(10), Inicio: base.Add(-time.Hour), Pendentes: 1}
		prio := demandaMarketing{Empresa: empresaN(1), Campanha: empresaN(11), Inicio: base, Pendentes: 1, Prioritaria: true}
		if compararDemanda(prio, normal, nil) >= 0 || compararDemanda(normal, prio, nil) <= 0 {
			t.Fatal("a prioritária deve vir antes, mesmo começando depois")
		}
	})
	t.Run("depois da prioridade, o início mais cedo e então o id da campanha", func(t *testing.T) {
		cedo := demandaMarketing{Empresa: empresaN(1), Campanha: empresaN(20), Inicio: base.Add(-time.Hour)}
		tarde := demandaMarketing{Empresa: empresaN(1), Campanha: empresaN(10), Inicio: base}
		if compararDemanda(cedo, tarde, nil) >= 0 {
			t.Fatal("quem começou antes vem primeiro")
		}
		menor := demandaMarketing{Empresa: empresaN(1), Campanha: empresaN(1), Inicio: base}
		maior := demandaMarketing{Empresa: empresaN(1), Campanha: empresaN(2), Inicio: base}
		if compararDemanda(menor, maior, nil) >= 0 || compararDemanda(maior, menor, nil) <= 0 {
			t.Fatal("o desempate final é o id da campanha")
		}
	})
	t.Run("a prioridade não passa por cima do rodízio entre empresas", func(t *testing.T) {
		prioA := demandaMarketing{Empresa: empresaN(1), Inicio: base, Prioritaria: true}
		normalB := demandaMarketing{Empresa: empresaN(2), Inicio: base}
		if compararDemanda(prioA, normalB, nil) >= 0 {
			t.Fatal("a empresa 1 vem antes da 2 mesmo sem prioridade")
		}
		if compararDemanda(prioA, normalB, ultima(1)) <= 0 {
			t.Fatal("depois que a empresa 1 enviou, a 2 passa na frente da prioritária da 1")
		}
	})
}

func TestProximaDemanda(t *testing.T) {
	base := baseDemanda
	limite := base.Add(time.Hour)
	d := func(emp byte, pendentes int, inicio time.Time) demandaMarketing {
		return demandaMarketing{Empresa: empresaN(emp), Campanha: empresaN(100 + emp), Inicio: inicio, Pendentes: pendentes}
	}
	ultima := func(n byte) *uuid.UUID { u := empresaN(n); return &u }

	t.Run("lista vazia", func(t *testing.T) {
		if got := proximaDemanda(nil, nil, limite); got != -1 {
			t.Fatalf("vazia: %d", got)
		}
	})
	t.Run("ninguém com pendência", func(t *testing.T) {
		if got := proximaDemanda([]demandaMarketing{d(1, 0, base), d(2, 0, base)}, nil, limite); got != -1 {
			t.Fatalf("sem pendências: %d", got)
		}
	})
	t.Run("campanha que começa no limite ou depois ainda não entra", func(t *testing.T) {
		xs := []demandaMarketing{d(1, 5, limite), d(2, 5, limite.Add(time.Minute))}
		if got := proximaDemanda(xs, nil, limite); got != -1 {
			t.Fatalf("depois do limite: %d", got)
		}
		xs[1] = d(2, 5, limite.Add(-time.Nanosecond))
		if got := proximaDemanda(xs, nil, limite); got != 1 {
			t.Fatalf("um instante antes do limite: %d", got)
		}
	})
	t.Run("escolhe pela ordem e devolve o índice da lista", func(t *testing.T) {
		xs := []demandaMarketing{d(3, 1, base), d(1, 1, base), d(2, 1, base)}
		if got := proximaDemanda(xs, nil, limite); got != 1 {
			t.Fatalf("sem última: %d", got)
		}
		if got := proximaDemanda(xs, ultima(1), limite); got != 2 {
			t.Fatalf("depois da empresa 1: %d", got)
		}
		if got := proximaDemanda(xs, ultima(3), limite); got != 1 {
			t.Fatalf("depois da empresa 3 o rodízio volta à 1: %d", got)
		}
	})
	t.Run("a última enviada só volta quando é a única com pendência", func(t *testing.T) {
		xs := []demandaMarketing{d(1, 4, base), d(2, 0, base)}
		if got := proximaDemanda(xs, ultima(1), limite); got != 0 {
			t.Fatalf("única pendente: %d", got)
		}
	})
	t.Run("empate total fica com o primeiro da lista", func(t *testing.T) {
		xs := []demandaMarketing{d(1, 1, base), d(1, 1, base)}
		if got := proximaDemanda(xs, nil, limite); got != 0 {
			t.Fatalf("empate: %d", got)
		}
	})
	t.Run("não altera a lista", func(t *testing.T) {
		xs := []demandaMarketing{d(2, 3, base), d(1, 3, base)}
		proximaDemanda(xs, nil, limite)
		if xs[0].Pendentes != 3 || xs[1].Pendentes != 3 || xs[0].Empresa != empresaN(2) {
			t.Fatalf("lista mudou: %+v", xs)
		}
	})
}

func campanhaPronta() CampanhaMarketing {
	loja := uuid.New()
	var c CampanhaMarketing
	c.LojaID = &loja
	c.Assunto = "Promoção da semana"
	c.Blocos = []BlocoCampanhaMarketing{{Tipo: "titulo", Texto: "Olá"}}
	return c
}

func msgInvalida(t *testing.T, err error) string {
	t.Helper()
	ae, ok := err.(*apperr.Error)
	if !ok || ae.Kind != apperr.KindInvalid {
		t.Fatalf("esperava apperr de entrada inválida, veio %T %v", err, err)
	}
	return ae.Msg
}

func TestConferirConteudo(t *testing.T) {
	t.Run("campanha completa passa", func(t *testing.T) {
		c := campanhaPronta()
		c.Blocos = []BlocoCampanhaMarketing{
			{Tipo: "logo"}, {Tipo: "titulo", Texto: "Olá"}, {Tipo: "texto", Texto: "Corpo"}, {Tipo: "botao", Texto: "Comprar", URL: "https://loja.nitrous.test"},
			{Tipo: "imagem", URL: "https://loja.nitrous.test/a.png", Alt: "Foto"}, {Tipo: "produtos", Produtos: []uuid.UUID{uuid.New()}}, {Tipo: "divisor"}, {Tipo: "espaco"},
		}
		if err := conferirConteudo(c); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("sem loja", func(t *testing.T) {
		c := campanhaPronta()
		c.LojaID = nil
		if m := msgInvalida(t, conferirConteudo(c)); !strings.Contains(m, "loja") {
			t.Fatal(m)
		}
	})
	for nome, assunto := range map[string]string{"assunto vazio": "", "assunto só com espaços": "   \t "} {
		t.Run(nome, func(t *testing.T) {
			c := campanhaPronta()
			c.Assunto = assunto
			if m := msgInvalida(t, conferirConteudo(c)); !strings.Contains(m, "assunto") {
				t.Fatal(m)
			}
		})
	}
	t.Run("sem blocos", func(t *testing.T) {
		for _, blocos := range [][]BlocoCampanhaMarketing{nil, {}} {
			c := campanhaPronta()
			c.Blocos = blocos
			if m := msgInvalida(t, conferirConteudo(c)); !strings.Contains(m, "conteúdo") {
				t.Fatal(m)
			}
		}
	})
	for _, tipo := range []string{"titulo", "texto", "botao"} {
		for nome, texto := range map[string]string{"vazio": "", "só espaços": "  \n\t "} {
			t.Run(tipo+" "+nome, func(t *testing.T) {
				c := campanhaPronta()
				c.Blocos = []BlocoCampanhaMarketing{{Tipo: "titulo", Texto: "ok"}, {Tipo: tipo, Texto: texto}}
				if m := msgInvalida(t, conferirConteudo(c)); !strings.Contains(m, "texto dos blocos") {
					t.Fatal(m)
				}
			})
		}
	}
	t.Run("imagem sem texto alternativo, só com espaços ou sem endereço", func(t *testing.T) {
		for _, b := range []BlocoCampanhaMarketing{
			{Tipo: "imagem", URL: "https://loja.nitrous.test/a.png"},
			{Tipo: "imagem", URL: "https://loja.nitrous.test/a.png", Alt: "  "},
			{Tipo: "imagem", Alt: "Foto"},
		} {
			c := campanhaPronta()
			c.Blocos = []BlocoCampanhaMarketing{b}
			if m := msgInvalida(t, conferirConteudo(c)); !strings.Contains(m, "imagem") {
				t.Fatal(m)
			}
		}
	})
	t.Run("bloco de produtos sem produto", func(t *testing.T) {
		c := campanhaPronta()
		c.Blocos = []BlocoCampanhaMarketing{{Tipo: "produtos"}}
		if m := msgInvalida(t, conferirConteudo(c)); !strings.Contains(m, "produtos") {
			t.Fatal(m)
		}
	})
	t.Run("blocos sem texto próprio passam vazios", func(t *testing.T) {
		c := campanhaPronta()
		c.Blocos = []BlocoCampanhaMarketing{{Tipo: "logo"}, {Tipo: "divisor"}, {Tipo: "espaco"}}
		if err := conferirConteudo(c); err != nil {
			t.Fatal(err)
		}
	})
	// O limite de tamanho (texto 10000, assunto 200, alt 250) é do esquema da API (maxLength), não desta conferência:
	// aqui um texto longo passa; quem barra é o schema na entrada.
	t.Run("tamanho não é conferido aqui", func(t *testing.T) {
		c := campanhaPronta()
		c.Assunto = strings.Repeat("a", 5000)
		c.Blocos = []BlocoCampanhaMarketing{{Tipo: "texto", Texto: strings.Repeat("x", 20000)}}
		if err := conferirConteudo(c); err != nil {
			t.Fatal(err)
		}
	})
}
