package app_test

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"nitrous/api/internal/integracoes/mercadopago"
	"nitrous/api/internal/platform/db/dbtest"
)

// MP-04: a máquina de estados da cobrança na maquininha. Cobrança de resultado desconhecido nunca vira recusa, expiração ou
// cobrança livre; só uma resposta definitiva do Mercado Pago (ou uma pessoa, na revisão) a encerra.

func prepararPoint(t *testing.T, nome string) (mpEnv, string) {
	t.Helper()
	e := montarPoint(t, nome)
	e.ligarPoint(t)
	return e, e.receber(t, nil)[0]
}

// cobrarOk manda a cobrança e devolve o id.
func (e mpEnv) cobrarOk(t *testing.T, lanc string) string {
	t.Helper()
	r := e.cobrar(lanc, mercadopago.TerminalFalso, uuid.NewString())
	expect(t, r, 201)
	return r.M()["id"].(string)
}

func (e mpEnv) sql(t *testing.T, q string, args ...any) {
	t.Helper()
	if _, err := e.h.db.Sys.Exec(context.Background(), q, args...); err != nil {
		t.Fatal(err)
	}
}

func (e mpEnv) rodada(t *testing.T) {
	t.Helper()
	if err := e.h.app.Financeiro.RodarMercadoPago(context.Background()); err != nil {
		t.Log("rodada:", err)
	}
}

func (e mpEnv) conferido(id string) resp {
	return e.c.do("POST", "/v1/financeiro/mercado-pago/point/cobrancas/"+id+"/cancelar?conferi=true", nil)
}

// agir faz a ação na maquininha e entrega o aviso.
func (e mpEnv) agir(t *testing.T, id, acao, valor string) int {
	t.Helper()
	ordem, st := e.f.Maquininha(mercadopago.AcaoOrdem{Referencia: id, Acao: acao, Valor: valor})
	if ordem == "" {
		t.Fatalf("%s: ordem não encontrada", acao)
	}
	return st
}

func (e mpEnv) linkStatus(lanc string) int {
	return e.c.do("POST", "/v1/financeiro/mercado-pago/links", map[string]any{"lancamento_id": lanc}).Status
}

func (e mpEnv) linha(t *testing.T, id string) (sit, ordem string) {
	t.Helper()
	if err := e.h.db.Sys.QueryRow(context.Background(), `SELECT situacao, order_id FROM mp_point_cobrancas WHERE id = $1`, id).Scan(&sit, &ordem); err != nil {
		t.Fatal(err)
	}
	return sit, ordem
}

func (e mpEnv) idAtual(t *testing.T, lanc string) string {
	t.Helper()
	return e.pointDe(t, lanc)["cobrancas"].([]any)[0].(map[string]any)["id"].(string)
}

func TestMPPointEnvioEmVooNaoReenvia(t *testing.T) {
	e, lanc := prepararPoint(t, "MP Point Voo")
	soltar := e.f.SegurarCriacao()
	defer soltar()
	primeiro := make(chan resp, 1)
	go func() { primeiro <- e.cobrar(lanc, mercadopago.TerminalFalso, uuid.NewString()) }()
	dbtest.Esperar(t, func() bool { return e.f.Contagem("criar_ordem") > 0 }, 5*time.Second, func() string { return "o primeiro envio não chegou ao falso" })
	// outro clique (outra aba, outra pessoa) enquanto o primeiro está no ar: espera, não reenvia
	r := e.cobrar(lanc, mercadopago.TerminalFalso, uuid.NewString())
	expect(t, r, 409)
	if n := e.f.Contagem("criar_ordem"); n != 1 {
		t.Fatalf("envios simultâneos: %d", n)
	}
	if st := e.linkStatus(lanc); st != 409 {
		t.Fatalf("link com envio em voo: %d", st)
	}
	soltar()
	if r := <-primeiro; r.Status != 201 || r.M()["situacao"] != "aberta" {
		t.Fatalf("primeiro envio: %d %s", r.Status, r.Body)
	}
}

