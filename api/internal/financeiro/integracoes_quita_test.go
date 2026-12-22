package financeiro

import (
	"testing"

	"nitrous/api/internal/platform/br"
)

// TEST-116: a parcela que já nasce confirmada. O «hoje» é o de br.HojeData() e as datas do teste saem dele por deslocamento
// em dias (sem relógio fixo, sem time.Now()).
func TestQuitaNoAto(t *testing.T) {
	hoje := br.HojeData()
	casos := []struct {
		nome  string
		lado  string
		forma formaInfo
		dias  int // vencimento em relação a hoje
		quer  bool
	}{
		{"vale-compra a receber é sempre quitado (vencimento futuro)", Receber, formaInfo{tipo: "vale", confirmacao: "nunca"}, 30, true},
		{"vale-compra a receber é sempre quitado (vencimento passado)", Receber, formaInfo{tipo: "vale", confirmacao: "nunca"}, -1, true},
		{"vale-compra a receber é quitado mesmo sem confirmação cadastrada", Receber, formaInfo{tipo: "vale"}, 1, true},
		{"vale em conta a pagar segue a regra comum: futuro não quita", Pagar, formaInfo{tipo: "vale", confirmacao: "sempre"}, 1, false},
		{"vale em conta a pagar com forma «sempre» vencendo hoje quita", Pagar, formaInfo{tipo: "vale", confirmacao: "sempre"}, 0, true},
		{"vale em conta a pagar com forma «nunca» não quita", Pagar, formaInfo{tipo: "vale", confirmacao: "nunca"}, 0, false},
		{"vencimento de amanhã nunca quita, mesmo com forma «sempre»", Receber, formaInfo{tipo: "dinheiro", confirmacao: "sempre"}, 1, false},
		{"vencimento daqui a 30 dias não quita", Receber, formaInfo{tipo: "cartao", confirmacao: "sempre"}, 30, false},
		{"forma «sempre» vencendo hoje quita", Receber, formaInfo{tipo: "dinheiro", confirmacao: "sempre"}, 0, true},
		{"forma «sempre» vencida quita", Receber, formaInfo{tipo: "dinheiro", confirmacao: "sempre"}, -1, true},
		{"forma «sempre» em conta a pagar vencendo hoje quita", Pagar, formaInfo{tipo: "dinheiro", confirmacao: "sempre"}, 0, true},
		{"forma «nunca» vencendo hoje não quita", Receber, formaInfo{tipo: "dinheiro", confirmacao: "nunca"}, 0, false},
		{"forma «nunca» vencida não quita", Receber, formaInfo{tipo: "boleto", confirmacao: "nunca"}, -1, false},
		{"confirmação vazia não quita", Receber, formaInfo{tipo: "dinheiro"}, 0, false},
	}
	for _, c := range casos {
		if got := quitaNoAto(Origem{Tipo: c.lado}, c.forma, hoje.AddDate(0, 0, c.dias)); got != c.quer {
			t.Errorf("%s: %v, queria %v", c.nome, got, c.quer)
		}
	}
}
