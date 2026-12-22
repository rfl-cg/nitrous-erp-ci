package app_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/db/dbtest"
	"nitrous/api/internal/platform/eventos"
)

// W-01: base de eventos (outbox). Os testes de entrega usam um consumidor de teste e chamam Rodada à mão; o laço
// em segundo plano (Iniciar) só roda no cmd/nitrous.

type consumidorTeste struct {
	nome   string
	mu     sync.Mutex
	vistas []eventos.EventoSistema // todas as chamadas, na ordem
	falha  func(e eventos.EventoSistema) error
	atual  map[uuid.UUID]int // chamadas simultâneas por evento
	pico   int
	pausa  time.Duration
}

func (c *consumidorTeste) Nome() string { return c.nome }

func (c *consumidorTeste) Tratar(_ context.Context, e eventos.EventoSistema) error {
	c.mu.Lock()
	if c.atual == nil {
		c.atual = map[uuid.UUID]int{}
	}
	c.atual[e.ID]++
	c.pico = max(c.pico, c.atual[e.ID])
	c.vistas = append(c.vistas, e)
	falha := c.falha
	c.mu.Unlock()
	if c.pausa > 0 {
		time.Sleep(c.pausa) // espera:ok a pausa é o atraso do assinante falso, escolhido pelo teste
	}
	c.mu.Lock()
	c.atual[e.ID]--
	c.mu.Unlock()
	if falha != nil {
		return falha(e)
	}
	return nil
}

func (c *consumidorTeste) chamadas(agregadoID uuid.UUID) []eventos.EventoSistema {
	c.mu.Lock()
	defer c.mu.Unlock()
	var out []eventos.EventoSistema
	for _, e := range c.vistas {
		if e.AgregadoID == agregadoID {
			out = append(out, e)
		}
	}
	return out
}

// preparaEventos limpa as tabelas, troca a política de espera para algo imediato e registra o consumidor de teste.
func preparaEventos(t *testing.T, h *harness, cfg func(*eventos.Config)) *consumidorTeste {
	t.Helper()
	if _, err := h.db.Sys.Exec(context.Background(), `TRUNCATE eventos CASCADE`); err != nil {
		t.Fatal(err)
	}
	cons := &consumidorTeste{nome: "teste"}
	h.app.Eventos.Cfg = eventos.Config{Lote: 50, Limite: 5 * time.Second, Reserva: time.Minute, MaxTentativas: 5, Espera: func(int) time.Duration { return 0 }}
	if cfg != nil {
		cfg(&h.app.Eventos.Cfg)
	}
	h.app.Eventos.Registrar(cons)
	return cons
}

