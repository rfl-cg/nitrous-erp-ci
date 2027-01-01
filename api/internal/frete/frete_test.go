package frete

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/apperr"
)

func TestPrazoTexto(t *testing.T) {
	for _, c := range []struct {
		min, max int
		want     string
	}{{6, 8, "6 a 8 dias úteis"}, {3, 3, "3 dias úteis"}, {0, 1, "1 dia útil"}, {0, 5, "5 dias úteis"}, {1, 1, "1 dia útil"}, {2, 2, "2 dias úteis"}, {1, 2, "1 a 2 dias úteis"}, {0, 0, ""}, {2, 0, ""}} {
		if got := prazoTexto(c.min, c.max); got != c.want {
			t.Errorf("prazoTexto(%d,%d) = %q, queria %q", c.min, c.max, got, c.want)
		}
	}
}

func TestCEP(t *testing.T) {
	for in, ok := range map[string]bool{"01310-100": true, "01310100": true, " 01.310-100 ": true, "0131010": false, "013101000": false, "": false, "abcdefgh": false} {
		if d, got := cep(in); got != ok || (ok && len(d) != 8) {
			t.Errorf("cep(%q) = %q, %v", in, d, got)
		}
	}
}

func TestPositivo(t *testing.T) {
	for in, ok := range map[string]bool{"1": true, "0,5": true, " 2.75 ": true, "1,2": true, "1.234,56": true, "0": false, "-1": false, "": false, "x": false} {
		if _, got := positivo(in); got != ok {
			t.Errorf("positivo(%q) = %v, queria %v", in, got, ok)
		}
	}
	if d, _ := positivo("0,5"); !d.Equal(decimal.RequireFromString("0.5")) {
		t.Errorf("vírgula decimal: %s", d)
	}
	// DUP-121: «1.234,56» era recusado (virava «1.234.56»); agora é lido por num.Texto
	if d, _ := positivo("1.234,56"); d.String() != "1234.56" {
		t.Errorf("milhar com ponto: %s", d)
	}
}

func TestVolumesDeCaixaAMao(t *testing.T) {
	// a caixa informada à mão não consulta o banco
	vs, _, err := volumesDe(context.Background(), nil, FreteCotarIn{Pacote: &FretePacote{PesoKg: "0,5", LarguraCm: "10", AlturaCm: "5", ComprimentoCm: "15"}}, decimal.NewFromInt(80))
	if err != nil || len(vs) != 1 || vs[0].Quantidade != 1 || !vs[0].PesoKg.Equal(decimal.RequireFromString("0.5")) || !vs[0].Seguro.Equal(decimal.NewFromInt(80)) {
		t.Fatalf("caixa: %v %+v", err, vs)
	}
	for nome, p := range map[string]FretePacote{
		"peso zero":  {PesoKg: "0", LarguraCm: "1", AlturaCm: "1", ComprimentoCm: "1"},
		"sem altura": {PesoKg: "1", LarguraCm: "1", ComprimentoCm: "1"},
	} {
		p := p
		if _, _, err := volumesDe(context.Background(), nil, FreteCotarIn{Pacote: &p}, decimal.Zero); err == nil {
			t.Errorf("%s deveria ser recusado", nome)
		}
	}
	if _, _, err := volumesDe(context.Background(), nil, FreteCotarIn{}, decimal.Zero); err == nil {
		t.Error("sem itens nem caixa deveria ser recusado")
	}
	if _, _, err := volumesDe(context.Background(), nil, FreteCotarIn{Itens: []FreteItem{{ItemID: uuid.New(), Quantidade: "0"}}}, decimal.Zero); err == nil {
		t.Error("quantidade zero deveria ser recusada antes de consultar o banco")
	}
}

func TestSeguroPorUnidade(t *testing.T) {
	vs := []Volume{{Quantidade: 2}, {Quantidade: 1}}
	ratearSeguro(vs, 3, decimal.NewFromInt(100))
	// 100 / 3 unidades = 33,33 por unidade
	for _, v := range vs {
		if !v.Seguro.Equal(decimal.RequireFromString("33.33")) {
			t.Errorf("seguro por unidade: %s", v.Seguro)
		}
	}
	vs = []Volume{{Quantidade: 1}}
	ratearSeguro(vs, 1, decimal.Zero)
	if !vs[0].Seguro.IsZero() {
		t.Error("sem valor declarado não há seguro")
	}
}

type cotadorFalso struct {
	ops []Opcao
	err error
}

func (cotadorFalso) Provedor() string { return "x" }
func (cotadorFalso) Nome() string     { return "X" }
func (c cotadorFalso) Cotar(context.Context, Conta, Pedido) ([]Opcao, error) {
	return c.ops, c.err
}

func TestErrosNeutrosSaoDistintos(t *testing.T) {
	if errors.Is(ErrCredencial, ErrDados) || errors.Is(ErrDados, ErrCredencial) {
		t.Fatal("os erros neutros não podem se confundir")
	}
	var _ Cotador = cotadorFalso{}
}

func opc(prov, valor string, prazo int, ok bool) FreteOpcao {
	return FreteOpcao{Provedor: prov, Valor: valor, PrazoMaxDias: prazo, Disponivel: ok}
}

func TestOrdenarPorPrecoDepoisPrazoEIndisponiveisNoFim(t *testing.T) {
	ops := ordenar([]FreteOpcao{
		opc("a", "30.00", 3, true), opc("b", "0.00", 0, false), opc("b", "20.00", 8, true), opc("a", "20.00", 5, true), opc("b", "20.00", 0, true), opc("a", "9.99", 9, true),
	})
	var got []string
	for _, o := range ops {
		got = append(got, o.Provedor+o.Valor)
	}
	want := []string{"a9.99", "a20.00", "b20.00", "b20.00", "a30.00", "b0.00"}
	if strings.Join(got, " ") != strings.Join(want, " ") {
		t.Fatalf("ordem: %v, queria %v", got, want)
	}
	if ops[2].PrazoMaxDias != 8 || ops[3].PrazoMaxDias != 0 {
		t.Fatalf("empate de preço: o menor prazo primeiro e sem prazo por último: %+v", ops)
	}
}

