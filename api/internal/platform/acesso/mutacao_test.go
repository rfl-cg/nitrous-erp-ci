package acesso

import (
	"context"
	"github.com/google/uuid"
	"github.com/shopspring/decimal"
	"nitrous/api/internal/platform/apperr"
	"testing"
	"time"
)

func TestAcessoPERM11Faixas(t *testing.T) {
	inicio := time.Date(2026, 11, 10, 12, 0, 0, 0, time.UTC)
	livre, teto := decimal.NewFromInt(1), decimal.NewFromInt(2)
	for _, chave := range []string{"vendas.cancelar_janela_h", "vendas.editar_apos_venda_h", "vendas.devolucao_janela_dias", "vendas.devolucao_valor_max", "vendas.vale_valor_max", "financeiro.baixa_receber_valor", "financeiro.desconto_baixa_pct", "financeiro.dispensa_juros_pct", "financeiro.estorno_janela_h", "financeiro.lancamento_valor", "estoque.ajuste_valor", "estoque.ajuste_qtd_pct", "estoque.contagem_diferenca_valor", "fiscal.cancelar_janela_h", "fiscal.nota_valor"} {
		info, ok := InfoLimite(chave)
		if !ok || !info.Aplicada {
			t.Fatal(chave)
		}
		l := &LimitesDoDocumento{num: map[string]LimiteEfetivo{chave: {Chave: chave, Livre: &livre, Teto: &teto}}}
		for dur, codigo := range map[time.Duration]string{time.Hour: "", time.Hour + time.Second: "limite-aprovacao", 2 * time.Hour: "limite-aprovacao", 2*time.Hour + time.Second: "limite-negado"} {
			err := l.ConferirMedidas(context.Background(), nil, uuid.Nil, uuid.Nil, Valor(chave, Horas(inicio, inicio.Add(dur))))
			if codigo == "" && err == nil {
				continue
			}
			if e, ok := err.(*apperr.Error); !ok || e.Code != codigo {
				t.Fatalf("%s em %v: %v", chave, dur, err)
			}
		}
	}
}