func tenantDe(t *testing.T, h *harness, email string) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT tenant_id FROM users WHERE email = $1`, email).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

// txEmpresa roda fn numa transação do papel da aplicação já dentro da empresa; commit decide se confirma.
func txEmpresa(t *testing.T, h *harness, tenant uuid.UUID, commit bool, fn func(ctx context.Context, tx pgx.Tx) error) {
	t.Helper()
	ctx := context.Background()
	tx, err := h.db.App.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `SELECT set_config('app.tenant_id', $1, true)`, tenant.String()); err != nil {
		t.Fatal(err)
	}
	if err := fn(ctx, tx); err != nil {
		t.Fatal(err)
	}
	if commit {
		if err := tx.Commit(ctx); err != nil {
			t.Fatal(err)
		}
	}
}

func publicar(t *testing.T, h *harness, tenant, agregado uuid.UUID, tipo string, n int) {
	t.Helper()
	txEmpresa(t, h, tenant, true, func(ctx context.Context, tx pgx.Tx) error {
		return eventos.Publicar(ctx, tx, tipo, agregado, map[string]any{"id": agregado, "n": n})
	})
}

func contar(t *testing.T, h *harness, sql string, args ...any) int {
	t.Helper()
	var n int
	if err := h.db.Sys.QueryRow(context.Background(), sql, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func rodadas(t *testing.T, h *harness, quantas int) {
	t.Helper()
	for range quantas {
		if _, err := h.app.Eventos.Rodada(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
}

// Só há evento se a transação confirma; o rollback leva o evento junto.
func TestEventosSoComCommit(t *testing.T) {
	h := setup(t)
	_, email := h.empresa("Loja Eventos A")
	tid := tenantDe(t, h, email)
	preparaEventos(t, h, nil)

	id := uuid.New()
	txEmpresa(t, h, tid, false, func(ctx context.Context, tx pgx.Tx) error {
		return eventos.Publicar(ctx, tx, eventos.VendaCriada, id, map[string]any{"id": id})
	})
	if n := contar(t, h, `SELECT count(*) FROM eventos`); n != 0 {
		t.Fatalf("rollback deixou %d evento(s)", n)
	}
	publicar(t, h, tid, id, eventos.VendaCriada, 1)
	if n := contar(t, h, `SELECT count(*) FROM eventos WHERE agregado = 'pedido' AND agregado_id = $1 AND versao = 1 AND canal = 'sistema'`, id); n != 1 {
		t.Fatalf("commit gravou %d evento(s) (esperava 1, canal sistema sem principal)", n)
	}
	// tipo fora do catálogo é erro de programação, não evento perdido em silêncio
	txEmpresa(t, h, tid, false, func(ctx context.Context, tx pgx.Tx) error {
		if err := eventos.Publicar(ctx, tx, "venda.inventada", id, nil); err == nil {
			t.Fatal("tipo fora do catálogo foi aceito")
		}
		return nil
	})
}

// Cada empresa só enxerga os próprios eventos (e entregas); a API também.
func TestIsolamentoEventos(t *testing.T) {
	h := setup(t)
	a, emailA := h.empresa("Loja Eventos Iso A")
	b, emailB := h.empresa("Loja Eventos Iso B")
	tA, tB := tenantDe(t, h, emailA), tenantDe(t, h, emailB)
	cons := preparaEventos(t, h, nil)

	idA := uuid.New()
	publicar(t, h, tA, idA, eventos.VendaCriada, 1)
	rodadas(t, h, 2)
	if len(cons.chamadas(idA)) != 1 {
		t.Fatal("evento da empresa A não foi entregue")
	}

	for _, tabela := range []string{"eventos", "evento_entregas"} {
		txEmpresa(t, h, tB, false, func(ctx context.Context, tx pgx.Tx) error {
			var n int
			if err := tx.QueryRow(ctx, `SELECT count(*) FROM `+tabela).Scan(&n); err != nil {
				return err
			}
			if n != 0 {
				return fmt.Errorf("a empresa B enxerga %d linha(s) de %s da empresa A", n, tabela)
			}
			return nil
		})
	}
	// a aplicação não consegue alterar nem apagar eventos (só o despachante, como nitrous_sys)
	txEmpresa(t, h, tA, false, func(ctx context.Context, tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `DELETE FROM eventos`); err == nil {
			return errors.New("nitrous_app apagou eventos")
		}
		return nil
	})
	var pa, pb struct{ Total int }
	a.do("GET", "/v1/eventos?tipo=venda", nil).JSON(&pa)
	b.do("GET", "/v1/eventos?tipo=venda", nil).JSON(&pb)
	if pa.Total != 1 || pb.Total != 0 {
		t.Fatalf("API: empresa A vê %d, empresa B vê %d (esperava 1 e 0)", pa.Total, pb.Total)
	}
	expect(t, h.anon().do("GET", "/v1/eventos", nil), 401)
}

// Entrega pelo menos uma vez: o consumidor falha, o evento volta com espera e chega; depois de entregue não repete.
func TestEventosEntregaComReprocessamento(t *testing.T) {
	h := setup(t)
	_, email := h.empresa("Loja Eventos Retry")
	tid := tenantDe(t, h, email)
	cons := preparaEventos(t, h, nil)
	cons.falha = func(e eventos.EventoSistema) error {
		if e.Tentativa < 3 {
			return fmt.Errorf("fora do ar (tentativa %d)", e.Tentativa)
		}
		return nil
	}
	id := uuid.New()
	publicar(t, h, tid, id, eventos.NotaAutorizada, 1)

	rodadas(t, h, 5)
	ch := cons.chamadas(id)
	if len(ch) != 3 {
		t.Fatalf("chamadas: %d (esperava 3: duas falhas e o sucesso)", len(ch))
	}
	var estado string
	var tentativas int
	var erro *string
	h.db.Sys.QueryRow(context.Background(), `SELECT estado, tentativas, ultimo_erro FROM evento_entregas WHERE evento_id = $1 AND consumidor = 'teste'`, ch[0].ID).Scan(&estado, &tentativas, &erro)
	if estado != "entregue" || tentativas != 3 || erro != nil {
		t.Fatalf("entrega: %s, %d tentativas, erro %v", estado, tentativas, erro)
	}
	if ch[0].Tipo != eventos.NotaAutorizada || ch[0].Versao != 1 || ch[0].Agregado != "nota_fiscal" || ch[0].TenantID != tid {
		t.Fatalf("evento entregue: %+v", ch[0])
	}

	// a espera crescente vale: com 1h de espera a segunda tentativa não acontece na rodada seguinte
	cons2 := preparaEventos(t, h, func(c *eventos.Config) { c.Espera = func(int) time.Duration { return time.Hour } })
	cons2.nome = "teste"
	cons2.falha = func(eventos.EventoSistema) error { return errors.New("erro") }
	id2 := uuid.New()
	publicar(t, h, tid, id2, eventos.NotaRejeitada, 1)
	rodadas(t, h, 3)
	if n := len(cons2.chamadas(id2)); n != 1 {
		t.Fatalf("com espera de 1h houve %d tentativas em 3 rodadas", n)
	}

	// despachante que caiu no meio: reserva vencida volta para a fila
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE evento_entregas SET estado = 'em_andamento', reservado_ate = now() - interval '1 minute' WHERE evento_id IN (SELECT id FROM eventos WHERE agregado_id = $1)`, id2); err != nil {
		t.Fatal(err)
	}
	rodadas(t, h, 1)
	if n := len(cons2.chamadas(id2)); n != 2 {
		t.Fatalf("a entrega de reserva vencida não foi retomada (%d chamadas)", n)
	}
}

