package app_test

import (
	"context"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/fiscal"
	"nitrous/api/internal/fiscal/sefaz"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/db/dbtest"
)

// YT-07: emissão em lote das vendas selecionadas.

// emissorLote é a SEFAZ falsa que registra a ordem dos números enviados e rejeita a chamada pedida.
type emissorLote struct {
	*sefazFalsa
	mu        sync.Mutex
	ordem     []int
	chamadas  atomic.Int32
	rejeitaEm atomic.Int32        // número da chamada (1, 2...) a rejeitar; 0 = nenhuma
	cstat     atomic.Int32        // cStat da rejeição (padrão 225)
	aoEnviar  func(chamada int32) // opcional: roda dentro da chamada à SEFAZ, antes da resposta (testes de desligamento)
}

func (e *emissorLote) Autorizar(ctx context.Context, n fiscal.Nota) (fiscal.Retorno, error) {
	e.mu.Lock()
	e.ordem = append(e.ordem, n.Numero)
	e.mu.Unlock()
	c := e.chamadas.Add(1)
	if e.aoEnviar != nil {
		e.aoEnviar(c)
	}
	if c == e.rejeitaEm.Load() {
		e.sefazFalsa.autorizar.Add(1)
		if cs := int(e.cstat.Load()); cs != 0 {
			return fiscal.Retorno{CStat: cs, XMotivo: "Rejeicao de teste"}, nil
		}
		return fiscal.Retorno{CStat: 225, XMotivo: "Rejeicao: falha no schema XML (teste)"}, nil
	}
	return e.sefazFalsa.Autorizar(ctx, n)
}

type cenarioLote struct {
	h *harness
	c *client
	x cenarioFiscal
	e *emissorLote
}

func novoCenarioLote(t *testing.T, nome string) cenarioLote {
	t.Helper()
	e := &emissorLote{sefazFalsa: &sefazFalsa{}}
	h, c, x := cenarioEmissao(t, nome, func(sefaz.Config) (fiscal.Emissor, error) { return e, nil }, false)
	cfg := configBody(map[string]any{"crt": 1, "uf": "BA", "cidade": "Salvador", "codigo_municipio": "2927408", "csc": "12345678901234567890123456789012"})
	expect(t, c.do("PUT", "/v1/fiscal/config", cfg), 200)
	h.app.Fiscal.ConfigurarPausaLote(0)
	return cenarioLote{h, c, x, e}
}

func (s cenarioLote) venda(t *testing.T, cli *client) string {
	t.Helper()
	if cli == nil {
		cli = s.c
	}
	formas := formasPorTipo(t, s.c)
	cons := cli.do("POST", "/v1/clientes", map[string]any{"tipo_pessoa": "PF", "nome": "Consumidor final"})
	expect(t, cons, 201)
	r := cli.do("POST", "/v1/vendas", map[string]any{"cliente_id": cons.M()["id"], "data": br.Hoje(), "condicao": "avista",
		"itens":    []map[string]any{{"item_id": s.x.arroz, "quantidade": "1"}},
		"parcelas": []map[string]any{{"vencimento": br.Hoje(), "valor": "15,60", "forma_id": formas["dinheiro"]}}})
	expect(t, r, 201)
	return r.M()["id"].(string)
}

func (s cenarioLote) criar(t *testing.T, cli *client, modelo int, emitir *bool, ids ...string) resp {
	t.Helper()
	corpo := map[string]any{"modelo": modelo, "pedido_ids": ids}
	if emitir != nil {
		corpo["emitir"] = *emitir
	}
	return cli.do("POST", "/v1/fiscal/notas-lote", corpo)
}

// espera o lote sair de andamento e devolve o JSON dele.
func (s cenarioLote) esperar(t *testing.T, cli *client, id string) map[string]any {
	t.Helper()
	var out map[string]any
	dbtest.Esperar(t, func() bool {
		r := cli.do("GET", "/v1/fiscal/notas-lote/"+id, nil)
		expect(t, r, 200)
		st := r.M()["status"]
		out = r.M()
		return st != "pendente" && st != "executando"
	}, 40*time.Second, func() string { return "o lote não terminou" })
	return out
}

