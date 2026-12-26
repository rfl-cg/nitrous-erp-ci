package iam

import (
	"testing"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/acesso"
)

// A anti-escalada do editor de limites segue a direção da chave (PERM-08, invariante 4 do §5.6): em «max» o maior é mais permissivo; em «min»
// (entrada mínima) o menor é. Função pura: não precisa de banco.
func TestGuardaLimitesDirecao(t *testing.T) {
	d := func(s string) *decimal.Decimal { v := decimal.RequireFromString(s); return &v }
	g := func(chave string, meu acesso.LimiteEfetivo) *guardaLimites {
		return &guardaLimites{editor: uuid.New(), antes: map[string]acesso.LimiteEfetivo{chave: meu}}
	}
	const max, min = acesso.LimiteDescontoPedido, "vendas.entrada_min_pct"
	casos := []struct {
		nome    string
		chave   string
		meu     acesso.LimiteEfetivo
		papel   string
		livre   *decimal.Decimal
		teto    *decimal.Decimal
		recusar bool
	}{
		{"max: maior que o meu", max, acesso.LimiteEfetivo{Chave: max, Direcao: acesso.DirecaoMax, Livre: d("10")}, acesso.PapelValor, d("11"), nil, true},
		{"max: igual ao meu", max, acesso.LimiteEfetivo{Chave: max, Direcao: acesso.DirecaoMax, Livre: d("10")}, acesso.PapelValor, d("10"), nil, false},
		{"max: menor que o meu", max, acesso.LimiteEfetivo{Chave: max, Direcao: acesso.DirecaoMax, Livre: d("10")}, acesso.PapelValor, d("5"), nil, false},
		{"max: sem livre e só teto acima do meu livre", max, acesso.LimiteEfetivo{Chave: max, Direcao: acesso.DirecaoMax, Livre: d("10")}, acesso.PapelValor, nil, d("30"), true},
		{"max: teto menor que o meu teto", max, acesso.LimiteEfetivo{Chave: max, Direcao: acesso.DirecaoMax, Livre: d("10"), Teto: d("20")}, acesso.PapelValor, d("5"), d("15"), false},
		{"max: sem teto quando o meu tem", max, acesso.LimiteEfetivo{Chave: max, Direcao: acesso.DirecaoMax, Livre: d("10"), Teto: d("20")}, acesso.PapelValor, d("5"), nil, true},
		{"max: eu sem limite, qualquer valor", max, acesso.LimiteEfetivo{Chave: max, Direcao: acesso.DirecaoMax}, acesso.PapelValor, d("100"), nil, false},
		{"min: menor que o meu é mais permissivo", min, acesso.LimiteEfetivo{Chave: min, Direcao: acesso.DirecaoMin, Livre: d("20")}, acesso.PapelValor, d("10"), nil, true},
		{"min: maior que o meu é mais restritivo", min, acesso.LimiteEfetivo{Chave: min, Direcao: acesso.DirecaoMin, Livre: d("20")}, acesso.PapelValor, d("30"), nil, false},
		{"o teto só corta: passa", max, acesso.LimiteEfetivo{Chave: max, Direcao: acesso.DirecaoMax, Livre: d("10")}, acesso.PapelTeto, nil, d("90"), false},
	}
	for _, c := range casos {
		err := g(c.chave, c.meu).confereValor(AcessoLimiteEntrada{Chave: c.chave, PapelRegra: c.papel}, c.livre, c.teto)
		if (err != nil) != c.recusar {
			t.Errorf("%s: recusar=%v, veio %v", c.nome, c.recusar, err)
		}
	}
	// sem editor-pessoa (ou com «*») a guarda não confere
	sem := &guardaLimites{antes: map[string]acesso.LimiteEfetivo{max: {Chave: max, Livre: d("1")}}}
	if err := sem.confereValor(AcessoLimiteEntrada{Chave: max, PapelRegra: acesso.PapelValor}, d("99"), nil); err != nil {
		t.Errorf("sem editor: %v", err)
	}
}