// Ordem por agregado: o evento seguinte do mesmo agregado espera o anterior; outros agregados andam. Esgotadas as
// tentativas a entrega fica "falhou" e libera os seguintes; reenviar a devolve à fila.
func TestEventosOrdemPorAgregado(t *testing.T) {
	h := setup(t)
	_, email := h.empresa("Loja Eventos Ordem")
	tid := tenantDe(t, h, email)
	cons := preparaEventos(t, h, func(c *eventos.Config) { c.MaxTentativas = 2 })
	a, b := uuid.New(), uuid.New()
	var falhando atomicBool
	falhando.set(true)
	cons.falha = func(e eventos.EventoSistema) error {
		if e.AgregadoID == a && e.Tipo == eventos.VendaCriada && falhando.get() {
			return errors.New("primeiro do agregado A falha")
		}
		return nil
	}
	publicar(t, h, tid, a, eventos.VendaCriada, 1)
	publicar(t, h, tid, a, eventos.VendaAtualizada, 2)
	publicar(t, h, tid, a, eventos.VendaSituacaoAlterada, 3)
	publicar(t, h, tid, b, eventos.VendaCriada, 1)

	rodadas(t, h, 1)
	if len(cons.chamadas(b)) != 1 {
		t.Fatal("o agregado B deveria andar mesmo com o A travado")
	}
	for _, e := range cons.chamadas(a) {
		if e.Tipo != eventos.VendaCriada {
			t.Fatalf("o evento %s do agregado A passou na frente do primeiro", e.Tipo)
		}
	}
	rodadas(t, h, 1) // segunda e última tentativa do primeiro: vira "falhou" e libera os seguintes
	rodadas(t, h, 2)
	var tipos []string
	for _, e := range cons.chamadas(a) {
		tipos = append(tipos, e.Tipo)
	}
	want := []string{eventos.VendaCriada, eventos.VendaCriada, eventos.VendaAtualizada, eventos.VendaSituacaoAlterada}
	if strings.Join(tipos, ",") != strings.Join(want, ",") {
		t.Fatalf("ordem das chamadas do agregado A:\n got %v\nwant %v", tipos, want)
	}
	// "falhou" aparece no histórico; reenviar devolve à fila e agora passa
	var primeiro uuid.UUID
	h.db.Sys.QueryRow(context.Background(), `SELECT id FROM eventos WHERE agregado_id = $1 AND tipo = $2`, a, eventos.VendaCriada).Scan(&primeiro)
	if s := contar(t, h, `SELECT count(*) FROM evento_entregas WHERE evento_id = $1 AND estado = 'falhou'`, primeiro); s != 1 {
		t.Fatal("a entrega esgotada deveria estar 'falhou'")
	}
	falhando.set(false)
	ok, err := h.app.Eventos.Reenviar(context.Background(), primeiro, "teste")
	if err != nil || !ok {
		t.Fatalf("reenviar: %v %v", ok, err)
	}
	rodadas(t, h, 1)
	if s := contar(t, h, `SELECT count(*) FROM evento_entregas WHERE estado <> 'entregue'`); s != 0 {
		t.Fatalf("%d entrega(s) ainda não entregues", s)
	}
}

type atomicBool struct {
	mu sync.Mutex
	v  bool
}

func (a *atomicBool) set(v bool) { a.mu.Lock(); a.v = v; a.mu.Unlock() }
func (a *atomicBool) get() bool  { a.mu.Lock(); defer a.mu.Unlock(); return a.v }