func TestMPPointRespostaSemDefinicaoMantemACobranca(t *testing.T) {
	for _, modo := range []string{"nao_chegou", "erro500", "limite", "travada", "chave_usada", "sem_permissao"} {
		t.Run(modo, func(t *testing.T) {
			e, lanc := prepararPoint(t, "MP Point "+modo)
			e.f.SimularCriacao(modo)
			r := e.cobrar(lanc, mercadopago.TerminalFalso, uuid.NewString())
			if r.Status < 400 {
				t.Fatalf("envio: %d %s", r.Status, r.Body)
			}
			if s := e.situacaoPoint(t, lanc); s != "criando" {
				t.Fatalf("situação: %s", s)
			}
			if modo == "sem_permissao" {
				return // a credencial recusada marca a conexão para reconectar
			}
			if st := e.linkStatus(lanc); st != 409 {
				t.Fatalf("link com cobrança sem confirmação: %d", st)
			}
			// uma recusa no REENVIO também não encerra: o primeiro pedido pode ter virado ordem
			e.f.SimularCriacao("recusa")
			expect(t, e.cobrar(lanc, mercadopago.TerminalFalso, uuid.NewString()), 409)
			if s := e.situacaoPoint(t, lanc); s != "criando" {
				t.Fatalf("depois do reenvio recusado: %s", s)
			}
			r = e.cobrar(lanc, mercadopago.TerminalFalso, uuid.NewString())
			expect(t, r, 201)
			if r.M()["situacao"] != "aberta" || contar(t, e.h, `SELECT count(*) FROM mp_point_cobrancas`) != 1 {
				t.Fatalf("reenvio: %s", r.Body)
			}
		})
	}
}

func TestMPPointRecusaDefinitivaPedeChaveNova(t *testing.T) {
	e, lanc := prepararPoint(t, "MP Point Recusa")
	chave := uuid.NewString()
	e.f.SimularCriacao("recusa")
	expect(t, e.cobrar(lanc, mercadopago.TerminalFalso, chave), 409)
	if s := e.situacaoPoint(t, lanc); s != "falhou" {
		t.Fatal(s)
	}
	// repetir a chave morta não pode responder «enviada»
	expect(t, e.cobrar(lanc, mercadopago.TerminalFalso, chave), 409)
	id := e.cobrarOk(t, lanc)
	if s, _ := e.linha(t, id); s != "aberta" {
		t.Fatal(s)
	}
	// terminal ocupado por outra conta: recusa definitiva, com texto em português
	outra := e.receber(t, nil)[0]
	r := e.cobrar(outra, mercadopago.TerminalFalso, uuid.NewString())
	expect(t, r, 409)
	if !strings.Contains(string(r.Body), "maquininha já tem uma cobrança") {
		t.Fatalf("mensagem: %s", r.Body)
	}
	if s := e.situacaoPoint(t, outra); s != "falhou" {
		t.Fatal(s)
	}
}

func TestMPPointSaldoMudouVaiParaRevisao(t *testing.T) {
	e, lanc := prepararPoint(t, "MP Point Saldo")
	e.f.SimularCriacao("nao_chegou")
	expect(t, e.cobrar(lanc, mercadopago.TerminalFalso, uuid.NewString()), 409)
	expect(t, e.c.do("POST", "/v1/financeiro/contas-a-receber/"+lanc+"/baixas", map[string]any{"valor": "10,00", "confirmar_cobranca_na_maquininha": true}), 200)
	antes := e.f.Contagem("criar_ordem")
	expect(t, e.cobrar(lanc, mercadopago.TerminalFalso, uuid.NewString()), 409)
	if n := e.f.Contagem("criar_ordem"); n != antes {
		t.Fatalf("o valor antigo foi reenviado: %d chamadas", n-antes)
	}
	if s := e.situacaoPoint(t, lanc); s != "conferencia" {
		t.Fatal(s)
	}
	if st := e.linkStatus(lanc); st != 409 {
		t.Fatalf("link com cobrança em revisão: %d", st)
	}
	expect(t, e.cobrar(lanc, mercadopago.TerminalFalso, uuid.NewString()), 409)
	id := e.idAtual(t, lanc)
	expect(t, e.c.do("POST", "/v1/financeiro/mercado-pago/point/cobrancas/"+id+"/cancelar", nil), 422) // sem a confirmação explícita
	r := e.conferido(id)
	expect(t, r, 200)
	if r.M()["situacao"] != "cancelada" {
		t.Fatalf("descartada: %s", r.Body)
	}
	e.cobrarOk(t, lanc)
}