func itensPorPedido(lote map[string]any) map[string]map[string]any {
	out := map[string]map[string]any{}
	for _, raw := range lote["itens"].([]any) {
		it := raw.(map[string]any)
		out[it["pedido_id"].(string)] = it
	}
	return out
}

func contagem(lote map[string]any, campo string) int {
	return int(lote["contagem"].(map[string]any)[campo].(float64))
}

func TestLoteNotasMistoOrdemEIdempotencia(t *testing.T) {
	s := novoCenarioLote(t, "Lote Misto")
	c := s.c
	// v0 já tem NFC-e autorizada (pelo caminho avulso): o lote não gera outra.
	v0 := s.venda(t, nil)
	g := c.do("POST", "/v1/fiscal/nfce/de-venda", map[string]any{"pedido_id": v0})
	expect(t, g, 201)
	expect(t, c.do("POST", "/v1/fiscal/nfce/"+g.M()["id"].(string)+"/emitir", nil), 200)
	// orçamento não gera nota
	cons := c.do("POST", "/v1/clientes", map[string]any{"tipo_pessoa": "PF", "nome": "Cliente orçamento"})
	expect(t, cons, 201)
	orc := c.do("POST", "/v1/orcamentos", map[string]any{"cliente_id": cons.M()["id"], "data": br.Hoje(), "itens": []map[string]any{{"item_id": s.x.arroz, "quantidade": "1"}}})
	expect(t, orc, 201)

	v := []string{s.venda(t, nil), s.venda(t, nil), s.venda(t, nil), s.venda(t, nil)}
	s.e.ordem = nil                                                           // só as vendas do lote contam
	s.e.rejeitaEm.Store(s.e.chamadas.Load() + 3)                              // a terceira venda do lote a ser enviada é rejeitada
	ids := []string{v[3], v0, v[1], orc.M()["id"].(string), v[0], v[2], v[1]} // fora de ordem e com repetida
	r := s.criar(t, c, 65, nil, ids...)
	expect(t, r, 202)
	lote := s.esperar(t, c, r.M()["id"].(string))
	if lote["status"] != "concluido" || contagem(lote, "total") != 6 || contagem(lote, "autorizadas") != 3 || contagem(lote, "rejeitadas") != 1 || contagem(lote, "puladas") != 2 || contagem(lote, "pendentes") != 0 {
		t.Fatalf("resultado do lote: %v", lote)
	}
	itens := itensPorPedido(lote)
	if it := itens[v0]; it["status"] != "pulada" || !strings.Contains(it["motivo"].(string), "já tem") || it["nota_id"] == nil {
		t.Fatalf("venda com nota: %v", it)
	}
	if it := itens[orc.M()["id"].(string)]; it["status"] != "pulada" || !strings.Contains(it["motivo"].(string), "venda") {
		t.Fatalf("orçamento: %v", it)
	}
	// a ordem do envio é a da venda (numeração crescente), e a 3ª foi a rejeitada
	if !slices.IsSorted(s.e.ordem) || len(s.e.ordem) != 4 {
		t.Fatalf("ordem de envio: %v", s.e.ordem)
	}
	rej := itens[v[2]]
	if rej["status"] != "rejeitada" || !strings.Contains(rej["motivo"].(string), "schema") || rej["nota_id"] == nil {
		t.Fatalf("rejeitada: %v", rej)
	}
	for _, i := range []int{0, 1, 3} {
		if it := itens[v[i]]; it["status"] != "autorizada" || it["nota_id"] == nil || it["nota_numero"] == nil {
			t.Fatalf("venda %d: %v", i, it)
		}
	}
	// o lote aparece na lista, sem as vendas
	var lista []map[string]any
	c.do("GET", "/v1/fiscal/notas-lote", nil).JSON(&lista)
	if len(lista) != 1 || lista[0]["id"] != lote["id"] || len(lista[0]["itens"].([]any)) != 0 {
		t.Fatalf("lista de lotes: %v", lista)
	}

	// Idempotência: outro lote com as mesmas vendas não duplica nota; a rejeitada é reemitida (mesma nota).
	s.e.rejeitaEm.Store(0)
	envios := s.e.autorizar.Load()
	r2 := s.criar(t, c, 65, nil, v[0], v[1], v[2], v[3], v0)
	expect(t, r2, 202)
	l2 := s.esperar(t, c, r2.M()["id"].(string))
	if contagem(l2, "autorizadas") != 1 || contagem(l2, "puladas") != 4 || s.e.autorizar.Load() != envios+1 {
		t.Fatalf("segundo lote: %v (envios %d→%d)", l2, envios, s.e.autorizar.Load())
	}
	if it := itensPorPedido(l2)[v[2]]; it["nota_id"] != rej["nota_id"] {
		t.Fatalf("a rejeitada deve ser reemitida na mesma nota: %v / %v", it, rej)
	}
	for _, p := range append(v, v0) {
		var n int
		s.h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM notas_fiscais WHERE pedido_id=$1 AND modelo=65 AND status<>'cancelada'`, p).Scan(&n)
		if n != 1 {
			t.Fatalf("a venda %s ficou com %d notas", p, n)
		}
	}
}

func TestLoteNotasRepetirRejeitadas(t *testing.T) {
	s := novoCenarioLote(t, "Lote Repetir")
	c := s.c
	v := []string{s.venda(t, nil), s.venda(t, nil), s.venda(t, nil)}
	s.e.rejeitaEm.Store(2)
	r := s.criar(t, c, 65, nil, v...)
	expect(t, r, 202)
	id := r.M()["id"].(string)
	lote := s.esperar(t, c, id)
	if contagem(lote, "rejeitadas") != 1 || contagem(lote, "autorizadas") != 2 {
		t.Fatalf("lote: %v", lote)
	}
	s.e.rejeitaEm.Store(0)
	envios := s.e.autorizar.Load()
	rr := c.do("POST", "/v1/fiscal/notas-lote/"+id+"/repetir", nil)
	expect(t, rr, 202)
	lote = s.esperar(t, c, id)
	if contagem(lote, "autorizadas") != 3 || contagem(lote, "rejeitadas") != 0 || s.e.autorizar.Load() != envios+1 {
		t.Fatalf("depois de repetir: %v", lote)
	}
	// nada mais a repetir
	expect(t, c.do("POST", "/v1/fiscal/notas-lote/"+id+"/repetir", nil), 409)
	// cancelar lote terminado também recusa
	expect(t, c.do("POST", "/v1/fiscal/notas-lote/"+id+"/cancelar", nil), 409)
}

func TestLoteNotasCancelaOQueFalta(t *testing.T) {
	s := novoCenarioLote(t, "Lote Cancelar")
	c := s.c
	v := []string{s.venda(t, nil), s.venda(t, nil), s.venda(t, nil)}
	s.e.segura = make(chan struct{})
	r := s.criar(t, c, 65, nil, v...)
	expect(t, r, 202)
	id := r.M()["id"].(string)
	// a primeira venda está no ar
	dbtest.Esperar(t, func() bool { return s.e.autorizar.Load() == 1 }, 4*time.Second, func() string { return "o lote não começou" })
	if s.e.autorizar.Load() != 1 {
		t.Fatal("o lote não começou")
	}
	cn := c.do("POST", "/v1/fiscal/notas-lote/"+id+"/cancelar", nil)
	expect(t, cn, 200)
	if cn.M()["cancelando"] != true {
		t.Fatalf("o cancelamento deve ficar anotado enquanto a venda atual termina: %s", cn.Body)
	}
	close(s.e.segura)
	lote := s.esperar(t, c, id)
	if lote["status"] != "cancelado" || contagem(lote, "autorizadas") != 1 || contagem(lote, "canceladas") != 2 || s.e.autorizar.Load() != 1 {
		t.Fatalf("lote cancelado: %v", lote)
	}
}

func TestLoteNotasSoRascunhos(t *testing.T) {
	s := novoCenarioLote(t, "Lote Rascunhos")
	c := s.c
	a, b := s.venda(t, nil), s.venda(t, nil)
	nao := false
	r := s.criar(t, c, 65, &nao, a, b)
	expect(t, r, 202)
	lote := s.esperar(t, c, r.M()["id"].(string))
	if contagem(lote, "geradas") != 2 || s.e.autorizar.Load() != 0 {
		t.Fatalf("emitir=false deve só gerar: %v", lote)
	}
	// um lote em andamento segura a venda: outro lote com ela a pula
	var n int
	s.h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM notas_fiscais WHERE status='rascunho' AND modelo=65`).Scan(&n)
	if n != 2 {
		t.Fatalf("rascunhos: %d", n)
	}
	// emitir depois reaproveita os rascunhos (mesmo número, sem gerar outra nota)
	r = s.criar(t, c, 65, nil, a, b)
	expect(t, r, 202)
	lote = s.esperar(t, c, r.M()["id"].(string))
	s.h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM notas_fiscais WHERE modelo=65`).Scan(&n)
	if contagem(lote, "autorizadas") != 2 || n != 2 {
		t.Fatalf("emissão dos rascunhos: %v (%d notas)", lote, n)
	}
}

func TestLoteNotasPermissoesELojas(t *testing.T) {
	s := novoCenarioLote(t, "Lote Permissoes")
	c := s.c
	var me map[string]any
	c.do("GET", "/v1/auth/me", nil).JSON(&me)
	lojaA := me["loja_atual"].(map[string]any)["id"].(string)
	r := c.do("POST", "/v1/lojas", map[string]any{"nome": "Filial Lote", "cnpj": "11222333000181"})
	expect(t, r, 201)
	lojaB := r.M()["id"].(string)
	vA := s.venda(t, nil)

	semEmitir := usuarioComLojas(t, s.h, c, "Sem emitir", []string{"fiscal.notas.ver", "fiscal.notas.criar", "vendas.vendas.ver"}, []string{lojaA})
	sem := s.criar(t, semEmitir, 65, nil, vA)
	expect(t, sem, 403)
	nao := false
	expect(t, s.criar(t, semEmitir, 65, &nao, vA), 202) // só gerar rascunho vale com «criar»
	somenteVer := usuarioComLojas(t, s.h, c, "Só ver", []string{"fiscal.notas.ver"}, []string{lojaA})
	expect(t, s.criar(t, somenteVer, 65, &nao, vA), 403)

	// uma venda da loja B, a quem só tem a loja A: o lote inteiro é recusado, sem tocar em nota
	vB := s.venda(t, nil)
	if _, err := s.h.db.Sys.Exec(context.Background(), `UPDATE pedidos SET loja_id=$2 WHERE id=$1`, vB, lojaB); err != nil {
		t.Fatal(err)
	}
	soA := usuarioComLojas(t, s.h, c, "So A lote", gruposAmplos, []string{lojaA})
	expect(t, s.criar(t, soA, 65, &nao, vA, vB), 403)
	var n int
	s.h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM notas_fiscais WHERE pedido_id=$1`, vB).Scan(&n)
	if n != 0 {
		t.Fatal("gerou nota de uma loja sem acesso")
	}
}