// Adiar não é falha: a entrega volta na hora pedida e não gasta tentativa (FID-02: janela de envio fechada).
func TestEventosAdiamentoNaoGastaTentativa(t *testing.T) {
	h := setup(t)
	_, email := h.empresa("Loja Eventos Adiar")
	tid := tenantDe(t, h, email)
	cons := preparaEventos(t, h, func(c *eventos.Config) { c.MaxTentativas = 1 })
	quando := time.Now().Add(-time.Second) // já vencido: a próxima rodada entrega de novo
	var vezes atomicBool
	cons.falha = func(eventos.EventoSistema) error {
		if !vezes.get() {
			return eventos.Adiar(quando)
		}
		return nil
	}
	a := uuid.New()
	publicar(t, h, tid, a, eventos.VendaCriada, 1)
	rodadas(t, h, 3)
	if s := contar(t, h, `SELECT count(*) FROM evento_entregas WHERE estado = 'pendente' AND tentativas = 0`); s != 1 || len(cons.chamadas(a)) != 3 {
		t.Fatalf("adiada deveria seguir pendente sem gastar tentativa: %d, %d chamadas", s, len(cons.chamadas(a)))
	}
	vezes.set(true)
	rodadas(t, h, 1)
	if s := contar(t, h, `SELECT count(*) FROM evento_entregas WHERE estado <> 'entregue'`); s != 0 {
		t.Fatalf("%d entrega(s) ainda não entregues", s)
	}
}

// A entrega adiada não passa na frente de evento mais novo que já esperava (a ordem é pela hora em que venceu).
func TestEventosAdiadaNaoPassaNaFrente(t *testing.T) {
	h := setup(t)
	_, email := h.empresa("Loja Eventos Fila Justa")
	tid := tenantDe(t, h, email)
	cons := preparaEventos(t, h, func(c *eventos.Config) { c.Lote = 1 })
	a, b := uuid.New(), uuid.New()
	cons.falha = func(e eventos.EventoSistema) error {
		if e.AgregadoID == a {
			return eventos.Adiar(time.Now())
		}
		return nil
	}
	publicar(t, h, tid, a, eventos.VendaCriada, 1)
	publicar(t, h, tid, b, eventos.VendaCriada, 1)
	rodadas(t, h, 40) // o lote de 1 é dividido com os consumidores da aplicação
	// na ordem antiga (só seq) o adiado, sempre vencido, ocuparia o lote e o mais novo nunca sairia
	if len(cons.chamadas(b)) != 1 {
		t.Fatalf("o evento mais novo deveria andar mesmo com o adiado voltando: %d (adiado: %d chamadas)", len(cons.chamadas(b)), len(cons.chamadas(a)))
	}
}

