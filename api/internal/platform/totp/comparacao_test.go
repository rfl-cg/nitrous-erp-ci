package totp

import (
	"testing"
	"time"
)

// TestConferirTabelaDaJanela (DUP-123): a tabela de casos do Conferir (código certo na janela anterior, na atual e na
// seguinte; fora da janela; errado; curto; longo; vazio; com espaços e hífen). Roda antes e depois de trocar a comparação
// por token.Igual: o resultado (ok e passo) tem de ser o mesmo.
func TestConferirTabelaDaJanela(t *testing.T) {
	seg := b32.EncodeToString([]byte("12345678901234567890")) // RFC 6238, segredo de teste
	agora := time.Unix(59, 0)                                 // passo 1
	cod := func(passo int64) string {
		c, err := Codigo(seg, passo)
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	anterior, atual, seguinte := cod(0), cod(1), cod(2)
	trocado := []byte(atual)
	trocado[5] = '0' + (trocado[5]-'0'+1)%10 // um dígito diferente do certo
	casos := []struct {
		nome, codigo string
		ok           bool
		passo        int64
	}{
		{"janela anterior", anterior, true, 0},
		{"janela atual", atual, true, 1},
		{"janela seguinte", seguinte, true, 2},
		{"com espaço e hífen", atual[:3] + " " + atual[3:], true, 1},
		{"dígito errado", string(trocado), false, 0},
		{"curto", atual[:5], false, 0},
		{"longo", atual + "0", false, 0},
		{"vazio", "", false, 0},
		{"só separadores", " - - - ", false, 0},
	}
	for _, c := range casos {
		passo, ok := Conferir(seg, c.codigo, agora)
		if ok != c.ok {
			t.Errorf("%s (%q): ok=%v, quer %v", c.nome, c.codigo, ok, c.ok)
			continue
		}
		if ok && passo != c.passo {
			t.Errorf("%s: passo=%d, quer %d", c.nome, passo, c.passo)
		}
	}
	// fora da janela: três passos adiante não vale
	if _, ok := Conferir(seg, cod(3), agora); ok {
		t.Error("código do passo 3 não deveria valer no passo 1")
	}
}