func TestIsolamentoLoteNotas(t *testing.T) {
	s := novoCenarioLote(t, "Lote Isola A")
	b, _ := s.h.empresa("Lote Isola B")
	v, v2 := s.venda(t, nil), s.venda(t, nil)
	nao := false
	r := s.criar(t, s.c, 65, &nao, v)
	expect(t, r, 202)
	id := r.M()["id"].(string)
	s.esperar(t, s.c, id)
	expect(t, b.do("GET", "/v1/fiscal/notas-lote/"+id, nil), 404)
	expect(t, b.do("POST", "/v1/fiscal/notas-lote/"+id+"/cancelar", nil), 404)
	expect(t, b.do("POST", "/v1/fiscal/notas-lote/"+id+"/repetir", nil), 404)
	var lista []map[string]any
	b.do("GET", "/v1/fiscal/notas-lote", nil).JSON(&lista)
	if len(lista) != 0 {
		t.Fatal("B viu lote da A")
	}
	expect(t, s.criar(t, b, 65, &nao, v), 422)

	ctx := context.Background()
	var tenantB, lojaB string
	s.h.db.Sys.QueryRow(ctx, `SELECT id::text FROM tenants WHERE nome = 'Lote Isola B'`).Scan(&tenantB)
	s.h.db.Sys.QueryRow(ctx, `SELECT id::text FROM lojas WHERE tenant_id = $1`, tenantB).Scan(&lojaB)
	_, err := s.h.db.Sys.Exec(ctx, `INSERT INTO notas_lote_itens (tenant_id, lote_id, pedido_id, loja_id, ordem) SELECT $1, $2, $3, $4, 9`, tenantB, id, v2, lojaB)
	if err == nil || !strings.Contains(err.Error(), "tenant_fk") {
		t.Fatalf("FK composta deveria barrar: %v", err)
	}
	for _, tabela := range []string{"notas_lotes", "notas_lote_itens"} {
		var n int
		if err := s.h.db.App.QueryRow(ctx, `SELECT count(*) FROM `+tabela).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n != 0 {
			t.Fatalf("RLS falhou em %s: %d linhas sem tenant", tabela, n)
		}
	}
}