func TestMPPointSemRespostaNoPrazo(t *testing.T) {
	e, lanc := prepararPoint(t, "MP Point Prazo")
	envelhecer := func() { e.sql(t, `UPDATE mp_point_cobrancas SET created_at = now() - interval '2 hours'`) }
	// a ordem existe no Mercado Pago: a rotina a acha pela referência
	e.f.SimularCriacao("perdida")
	expect(t, e.cobrar(lanc, mercadopago.TerminalFalso, uuid.NewString()), 409)
	id := e.idAtual(t, lanc)
	envelhecer()
	e.rodada(t)
	if s, ordem := e.linha(t, id); s != "aberta" || ordem == "" {
		t.Fatalf("achada pela referência: %s %q", s, ordem)
	}
	// não existe (ou a busca não a acha): revisão, nunca «expirada»
	outra := e.receber(t, nil)[0]
	e.agir(t, id, "expirar", "")
	e.f.SimularCriacao("nao_chegou")
	expect(t, e.cobrar(outra, mercadopago.TerminalFalso, uuid.NewString()), 409)
	envelhecer()
	e.rodada(t)
	if s := e.situacaoPoint(t, outra); s != "conferencia" {
		t.Fatal(s)
	}
	expect(t, e.cobrar(outra, mercadopago.TerminalFalso, uuid.NewString()), 409)
	if st := e.linkStatus(outra); st != 409 {
		t.Fatalf("link em revisão: %d", st)
	}
	// o clique também leva à revisão, sem esperar a rotina
	terceira := e.receber(t, nil)[0]
	e.f.SimularCriacao("nao_chegou")
	expect(t, e.cobrar(terceira, mercadopago.TerminalFalso, uuid.NewString()), 409)
	envelhecer()
	antes := e.f.Contagem("criar_ordem")
	expect(t, e.cobrar(terceira, mercadopago.TerminalFalso, uuid.NewString()), 409)
	if s := e.situacaoPoint(t, terceira); s != "conferencia" || e.f.Contagem("criar_ordem") != antes {
		t.Fatalf("revisão no clique: %s", s)
	}
}

func TestMPPointAvisoRepetidoEPagamentoTardio(t *testing.T) {
	e, lanc := prepararPoint(t, "MP Point Tardio")
	id := e.cobrarOk(t, lanc)
	// o Mercado Pago está fora: o aviso tem de voltar depois
	ordem, _ := e.f.Maquininha(mercadopago.AcaoOrdem{Referencia: id, Acao: "pagar", Entregar: new(bool)})
	for _, st := range []int{500, 429} {
		e.f.Indisponivel(st)
		if got := e.f.AvisarOrdem(e.f.PointAviso, ordem, id, "processed", "7000001", ""); got < 500 {
			t.Fatalf("provedor com %d: o aviso respondeu %d", st, got)
		}
	}
	e.f.Indisponivel(0)
	// sem aviso, a rotina acha o pagamento
	e.rodada(t)
	if s := e.situacaoPoint(t, lanc); s != "paga" {
		t.Fatal(s)
	}
	// descartada e depois paga de verdade: aparece para conferir, não vira «paga» sozinha
	outra := e.receber(t, nil)[0]
	e.f.SimularCriacao("perdida")
	expect(t, e.cobrar(outra, mercadopago.TerminalFalso, uuid.NewString()), 409)
	id = e.idAtual(t, outra)
	e.sql(t, `UPDATE mp_point_cobrancas SET situacao = 'cancelada', descartada_em = now() WHERE id = $1`, id)
	e.agir(t, id, "pagar", "")
	if s, _ := e.linha(t, id); s != "conferencia" {
		t.Fatalf("pagamento depois do descarte: %s", s)
	}
	expect(t, e.cobrar(outra, mercadopago.TerminalFalso, uuid.NewString()), 409)
	expect(t, e.conferido(id), 200)
	// o aviso do mesmo pagamento de novo: a pessoa já o viu
	_, ordem = e.linha(t, id)
	if st := e.f.AvisarOrdem(e.f.PointAviso, ordem, id, "processed", "7000001", ""); st != 200 {
		t.Fatalf("aviso repetido: %d", st)
	}
	if s, _ := e.linha(t, id); s != "cancelada" {
		t.Fatalf("aviso repetido reabriu a descartada: %s", s)
	}
}

