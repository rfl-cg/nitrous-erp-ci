package app_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/pressly/goose/v3"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/estoque/movimento"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/db/dbtest"
	"nitrous/api/internal/platform/eventos"
	"nitrous/api/migrations"
)

// W-01b: eventos por tempo (lancamento.vencendo/.vencido, certificado.vencendo e a varredura do estoque mínimo).
// RodarTempo roda com o pool nitrous_sys de verdade (a API sob teste); os dados são preparados e conferidos pelo superusuário.

type eventoTempoT struct {
	Agregado uuid.UUID
	Loja     *uuid.UUID
	Canal    string
	Carga    map[string]any
}

// eventosDe devolve, em ordem, os eventos do tipo gravados para a empresa.
func eventosDe(t *testing.T, h *harness, tenant uuid.UUID, tipo string) []eventoTempoT {
	t.Helper()
	rows, err := h.db.Sys.Query(context.Background(), `SELECT agregado_id, loja_id, canal, carga FROM eventos WHERE tenant_id = $1 AND tipo = $2 ORDER BY seq`, tenant, tipo)
	if err != nil {
		t.Fatal(err)
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (eventoTempoT, error) {
		var e eventoTempoT
		var raw []byte
		if err := r.Scan(&e.Agregado, &e.Loja, &e.Canal, &raw); err != nil {
			return e, err
		}
		return e, json.Unmarshal(raw, &e.Carga)
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// preparaTempo limpa eventos, marcas e o estado da rodada (cada teste usa empresas próprias, mas o banco é compartilhado).
func preparaTempo(t *testing.T, h *harness) {
	t.Helper()
	preparaEventos(t, h, nil)
	if _, err := h.db.Sys.Exec(context.Background(), `TRUNCATE evento_marcas, eventos_tempo`); err != nil {
		t.Fatal(err)
	}
}

// rodaTempo roda a varredura como se agora fosse o instante dado.
func rodaTempo(t *testing.T, h *harness, agora time.Time) eventos.ResultadoTempo {
	t.Helper()
	r, err := h.app.Eventos.RodarTempo(context.Background(), agora)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// novaRodada libera a empresa para rodar de novo no mesmo dia (prova que as marcas, e não só o «já rodei hoje», evitam a repetição).
func novaRodada(t *testing.T, h *harness) {
	t.Helper()
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE eventos_tempo SET ultima_rodada = NULL`); err != nil {
		t.Fatal(err)
	}
}

func dia(n int) string { return diaRelogio(n) }

// pagarEm cria uma conta a pagar pela API e leva o vencimento à data pedida direto no banco (a API barra datas antigas).
func pagarEm(t *testing.T, h *harness, c *client, fin finBase, desc, venc string) uuid.UUID {
	t.Helper()
	r := c.do("POST", "/v1/financeiro/contas-a-pagar", fin.pagar(map[string]any{"descricao": desc, "vencimento": dia(30)}))
	expect(t, r, 201)
	id := uuid.MustParse(r.M()["id"].(string))
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE lancamentos SET vencimento = $2::date WHERE id = $1`, id, venc); err != nil {
		t.Fatal(err)
	}
	return id
}

func tem(t *testing.T, got []eventoTempoT, agregado uuid.UUID) bool {
	t.Helper()
	for _, e := range got {
		if e.Agregado == agregado {
			return true
		}
	}
	return false
}

// Cada fato sai uma vez: a rodada repetida, a rodada simultânea de duas instâncias e o dia seguinte não duplicam.
func TestEventosTempoLancamentos(t *testing.T) {
	h := setup(t)
	c, email := h.empresa("Loja Tempo Lanc")
	tid := tenantDe(t, h, email)
	preparaTempo(t, h)
	fin := montarFin(t, c)

	emDois := pagarEm(t, h, c, fin, "Vence em dois dias", dia(2))
	hoje := pagarEm(t, h, c, fin, "Vence hoje", dia(0))
	longe := pagarEm(t, h, c, fin, "Vence em dez dias", dia(10))
	ontem := pagarEm(t, h, c, fin, "Venceu ontem", dia(-1))
	antiga := pagarEm(t, h, c, fin, "Venceu há dois meses", dia(-60))
	paga := pagarEm(t, h, c, fin, "Vencida e paga", dia(-2))
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE lancamentos SET valor_pago = valor WHERE id = $1`, paga); err != nil {
		t.Fatal(err)
	}
	cancelada := pagarEm(t, h, c, fin, "Vencida e cancelada", dia(-2))
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE lancamentos SET cancelado_em = now() WHERE id = $1`, cancelada); err != nil {
		t.Fatal(err)
	}

	// duas instâncias ao mesmo tempo: uma só publica
	var wg sync.WaitGroup
	agora := time.Now()
	for range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := h.app.Eventos.RodarTempo(context.Background(), agora); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()

	vendo, vencidos := eventosDe(t, h, tid, eventos.LancamentoVencendo), eventosDe(t, h, tid, eventos.LancamentoVencido)
	if len(vendo) != 2 || !tem(t, vendo, emDois) || !tem(t, vendo, hoje) || tem(t, vendo, longe) {
		t.Fatalf("vencendo (padrão 3 dias): %+v", vendo)
	}
	if len(vencidos) != 1 || !tem(t, vencidos, ontem) || tem(t, vencidos, antiga) || tem(t, vencidos, paga) || tem(t, vencidos, cancelada) {
		t.Fatalf("vencido (só a de ontem; a de dois meses, a paga e a cancelada não): %+v", vencidos)
	}
	for _, e := range vendo {
		if e.Agregado == emDois {
			if e.Carga["dias"] != float64(2) || e.Carga["tipo"] != "pagar" || e.Carga["vencimento"] != dia(2) || e.Carga["numero"] == nil || e.Loja == nil || e.Canal != "agendador" {
				t.Fatalf("carga do vencendo: %+v", e)
			}
		}
	}
	if vencidos[0].Carga["dias"] != float64(-1) {
		t.Fatalf("carga do vencido: %+v", vencidos[0])
	}

	// mesma rodada de novo (com e sem o «já rodei hoje»): nada novo
	rodaTempo(t, h, agora)
	novaRodada(t, h)
	if r := rodaTempo(t, h, agora); r.Vencendo != 0 || r.Vencido != 0 {
		t.Fatalf("a rodada repetida publicou de novo: %+v", r)
	}
	if n := len(eventosDe(t, h, tid, eventos.LancamentoVencendo)) + len(eventosDe(t, h, tid, eventos.LancamentoVencido)); n != 3 {
		t.Fatalf("eventos depois de repetir a rodada: %d", n)
	}

	// dia seguinte: nada novo para quem já foi avisado; a que vence em 10 dias entra quando faltarem 3 (dia 7) e a de dois dias vence depois do dia 2
	rodaTempo(t, h, agora.AddDate(0, 0, 1))
	if n := len(eventosDe(t, h, tid, eventos.LancamentoVencendo)); n != 2 {
		t.Fatalf("o dia seguinte repetiu o vencendo: %d", n)
	}
	// no dia seguinte a conta «de hoje» já venceu (1 vencido novo); no terceiro dia, a «de dois dias» (mais 1)
	if r := rodaTempo(t, h, agora.AddDate(0, 0, 3)); r.Vencido != 1 {
		t.Fatalf("depois de 3 dias: %+v", r)
	}
	vencidos = eventosDe(t, h, tid, eventos.LancamentoVencido)
	if len(vencidos) != 3 || !tem(t, vencidos, emDois) || !tem(t, vencidos, hoje) {
		t.Fatalf("vencido de quem passou do prazo: %+v", vencidos)
	}
	rodaTempo(t, h, agora.AddDate(0, 0, 8))
	if !tem(t, eventosDe(t, h, tid, eventos.LancamentoVencendo), longe) {
		t.Fatal("a conta de dez dias deveria avisar quando faltassem 3")
	}
}

// A antecedência é por empresa e a rotina pode ser desligada.
func TestEventosTempoConfig(t *testing.T) {
	h := setup(t)
	c, email := h.empresa("Loja Tempo Config")
	tid := tenantDe(t, h, email)
	preparaTempo(t, h)
	fin := montarFin(t, c)
	longe := pagarEm(t, h, c, fin, "Vence em oito dias", dia(8))

	// empresa que desligou: nada sai, mas o dia conta como feito
	if _, err := h.db.Sys.Exec(context.Background(), `INSERT INTO eventos_tempo (tenant_id, ativo) VALUES ($1, false)`, tid); err != nil {
		t.Fatal(err)
	}
	rodaTempo(t, h, time.Now())
	if n := len(eventosDe(t, h, tid, eventos.LancamentoVencendo)); n != 0 {
		t.Fatalf("empresa desligada publicou %d", n)
	}
	if n := contar(t, h, `SELECT count(*) FROM eventos_tempo WHERE tenant_id = $1 AND ultima_rodada = $2::date`, tid, br.Hoje()); n != 1 {
		t.Fatalf("a rodada do dia não foi registrada: %d", n)
	}

	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE eventos_tempo SET ativo = true, antecedencia_dias = 10, ultima_rodada = NULL WHERE tenant_id = $1`, tid); err != nil {
		t.Fatal(err)
	}
	rodaTempo(t, h, time.Now())
	if got := eventosDe(t, h, tid, eventos.LancamentoVencendo); len(got) != 1 || !tem(t, got, longe) || got[0].Carga["dias"] != float64(8) {
		t.Fatalf("antecedência de 10 dias: %+v", got)
	}
}

// O «hoje» é o de Brasília: às 23h30 de Brasília o servidor já está no dia seguinte (UTC), e o vencimento ainda é hoje.
func TestEventosTempoFusoHorario(t *testing.T) {
	h := setup(t)
	c, email := h.empresa("Loja Tempo Fuso")
	tid := tenantDe(t, h, email)
	preparaTempo(t, h)
	fin := montarFin(t, c)
	l := pagarEm(t, h, c, fin, "Vence em 10/03", "2027-03-10")

	antes := time.Date(2027, 3, 11, 2, 30, 0, 0, time.UTC) // 23h30 de 10/03 em Brasília
	if br.DataEm(antes) != "2027-03-10" {
		t.Fatalf("premissa do teste: %s", br.DataEm(antes))
	}
	rodaTempo(t, h, antes)
	vendo, vencidos := eventosDe(t, h, tid, eventos.LancamentoVencendo), eventosDe(t, h, tid, eventos.LancamentoVencido)
	if len(vendo) != 1 || !tem(t, vendo, l) || vendo[0].Carga["dias"] != float64(0) || len(vencidos) != 0 {
		t.Fatalf("23h30 de Brasília: vencendo=%+v vencido=%+v", vendo, vencidos)
	}

	// mesmo dia de Brasília, depois de a empresa já ter rodado: nada
	if r := rodaTempo(t, h, antes.Add(20*time.Minute)); r.Empresas != 0 {
		t.Fatalf("a empresa rodou duas vezes no mesmo dia de Brasília: %+v", r)
	}

	depois := time.Date(2027, 3, 11, 3, 30, 0, 0, time.UTC) // 00h30 de 11/03 em Brasília
	if r := rodaTempo(t, h, depois); r.Empresas != 1 || r.Vencido != 1 || r.Vencendo != 0 {
		t.Fatalf("00h30 de Brasília: %+v", r)
	}
	vencidos = eventosDe(t, h, tid, eventos.LancamentoVencido)
	if len(vencidos) != 1 || vencidos[0].Carga["dias"] != float64(-1) {
		t.Fatalf("vencido na virada: %+v", vencidos)
	}
}

func tenantPorNome(t *testing.T, h *harness, nome string) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT id FROM tenants WHERE nome = $1`, nome).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

// Certificado A1: um evento por limiar (30, 15, 7 e 1 dia) e por certificado; quem entra já abaixo de vários limiares recebe só o menor.
func TestEventosTempoCertificado(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	x := novoCenarioLojas(t, h, "Loja Tempo Cert")
	tid := tenantPorNome(t, h, "Loja Tempo Cert")
	preparaTempo(t, h)
	r := x.admin.do("POST", "/v1/lojas", map[string]any{"nome": "Filial C", "cnpj": "11444777000161"})
	expect(t, r, 201)
	lojaC := r.M()["id"].(string)

	cert := func(loja string, dias int) {
		t.Helper()
		// meio-dia em Brasília: o dia do vencimento não depende da hora em que o teste roda
		_, err := h.db.Sys.Exec(ctx, `INSERT INTO fiscal_certificados (tenant_id, loja_id, titular, valido_de, valido_ate, impressao, pfx_cifrado, senha_cifrada)
			SELECT tenant_id, id, 'Titular Teste', now() - interval '300 days', (($2::date + $3::int)::timestamp + interval '12 hours') AT TIME ZONE 'America/Sao_Paulo',
			       'imp-' || id::text, '\x00', '\x00' FROM lojas WHERE id = $1`, loja, dia(0), dias)
		if err != nil {
			t.Fatal(err)
		}
	}
	cert(x.lojaA, 5)  // entra já abaixo dos limiares 30, 15 e 7: só o de 7
	cert(x.lojaB, 20) // limiar 30
	cert(lojaC, 40)   // fora da janela
	a, b := uuid.MustParse(x.lojaA), uuid.MustParse(x.lojaB)

	agora := time.Now()
	if r := rodaTempo(t, h, agora); r.Certificado != 2 {
		t.Fatalf("primeira rodada: %+v", r)
	}
	got := eventosDe(t, h, tid, eventos.CertificadoVencendo)
	if len(got) != 2 || !tem(t, got, a) || !tem(t, got, b) || tem(t, got, uuid.MustParse(lojaC)) {
		t.Fatalf("certificados avisados: %+v", got)
	}
	for _, e := range got {
		want := map[uuid.UUID]float64{a: 5, b: 20}[e.Agregado]
		if e.Carga["dias"] != want || e.Carga["loja_id"] != e.Agregado.String() || e.Carga["valido_ate"] == nil || e.Loja == nil || *e.Loja != e.Agregado {
			t.Fatalf("carga do certificado: %+v", e)
		}
	}
	novaRodada(t, h)
	rodaTempo(t, h, agora)
	rodaTempo(t, h, agora.AddDate(0, 0, 1)) // faltam 4 e 19 dias: mesmos limiares
	rodaTempo(t, h, agora.AddDate(0, 0, 2))
	if n := len(eventosDe(t, h, tid, eventos.CertificadoVencendo)); n != 2 {
		t.Fatalf("rodadas repetidas publicaram de novo: %d", n)
	}
	rodaTempo(t, h, agora.AddDate(0, 0, 4)) // A: falta 1 dia (limiar 1); B: faltam 16 (limiar 30, já avisado)
	rodaTempo(t, h, agora.AddDate(0, 0, 5)) // A: faltam 0 (limiar 1, já avisado); B: faltam 15 (limiar 15)
	got = eventosDe(t, h, tid, eventos.CertificadoVencendo)
	var dias []float64
	for _, e := range got {
		dias = append(dias, e.Carga["dias"].(float64))
	}
	if fmt.Sprint(dias) != "[5 20 1 15]" {
		t.Fatalf("dias de cada evento ao longo do tempo: %v", dias)
	}
	rodaTempo(t, h, agora.AddDate(0, 0, 6)) // A já venceu: não é mais «vencendo»
	if n := len(eventosDe(t, h, tid, eventos.CertificadoVencendo)); n != 4 {
		t.Fatalf("certificado vencido voltou a avisar: %d", n)
	}
}

// Estoque mínimo: a varredura pega o que o cruzamento ao vivo não pega, sem repetir o que ele já avisou,
// e avisa de novo só num novo episódio (o saldo voltou ao mínimo e caiu outra vez).
func TestEventosTempoEstoqueMinimo(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	c, email := h.empresa("Loja Tempo Estoque")
	tid := tenantDe(t, h, email)
	preparaTempo(t, h)
	b := carregarBase(t, c)
	novo := func(nome, atual string) uuid.UUID {
		r := c.do("POST", "/v1/produtos", produto(b, nome, map[string]any{"lojas": []map[string]any{{"loja_id": b.loja, "minimo": "5", "maximo": "100", "atual": atual}}}))
		expect(t, r, 201)
		return uuid.MustParse(r.M()["id"].(string))
	}
	p1, p2, ok := novo("Tempo Item 1", "1"), novo("Tempo Item 2", "10"), novo("Tempo Item 3", "50")
	// O caminho real publica antes da primeira varredura. O alerta já tem vários dias.
	expect(t, c.do("POST", "/v1/ajustes-estoque", map[string]any{"tipo": "saida", "itens": []map[string]any{
		{"item_id": p2, "quantidade": "8"},
	}}), 201)
	if _, err := h.db.Sys.Exec(ctx, `UPDATE eventos SET ocorrido_em = now() - interval '5 days'
		WHERE agregado_id = $1 AND tipo = $2`, p2, eventos.EstoqueAbaixoDoMinimo); err != nil {
		t.Fatal(err)
	}

	if r := rodaTempo(t, h, time.Now()); r.EstoqueMinimo != 1 {
		t.Fatalf("a varredura deveria publicar só o item 1: %+v", r)
	}
	got := eventosDe(t, h, tid, eventos.EstoqueAbaixoDoMinimo)
	if len(got) != 2 || !tem(t, got, p1) || !tem(t, got, p2) || tem(t, got, ok) {
		t.Fatalf("eventos de estoque: %+v", got)
	}
	for _, e := range got {
		if e.Agregado == p1 && (e.Carga["loja_id"] != b.loja || e.Carga["minimo"] == nil || e.Canal != "agendador") {
			t.Fatalf("carga da varredura: %+v", e)
		}
	}
	novaRodada(t, h)
	if r := rodaTempo(t, h, time.Now()); r.EstoqueMinimo != 0 {
		t.Fatalf("a segunda rodada repetiu o aviso: %+v", r)
	}

	// o saldo volta ao mínimo (a marca sai) e cai outra vez: novo episódio, novo aviso
	if _, err := h.db.Sys.Exec(ctx, `UPDATE item_lojas SET atual = 10 WHERE item_id = $1`, p1); err != nil {
		t.Fatal(err)
	}
	novaRodada(t, h)
	rodaTempo(t, h, time.Now())
	if n := contar(t, h, `SELECT count(*) FROM evento_marcas WHERE tenant_id = $1 AND chave LIKE $2`, tid, "estoque.abaixo_do_minimo:"+p1.String()+":%"); n != 0 {
		t.Fatalf("a marca do item recuperado ficou: %d", n)
	}
	if _, err := h.db.Sys.Exec(ctx, `UPDATE item_lojas SET atual = 2 WHERE item_id = $1`, p1); err != nil {
		t.Fatal(err)
	}
	novaRodada(t, h)
	if r := rodaTempo(t, h, time.Now()); r.EstoqueMinimo != 1 {
		t.Fatalf("novo episódio não avisou: %+v", r)
	}
	if n := len(eventosDe(t, h, tid, eventos.EstoqueAbaixoDoMinimo)); n != 3 {
		t.Fatalf("eventos de estoque no fim: %d", n)
	}

	// A queda do mínimo encerra o episódio mesmo sem varredura. Subir o mínimo abre outro.
	txEmpresa(t, h, tid, true, func(ctx context.Context, tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `UPDATE item_lojas SET minimo = 1 WHERE item_id = $1`, p1); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `UPDATE item_lojas SET minimo = 5 WHERE item_id = $1`, p1)
		return err
	})
	novaRodada(t, h)
	if r := rodaTempo(t, h, time.Now()); r.EstoqueMinimo != 1 {
		t.Fatalf("mudança de mínimo entre varreduras: %+v", r)
	}

	// Uma entrada recupera o estoque e a próxima saída avisa ao vivo; a varredura não repete.
	for _, tipo := range []string{"entrada", "saida"} {
		expect(t, c.do("POST", "/v1/ajustes-estoque", map[string]any{"tipo": tipo, "itens": []map[string]any{
			{"item_id": p1, "quantidade": "8"},
		}}), 201)
	}
	novaRodada(t, h)
	if r := rodaTempo(t, h, time.Now()); r.EstoqueMinimo != 0 {
		t.Fatalf("repetiu o novo aviso ao vivo: %+v", r)
	}
	if n := len(eventosDe(t, h, tid, eventos.EstoqueAbaixoDoMinimo)); n != 5 {
		t.Fatalf("eventos de estoque depois do novo cruzamento: %d", n)
	}
}