func TestLoteNotasPerdidoViraInterrompido(t *testing.T) {
	s := novoCenarioLote(t, "Lote Perdido")
	v := s.venda(t, nil)
	nao := false
	r := s.criar(t, s.c, 65, &nao, v)
	expect(t, r, 202)
	id := r.M()["id"].(string)
	s.esperar(t, s.c, id)
	// simula a queda do processo no meio: lote «executando» sem batimento e venda «processando»
	ctx := context.Background()
	if _, err := s.h.db.Sys.Exec(ctx, `UPDATE notas_lotes SET status='executando', concluido_em=NULL, atualizado_em=now()-interval '10 minutes' WHERE id=$1`, id); err != nil {
		t.Fatal(err)
	}
	if _, err := s.h.db.Sys.Exec(ctx, `UPDATE notas_lote_itens SET status='processando', nota_id=NULL, nota_numero=NULL WHERE lote_id=$1`, id); err != nil {
		t.Fatal(err)
	}
	if _, err := s.h.db.Sys.Exec(ctx, `DELETE FROM notas_fiscais WHERE pedido_id=$1`, v); err != nil {
		t.Fatal(err)
	}
	g := s.c.do("GET", "/v1/fiscal/notas-lote/"+id, nil)
	expect(t, g, 200)
	if g.M()["status"] != "interrompido" || contagem(g.M(), "pendentes") != 1 {
		t.Fatalf("lote perdido: %s", g.Body)
	}
	expect(t, s.c.do("POST", "/v1/fiscal/notas-lote/"+id+"/repetir", nil), 202)
	lote := s.esperar(t, s.c, id)
	if contagem(lote, "geradas") != 1 {
		t.Fatalf("depois de continuar: %v", lote)
	}
}

