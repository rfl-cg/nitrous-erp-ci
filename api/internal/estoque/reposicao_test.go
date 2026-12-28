package estoque

import (
	"testing"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
)

func d(s string) decimal.Decimal { return decimal.RequireFromString(s) }

func TestCalcularSugestao(t *testing.T) {
	base := reposEntrada{atual: d("4"), minimo: d("10"), maximo: d("50"), fatorCompra: d("1"), prazo: 7}
	casos := []struct {
		nome         string
		e            func(e reposEntrada) reposEntrada
		diasMedia    int
		diasSeg      int
		precisa      bool
		sugerida     string
		motivo       string
		media, ponto string
		disponivel   string
		temCobertura bool
	}{
		{"abaixo do mínimo sem vendas: até o máximo", func(e reposEntrada) reposEntrada { return e }, 30, 3, true, "46", "abaixo_do_minimo", "0", "10", "4", false},
		{"acima do mínimo e sem vendas: nada", func(e reposEntrada) reposEntrada { e.atual = d("10"); return e }, 30, 3, false, "0", "", "0", "10", "10", false},
		{"o que está a chegar entra no disponível", func(e reposEntrada) reposEntrada { e.aChegar = d("50"); return e }, 30, 3, false, "0", "", "0", "10", "54", false},
		{"a chegar cobre só em parte: pede o resto até o máximo", func(e reposEntrada) reposEntrada { e.aChegar = d("2"); return e }, 30, 3, true, "44", "abaixo_do_minimo", "0", "10", "6", false},
		// 60 vendidos em 30 dias = 2/dia; prazo 7 + 3 de folga = 10 dias → consumo 20; ponto de pedido = max(5, 20) = 20; sem máximo: alvo 20 + 20 = 40
		{"previsão pela velocidade de venda", func(e reposEntrada) reposEntrada {
			e.vendido, e.minimo, e.maximo, e.atual = d("60"), d("5"), d("0"), d("15")
			return e
		}, 30, 3, true, "25", "previsao", "2", "20", "15", true},
		{"previsão satisfeita: nada", func(e reposEntrada) reposEntrada {
			e.vendido, e.minimo, e.maximo, e.atual = d("60"), d("5"), d("0"), d("20")
			return e
		}, 30, 3, false, "0", "", "2", "20", "20", true},
		{"sem mínimo nem máximo, só vendas", func(e reposEntrada) reposEntrada {
			e.vendido, e.minimo, e.maximo, e.atual = d("30"), d("0"), d("0"), d("0")
			return e
		}, 30, 0, true, "14", "previsao", "1", "7", "0", true}, // consumo 1/dia × 7 = 7; alvo 14
		{"múltiplo da embalagem arredonda para cima", func(e reposEntrada) reposEntrada {
			e.vendido, e.minimo, e.maximo, e.atual, e.fatorCompra = d("60"), d("5"), d("0"), d("15"), d("12")
			return e
		}, 30, 3, true, "36", "previsao", "2", "20", "15", true}, // 25 → 3 caixas de 12
		{"mínimo do fornecedor antes do múltiplo da embalagem: continua múltiplo", func(e reposEntrada) reposEntrada { e.qtdMinimaForn, e.fatorCompra = d("100"), d("12"); return e }, 30, 3, true, "108", "abaixo_do_minimo", "0", "10", "4", false},
		{"quantidade mínima do fornecedor", func(e reposEntrada) reposEntrada { e.qtdMinimaForn = d("100"); return e }, 30, 3, true, "100", "abaixo_do_minimo", "0", "10", "4", false},
		{"vendas líquidas negativas (devoluções) não geram média", func(e reposEntrada) reposEntrada { e.vendido = d("-5"); return e }, 30, 3, true, "46", "abaixo_do_minimo", "0", "10", "4", false},
		{"máximo menor que o ponto de pedido: alvo = ponto + consumo", func(e reposEntrada) reposEntrada {
			e.vendido, e.minimo, e.maximo, e.atual = d("60"), d("5"), d("10"), d("15")
			return e
		}, 30, 3, true, "25", "previsao", "2", "20", "15", true},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			r := calcularSugestao(c.e(base), c.diasMedia, c.diasSeg)
			if r.precisa != c.precisa {
				t.Fatalf("precisa = %v, quer %v (%+v)", r.precisa, c.precisa, r)
			}
			if !r.sugerida.Equal(d(c.sugerida)) {
				t.Fatalf("sugerida = %s, quer %s", r.sugerida, c.sugerida)
			}
			if c.precisa && r.motivo != c.motivo {
				t.Fatalf("motivo = %q, quer %q", r.motivo, c.motivo)
			}
			if !r.media.Equal(d(c.media)) || !r.ponto.Equal(d(c.ponto)) || !r.disponivel.Equal(d(c.disponivel)) {
				t.Fatalf("média/ponto/disponível = %s/%s/%s, quer %s/%s/%s", r.media, r.ponto, r.disponivel, c.media, c.ponto, c.disponivel)
			}
			if (r.cobertura != nil) != c.temCobertura {
				t.Fatalf("cobertura = %v, quer presença %v", r.cobertura, c.temCobertura)
			}
		})
	}
}

func TestAgruparReposicao(t *testing.T) {
	f1, f2 := uuid.New(), uuid.New()
	l := func(forn *uuid.UUID, nome string, nm string, valor string, prazo int) linhaRepos {
		return linhaRepos{fornecedor: forn, fornNome: nome, prazo: prazo, item: ReposicaoItem{Nome: nm, Valor: valor}}
	}
	grupos, total := agruparReposicao([]linhaRepos{
		l(nil, "", "Sem dono", "10.00", 7),
		l(&f2, "Zeta", "B", "20.00", 5),
		l(&f1, "Alfa", "A", "30.00", 3),
		l(&f2, "Zeta", "C", "5.50", 9),
	})
	if len(grupos) != 3 || grupos[0].FornecedorNome != "Alfa" || grupos[1].FornecedorNome != "Zeta" || grupos[2].FornecedorID != nil {
		t.Fatalf("ordem dos grupos (por nome, sem fornecedor por último): %+v", grupos)
	}
	if grupos[1].Total != "25.50" || len(grupos[1].Itens) != 2 || grupos[1].PrazoDias != 9 || total != "65.50" {
		t.Fatalf("totais: %+v %s", grupos[1], total)
	}
}
