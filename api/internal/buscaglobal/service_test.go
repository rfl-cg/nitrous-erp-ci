package buscaglobal

import (
	"context"
	"errors"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/authctx"
)

func servicoVazio() *Service { return New(nil, nil, nil, nil, nil, nil, nil, 0) }

// A busca fica com um quarto do pool da aplicação, e nunca com menos de duas conexões.
func TestVagasSaemDoPool(t *testing.T) {
	for _, caso := range []struct {
		pool  int32
		vagas int
	}{{0, 2}, {4, 2}, {8, 2}, {12, 3}, {20, 5}} {
		if n := cap(New(nil, nil, nil, nil, nil, nil, nil, caso.pool).vagas); n != caso.vagas {
			t.Errorf("pool %d: %d vagas, esperado %d", caso.pool, n, caso.vagas)
		}
	}
}

// As vagas são de todos os pedidos juntos (o pool do banco é um só), e quem desiste enquanto espera sai na hora.
func TestVagasSaoDeTodosOsPedidos(t *testing.T) {
	antes := grupos
	t.Cleanup(func() { grupos = antes })
	var agora, pico atomic.Int32
	entrou, solta := make(chan struct{}, 64), make(chan struct{})
	lento := grupo{tipo: GrupoClientes, perm: "cadastros.clientes.ver", modulo: acesso.IACadastros,
		buscar: func(*Service, context.Context, consulta) ([]AchadoBuscaGlobal, error) {
			n := agora.Add(1)
			defer agora.Add(-1)
			for p := pico.Load(); n > p && !pico.CompareAndSwap(p, n); p = pico.Load() {
			}
			entrou <- struct{}{}
			<-solta
			return nil, nil
		}}
	grupos = []grupo{lento, lento, lento}
	base := authctx.With(context.Background(), authctx.Principal{Tipo: "usuario", Perms: []string{"*"}})
	s := servicoVazio()
	buscar := func(ctx context.Context) <-chan error {
		fim := make(chan error, 1)
		go func() { //x:ok goroutine de teste
			_, err := s.Buscar(ctx, "serra", nil)
			fim <- err
		}()
		return fim
	}
	espera := func(c <-chan struct{}, oQue string) {
		t.Helper()
		select {
		case <-c:
		case <-time.After(2 * time.Second):
			t.Fatal("não aconteceu: " + oQue)
		}
	}
	primeiro := buscar(base)
	espera(entrou, "primeiro grupo")
	espera(entrou, "segundo grupo")

	// com as vagas tomadas, o segundo pedido espera; cancelado, volta sem ter entrado em grupo nenhum
	ctx, cancela := context.WithCancel(base)
	segundo := buscar(ctx)
	select {
	case <-entrou:
		t.Fatal("entrou mais um grupo do que cabe")
	case <-time.After(200 * time.Millisecond):
	}
	cancela()
	select {
	case err := <-segundo:
		if !errors.Is(err, context.Canceled) {
			t.Errorf("cancelado: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("quem cancelou continuou esperando a vaga")
	}

	terceiro := buscar(base)
	close(solta)
	for _, c := range []<-chan error{primeiro, terceiro} {
		if err := <-c; err != nil {
			t.Error(err)
		}
	}
	if p := pico.Load(); p != simultaneos {
		t.Errorf("pico de grupos ao mesmo tempo: %d", p)
	}
}

// Um grupo lento, quebrado ou que estoura não derruba os outros; o recusado some sem rastro.
func TestGrupoRuimNaoDerrubaOsOutros(t *testing.T) {
	antes := grupos
	t.Cleanup(func() { grupos = antes })
	achado := []AchadoBuscaGlobal{{ID: uuid.New(), Titulo: "achado"}}
	falso := func(tipo string, f func(context.Context) ([]AchadoBuscaGlobal, error)) grupo {
		return grupo{tipo: tipo, perm: "cadastros.clientes.ver", modulo: acesso.IACadastros,
			buscar: func(_ *Service, ctx context.Context, _ consulta) ([]AchadoBuscaGlobal, error) { return f(ctx) }}
	}
	bom := func(context.Context) ([]AchadoBuscaGlobal, error) { return achado, nil }
	grupos = []grupo{
		falso(GrupoClientes, bom),
		falso(GrupoProdutos, func(ctx context.Context) ([]AchadoBuscaGlobal, error) { <-ctx.Done(); return nil, ctx.Err() }),
		falso(GrupoVendas, func(context.Context) ([]AchadoBuscaGlobal, error) { return nil, errors.New("quebrou") }),
		falso(GrupoCompras, func(context.Context) ([]AchadoBuscaGlobal, error) { panic("estourou") }),
		falso(GrupoPagar, func(context.Context) ([]AchadoBuscaGlobal, error) { return nil, apperr.SemPermissao() }),
		falso(GrupoNotas, bom),
		falso(GrupoFuncionarios, func(context.Context) ([]AchadoBuscaGlobal, error) { return nil, nil }),
	}
	ctx := authctx.With(context.Background(), authctx.Principal{Tipo: "usuario", Perms: []string{"*"}})
	out, err := servicoVazio().Buscar(ctx, "serra", nil)
	if err != nil {
		t.Fatal(err)
	}
	var tipos []string
	for _, g := range out.Grupos {
		tipos = append(tipos, g.Tipo)
	}
	if !slices.Equal(tipos, []string{GrupoClientes, GrupoNotas}) {
		t.Errorf("grupos: %v", tipos)
	}
	if !slices.Equal(out.Incompletos, []string{GrupoProdutos, GrupoVendas, GrupoCompras}) {
		t.Errorf("incompletos: %v", out.Incompletos)
	}
}

// Número ou código exato, começo, palavra, trecho e só então o parecido.
func TestEscolherOrdenaECortaEmCinco(t *testing.T) {
	c := func(titulo, codigo string) candidatoBusca {
		return candidatoBusca{achado: AchadoBuscaGlobal{ID: uuid.New(), Titulo: titulo}, codigos: []string{codigo}, nomes: []string{titulo}}
	}
	cs := []candidatoBusca{c("Sr. Parecido", "1"), c("Loja do Ipezinho", "2"), c("Tripe", "3"), c("Ipê Roxo", "4"), c("Qualquer", "ipe"), c("Outro parecido", "6")}
	cs = append(cs, cs[3]) // repetido sai
	var got []string
	for _, a := range escolher("ipe", cs) {
		got = append(got, a.Titulo)
	}
	if quer := []string{"Qualquer", "Ipê Roxo", "Loja do Ipezinho", "Tripe", "Sr. Parecido"}; !slices.Equal(got, quer) {
		t.Errorf("ordem: %v", got)
	}
	if n := numeroDe("#123"); n != 123 {
		t.Errorf("#123 = %d", n)
	}
	for _, q := range []string{"12a", "", "#", "1234567890123"} {
		if n := numeroDe(q); n != 0 {
			t.Errorf("numeroDe(%q) = %d", q, n)
		}
	}
}