func TestMCPLoteNotas(t *testing.T) {
	h, c, x := cenarioEmissao(t, "Lote MCP", nil, true)
	h.app.Fiscal.ConfigurarPausaLote(0)
	s := cenarioLote{h, c, x, nil}
	v := []string{s.venda(t, nil), s.venda(t, nil)}
	regrasMCP(t, c, true, map[string]string{"fiscal": "liberar"})
	sess := h.sessaoMCP(t, c, "mcp:read", "mcp:write")
	leitura := h.sessaoMCP(t, c)
	ctx := context.Background()
	args := map[string]any{"modelo": 65, "pedido_ids": v}
	if res, _ := leitura.CallTool(ctx, &mcp.CallToolParams{Name: "gerar_notas_em_lote", Arguments: args}); !res.IsError {
		t.Fatalf("mcp:read não gera lote: %s", textoMCP(res))
	}
	res, _ := sess.CallTool(ctx, &mcp.CallToolParams{Name: "gerar_notas_em_lote", Arguments: args})
	if res.IsError || !strings.Contains(textoMCP(res), `"modelo":65`) {
		t.Fatalf("gerar_notas_em_lote: %s", textoMCP(res))
	}
	id := strings.Split(strings.Split(textoMCP(res), `"id":"`)[1], `"`)[0]
	lote := s.esperar(t, c, id)
	if contagem(lote, "autorizadas") != 2 {
		t.Fatalf("lote pelo MCP: %v", lote)
	}
	res, _ = leitura.CallTool(ctx, &mcp.CallToolParams{Name: "ver_lote_notas", Arguments: map[string]any{"id": id}})
	if res.IsError || !strings.Contains(textoMCP(res), `"autorizadas":2`) {
		t.Fatalf("ver_lote_notas: %s", textoMCP(res))
	}
}