func TestCacheCurtoPorCotacao(t *testing.T) {
	c := NovoCache(time.Minute, 2)
	t0 := time.Now()
	c.Agora = func() time.Time { return t0 }
	c.Guardar("k1", []Opcao{{Servico: "PAC"}})
	c.Agora = func() time.Time { return t0.Add(30 * time.Second) }
	if ops, ok := c.Pegar("k1"); !ok || len(ops) != 1 {
		t.Fatalf("dentro do prazo deveria vir do cache: %v %v", ops, ok)
	}
	c.Agora = func() time.Time { return t0.Add(2 * time.Minute) }
	if _, ok := c.Pegar("k1"); ok {
		t.Fatal("vencido não pode vir do cache")
	}
	c.Guardar("a", nil)
	c.Guardar("b", nil)
	c.Guardar("c", nil) // passou do teto: recomeça, nunca cresce sem limite
	if len(c.m) > 2 {
		t.Fatalf("cache sem limite: %d", len(c.m))
	}
	if _, ok := NovoCache(0, 10).Pegar("x"); ok {
		t.Fatal("cache desligado não guarda")
	}
}

func TestChaveDoPedidoMudaComPesoECep(t *testing.T) {
	vol := Volume{PesoKg: decimal.NewFromInt(1), LarguraCm: decimal.NewFromInt(10), AlturaCm: decimal.NewFromInt(10), ComprimentoCm: decimal.NewFromInt(10), Quantidade: 1}
	base := Pedido{CEPOrigem: "01310100", CEPDestino: "20040020", Volumes: []Volume{vol}}
	k := ChavePedido(base)
	vol2 := vol
	vol2.PesoKg = decimal.NewFromInt(2)
	for nome, p := range map[string]Pedido{
		"peso":    {CEPOrigem: "01310100", CEPDestino: "20040020", Volumes: []Volume{vol2}},
		"destino": {CEPOrigem: "01310100", CEPDestino: "20040021", Volumes: []Volume{vol}},
		"origem":  {CEPOrigem: "01310101", CEPDestino: "20040020", Volumes: []Volume{vol}},
	} {
		if ChavePedido(p) == k {
			t.Errorf("a chave deveria mudar com %s", nome)
		}
	}
	if ChavePedido(base) != k {
		t.Error("a chave é estável")
	}
}

type cotadorArtigo struct {
	cotadorFalso
	artigo string
	prazo  time.Duration
}

func (c cotadorArtigo) Nome() string         { return "Correios" }
func (c cotadorArtigo) Artigo() string       { return c.artigo }
func (c cotadorArtigo) Prazo() time.Duration { return c.prazo }

func TestFrasesConcordamComOArtigo(t *testing.T) {
	me := fraseDe(cotadorArtigo{artigo: "o"})
	if me.sujeito() != "O Correios" || me.de() != "do Correios" || me.v("está", "estão") != "está" {
		t.Fatalf("singular: %q %q", me.sujeito(), me.de())
	}
	co := fraseDe(cotadorArtigo{artigo: "os"})
	if co.sujeito() != "Os Correios" || co.de() != "dos Correios" || co.v("está", "estão") != "estão" {
		t.Fatalf("plural: %q %q", co.sujeito(), co.de())
	}
	sem := fraseDe(cotadorFalso{})
	if sem.sujeito() != "X" || sem.de() != "de X" {
		t.Fatalf("sem artigo: %q %q", sem.sujeito(), sem.de())
	}
}

func TestPrazoDeCadaProvedor(t *testing.T) {
	s := &Service{}
	if got := s.prazoDe(cotadorFalso{}); got != PrazoCotacao {
		t.Fatalf("padrão: %v", got)
	}
	if got := s.prazoDe(cotadorArtigo{prazo: 25 * time.Second}); got != 25*time.Second {
		t.Fatalf("próprio: %v", got)
	}
	s.ComPrazo(time.Second)
	if got := s.prazoDe(cotadorArtigo{prazo: 25 * time.Second}); got != time.Second {
		t.Fatalf("forçado nos testes: %v", got)
	}
}

// ROB-130: quantidade grande demais dava a volta no IntPart («18446744073709551617» cotava 1 unidade). O tx é nil: a recusa
// vem antes da consulta do produto.
func TestQuantidadeDoItemTemTeto(t *testing.T) {
	const demais = "A cotação aceita até 100.000 unidades por item."
	for _, q := range []string{"18446744073709551617", "99999999999999999999", "100001", "100000,01"} {
		vols, _, err := volumesDe(context.Background(), nil, FreteCotarIn{Itens: []FreteItem{{ItemID: uuid.New(), Quantidade: q}}}, decimal.Zero)
		var p *apperr.Error
		if vols != nil || !errors.As(err, &p) || len(p.Fields) != 1 || p.Fields["itens.0.quantidade"] != demais {
			t.Errorf("%s: %v %+v", q, err, vols)
		}
	}
	for q, want := range map[string]int{"1": 1, "0,2": 1, "2.5": 3, "99999,5": 100_000, "100000": 100_000} {
		if n, msg := unidadesDe(q); n != want || msg != "" {
			t.Errorf("%s: %d %q; esperava %d", q, n, msg, want)
		}
	}
}