func TestMPPointEstornoParcialEContestacao(t *testing.T) {
	for _, acao := range []string{"reembolsar_parcial", "contestar"} {
		t.Run(acao, func(t *testing.T) {
			e, lanc := prepararPoint(t, "MP Point "+acao)
			id := e.cobrarOk(t, lanc)
			libera := diaRelogio(10) // aprovada, ainda não liberada
			e.f.Maquininha(mercadopago.AcaoOrdem{Referencia: id, Acao: "pagar", Libera: libera})
			if s := e.situacaoPoint(t, lanc); s != "paga" {
				t.Fatal(s)
			}
			e.agir(t, id, acao, "30.00")
			e.sql(t, `UPDATE mp_point_cobrancas SET updated_at = now() - interval '1 day'`)
			e.rodada(t)
			if s := e.situacaoPoint(t, lanc); s != "conferencia" {
				t.Fatal(s)
			}
			if contar(t, e.h, `SELECT count(*) FROM cartao_pagamentos`) != 0 {
				t.Fatal("o valor cheio não pode ser liberado")
			}
			if st := e.linkStatus(lanc); st != 409 {
				t.Fatalf("link: %d", st)
			}
		})
	}
}

func TestMPPointParcelaDesvinculadaNaoVolta(t *testing.T) {
	e, lanc := prepararPoint(t, "MP Point Desvincula")
	id := e.cobrarOk(t, lanc)
	e.f.Maquininha(mercadopago.AcaoOrdem{Referencia: id, Acao: "pagar", Libera: diaRelogio(10)})
	var parcela string
	if err := e.h.db.Sys.QueryRow(context.Background(), `SELECT id::text FROM cartao_parcelas`).Scan(&parcela); err != nil {
		t.Fatal(err)
	}
	e.sql(t, `UPDATE cartao_parcelas SET lancamento_id = NULL, casamento = '' WHERE id = $1`, parcela)
	e.rodada(t)
	if contar(t, e.h, `SELECT count(*) FROM cartao_parcelas WHERE lancamento_id IS NOT NULL`) != 0 {
		t.Fatal("a rotina religou a parcela que a pessoa soltou")
	}
}

// Link e maquininha cobram o mesmo saldo: ao mesmo tempo, só um vence, e ninguém recebe erro 500 (deadlock).
func TestMPPointConcorrenciaComLink(t *testing.T) {
	e := montarPoint(t, "MP Point Corrida")
	e.ligarPoint(t)
	for i := range 6 {
		lanc := e.receber(t, nil)[0]
		var wg sync.WaitGroup
		var point, link int
		wg.Add(2)
		a := func() { defer wg.Done(); point = e.cobrar(lanc, mercadopago.TerminalFalso, uuid.NewString()).Status }
		b := func() { defer wg.Done(); link = e.linkStatus(lanc) }
		if i%2 == 0 {
			go a()
			go b()
		} else {
			go b()
			go a()
		}
		wg.Wait()
		if !(point == 201 && link == 409 || point == 409 && link == 201) {
			t.Fatalf("rodada %d: maquininha %d, link %d", i, point, link)
		}
		if point == 201 {
			e.agir(t, e.idAtual(t, lanc), "expirar", "")
		}
	}
}