// notaDaVenda devolve o id da nota ativa da venda (leitura direta, para os testes).
func (s cenarioLote) notaDaVenda(t *testing.T, venda string) string {
	t.Helper()
	var id string
	dbtest.Esperar(t, func() bool {
		return s.h.db.Sys.QueryRow(context.Background(), `SELECT id::text FROM notas_fiscais WHERE pedido_id=$1 AND modelo=65 AND deleted_at IS NULL LIMIT 1`, venda).Scan(&id) == nil
	}, 4*time.Second, func() string { return "a venda não ganhou nota" })
	return id
}

func (s cenarioLote) noAr(t *testing.T) {
	t.Helper()
	dbtest.Esperar(t, func() bool { return s.e.autorizar.Load() >= 1 }, 4*time.Second, func() string { return "nenhuma venda chegou à SEFAZ" })
}

func TestLoteNotasPausaPor656EContinua(t *testing.T) {
	s := novoCenarioLote(t, "Lote 656")
	v := []string{s.venda(t, nil), s.venda(t, nil), s.venda(t, nil), s.venda(t, nil)}
	s.e.cstat.Store(656)
	s.e.rejeitaEm.Store(2)
	r := s.criar(t, s.c, 65, nil, v...)
	expect(t, r, 202)
	id := r.M()["id"].(string)
	lote := s.esperar(t, s.c, id)
	if lote["status"] != "pausado" || !strings.Contains(lote["pausa_motivo"].(string), "656") {
		t.Fatalf("656 deve pausar o lote: %v", lote)
	}
	if contagem(lote, "autorizadas") != 1 || contagem(lote, "rejeitadas") != 0 || contagem(lote, "pendentes") != 3 {
		t.Fatalf("a venda do 656 e as seguintes ficam na fila, sem rejeição: %v", lote)
	}
	if s.e.autorizar.Load() != 2 {
		t.Fatalf("nada pode ir à SEFAZ depois do 656: %d envios", s.e.autorizar.Load())
	}
	s.e.rejeitaEm.Store(0)
	expect(t, s.c.do("POST", "/v1/fiscal/notas-lote/"+id+"/repetir", nil), 202)
	lote = s.esperar(t, s.c, id)
	if lote["status"] != "concluido" || contagem(lote, "autorizadas") != 4 {
		t.Fatalf("depois de continuar: %v", lote)
	}
	for _, p := range v {
		var n int
		s.h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM notas_fiscais WHERE pedido_id=$1 AND modelo=65 AND status<>'cancelada'`, p).Scan(&n)
		if n != 1 {
			t.Fatalf("a venda %s ficou com %d notas", p, n)
		}
	}
}

func TestLoteNotasPausaPorFalhasDeComunicacao(t *testing.T) {
	s := novoCenarioLote(t, "Lote Comunicacao")
	v := []string{s.venda(t, nil), s.venda(t, nil), s.venda(t, nil), s.venda(t, nil), s.venda(t, nil)}
	s.e.cai.Store(true)
	r := s.criar(t, s.c, 65, nil, v...)
	expect(t, r, 202)
	id := r.M()["id"].(string)
	lote := s.esperar(t, s.c, id)
	if lote["status"] != "pausado" || contagem(lote, "rejeitadas") != 0 || contagem(lote, "autorizadas") != 0 || contagem(lote, "pendentes") != 5 {
		t.Fatalf("falhas de comunicação pausam sem rejeitar: %v", lote)
	}
	if s.e.autorizar.Load() != 3 {
		t.Fatalf("a fila deve parar na 3ª falha seguida: %d envios", s.e.autorizar.Load())
	}
	s.e.cai.Store(false)
	expect(t, s.c.do("POST", "/v1/fiscal/notas-lote/"+id+"/repetir", nil), 202)
	lote = s.esperar(t, s.c, id)
	if lote["status"] != "concluido" || contagem(lote, "autorizadas") != 5 {
		t.Fatalf("depois de voltar a rede: %v", lote)
	}
	for _, p := range v {
		var n int
		s.h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM notas_fiscais WHERE pedido_id=$1 AND modelo=65 AND status<>'cancelada'`, p).Scan(&n)
		if n != 1 {
			t.Fatalf("a venda %s ficou com %d notas", p, n)
		}
	}
}