// A varredura da empresa A nunca enxerga nem grava na B; as tabelas novas seguem o RLS e o nitrous_sys só vê o mínimo.
func TestIsolamentoEventosTempo(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	a, _ := h.empresa("Tempo Iso A")
	bc, _ := h.empresa("Tempo Iso B")
	tA, tB := tenantPorNome(t, h, "Tempo Iso A"), tenantPorNome(t, h, "Tempo Iso B")
	preparaTempo(t, h)
	lA := pagarEm(t, h, a, montarFin(t, a), "Conta da A", dia(1))
	lB := pagarEm(t, h, bc, montarFin(t, bc), "Conta da B", dia(1))
	// a empresa B pediu para não receber nada por tempo
	if _, err := h.db.Sys.Exec(ctx, `INSERT INTO eventos_tempo (tenant_id, ativo) VALUES ($1, false)`, tB); err != nil {
		t.Fatal(err)
	}

	rodaTempo(t, h, time.Now())
	if got := eventosDe(t, h, tA, eventos.LancamentoVencendo); len(got) != 1 || !tem(t, got, lA) {
		t.Fatalf("A: %+v", got)
	}
	if got := eventosDe(t, h, tB, eventos.LancamentoVencendo); len(got) != 0 {
		t.Fatalf("B desligou e recebeu: %+v", got)
	}
	// agora a B liga: só os fatos dela saem, com marcas só dela
	if _, err := h.db.Sys.Exec(ctx, `UPDATE eventos_tempo SET ativo = true, ultima_rodada = NULL WHERE tenant_id = $1`, tB); err != nil {
		t.Fatal(err)
	}
	rodaTempo(t, h, time.Now())
	if got := eventosDe(t, h, tB, eventos.LancamentoVencendo); len(got) != 1 || !tem(t, got, lB) || tem(t, got, lA) {
		t.Fatalf("B: %+v", got)
	}
	if n := contar(t, h, `SELECT count(*) FROM eventos WHERE tipo = 'lancamento.vencendo'`); n != 2 {
		t.Fatalf("total de eventos: %d", n)
	}
	for _, tabela := range []string{"evento_marcas", "eventos_tempo"} {
		txEmpresa(t, h, tB, false, func(ctx context.Context, tx pgx.Tx) error {
			var outras int
			if err := tx.QueryRow(ctx, `SELECT count(*) FROM `+tabela+` WHERE tenant_id <> app_tenant()`).Scan(&outras); err != nil {
				return err
			}
			if outras != 0 {
				return fmt.Errorf("a empresa B enxerga %d linha(s) de %s de outra empresa", outras, tabela)
			}
			return nil
		})
	}
	// a empresa B não grava marca em nome da A
	txEmpresa(t, h, tB, false, func(ctx context.Context, tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO evento_marcas (tenant_id, chave) VALUES ($1, 'intruso')`, tA); err == nil {
			return fmt.Errorf("B gravou marca na empresa A")
		}
		return nil
	})

	// papel nitrous_sys de verdade: lista as empresas e o dia da rodada, e só isso
	sys, err := pgx.Connect(ctx, dbtest.Ambiente().Sys)
	if err != nil {
		t.Fatal(err)
	}
	defer sys.Close(ctx)
	var n int
	if err := sys.QueryRow(ctx, `SELECT count(*) FROM tenants t JOIN eventos_tempo e ON e.tenant_id = t.id`).Scan(&n); err != nil || n != 2 {
		t.Fatalf("nitrous_sys deveria listar as empresas e o dia da rodada: n=%d err=%v", n, err)
	}
	for _, sql := range []string{`SELECT nome FROM tenants`, `SELECT antecedencia_dias FROM eventos_tempo`, `SELECT * FROM evento_marcas`,
		`INSERT INTO evento_marcas (tenant_id, chave) VALUES ('` + tA.String() + `', 'x')`, `UPDATE eventos_tempo SET ativo = false`, `DELETE FROM evento_marcas`} {
		if _, err := sys.Exec(ctx, sql); err == nil {
			t.Fatalf("nitrous_sys não deveria poder: %s", sql)
		}
	}
}

func TestEventosTempoVencimentoAntecedencia300Dias(t *testing.T) {
	h := setup(t)
	c, email := h.empresa("Loja Tempo Antecedência")
	tid := tenantDe(t, h, email)
	preparaTempo(t, h)
	agora := time.Now()
	l := pagarEm(t, h, c, montarFin(t, c), "Prazo longo", br.DataEm(agora.AddDate(0, 0, 300)))
	if _, err := h.db.Sys.Exec(context.Background(), `INSERT INTO eventos_tempo (tenant_id, antecedencia_dias) VALUES ($1, 300)`, tid); err != nil {
		t.Fatal(err)
	}
	rodaTempo(t, h, agora)
	rodaTempo(t, h, agora.AddDate(0, 0, 299))
	rodaTempo(t, h, agora.AddDate(0, 0, 300))
	if got := eventosDe(t, h, tid, eventos.LancamentoVencendo); len(got) != 1 || !tem(t, got, l) {
		t.Fatalf("vencimento avisado mais de uma vez em 300 dias: %+v", got)
	}
}

func TestEventosTempoLotesNaVirada(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	c, email := h.empresa("Loja Tempo Lotes")
	tid := tenantDe(t, h, email)
	outra, emailOutra := h.empresa("Loja Tempo Fila")
	tidOutra := tenantDe(t, h, emailOutra)
	preparaTempo(t, h)
	// 23h59 de Brasília. Amanhã as contas e os certificados abaixo saem das janelas originais.
	antes := time.Date(2027, 3, 11, 2, 59, 0, 0, time.UTC)
	d := br.DataEm(antes)
	fin := montarFin(t, c)
	modelo := pagarEm(t, h, c, fin, "Vence hoje", d)
	intermediaria := pagarEm(t, h, c, fin, "Vence no dia intermediário", br.DataEm(antes.AddDate(0, 0, 1)))
	if _, err := h.db.Sys.Exec(ctx, `INSERT INTO eventos_tempo (tenant_id, antecedencia_dias) VALUES ($1, 0)`, tid); err != nil {
		t.Fatal(err)
	}
	pagarEm(t, h, outra, montarFin(t, outra), "Outra empresa", d)
	if _, err := h.db.Sys.Exec(ctx, `INSERT INTO lancamentos
		(id, tenant_id, loja_id, numero, tipo, descricao, competencia, vencimento, valor, plano_conta_id, forma_pagamento_id, conta_bancaria_id, situacao_id)
		SELECT gen_random_uuid(), tenant_id, loja_id, numero + 1000 + n, tipo, descricao, competencia,
			vencimento - CASE WHEN n <= 100 THEN 0 ELSE 30 END, valor, plano_conta_id, forma_pagamento_id, conta_bancaria_id, situacao_id
		FROM lancamentos CROSS JOIN generate_series(1, 201) n WHERE id = $1`, modelo); err != nil {
		t.Fatal(err)
	}
	if _, err := h.db.Sys.Exec(ctx, `WITH novas AS (
		INSERT INTO lojas (id, tenant_id, nome)
		SELECT gen_random_uuid(), $1, 'Filial ' || n FROM generate_series(1, 101) n RETURNING id, tenant_id
	)
	INSERT INTO fiscal_certificados (tenant_id, loja_id, titular, valido_de, valido_ate, impressao, pfx_cifrado, senha_cifrada)
	SELECT tenant_id, id, 'Titular Teste', $2::date - interval '300 days', $2::date + interval '15 hours',
		id::text, '\x00', '\x00' FROM novas`, tid, d); err != nil {
		t.Fatal(err)
	}

	rodaTempo(t, h, antes)
	for _, tipo := range []string{eventos.LancamentoVencendo, eventos.LancamentoVencido, eventos.CertificadoVencendo} {
		if got := eventosDe(t, h, tid, tipo); len(got) != 100 {
			t.Fatalf("primeiro lote de %s: %d eventos", tipo, len(got))
		}
	}
	if got := eventosDe(t, h, tidOutra, eventos.LancamentoVencendo); len(got) != 1 {
		t.Fatalf("a empresa com fila impediu o processamento da outra: %d", len(got))
	}
	if n := contar(t, h, `SELECT count(*) FROM eventos_tempo WHERE tenant_id = $1
		AND ultima_rodada IS NULL AND $2::date = ANY(dias_pendentes)`, tid, d); n != 1 {
		t.Fatal("marcou rodada completa com fatos pendentes")
	}

	depois := antes.AddDate(0, 0, 1).Add(2 * time.Minute)
	// Novo despachante, como após reinício, com o mesmo banco e estado pendente.
	r, err := eventos.NovoDespachante(h.api, h.app.Eventos.Cfg).RodarTempo(ctx, depois)
	if err != nil {
		t.Fatal(err)
	}
	// Retoma a janela anterior e também roda os dias recém-agendados.
	if r.Vencendo != 2 || r.Vencido != 104 || r.Certificado != 1 {
		t.Fatalf("continuação na virada: %+v", r)
	}
	for _, caso := range []struct {
		tipo  string
		total int
	}{{eventos.LancamentoVencendo, 102}, {eventos.LancamentoVencido, 203}, {eventos.CertificadoVencendo, 101}} {
		if got := eventosDe(t, h, tid, caso.tipo); len(got) != caso.total {
			t.Fatalf("fila de %s depois da virada: %d eventos", caso.tipo, len(got))
		}
	}
	if n := contar(t, h, `SELECT count(*) FROM eventos_tempo WHERE tenant_id = $1
		AND NOT ($2::date = ANY(dias_pendentes))`, tid, d); n != 1 {
		t.Fatal("não marcou a janela anterior depois de esgotar a fila")
	}
	if n := contar(t, h, `SELECT count(*) FROM eventos a JOIN eventos b
    ON a.tenant_id = b.tenant_id AND a.agregado_id = b.agregado_id AND a.seq < b.seq
    WHERE a.agregado_id = $1 AND a.tipo = 'lancamento.vencendo' AND b.tipo = 'lancamento.vencido'`, intermediaria); n != 1 {
		t.Fatal("a conta do dia intermediário não teve vencendo antes de vencido")
	}

}

func TestEventosTempoEstoqueAjusteConcorrente(t *testing.T) {
	h := setup(t)
	c, email := h.empresa("Loja Tempo Ajuste")
	tid := tenantDe(t, h, email)
	preparaTempo(t, h)
	b := carregarBase(t, c)
	novo := func(nome string) uuid.UUID {
		r := c.do("POST", "/v1/produtos", produto(b, nome, map[string]any{"lojas": []map[string]any{{"loja_id": b.loja, "minimo": "10", "atual": "2"}}}))
		expect(t, r, 201)
		return uuid.MustParse(r.M()["id"].(string))
	}
	primeiro, segundo := novo("Item A"), novo("Item B")
	if primeiro.String() > segundo.String() {
		primeiro, segundo = segundo, primeiro
	}
	ctx := authctx.With(context.Background(), authctx.Principal{TenantID: tid, TodasLojas: true})
	agora := time.Now()
	err := h.api.Tx(ctx, func(tx pgx.Tx) error {
		mov := movimento.Mov{LojaID: uuid.MustParse(b.loja), ItemID: segundo, Tipo: movimento.Entrada,
			Qtd: decimal.NewFromInt(1), Origem: "ajuste"}
		if _, err := movimento.Aplicar(ctx, tx, mov); err != nil {
			return err
		}
		// O ajuste segura o item de maior id e ainda precisa do menor. A
		// varredura deve avistar apenas o menor e deixar o maior pendente.
		r, err := h.app.Eventos.RodarTempo(ctx, agora)
		if err != nil || r.EstoqueMinimo != 1 {
			return fmt.Errorf("varredura durante ajuste: %+v, %v", r, err)
		}
		mov.ItemID = primeiro
		_, err = movimento.Aplicar(ctx, tx, mov)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if r := rodaTempo(t, h, agora); r.EstoqueMinimo != 1 {
		t.Fatalf("a varredura não retomou o registro pulado: %+v", r)
	}
	got := eventosDe(t, h, tid, eventos.EstoqueAbaixoDoMinimo)
	if len(got) != 2 || got[0].Agregado != primeiro || got[1].Agregado != segundo {
		t.Fatalf("avisos de estoque: %+v", got)
	}
}

func TestEventosTempoEstoqueMinimoHistorico(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	c, email := h.empresa("Loja Tempo Histórico")
	tid := tenantDe(t, h, email)
	preparaTempo(t, h)
	b := carregarBase(t, c)
	r := c.do("POST", "/v1/produtos", produto(b, "Item histórico", map[string]any{"lojas": []map[string]any{{"loja_id": b.loja, "minimo": "10", "atual": "12"}}}))
	expect(t, r, 201)
	id := uuid.MustParse(r.M()["id"].(string))
	for _, quantidade := range []string{"4", "2", "4"} {
		expect(t, c.do("POST", "/v1/ajustes-estoque", map[string]any{"tipo": "saida", "itens": []map[string]any{
			{"item_id": id, "quantidade": quantidade},
		}}), 201)
	}
	// Simula o alerta do W-01, antes da existência de marcas. O saldo 6
	// veio depois do alerta, mas ainda estava abaixo do mínimo original.
	for _, sql := range []string{
		`DELETE FROM evento_marcas WHERE chave = evento_chave_minimo($1, $2)`,
		`UPDATE item_lojas SET minimo = 5 WHERE item_id = $1 AND loja_id = $2`,
	} {
		if _, err := h.db.Sys.Exec(ctx, sql, id, b.loja); err != nil {
			t.Fatal(err)
		}
	}
	if r := rodaTempo(t, h, time.Now()); r.EstoqueMinimo != 0 {
		t.Fatalf("mínimo menor gerou um aviso duplicado: %+v", r)
	}
	if n := contar(t, h, `SELECT count(*) FROM evento_marcas WHERE tenant_id = $1 AND chave = evento_chave_minimo($2, $3)`, tid, id, b.loja); n != 1 {
		t.Fatal("a primeira varredura não importou a marca")
	}
}

func TestEventosTempoLancamentoBaixaConcorrente(t *testing.T) {
	h := setup(t)
	c, email := h.empresa("Loja Tempo Baixa")
	tid := tenantDe(t, h, email)
	preparaTempo(t, h)
	fin := montarFin(t, c)
	id := pagarEm(t, h, c, fin, "Baixa concorrente", dia(0))
	travada := pagarEm(t, h, c, fin, "Conta ainda aberta", dia(0))
	livre := pagarEm(t, h, c, fin, "Conta livre", dia(1))
	agora := time.Now()
	txEmpresa(t, h, tid, true, func(ctx context.Context, tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `UPDATE lancamentos SET valor_pago = valor WHERE id = $1`, id); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `SELECT id FROM lancamentos WHERE id = $1 FOR UPDATE`, travada); err != nil {
			return err
		}
		r, err := h.app.Eventos.RodarTempo(ctx, agora)
		if err != nil || r.Vencendo != 1 {
			return fmt.Errorf("a varredura deveria pular as contas travadas e avisar a livre: %+v, %v", r, err)
		}
		return nil
	})
	if n := contar(t, h, `SELECT count(*) FROM eventos_tempo WHERE tenant_id = $1 AND cardinality(dias_pendentes) > 0`, tid); n != 1 {
		t.Fatal("a conta travada ficou fora da retomada")
	}
	if r := rodaTempo(t, h, agora); r.Vencendo != 1 {
		t.Fatalf("a varredura não retomou a conta em aberto: %+v", r)
	}
	if got := eventosDe(t, h, tid, eventos.LancamentoVencendo); len(got) != 2 || got[0].Agregado != livre || got[1].Agregado != travada {
		t.Fatalf("avisos durante e depois da baixa: %+v", got)
	}
}

func TestEventosTempoPrefixoTravado(t *testing.T) {
	h := setup(t)
	c, email := h.empresa("Loja Tempo Prefixo")
	tid := tenantDe(t, h, email)
	preparaTempo(t, h)
	agora := time.Now()
	hoje := br.DataEm(agora)
	fin := montarFin(t, c)
	modelo := pagarEm(t, h, c, fin, "Vence hoje", hoje)
	duplicaLancamentos(t, h, modelo, 99, 1000)
	livre := pagarEm(t, h, c, fin, "Vence amanhã", br.DataEm(agora.AddDate(0, 0, 1)))

	var prefixo []uuid.UUID
	txEmpresa(t, h, tid, true, func(ctx context.Context, tx pgx.Tx) error {
		ctx, cancelar := context.WithTimeout(ctx, 10*time.Second)
		defer cancelar()
		rows, err := tx.Query(ctx, `SELECT id FROM lancamentos WHERE vencimento = $1::date ORDER BY id FOR UPDATE`, hoje)
		if err != nil {
			return err
		}
		prefixo, err = pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
		if err != nil {
			return err
		}
		if len(prefixo) != 100 {
			return fmt.Errorf("prefixo travado: %d contas", len(prefixo))
		}
		r, err := h.app.Eventos.RodarTempo(ctx, agora)
		if err != nil || r.Vencendo != 1 {
			return fmt.Errorf("a conta 101 deveria publicar com o prefixo travado: %+v, %v", r, err)
		}
		got := eventosDe(t, h, tid, eventos.LancamentoVencendo)
		if len(got) != 1 || got[0].Agregado != livre {
			return fmt.Errorf("avisos com o prefixo travado: %+v", got)
		}
		if n := contar(t, h, `SELECT count(*) FROM eventos_tempo WHERE tenant_id = $1
			AND $2::date = ANY(dias_pendentes)`, tid, hoje); n != 1 {
			return fmt.Errorf("a data saiu da fila com o prefixo travado")
		}
		return nil
	})

	if r := rodaTempo(t, h, agora); r.Vencendo != len(prefixo) {
		t.Fatalf("retomada após liberar o prefixo: %+v", r)
	}
	got := eventosDe(t, h, tid, eventos.LancamentoVencendo)
	if len(got) != 101 {
		t.Fatalf("avisos após a retomada: %d", len(got))
	}
	for i, id := range prefixo {
		if got[i+1].Agregado != id {
			t.Fatalf("aviso %d fora de ordem: %s, esperado %s", i+2, got[i+1].Agregado, id)
		}
	}
	rodaTempo(t, h, agora)
	if r := rodaTempo(t, h, agora); r.Empresas != 0 || r.Vencendo != 0 {
		t.Fatalf("a data concluída voltou à fila: %+v", r)
	}
}

func TestEventosTempoTravaDeUmaEmpresa(t *testing.T) {
	for _, caso := range []struct {
		nome string
		sql  string
	}{
		{"advisory", `SELECT pg_advisory_xact_lock(hashtextextended(app_tenant()::text, 614))`},
		{"fila", `SELECT tenant_id FROM eventos_tempo WHERE tenant_id = app_tenant() FOR UPDATE`},
	} {
		t.Run(caso.nome, func(t *testing.T) {
			h := setup(t)
			primeira, email1 := h.empresa("Loja Tempo Primeira")
			segunda, email2 := h.empresa("Loja Tempo Segunda")
			id1, id2 := tenantDe(t, h, email1), tenantDe(t, h, email2)
			if id1.String() > id2.String() {
				primeira, segunda = segunda, primeira
				id1, id2 = id2, id1
			}
			preparaTempo(t, h)
			agora := time.Now()
			hoje := br.DataEm(agora)
			ontem := br.DataEm(agora.AddDate(0, 0, -1))
			conta1 := pagarEm(t, h, primeira, montarFin(t, primeira), "Empresa travada", ontem)
			conta2 := pagarEm(t, h, segunda, montarFin(t, segunda), "Empresa livre", hoje)
			if _, err := h.db.Sys.Exec(context.Background(), `INSERT INTO eventos_tempo (tenant_id, ultima_rodada, dias_pendentes)
				VALUES ($1, $2::date, ARRAY[$3::date])`, id1, hoje, ontem); err != nil {
				t.Fatal(err)
			}

			txEmpresa(t, h, id1, true, func(ctx context.Context, tx pgx.Tx) error {
				if _, err := tx.Exec(ctx, caso.sql); err != nil {
					return err
				}
				ctx, cancelar := context.WithTimeout(ctx, 5*time.Second)
				defer cancelar()
				r, err := h.app.Eventos.RodarTempo(ctx, agora)
				// ROB-23: o estouro do lock_timeout (55P03) chega como 503 «servidor demorou demais» (apperr.KindUnavailable)
				var pg *pgconn.PgError
				esperaEstourou := errors.As(err, &pg) && pg.Code == "55P03"
				if e, ok := apperr.As(err); ok && e.Kind == apperr.KindUnavailable {
					esperaEstourou = true
				}
				if !esperaEstourou || r.Vencendo != 1 {
					return fmt.Errorf("a trava da primeira empresa deveria expirar e liberar a passagem da segunda: %+v, %v", r, err)
				}
				if got := eventosDe(t, h, id2, eventos.LancamentoVencendo); len(got) != 1 || got[0].Agregado != conta2 {
					return fmt.Errorf("avisos da segunda empresa antes de liberar a trava: %+v", got)
				}
				if got := eventosDe(t, h, id1, eventos.LancamentoVencendo); len(got) != 0 {
					return fmt.Errorf("avisos da primeira empresa sob trava: %+v", got)
				}
				ctxCurto, cancelarCurto := context.WithTimeout(ctx, 100*time.Millisecond)
				defer cancelarCurto()
				if _, err := h.app.Eventos.RodarTempo(ctxCurto, agora); !errors.Is(err, context.DeadlineExceeded) {
					return fmt.Errorf("a rodada deveria respeitar o prazo do chamador: %v", err)
				}
				return nil
			})

			if r := rodaTempo(t, h, agora); r.Vencendo != 1 {
				t.Fatalf("retomada da primeira empresa: %+v", r)
			}
			if got := eventosDe(t, h, id1, eventos.LancamentoVencendo); len(got) != 1 || got[0].Agregado != conta1 {
				t.Fatalf("avisos da primeira empresa após liberar a trava: %+v", got)
			}
		})
	}
}

// duplicaLancamentos cria contas abertas a partir de um lançamento de teste.
func duplicaLancamentos(t *testing.T, h *harness, modelo uuid.UUID, quantidade int, deslocamento int) {
	t.Helper()
	if _, err := h.db.Sys.Exec(context.Background(), `INSERT INTO lancamentos
		(id, tenant_id, loja_id, numero, tipo, descricao, competencia, vencimento, valor, plano_conta_id, forma_pagamento_id, conta_bancaria_id, situacao_id)
		SELECT gen_random_uuid(), tenant_id, loja_id, numero + $3::int + n, tipo, descricao, competencia, vencimento,
			valor, plano_conta_id, forma_pagamento_id, conta_bancaria_id, situacao_id
		FROM lancamentos CROSS JOIN generate_series(1, $2::int) n WHERE id = $1`, modelo, quantidade, deslocamento); err != nil {
		t.Fatal(err)
	}
}

func TestEventosTempoReagendaAntesDoLoteAnterior(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	c, email := h.empresa("Loja Tempo Reagenda")
	tid := tenantDe(t, h, email)
	preparaTempo(t, h)
	fin := montarFin(t, c)
	agora := time.Now()
	modelo := pagarEm(t, h, c, fin, "Vence amanhã", br.DataEm(agora.AddDate(0, 0, 1)))
	reagendada := pagarEm(t, h, c, fin, "Fora da janela", br.DataEm(agora.AddDate(0, 0, 4)))
	duplicaLancamentos(t, h, modelo, 100, 1000)
	if r := rodaTempo(t, h, agora); r.Vencendo != 100 {
		t.Fatalf("primeiro lote: %+v", r)
	}
	if _, err := h.db.Sys.Exec(ctx, `UPDATE lancamentos SET vencimento = $2::date WHERE id = $1`, reagendada, br.DataEm(agora)); err != nil {
		t.Fatal(err)
	}
	if r := rodaTempo(t, h, agora); r.Vencendo != 2 {
		t.Fatalf("segundo lote: %+v", r)
	}
	if got := eventosDe(t, h, tid, eventos.LancamentoVencendo); len(got) != 102 || !tem(t, got, reagendada) {
		t.Fatalf("avisos após reagendar: %d", len(got))
	}
}

func TestEventosTempoFilaGrandeSemCorte(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	c, email := h.empresa("Loja Tempo Fila Grande")
	tid := tenantDe(t, h, email)
	preparaTempo(t, h)
	agora := time.Now()
	modelo := pagarEm(t, h, c, montarFin(t, c), "Vence hoje", br.DataEm(agora))
	const total = 1201
	duplicaLancamentos(t, h, modelo, total-1, 1000)
	for range total / 100 {
		if r := rodaTempo(t, h, agora); r.Vencendo != 100 {
			t.Fatalf("lote cheio: %+v", r)
		}
	}
	if n := contar(t, h, `SELECT count(*) FROM eventos_tempo WHERE tenant_id = $1 AND cardinality(dias_pendentes) > 0`, tid); n != 1 {
		t.Fatal("a data saiu da fila antes do último lote")
	}
	// A última conta fica temporariamente travada durante mais passagens
	// bem-sucedidas que o limite antigo tolerava.
	var restante uuid.UUID
	if err := h.db.Sys.QueryRow(ctx, `SELECT l.id FROM lancamentos l WHERE l.tenant_id = $1
		AND NOT EXISTS (SELECT 1 FROM evento_marcas m WHERE m.tenant_id = l.tenant_id
			AND m.chave = 'lancamento.vencendo:' || l.id || ':' || l.vencimento)`, tid).Scan(&restante); err != nil {
		t.Fatal(err)
	}
	txEmpresa(t, h, tid, true, func(ctx context.Context, tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT id FROM lancamentos WHERE id = $1 FOR UPDATE`, restante); err != nil {
			return err
		}
		for i := range 1025 {
			// a transação que segura a trava não pode ficar parada: o idle_in_transaction_session_timeout (ROB-23) a derrubaria
			// em máquina lenta, soltaria a conta e a passagem a publicaria
			if _, err := tx.Exec(ctx, `SELECT 1`); err != nil {
				return fmt.Errorf("a transação da trava caiu na passagem %d: %w", i, err)
			}
			r, err := h.app.Eventos.RodarTempo(ctx, agora)
			if err != nil || r.Empresas != 1 || r.Vencendo != 0 {
				return fmt.Errorf("passagem %d com a conta travada: %+v, %v", i, r, err)
			}
		}
		return nil
	})
	if r := rodaTempo(t, h, agora); r.Vencendo != 1 {
		t.Fatalf("último lote: %+v", r)
	}
	if got := eventosDe(t, h, tid, eventos.LancamentoVencendo); len(got) != total {
		t.Fatalf("publicou %d de %d", len(got), total)
	}
	if r := rodaTempo(t, h, agora); r.Empresas != 0 || r.Vencendo != 0 {
		t.Fatalf("a data concluída voltou à fila: %+v", r)
	}
}