func TestEventosExpurgo(t *testing.T) {
	h := setup(t)
	_, email := h.empresa("Loja Eventos Expurgo")
	tid := tenantDe(t, h, email)
	cons := preparaEventos(t, h, func(c *eventos.Config) { c.MaxTentativas = 1 })
	cons.falha = func(e eventos.EventoSistema) error {
		if e.Tipo == eventos.NotaRejeitada {
			return errors.New("webhook fora do ar")
		}
		return nil
	}
	ok1, falha, pend := uuid.New(), uuid.New(), uuid.New()
	publicar(t, h, tid, ok1, eventos.VendaCriada, 1)
	publicar(t, h, tid, falha, eventos.NotaRejeitada, 1)
	rodadas(t, h, 2)
	cons.falha = func(eventos.EventoSistema) error { return errors.New("segue falhando") }
	h.app.Eventos.Cfg.MaxTentativas = 9
	h.app.Eventos.Cfg.Espera = func(int) time.Duration { return time.Hour }
	publicar(t, h, tid, pend, eventos.ClienteCriado, 1)
	rodadas(t, h, 1)                                              // fica pendente, com espera de 1h
	publicar(t, h, tid, uuid.New(), eventos.ClienteAtualizado, 1) // ainda nem distribuído

	// tudo "velho": 40 dias
	h.db.Sys.Exec(context.Background(), `UPDATE eventos SET ocorrido_em = now() - interval '40 days'`)
	agora := time.Now()
	n, err := h.app.Eventos.Expurgar(context.Background(), agora.Add(-30*24*time.Hour), agora.Add(-90*24*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if n != 1 || contar(t, h, `SELECT count(*) FROM eventos WHERE agregado_id = $1`, ok1) != 0 {
		t.Fatalf("expurgo: apagou %d (esperava só o entregue)", n)
	}
	if contar(t, h, `SELECT count(*) FROM eventos`) != 3 {
		t.Fatal("o expurgo apagou evento com falha recente, pendente ou ainda não distribuído")
	}
	// passada a retenção das falhas, o que falhou também sai; pendente e não distribuído continuam
	h.db.Sys.Exec(context.Background(), `UPDATE eventos SET ocorrido_em = now() - interval '100 days'`)
	n, err = h.app.Eventos.Expurgar(context.Background(), agora.Add(-30*24*time.Hour), agora.Add(-90*24*time.Hour))
	if err != nil || n != 1 || contar(t, h, `SELECT count(*) FROM evento_entregas WHERE evento_id IN (SELECT id FROM eventos WHERE agregado_id = $1)`, falha) != 0 {
		t.Fatalf("expurgo das falhas: %d %v", n, err)
	}
	if contar(t, h, `SELECT count(*) FROM eventos`) != 2 {
		t.Fatal("pendente e não distribuído têm de sobreviver ao expurgo")
	}
}

// Dois despachantes ao mesmo tempo: cada evento é entregue uma única vez, nunca em paralelo consigo mesmo, e a
// ordem de cada agregado se mantém.
func TestEventosDoisDespachantes(t *testing.T) {
	h := setup(t)
	_, email := h.empresa("Loja Eventos Conc")
	tid := tenantDe(t, h, email)
	cons := preparaEventos(t, h, func(c *eventos.Config) { c.Lote = 10 })
	cons.pausa = 5 * time.Millisecond

	ctx := context.Background()
	urls := dbtest.Ambiente()
	outro, err := db.Open(ctx, urls.App, urls.Sys)
	if err != nil {
		t.Fatal(err)
	}
	defer outro.Close()
	d2 := eventos.NovoDespachante(outro, h.app.Eventos.Cfg)
	d2.Registrar(cons) // o mesmo consumidor: se os dois entregassem o mesmo evento, "pico" passaria de 1

	const agregados, porAgregado = 20, 5
	ids := make([]uuid.UUID, agregados)
	for i := range ids {
		ids[i] = uuid.New()
	}
	for n := 1; n <= porAgregado; n++ { // alternando os agregados: os eventos de cada um ficam intercalados com os dos outros
		for _, id := range ids {
			publicar(t, h, tid, id, eventos.VendaAtualizada, n)
		}
	}
	total := agregados * porAgregado

	var wg sync.WaitGroup
	rodar := func(d *eventos.Despachante) {
		defer wg.Done()
		for i := 0; i < 200; i++ {
			if _, err := d.Rodada(ctx); err != nil {
				t.Error(err)
				return
			}
			if contar(t, h, `SELECT count(*) FROM evento_entregas WHERE estado <> 'entregue'`) == 0 && contar(t, h, `SELECT count(*) FROM eventos WHERE distribuido_em IS NULL`) == 0 {
				return
			}
		}
	}
	wg.Add(2)
	go rodar(h.app.Eventos)
	go rodar(d2)
	wg.Wait()

	cons.mu.Lock()
	defer cons.mu.Unlock()
	if len(cons.vistas) != total {
		t.Fatalf("entregas: %d (esperava exatamente %d, uma por evento)", len(cons.vistas), total)
	}
	if cons.pico != 1 {
		t.Fatalf("o mesmo evento foi entregue em paralelo (%d simultâneas)", cons.pico)
	}
	ultimo := map[uuid.UUID]int64{}
	for _, e := range cons.vistas {
		if e.Seq <= ultimo[e.AgregadoID] {
			t.Fatalf("agregado %s entregue fora de ordem (seq %d depois de %d)", e.AgregadoID, e.Seq, ultimo[e.AgregadoID])
		}
		ultimo[e.AgregadoID] = e.Seq
	}
}

// Fluxos reais: os módulos publicam sem mudar o próprio comportamento, e a carga leva ids e dados principais, nunca documentos.
func TestEventosPublicadosPelosModulos(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Loja Eventos Reais")
	cons := preparaEventos(t, h, nil)
	x := montarVendas(t, c)
	b := x.b

	var pg struct {
		Items []struct {
			Tipo, Agregado, Canal string
			Versao                int
			Seq                   int64
			Carga                 map[string]any
		}
		Total int
	}
	ler := func(q string) {
		pg.Items = nil
		c.do("GET", "/v1/eventos?"+q, nil).JSON(&pg)
	}

	// cadastros: o cliente criado em montarVendas (documento nunca vai na carga)
	ler("tipo=cliente")
	if pg.Total != 1 || pg.Items[0].Tipo != "cliente.criado" || pg.Items[0].Carga["nome"] != "Mercado Serra" || pg.Items[0].Agregado != "pessoa" {
		t.Fatalf("cliente.criado: %+v", pg)
	}
	if raw := fmt.Sprint(pg.Items[0].Carga); strings.Contains(raw, "11222333000181") || strings.Contains(raw, "serra.nitrous.test") {
		t.Fatalf("a carga do cliente vazou documento ou e-mail: %s", raw)
	}
	ler("tipo=produto")
	if pg.Total < 4 || pg.Items[0].Carga["codigo"] == nil {
		t.Fatalf("produto.criado: %+v", pg)
	}

	// vendas: orçamento → venda
	r := c.do("POST", "/v1/orcamentos", map[string]any{"cliente_id": x.cliente, "data": "2026-11-08", "itens": []map[string]any{{"item_id": x.arroz, "quantidade": "2"}},
		"parcelas": []map[string]any{{"vencimento": "2026-11-08", "valor": "31,20", "forma_id": x.formaDinheiro}}})
	expect(t, r, 201)
	id := r.M()["id"].(string)
	expect(t, c.do("POST", "/v1/orcamentos/"+id+"/gerar-venda", map[string]any{}), 200)
	ler("agregado_id=" + id)
	var tipos []string
	for i := len(pg.Items) - 1; i >= 0; i-- { // da lista (mais novo primeiro) para a ordem de ocorrência
		tipos = append(tipos, pg.Items[i].Tipo)
	}
	if len(tipos) < 2 || tipos[0] != "orcamento.criado" || tipos[len(tipos)-1] != "venda.gerada" && tipos[len(tipos)-1] != "venda.situacao_alterada" {
		t.Fatalf("eventos do orçamento/venda: %v", tipos)
	}
	if pg.Items[0].Carga["cliente_id"] != x.cliente || pg.Items[0].Canal != "api" || pg.Items[0].Versao != 1 {
		t.Fatalf("carga da venda: %+v", pg.Items[0])
	}

	// estoque: saída que cruza o mínimo (5) avisa uma vez; saída seguinte (já abaixo) não repete; entrada não avisa
	rr := c.do("POST", "/v1/ajustes-estoque", map[string]any{"tipo": "saida", "itens": []map[string]any{{"item_id": x.copo, "quantidade": "4"}}}) // 8 → 4 (mínimo 5)
	expect(t, rr, 201)
	expect(t, c.do("POST", "/v1/ajustes-estoque", map[string]any{"tipo": "saida", "itens": []map[string]any{{"item_id": x.copo, "quantidade": "1"}}}), 201)
	expect(t, c.do("POST", "/v1/ajustes-estoque", map[string]any{"tipo": "entrada", "itens": []map[string]any{{"item_id": x.copo, "quantidade": "20"}}}), 201)
	ler("tipo=estoque")
	var avisos int
	for _, e := range pg.Items {
		if e.Tipo == "estoque.abaixo_do_minimo" {
			avisos++
			if e.Carga["saldo"] != "4" || e.Carga["minimo"] != "5" || e.Carga["loja_id"] != b.loja {
				t.Fatalf("carga do estoque baixo: %v", e.Carga)
			}
		}
	}
	if avisos != 1 {
		t.Fatalf("estoque.abaixo_do_minimo: %d aviso(s), esperava 1", avisos)
	}

	// financeiro: criação e baixa da conta
	fb := montarFin(t, c)
	forn := fornecedor(t, c, "42407426000104", "Fornecedor Luz")
	r = c.do("POST", "/v1/financeiro/contas-a-pagar", fb.pagar(map[string]any{"pessoa_id": forn}))
	expect(t, r, 201)
	lid := r.M()["id"].(string)
	if r := c.do("POST", "/v1/financeiro/contas-a-pagar/"+lid+"/baixas", map[string]any{"data": "2026-12-01", "valor": "400,00"}); r.Status >= 300 {
		t.Fatalf("baixa: %d %s", r.Status, r.Body)
	}
	ler("agregado_id=" + lid)
	var tl []string
	for _, e := range pg.Items {
		tl = append(tl, e.Tipo)
		if e.Carga["tipo"] != "pagar" || e.Carga["pessoa_id"] != forn {
			t.Fatalf("carga do lançamento: %v", e.Carga)
		}
	}
	if strings.Join(tl, ",") != "pagamento.baixado,lancamento.criado" {
		t.Fatalf("eventos do lançamento: %v", tl)
	}

	// o consumidor (canal) recebe tudo isso na ordem de gravação de cada agregado
	rodadas(t, h, 40)
	if len(cons.chamadas(uuid.MustParse(id))) < 2 {
		t.Fatal("o consumidor não recebeu os eventos da venda")
	}

	// catálogo e leitura incremental
	var cat []map[string]any
	c.do("GET", "/v1/eventos/catalogo", nil).JSON(&cat)
	if len(cat) < 40 || cat[0]["versao"].(float64) != 1 {
		t.Fatalf("catálogo: %d tipos", len(cat))
	}
	ler("per_page=1")
	ultimo := pg.Items[0].Seq
	ler(fmt.Sprintf("apos=%d", ultimo))
	if pg.Total != 0 {
		t.Fatalf("leitura incremental devolveu %d depois do último", pg.Total)
	}
}

// Todo (entidade, ação) mapeado precisa ter SQL válido nos leitores: um erro de coluna aqui derrubaria a gravação do módulo.
func TestEventosLeitoresDaAuditoria(t *testing.T) {
	h := setup(t)
	_, email := h.empresa("Loja Eventos SQL")
	tid := tenantDe(t, h, email)
	preparaEventos(t, h, nil)
	for _, chave := range eventos.ChavesDeAuditoria() {
		entidade, acao, _ := strings.Cut(chave, ":")
		txEmpresa(t, h, tid, false, func(ctx context.Context, tx pgx.Tx) error {
			if err := eventos.DeAuditoria(ctx, tx, entidade, uuid.New(), acao, []byte(`{"etapa":"venda","numero":1}`)); err != nil {
				return fmt.Errorf("%s: %w", chave, err)
			}
			return nil
		})
	}
	// o que não está mapeado não gera nada (e não custa nada)
	txEmpresa(t, h, tid, false, func(ctx context.Context, tx pgx.Tx) error {
		return eventos.DeAuditoria(ctx, tx, "pedido", uuid.New(), "assinado", nil)
	})
}

// Dois despachantes: enquanto um ainda distribui (linha travada, sem commit) o 1º evento do agregado, o outro não
// pode entregar o 2º antes do 1º.
func TestEventosOrdemComDistribuicaoConcorrente(t *testing.T) {
	h := setup(t)
	_, email := h.empresa("Loja Eventos Ordem Conc")
	tid := tenantDe(t, h, email)
	cons := preparaEventos(t, h, nil)
	x := uuid.New()
	publicar(t, h, tid, x, eventos.VendaCriada, 1)
	publicar(t, h, tid, x, eventos.VendaAtualizada, 2)

	ctx := context.Background()
	outro, err := h.db.Sys.Begin(ctx) // faz o papel do "distribuir" do outro despachante, ainda sem commit
	if err != nil {
		t.Fatal(err)
	}
	if _, err := outro.Exec(ctx, `SELECT 1 FROM eventos WHERE agregado_id = $1 AND tipo = $2 FOR UPDATE`, x, eventos.VendaCriada); err != nil {
		t.Fatal(err)
	}
	rodadas(t, h, 1)
	got := cons.chamadas(x)
	_ = outro.Rollback(ctx)
	if len(got) > 0 {
		t.Fatalf("ordem por agregado quebrada: %s entregue com o evento anterior ainda em distribuição", got[0].Tipo)
	}
	rodadas(t, h, 3) // livre o evento anterior, os dois saem, na ordem
	got = cons.chamadas(x)
	if len(got) != 2 || got[0].Tipo != eventos.VendaCriada || got[1].Tipo != eventos.VendaAtualizada {
		t.Fatalf("depois de livre: %+v", got)
	}
}

// S-04: quem só tem a loja A não lê os eventos (vendas, valores) da loja B, pela API nem pelo MCP; o evento leva a
// loja do documento (não a da sessão) e os cadastros (sem loja) continuam visíveis.
func TestEventosRespeitamLojas(t *testing.T) {
	h := setup(t)
	x := novoCenarioLojas(t, h, "Eventos Lojas")
	perms := append(append([]string{}, gruposAmplos...), "config.eventos")
	soA := usuarioComLojas(t, h, x.admin, "Eventos So A", perms, []string{x.lojaA})
	ambas := usuarioComLojas(t, h, x.admin, "Eventos Ambas", perms, []string{x.lojaA, x.lojaB})

	r := x.adminB.do("POST", "/v1/clientes", map[string]any{"tipo_pessoa": "PF", "nome": "Cliente da B"})
	expect(t, r, 201)
	cli := r.M()["id"].(string)
	r = x.adminB.do("POST", "/v1/servicos", map[string]any{"nome": "Mão de obra B", "custo": "10", "valor_venda": "50,00", "lojas": []map[string]any{{"loja_id": x.lojaB}}})
	expect(t, r, 201)
	srv := r.M()["id"].(string)
	r = x.adminB.do("POST", "/v1/orcamentos", map[string]any{"cliente_id": cli, "data": "2026-11-08", "itens": []map[string]any{{"item_id": srv, "quantidade": "1"}}})
	expect(t, r, 201)
	orcB := r.M()["id"].(string)
	// publicado fora de uma sessão de loja (sem loja ativa), o evento leva mesmo assim a loja do documento
	var tid uuid.UUID
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT tenant_id FROM pedidos WHERE id = $1`, orcB).Scan(&tid); err != nil {
		t.Fatal(err)
	}
	txEmpresa(t, h, tid, true, func(ctx context.Context, tx pgx.Tx) error {
		return eventos.DeAuditoria(ctx, tx, "pedido", uuid.MustParse(orcB), "atualizado", nil)
	})
	var l *string
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT loja_id::text FROM eventos WHERE agregado_id = $1 AND tipo = 'orcamento.atualizado'`, orcB).Scan(&l); err != nil || l == nil || *l != x.lojaB {
		t.Fatalf("loja do evento: %v (esperava a loja B, a do documento): %v", l, err)
	}

	// os eventos sem leitor próprio também levam a loja do documento: transferência (origem) e certificado (a própria loja)
	trf := uuid.New()
	if _, err := h.db.Sys.Exec(context.Background(), `INSERT INTO transferencias (id, tenant_id, numero, loja_origem_id, loja_destino_id) VALUES ($1, $2, 990001, $3, $4)`, trf, tid, x.lojaB, x.lojaA); err != nil {
		t.Fatal(err)
	}
	txEmpresa(t, h, tid, true, func(ctx context.Context, tx pgx.Tx) error {
		if err := eventos.DeAuditoria(ctx, tx, "transferencia", trf, "criado", nil); err != nil {
			return err
		}
		return eventos.DeAuditoria(ctx, tx, "fiscal_loja", uuid.MustParse(x.lojaB), "certificado_removido", nil)
	})
	for _, c := range []struct{ tipo, agregado string }{{eventos.EstoqueTransferido, trf.String()}, {eventos.CertificadoRemovido, x.lojaB}} {
		var l *string
		if err := h.db.Sys.QueryRow(context.Background(), `SELECT loja_id::text FROM eventos WHERE agregado_id = $1 AND tipo = $2`, c.agregado, c.tipo).Scan(&l); err != nil || l == nil || *l != x.lojaB {
			t.Fatalf("loja do evento %s: %v (esperava a loja B, a do documento): %v", c.tipo, l, err)
		}
	}

	type pagina struct {
		Total int
		Items []map[string]any
	}
	lerHTTP := func(c *client) pagina {
		var p pagina
		expect(t, c.do("GET", "/v1/eventos?per_page=500", nil), 200)
		c.do("GET", "/v1/eventos?per_page=500", nil).JSON(&p)
		return p
	}
	soB := func(p pagina) (b, cadastros int) {
		for _, e := range p.Items {
			switch e["loja_id"] {
			case x.lojaB:
				b++
			case nil:
				cadastros++
			}
		}
		return
	}
	if b, cad := soB(lerHTTP(soA)); b != 0 || cad == 0 {
		t.Fatalf("só da loja A: %d eventos da loja B (esperava 0) e %d cadastros (esperava ao menos 1)", b, cad)
	}
	pA := lerHTTP(soA)
	if pA.Total != len(pA.Items) {
		t.Fatalf("total %d diferente dos itens %d: o total conta o que o usuário não vê", pA.Total, len(pA.Items))
	}
	for _, c := range []*client{x.admin, ambas} {
		if b, _ := soB(lerHTTP(c)); b == 0 {
			t.Fatalf("quem acessa a loja B deveria ver os eventos dela")
		}
	}

	// MCP: a chave segue as lojas de quem a criou
	chaveDe := func(c *client, nome string) *mcp.ClientSession {
		return h.sessaoMCPNome(t, c, nome, "mcp:read")
	}
	listar := func(s *mcp.ClientSession) string {
		res, err := s.CallTool(context.Background(), &mcp.CallToolParams{Name: "listar_eventos", Arguments: map[string]any{}})
		if err != nil || res.IsError {
			t.Fatalf("listar_eventos: %v %v", err, res)
		}
		return textoMCP(res)
	}
	if txt := listar(chaveDe(soA, "ev-so-a")); strings.Contains(txt, x.lojaB) {
		t.Fatalf("a chave de quem só tem a loja A leu evento da B: %s", txt)
	}
	if txt := listar(chaveDe(ambas, "ev-ambas")); !strings.Contains(txt, x.lojaB) {
		t.Fatalf("a chave de quem tem as duas lojas deveria ver a B: %s", txt)
	}
}

// pedido:venda_excluida (a venda volta a ser orçamento) gera evento próprio.
func TestEventosVendaRevertidaParaOrcamento(t *testing.T) {
	h := setup(t)
	_, email := h.empresa("Loja Eventos Reverte")
	tid := tenantDe(t, h, email)
	preparaEventos(t, h, nil)
	txEmpresa(t, h, tid, true, func(ctx context.Context, tx pgx.Tx) error {
		return eventos.DeAuditoria(ctx, tx, "pedido", uuid.New(), "venda_excluida", []byte(`{"numero_venda":3,"volta_orcamento":7}`))
	})
	if n := contar(t, h, `SELECT count(*) FROM eventos WHERE tipo = 'venda.revertida_para_orcamento' AND carga->>'volta_orcamento' = '7'`); n != 1 {
		t.Fatalf("eventos venda.revertida_para_orcamento: %d (esperava 1)", n)
	}
}