func TestLoteNotasContingenciaOfflineNoLote(t *testing.T) {
	h, c, x := cenarioEmissao(t, "Lote Offline", nil, true)
	h.app.Fiscal.ConfigurarPausaLote(0)
	s := cenarioLote{h, c, x, nil}
	cfg := configBody(map[string]any{"razao_social": "SIMULAR INDISPONIBILIDADE", "crt": 1, "uf": "BA", "cidade": "Salvador", "codigo_municipio": "2927408", "csc": "12345678901234567890123456789012"})
	expect(t, c.do("PUT", "/v1/fiscal/config", cfg), 200)
	v := []string{s.venda(t, nil), s.venda(t, nil)}
	r := s.criar(t, c, 65, nil, v...)
	expect(t, r, 202)
	id := r.M()["id"].(string)
	lote := s.esperar(t, c, id)
	if lote["status"] != "concluido" || contagem(lote, "geradas") != 2 || contagem(lote, "rejeitadas") != 0 {
		t.Fatalf("a contingência offline não é rejeição: %v", lote)
	}
	for _, p := range v {
		if it := itensPorPedido(lote)[p]; !strings.Contains(it["motivo"].(string), "contingência") || it["nota_id"] == nil {
			t.Fatalf("item em contingência: %v", it)
		}
	}
	// a SEFAZ volta e a fila de contingência transmite: o lote passa a mostrar a nota autorizada
	cfg["razao_social"] = "Loja Bahia"
	expect(t, c.do("PUT", "/v1/fiscal/config", cfg), 200)
	for _, p := range v {
		expect(t, c.do("POST", "/v1/fiscal/nfce/"+itensPorPedido(lote)[p]["nota_id"].(string)+"/emitir", nil), 200)
	}
	g := c.do("GET", "/v1/fiscal/notas-lote/"+id, nil)
	expect(t, g, 200)
	if contagem(g.M(), "autorizadas") != 2 || contagem(g.M(), "geradas") != 0 {
		t.Fatalf("o lote deve acompanhar a nota transmitida: %v", g.M())
	}
}

func TestLoteNotasContraEmissaoAvulsaDaMesmaVenda(t *testing.T) {
	s := novoCenarioLote(t, "Lote Avulsa")
	v := s.venda(t, nil)
	s.e.segura = make(chan struct{})
	r := s.criar(t, s.c, 65, nil, v)
	expect(t, r, 202)
	s.noAr(t)
	nota := s.notaDaVenda(t, v)
	// o lote está com a nota no ar: a emissão avulsa e outra geração não passam por cima
	expect(t, s.c.do("POST", "/v1/fiscal/nfce/"+nota+"/emitir", nil), 409)
	expect(t, s.c.do("POST", "/v1/fiscal/nfce/de-venda", map[string]any{"pedido_id": v}), 409)
	close(s.e.segura)
	lote := s.esperar(t, s.c, r.M()["id"].(string))
	if contagem(lote, "autorizadas") != 1 || s.e.autorizar.Load() != 1 {
		t.Fatalf("a nota deve sair uma vez só: %v (envios %d)", lote, s.e.autorizar.Load())
	}
}

func TestLoteNotasDoisLotesComAMesmaVenda(t *testing.T) {
	s := novoCenarioLote(t, "Lote Dois")
	v := []string{s.venda(t, nil), s.venda(t, nil)}
	s.e.segura = make(chan struct{})
	r1 := s.criar(t, s.c, 65, nil, v...)
	expect(t, r1, 202)
	s.noAr(t)
	r2 := s.criar(t, s.c, 65, nil, v...)
	expect(t, r2, 202)
	l2 := s.esperar(t, s.c, r2.M()["id"].(string))
	if contagem(l2, "puladas") != 2 || !strings.Contains(l2["itens"].([]any)[0].(map[string]any)["motivo"].(string), "outro lote") {
		t.Fatalf("o segundo lote deve pular as vendas do primeiro: %v", l2)
	}
	close(s.e.segura)
	l1 := s.esperar(t, s.c, r1.M()["id"].(string))
	if contagem(l1, "autorizadas") != 2 || s.e.autorizar.Load() != 2 {
		t.Fatalf("primeiro lote: %v (envios %d)", l1, s.e.autorizar.Load())
	}
}