func TestEventosTempoFalhaPersistenteNaoBloqueiaFila(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	c, email := h.empresa("Loja Tempo Falha")
	tid := tenantDe(t, h, email)
	outra, emailOutra := h.empresa("Loja Tempo Sem Falha")
	tidOutra := tenantDe(t, h, emailOutra)
	preparaTempo(t, h)
	fin := montarFin(t, c)
	// Instante fixo (meio-dia em Brasília): o teste não cruza a virada do dia nem muda de data sob carga.
	hoje := time.Now().In(br.Fuso)
	agora := time.Date(hoje.Year(), hoje.Month(), hoje.Day(), 12, 0, 0, 0, br.Fuso)
	id := pagarEm(t, h, c, fin, "Conta com falha", br.DataEm(agora))
	proxima := pagarEm(t, h, c, fin, "Dia seguinte", br.DataEm(agora.AddDate(0, 0, 1)))
	outraConta := pagarEm(t, h, outra, montarFin(t, outra), "Outra empresa", br.DataEm(agora))
	if _, err := h.db.Sys.Exec(ctx, `INSERT INTO eventos_tempo (tenant_id, antecedencia_dias) VALUES ($1, 0)`, tid); err != nil {
		t.Fatal(err)
	}
	// Uma rodada interrompida antes do Cleanup deixaria o objeto no banco e o CREATE abaixo falharia com «já existe».
	if _, err := h.db.Sys.Exec(ctx, `DROP TRIGGER IF EXISTS teste_eventos_tempo_falha ON eventos;
		DROP FUNCTION IF EXISTS teste_eventos_tempo_falha()`); err != nil {
		t.Fatal(err)
	}
	if _, err := h.db.Sys.Exec(ctx, fmt.Sprintf(`CREATE FUNCTION teste_eventos_tempo_falha() RETURNS trigger LANGUAGE plpgsql AS $$
		BEGIN RAISE EXCEPTION 'falha de teste'; END; $$;
		CREATE TRIGGER teste_eventos_tempo_falha BEFORE INSERT ON eventos
		FOR EACH ROW WHEN (NEW.tipo = 'lancamento.vencendo' AND NEW.agregado_id = '%s')
		EXECUTE FUNCTION teste_eventos_tempo_falha()`, id)); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := h.db.Sys.Exec(ctx, `DROP TRIGGER IF EXISTS teste_eventos_tempo_falha ON eventos;
			DROP FUNCTION IF EXISTS teste_eventos_tempo_falha()`); err != nil {
			t.Error(err)
		}
	})
	if r, err := h.app.Eventos.RodarTempo(ctx, agora); err == nil || r.Vencendo != 1 {
		t.Fatalf("falha deveria afetar só o lote: %+v, %v", r, err)
	}
	amanha := agora.AddDate(0, 0, 1)
	for range 3 {
		// O erro se repete mesmo após reinício. A fila e as marcas sobrevivem.
		if _, err := eventos.NovoDespachante(h.api, h.app.Eventos.Cfg).RodarTempo(ctx, amanha); err == nil {
			t.Fatal("a data com falha deixou de ser tentada")
		}
	}
	if got := eventosDe(t, h, tidOutra, eventos.LancamentoVencendo); len(got) != 1 || !tem(t, got, outraConta) {
		t.Fatalf("aviso da outra empresa: %+v", got)
	}
	if got := eventosDe(t, h, tid, eventos.LancamentoVencido); len(got) != 1 || !tem(t, got, id) {
		t.Fatalf("outro tipo da mesma empresa: %+v", got)
	}
	if got := eventosDe(t, h, tid, eventos.LancamentoVencendo); len(got) != 1 || !tem(t, got, proxima) {
		t.Fatalf("aviso da data seguinte: %+v", got)
	}
	if n := contar(t, h, `SELECT count(*) FROM eventos_tempo WHERE tenant_id = $1
		AND dias_pendentes = ARRAY[$2::date] AND ultima_rodada = $3::date`, tid, br.DataEm(agora), br.DataEm(amanha)); n != 1 {
		var pendentes []string
		var ultima *string
		_ = h.db.Sys.QueryRow(ctx, `SELECT dias_pendentes::text[], ultima_rodada::text FROM eventos_tempo WHERE tenant_id = $1`, tid).Scan(&pendentes, &ultima)
		t.Fatalf("a fila deveria conservar apenas a data que falhou (%s): pendentes=%v ultima_rodada=%v", br.DataEm(agora), pendentes, ultima)
	}
	if n := contar(t, h, `SELECT count(*) FROM evento_marcas WHERE tenant_id = $1 AND chave = $2`,
		tid, eventos.LancamentoVencendo+":"+id.String()+":"+br.DataEm(agora)); n != 0 {
		t.Fatal("a transação desfeita deixou uma marca sem aviso")
	}
	if _, err := h.db.Sys.Exec(ctx, `DROP TRIGGER teste_eventos_tempo_falha ON eventos`); err != nil {
		t.Fatal(err)
	}
	rodaTempo(t, h, amanha)
	if got := eventosDe(t, h, tid, eventos.LancamentoVencendo); len(got) != 2 || !tem(t, got, id) {
		t.Fatalf("a data pendente perdeu o aviso: %+v", got)
	}
}

