package app_test

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"nitrous/api/internal/fiscal"
	"nitrous/api/internal/fiscal/notas"
	"nitrous/api/internal/fiscal/sefaz"
)

// sefazSondagemLenta atrasa a primeira sondagem de status (conexão fria): responde só depois de "atraso", ou
// nunca (até o contexto acabar) quando atraso é negativo; as demais respondem na hora.
type sefazSondagemLenta struct {
	sefazFalsa
	atraso time.Duration
	chamou atomic.Int32
}

func (f *sefazSondagemLenta) StatusServico(ctx context.Context) (fiscal.Retorno, error) {
	if f.chamou.Add(1) == 1 {
		if f.atraso < 0 {
			<-ctx.Done()
			return fiscal.Retorno{}, ctx.Err()
		}
		select {
		case <-time.After(f.atraso):
		case <-ctx.Done():
			return fiscal.Retorno{}, ctx.Err()
		}
	}
	return f.sefazFalsa.StatusServico(ctx)
}

func (f *sefazSondagemLenta) PrepararOffline(_ context.Context, n fiscal.Nota) (fiscal.DocumentoContingencia, error) {
	b, k, err := sefaz.GerarXML(n)
	return fiscal.DocumentoContingencia{XML: b, Chave: k, Simulado: true}, err
}

func formasDasNFCe(t *testing.T, h *harness) (normais, offline int) {
	t.Helper()
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FILTER (WHERE forma_emissao=1), count(*) FILTER (WHERE forma_emissao=9) FROM notas_fiscais WHERE modelo=65`).Scan(&normais, &offline); err != nil {
		t.Fatal(err)
	}
	return
}

// X-54: a primeira sondagem passa dos 4 s antigos, mas cabe no limite novo: a NFC-e sai online, sem contingência.
func TestNFCeSondagemLentaDentroDoLimiteNaoVaiParaContingencia(t *testing.T) {
	f := &sefazSondagemLenta{atraso: 4500 * time.Millisecond}
	h, c, x := cenarioEmissao(t, "Sondagem Lenta Ok", comFalsa2(f), false)
	_, in := preparaNFCeBahia(t, c, x, "Loja Bahia")
	expect(t, vendaNFCe(t, h, c, x, in), 201)
	if n, off := formasDasNFCe(t, h); n != 1 || off != 0 {
		t.Fatalf("esperava 1 NFC-e normal e nenhuma offline, veio %d/%d", n, off)
	}
}

// Quando a sondagem estoura o tempo da primeira e da segunda tentativa, vai para contingência e o motivo fica no histórico.
func TestNFCeSondagemEstouraVaiParaContingenciaComMotivo(t *testing.T) {
	defer notas.AjustarSondagemParaTeste(300*time.Millisecond, 200*time.Millisecond)()
	f := &sefazSondagemLenta{atraso: -1}
	// A segunda tentativa também precisa estourar: o falso trava as duas primeiras chamadas.
	g := &sefazSondagemTrava{sefazSondagemLenta: f}
	h, c, x := cenarioEmissao(t, "Sondagem Estoura", comFalsa2(g), false)
	_, in := preparaNFCeBahia(t, c, x, "Loja Bahia")
	expect(t, vendaNFCe(t, h, c, x, in), 201)
	if n, off := formasDasNFCe(t, h); n != 0 || off != 1 {
		t.Fatalf("esperava contingência, veio %d normal / %d offline", n, off)
	}
	if g.chamou.Load() != 2 {
		t.Fatalf("esperava 2 tentativas de sondagem, veio %d", g.chamou.Load())
	}
	var causa string
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT coalesce(string_agg(a::text, ' '), '') FROM audit_log a WHERE entidade='nota_fiscal' AND acao='contingencia'`).Scan(&causa); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(causa, "sondagem de status falhou após 2 tentativa") {
		t.Fatalf("motivo da contingência não registrado: %s", causa)
	}
}

// sefazSondagemTrava trava toda sondagem até o contexto acabar.
type sefazSondagemTrava struct{ *sefazSondagemLenta }

func (f *sefazSondagemTrava) StatusServico(ctx context.Context) (fiscal.Retorno, error) {
	f.chamou.Add(1)
	<-ctx.Done()
	return fiscal.Retorno{}, ctx.Err()
}

func comFalsa2(e fiscal.Emissor) notas.FabricaEmissor {
	return func(sefaz.Config) (fiscal.Emissor, error) { return e, nil }
}
