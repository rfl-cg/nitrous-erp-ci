package stone

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"nitrous/api/internal/integracoes"
	"nitrous/api/internal/platform/br"
)

// Suíte de contrato do conector da Stone contra o servidor falso (HTTP de verdade, nenhuma rede): autenticação, códigos de erro da
// documentação, arquivo compactado, redirecionamento 307 e o que nunca pode aparecer em erro (a chave).

func subir(t *testing.T) (*Falso, *Conector, integracoes.Credenciais) {
	t.Helper()
	f := NovoFalso("chave-secreta-stone")
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	c := Novo(Config{APIURL: srv.URL})
	cred := integracoes.Credenciais{"chave_api": "chave-secreta-stone", "codigo_afiliacao": "185346049"}
	f.Arquivo("185346049", time.Now().In(br.Local()).AddDate(0, 0, -1).Format("20060102"), nil) // o código existe
	return f, c, cred
}

func TestContratoConector(t *testing.T) {
	f, c, cred := subir(t)
	ctx := context.Background()
	if c.ID() != "stone" || len(c.Campos()) != 2 || !c.Campos()[0].Secreto || c.Campos()[1].Secreto {
		t.Fatalf("campos: %+v", c.Campos())
	}
	if _, err := c.Iniciar(ctx, integracoes.IniciarEntrada{}); err != integracoes.ErrSemOAuth {
		t.Fatalf("Stone conecta por chaves: %v", err)
	}
	t.Run("testar ok", func(t *testing.T) {
		r, err := c.Testar(ctx, cred, "producao")
		if err != nil || r.ExtContaID != "185346049" || r.Apelido != "Stone 185346049" {
			t.Fatalf("%+v %v", r, err)
		}
	})
	t.Run("autenticação como a Stone confere", func(t *testing.T) {
		h := f.Cabecalhos[len(f.Cabecalhos)-1]
		if !strings.HasPrefix(h.Get("Authorization"), "Basic ") || h.Get("x-user-type") != "client" {
			t.Fatalf("cabeçalhos: %v", h)
		}
		ped := f.PedidosFeitos()
		if len(ped) == 0 || !strings.HasPrefix(ped[len(ped)-1], "185346049/") {
			t.Fatalf("pedidos: %v", ped)
		}
	})
	t.Run("chave errada: 401 sem vazar a chave", func(t *testing.T) {
		_, err := c.Testar(ctx, integracoes.Credenciais{"chave_api": "outra-chave-xyz", "codigo_afiliacao": "185346049"}, "producao")
		if err == nil || !strings.Contains(err.Error(), "não aceitou a chave") || strings.Contains(err.Error(), "outra-chave-xyz") {
			t.Fatalf("erro: %v", err)
		}
	})
	t.Run("StoneCode de outro CNPJ: 403", func(t *testing.T) {
		_, err := c.Testar(ctx, integracoes.Credenciais{"chave_api": "chave-secreta-stone", "codigo_afiliacao": "999999999"}, "producao")
		if err == nil || !strings.Contains(err.Error(), "não é do StoneCode") {
			t.Fatalf("erro: %v", err)
		}
	})
	t.Run("StoneCode inválido nem sai da máquina", func(t *testing.T) {
		antes := len(f.PedidosFeitos())
		for _, cod := range []string{"", "abc", "123/../x", "12"} {
			if _, err := c.Baixar(ctx, integracoes.Credenciais{"chave_api": "k", "codigo_afiliacao": cod}, time.Now()); err == nil {
				t.Fatalf("%q deveria falhar", cod)
			}
		}
		if len(f.PedidosFeitos()) != antes {
			t.Fatal("pedido com código inválido chegou à Stone")
		}
	})
	t.Run("503 é temporário", func(t *testing.T) {
		f.Falha = 503
		defer func() { f.Falha = 0 }()
		_, err := c.Baixar(ctx, cred, time.Now())
		e, ok := err.(*ErroAPI)
		if !ok || !e.Temporario() || !strings.Contains(err.Error(), "5h") {
			t.Fatalf("erro: %v", err)
		}
	})
	t.Run("arquivo do dia, compactado e por redirecionamento 307", func(t *testing.T) {
		dia := time.Date(2026, 11, 16, 0, 0, 0, 0, br.Local())
		f.Arquivo("185346049", "20261116", []byte(`<Conciliation><Header><ReferenceDate>20261116</ReferenceDate><StoneCode>185346049</StoneCode></Header><Payments><Payment><Id>7</Id><WalletTypeId>3</WalletTypeId><TotalAmount>10.50</TotalAmount></Payment></Payments></Conciliation>`))
		for _, red := range []bool{false, true} {
			f.Redireciona = red
			a, bruto, err := c.Arquivo(ctx, cred, dia)
			if err != nil || len(bruto) == 0 || len(a.Pagamentos) != 1 || a.Pagamentos[0].Chave != "7" || a.DataReferencia.Format("2006-01-02") != "2026-11-16" {
				t.Fatalf("redireciona=%v: %v %+v", red, err, a)
			}
		}
		f.Redireciona = false
	})
	t.Run("dia sem movimento vem vazio, não é erro", func(t *testing.T) {
		a, _, err := c.Arquivo(ctx, cred, time.Date(2026, 1, 5, 0, 0, 0, 0, br.Local()))
		if err != nil || len(a.Transacoes) != 0 || len(a.Pagamentos) != 0 {
			t.Fatalf("%v %+v", err, a)
		}
	})
}