func TestMigracao0080ReaplicaEReparaIndice(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	const nome = "0080_eventos_tempo.sql"
	corpo, err := migrations.FS.ReadFile(nome)
	if err != nil {
		t.Fatal(err)
	}
	conexao, err := sql.Open("pgx", h.db.Sys.Config().ConnConfig.ConnString())
	if err != nil {
		t.Fatal(err)
	}
	defer conexao.Close()
	provedor, err := goose.NewProvider(goose.DialectPostgres, conexao, fstest.MapFS{
		nome: &fstest.MapFile{Data: corpo},
	}, goose.WithDisableVersioning(true))
	if err != nil {
		t.Fatal(err)
	}

	// Reproduz o estado que um CREATE INDEX CONCURRENTLY interrompido deixa.
	const invalido = "lancamentos_eventos_tempo"
	const pronto = "certificados_eventos_tempo"
	oid := func(nome string) int {
		t.Helper()
		return contar(t, h, `SELECT $1::regclass::oid::int`, nome)
	}
	antesInvalido, antesPronto := oid(invalido), oid(pronto)
	if _, err := h.db.Sys.Exec(ctx, `UPDATE pg_index SET indisvalid = false WHERE indexrelid = $1::regclass`, invalido); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if _, err := provedor.Up(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if oid(invalido) == antesInvalido || oid(pronto) != antesPronto {
		t.Fatal("deveria recriar somente o índice inválido")
	}
	if n := contar(t, h, `SELECT count(*) FROM pg_index WHERE indexrelid = $1::regclass AND indisvalid`, invalido); n != 1 {
		t.Fatal("o índice recriado ficou inválido")
	}
}

func TestEventosTempoMinimoLegadoMudouSemRecuperar(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	c, email := h.empresa("Loja Tempo Mínimo Legado")
	tid := tenantDe(t, h, email)
	preparaTempo(t, h)
	b := carregarBase(t, c)
	r := c.do("POST", "/v1/produtos", produto(b, "Item legado", map[string]any{"lojas": []map[string]any{
		{"loja_id": b.loja, "minimo": "10", "atual": "12"},
	}}))
	expect(t, r, 201)
	id := uuid.MustParse(r.M()["id"].(string))
	ajuste := func(tipo string) {
		t.Helper()
		expect(t, c.do("POST", "/v1/ajustes-estoque", map[string]any{"tipo": tipo, "itens": []map[string]any{
			{"item_id": id, "quantidade": "4"},
		}}), 201)
	}
	minimo := func(valor int) {
		t.Helper()
		if _, err := h.db.Sys.Exec(ctx, `UPDATE item_lojas SET minimo = $3::int WHERE item_id = $1 AND loja_id = $2`, id, b.loja, valor); err != nil {
			t.Fatal(err)
		}
	}
	ajuste("saida") // alerta: 8 < 10
	minimo(20)
	ajuste("entrada") // 12 < 20, sem recuperação
	ajuste("saida")
	minimo(11)
	if _, err := h.db.Sys.Exec(ctx, `DELETE FROM evento_marcas WHERE chave = evento_chave_minimo($1, $2)`, id, b.loja); err != nil {
		t.Fatal(err)
	}
	if r := rodaTempo(t, h, time.Now()); r.EstoqueMinimo != 0 {
		t.Fatalf("o saldo 12 abaixo do mínimo 20 gerou aviso duplicado: %+v", r)
	}
	if n := len(eventosDe(t, h, tid, eventos.EstoqueAbaixoDoMinimo)); n != 1 {
		t.Fatalf("avisos do episódio legado: %d", n)
	}
}

func TestBaixaLoteOrdenaLancamentosPorID(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Loja Baixa Ordenada")
	fin := montarFin(t, c)
	menor := pagarEm(t, h, c, fin, "Vence depois", dia(2))
	maior := pagarEm(t, h, c, fin, "Vence primeiro", dia(1))
	if menor.String() >= maior.String() {
		t.Fatal("premissa do teste: IDs crescem na ordem de criação")
	}
	expect(t, c.do("POST", "/v1/financeiro/contas-a-pagar/baixar-lote", map[string]any{"ids": []uuid.UUID{maior, menor}}), 200)
	rows, err := h.db.Sys.Query(context.Background(), `SELECT lancamento_id FROM lancamento_baixas
		WHERE lancamento_id IN ($1, $2) ORDER BY id`, menor, maior)
	if err != nil {
		t.Fatal(err)
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	if err != nil || len(ids) != 2 || ids[0] != menor || ids[1] != maior {
		t.Fatalf("ordem das baixas: %v, %v", ids, err)
	}
}

// Uma data antiga que falha devagar não pode esgotar sozinha o tempo da empresa a cada passagem: depois de falhar ela vai
// para o fim da fila, e a data seguinte conclui na passagem seguinte.
func TestEventosTempoDataQueFalhaDevagarNaoFamintaAsOutras(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	c, email := h.empresa("Loja Tempo Lenta")
	tid := tenantDe(t, h, email)
	preparaTempo(t, h)
	fin := montarFin(t, c)
	hoje := time.Now().In(br.Fuso)
	agora := time.Date(hoje.Year(), hoje.Month(), hoje.Day(), 12, 0, 0, 0, br.Fuso)
	amanha := agora.AddDate(0, 0, 1)
	id := pagarEm(t, h, c, fin, "Conta lenta", br.DataEm(agora))
	proxima := pagarEm(t, h, c, fin, "Dia seguinte", br.DataEm(amanha))
	if _, err := h.db.Sys.Exec(ctx, `INSERT INTO eventos_tempo (tenant_id, antecedencia_dias) VALUES ($1, 0)`, tid); err != nil {
		t.Fatal(err)
	}
	if _, err := h.db.Sys.Exec(ctx, `DROP TRIGGER IF EXISTS teste_eventos_tempo_lenta ON eventos;
		DROP FUNCTION IF EXISTS teste_eventos_tempo_lenta()`); err != nil {
		t.Fatal(err)
	}
	if _, err := h.db.Sys.Exec(ctx, fmt.Sprintf(`CREATE FUNCTION teste_eventos_tempo_lenta() RETURNS trigger LANGUAGE plpgsql AS $$
		BEGIN PERFORM pg_sleep(5); RAISE EXCEPTION 'falha lenta de teste'; END; $$;
		CREATE TRIGGER teste_eventos_tempo_lenta BEFORE INSERT ON eventos
		FOR EACH ROW WHEN (NEW.tipo = 'lancamento.vencendo' AND NEW.agregado_id = '%s')
		EXECUTE FUNCTION teste_eventos_tempo_lenta()`, id)); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = h.db.Sys.Exec(ctx, `DROP TRIGGER IF EXISTS teste_eventos_tempo_lenta ON eventos;
			DROP FUNCTION IF EXISTS teste_eventos_tempo_lenta()`)
	})
	h.app.Eventos.Cfg.TempoEmpresa = 1500 * time.Millisecond
	passar := func(quando time.Time) {
		t.Helper()
		if _, err := eventos.NovoDespachante(h.api, h.app.Eventos.Cfg).RodarTempo(ctx, quando); err == nil {
			t.Fatal("a data lenta deveria falhar por tempo")
		}
	}
	passar(agora) // a data lenta entra na fila e estoura o prazo
	passar(amanha)
	passar(amanha)
	if n := contar(t, h, `SELECT count(*) FROM eventos_tempo WHERE tenant_id = $1
		AND dias_pendentes = ARRAY[$2::date] AND ultima_rodada = $3::date`, tid, br.DataEm(agora), br.DataEm(amanha)); n != 1 {
		t.Fatal("a data seguinte não concluiu: a data lenta esgotou o prazo de todas as passagens")
	}
	if got := eventosDe(t, h, tid, eventos.LancamentoVencendo); len(got) != 1 || !tem(t, got, proxima) {
		t.Fatalf("aviso da data seguinte: %+v", got)
	}
}
