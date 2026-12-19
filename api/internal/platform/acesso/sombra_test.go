package acesso

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/db"
)

// restaurar devolve o motor ao estado de fábrica (testes que mexem nos ganchos globais do modo sombra).
func restaurar(t *testing.T) {
	t.Helper()
	t.Cleanup(func() {
		RegistrarDecisorNovo(nil)
		ForcarCompat(false)
		UsarBancoSombra(nil)
		LimparCache()
		divergenciasTotal.Range(func(k, _ any) bool { divergenciasTotal.Delete(k); return true })
	})
	LimparCache()
}

func TestLerModos(t *testing.T) {
	casos := []struct {
		raw  string
		want map[string]string
	}{
		{``, nil}, {`{}`, nil}, {`null`, nil}, {`[1]`, nil}, {`{"vendas":"compat"}`, nil}, {`{"vendas":"xpto"}`, nil},
		{`{"vendas":"sombra","financeiro":"compat","*":"ativo"}`, map[string]string{"vendas": "sombra", "financeiro": "compat", "*": "ativo"}},
	}
	for _, c := range casos {
		got := LerModos([]byte(c.raw))
		if len(got) != len(c.want) {
			t.Errorf("%q: %v, esperava %v", c.raw, got, c.want)
			continue
		}
		for k, v := range c.want {
			if got[k] != v {
				t.Errorf("%q: %v, esperava %v", c.raw, got, c.want)
			}
		}
	}
}

func TestModuloDe(t *testing.T) {
	for acao, want := range map[string]string{"vendas.vendas.ver": "vendas", "cadastros.clientes.ver": "clientes", "financeiro.receber.baixar": "financeiro", "*": "*", "fiscal": "fiscal"} {
		if got := ModuloDe(Acao(acao)); got != want {
			t.Errorf("%s: %s, esperava %s", acao, got, want)
		}
	}
}

func principalSombra(modos map[string]string, perms ...string) authctx.Principal {
	return authctx.Principal{TenantID: uuid.New(), UserID: uuid.New(), Tipo: "usuario", Perms: perms, AcessoModos: modos}
}

// negarTudo é o decisor da «configuração nova» que, nos testes, discorda da compat em tudo.
func negarTudo(authctx.Principal, Pergunta) Efeito { return Negar }

// Empresa em sombra grava divergência simulada: a decisão que vale é a compat, a métrica sobe e a linha vai para a fila (amostrada).
func TestSombraRegistraDivergenciaSimulada(t *testing.T) {
	restaurar(t)
	UsarBancoSombra(&db.DB{}) // só a fila: nada é gravado sem DescarregarSombra
	RegistrarDecisorNovo(negarTudo)
	p := principalSombra(map[string]string{"vendas": "sombra"}, "vendas.vendas.ver", "financeiro.receber.ver")
	p = Anexar(p)
	ctx := authctx.With(context.Background(), p)

	if !Pode(ctx, "vendas.vendas.ver") { // a compat vale: continua permitido
		t.Fatal("o modo sombra não pode mudar a decisão que vale")
	}
	if d, err := Exigir(ctx, nil, "vendas.vendas.ver", Recurso{}); err != nil || d.Efeito != Permitir {
		t.Fatalf("Exigir em sombra: %+v %v", d, err)
	}
	if got := DivergenciasSombraTotal()[[2]string{"vendas", MotivoSombraMaisRestrita}]; got != 2 {
		t.Fatalf("métrica = %d, esperava 2 (Pode e Exigir)", got)
	}
	sombra.mu.Lock()
	n := len(sombra.fila)
	linha := sombra.fila[0]
	sombra.mu.Unlock()
	if n != 1 { // amostrada: a segunda ocorrência na janela não vira linha
		t.Fatalf("fila com %d linhas, esperava 1 (amostra)", n)
	}
	if linha.TenantID != p.TenantID || linha.Modulo != "vendas" || linha.Acao != "vendas.vendas.ver" || linha.EfeitoCompat != "permitir" || linha.EfeitoNovo != "negar" || linha.SujeitoID != p.UserID {
		t.Fatalf("linha errada: %+v", linha)
	}
	// o módulo que não está em sombra não diverge
	if !Pode(ctx, "financeiro.receber.ver") || len(DivergenciasSombraTotal()) != 1 {
		t.Fatalf("financeiro está em compat: %v", DivergenciasSombraTotal())
	}
	// a compat que nega, com o novo permitindo, é «mais permissiva»
	RegistrarDecisorNovo(func(authctx.Principal, Pergunta) Efeito { return Permitir })
	if Pode(ctx, "vendas.vendas.criar") {
		t.Fatal("a compat nega: o modo sombra não concede")
	}
	if DivergenciasSombraTotal()[[2]string{"vendas", MotivoSombraMaisPermissiva}] != 1 {
		t.Fatalf("faltou a divergência mais permissiva: %v", DivergenciasSombraTotal())
	}
}

// Voltar a compat, o curinga «*», a variável de forçar compat e a empresa sem linha: quem não está em sombra não paga nem registra nada.
func TestSombraDesligadaNaoRegistra(t *testing.T) {
	restaurar(t)
	UsarBancoSombra(&db.DB{})
	chamadas := 0
	RegistrarDecisorNovo(func(authctx.Principal, Pergunta) Efeito { chamadas++; return Negar })
	acao := Acao("vendas.vendas.ver")
	pode := func(p authctx.Principal) bool { return Pode(authctx.With(context.Background(), Anexar(p)), acao) }

	if !pode(principalSombra(nil, string(acao))) || !pode(principalSombra(map[string]string{}, string(acao))) {
		t.Fatal("empresa que nunca mexeu")
	}
	if chamadas != 0 {
		t.Fatalf("o decisor novo foi chamado %d vezes para empresa em compat", chamadas)
	}
	if !pode(principalSombra(map[string]string{"*": "sombra"}, string(acao))) || chamadas != 1 {
		t.Fatalf("o coringa «*» em sombra deveria valer (chamadas=%d)", chamadas)
	}
	if !pode(principalSombra(map[string]string{"*": "sombra", "vendas": "compat"}, string(acao))) || chamadas != 1 {
		t.Fatalf("o compat explícito do módulo vence o coringa «*» (chamadas=%d)", chamadas)
	}
	chamadas = 0
	ForcarCompat(true)
	if !pode(principalSombra(map[string]string{"vendas": "sombra"}, string(acao))) || chamadas != 0 {
		t.Fatalf("NITROUS_ACESSO_FORCAR_COMPAT ligado: o decisor novo não pode rodar (chamadas=%d)", chamadas)
	}
	ForcarCompat(false)
	// «ativo» ainda não tem configuração nova a aplicar: responde como compat e não grava divergência
	if !pode(principalSombra(map[string]string{"vendas": "ativo"}, string(acao))) || chamadas != 0 {
		t.Fatalf("ativo = compat por enquanto (chamadas=%d)", chamadas)
	}
}

// A compilada de um principal montado à mão (sem versão) não é reaproveitada por outro modo.
func TestCacheSeparaModos(t *testing.T) {
	restaurar(t)
	a := principalSombra(map[string]string{"vendas": "sombra"}, "x.y.z")
	b := a
	b.AcessoModos = nil
	ca, cb := compiladaDe(a), compiladaDe(b)
	if ca == cb || ca.Modos() == nil || cb.Modos() != nil {
		t.Fatalf("o cache misturou os modos: %v / %v", ca.Modos(), cb.Modos())
	}
}