func TestLoteNotasCriadorSemVerRecebeOLote(t *testing.T) {
	s := novoCenarioLote(t, "Lote Sem Ver")
	var me map[string]any
	s.c.do("GET", "/v1/auth/me", nil).JSON(&me)
	loja := me["loja_atual"].(map[string]any)["id"].(string)
	u := usuarioComLojas(t, s.h, s.c, "Sem ver lote", []string{"fiscal.notas.criar", "fiscal.notas.emitir", "vendas.vendas.ver"}, []string{loja})
	r := s.criar(t, u, 65, nil, s.venda(t, nil))
	expect(t, r, 202)
	id := r.M()["id"].(string)
	if id == "" || r.M()["contagem"] == nil {
		t.Fatalf("o criador recebe o lote: %s", r.Body)
	}
	expect(t, u.do("GET", "/v1/fiscal/notas-lote/"+id, nil), 403)
	s.esperar(t, s.c, id)
}

// ROB-13: o desligamento acorda a pausa entre vendas; o lote fica «interrompido» (não «concluído») e continua com «tentar de novo».
func TestLoteNotasDesligamentoNaPausaViraInterrompido(t *testing.T) {
	s := novoCenarioLote(t, "Lote Desliga")
	v := []string{s.venda(t, nil), s.venda(t, nil)}
	fim, desligar := context.WithCancel(context.Background())
	defer desligar()
	s.h.app.Fiscal.PararLotesCom(fim)
	s.h.app.Fiscal.ConfigurarPausaLote(time.Hour) // a pausa não acabaria sozinha
	r := s.criar(t, s.c, 65, nil, v...)
	expect(t, r, 202)
	id := r.M()["id"].(string)
	dbtest.Esperar(t, func() bool { return s.e.chamadas.Load() >= 1 }, 30*time.Second, func() string { return "a primeira venda não foi à SEFAZ" })
	desligar()
	lote := s.esperar(t, s.c, id)
	if lote["status"] != "interrompido" || contagem(lote, "autorizadas") != 1 || contagem(lote, "pendentes") != 1 {
		t.Fatalf("desligar na pausa deve interromper o lote: %v", lote)
	}
	s.h.app.Fiscal.PararLotesCom(context.Background())
	s.h.app.Fiscal.ConfigurarPausaLote(0)
	expect(t, s.c.do("POST", "/v1/fiscal/notas-lote/"+id+"/repetir", nil), 202)
	lote = s.esperar(t, s.c, id)
	if lote["status"] != "concluido" || contagem(lote, "autorizadas") != 2 {
		t.Fatalf("depois de continuar: %v", lote)
	}
}

// ROB-13: o desligamento no meio de uma venda não perde o resultado dela: a venda grava o que a SEFAZ respondeu e o lote fica «interrompido».
func TestLoteNotasDesligamentoNoMeioDaVendaGravaOResultado(t *testing.T) {
	s := novoCenarioLote(t, "Lote Desliga Meio")
	v := []string{s.venda(t, nil), s.venda(t, nil)}
	fim, desligar := context.WithCancel(context.Background())
	defer desligar()
	s.h.app.Fiscal.PararLotesCom(fim)
	s.e.aoEnviar = func(c int32) {
		if c == 1 {
			desligar() // SIGTERM no meio do envio da primeira venda
		}
	}
	r := s.criar(t, s.c, 65, nil, v...)
	expect(t, r, 202)
	id := r.M()["id"].(string)
	lote := s.esperar(t, s.c, id)
	if lote["status"] != "interrompido" || contagem(lote, "autorizadas") != 1 || contagem(lote, "pendentes") != 1 {
		t.Fatalf("a venda em andamento grava o resultado e o lote para: %v", lote)
	}
	for _, it := range itensPorPedido(lote) {
		if it["status"] == "processando" || it["status"] == "pulada" {
			t.Fatalf("item ficou %v: %v", it["status"], it)
		}
	}
	s.h.app.Fiscal.PararLotesCom(context.Background())
	expect(t, s.c.do("POST", "/v1/fiscal/notas-lote/"+id+"/repetir", nil), 202)
	lote = s.esperar(t, s.c, id)
	if lote["status"] != "concluido" || contagem(lote, "autorizadas") != 2 || contagem(lote, "puladas") != 0 {
		t.Fatalf("depois de continuar: %v", lote)
	}
}
