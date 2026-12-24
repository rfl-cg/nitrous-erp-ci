package app_test

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"testing/iotest"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/fiscal/notas"
	"nitrous/api/internal/platform/idempotencia"
)

// doRaw manda o corpo como está, com tipo de conteúdo e (opcional) Idempotency-Key.
func (c *client) doRaw(method, path, tipo, chave string, corpo []byte) resp {
	c.h.t.Helper()
	req, _ := http.NewRequest(method, c.h.srv.URL+path, bytes.NewReader(corpo))
	if tipo != "" {
		req.Header.Set("Content-Type", tipo)
	}
	if chave != "" {
		req.Header.Set("Idempotency-Key", chave)
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	return c.send(req)
}

func (c *client) doChave(method, path, chave string, body any) resp {
	c.h.t.Helper()
	b, _ := json.Marshal(body)
	return c.doRaw(method, path, "application/json", chave, b)
}

// Mesma chave e mesmo corpo devolvem a resposta original; corpo diferente dá 422; erro não gasta a chave.
func TestIdempotencyKeyPedidos(t *testing.T) {
	h := setup(t)
	c, email := h.empresa("Loja Idem Pedidos")
	tid := tenantDe(t, h, email)
	x := montarVendas(t, c)
	orc := func(qtd string) map[string]any {
		return map[string]any{"cliente_id": x.cliente, "data": "2026-11-09", "itens": []map[string]any{{"item_id": x.arroz, "quantidade": qtd}}}
	}
	docs := func() int {
		return contar(t, h, `SELECT count(*) FROM pedidos WHERE tenant_id = $1 AND etapa = 'orcamento'`, tid)
	}

	r1 := c.doChave("POST", "/v1/orcamentos", "campo-0001", orc("1"))
	expect(t, r1, 201)
	r2 := c.doChave("POST", "/v1/orcamentos", "campo-0001", orc("1"))
	expect(t, r2, 201)
	if r1.M()["id"] != r2.M()["id"] || !bytes.Equal(r1.Body, r2.Body) || r2.Header.Get("Idempotent-Replayed") != "true" || r1.Header.Get("Idempotent-Replayed") != "" {
		t.Fatalf("repetição não devolveu o original: %s | %s", r1.Body, r2.Body)
	}
	if docs() != 1 {
		t.Fatalf("a repetição criou outro documento: %d", docs())
	}
	// o mesmo conteúdo com outra formatação do JSON (espaços, ordem) é o mesmo corpo
	reordenado := []byte(fmt.Sprintf(`{ "itens": [ {"quantidade":"1","item_id":"%s"} ], "data":"2026-11-09", "cliente_id":"%s" }`, x.arroz, x.cliente))
	r3 := c.doRaw("POST", "/v1/orcamentos", "application/json", "campo-0001", reordenado)
	expect(t, r3, 201)
	if r3.M()["id"] != r1.M()["id"] {
		t.Fatal("JSON reformatado deveria ser o mesmo corpo")
	}

	// Ambos os corpos virariam o mesmo JSON canônico se o último membro vencesse.
	for _, duplicado := range [][]byte{
		bytes.Replace(reordenado, []byte(`"data":`), []byte(`"d\u0061ta":"2026-11-08","data":`), 1),
		bytes.Replace(reordenado, []byte(`"quantidade":`), []byte(`"quantidade":"2","quantidade":`), 1),
		bytes.Replace(reordenado, []byte(`"quantidade":"1"`), []byte(`"quantidade":"1","QUANTIDADE":"2"`), 1),
		bytes.Replace(reordenado, []byte(`"quantidade":"1"`), []byte(`"QUANTIDADE":"2","quantidade":"1"`), 1),
		bytes.Replace(reordenado, []byte(`"itens":`), []byte(`"iten\u017f":[],"itens":`), 1),
	} {
		for _, chave := range []string{"campo-0001", "campo-duplicado"} {
			r := c.doRaw("POST", "/v1/orcamentos", "application/json", chave, duplicado)
			expect(t, r, 422)
			if !bytes.Contains(r.Body, []byte("membros repetidos")) || r.Header.Get("Idempotent-Replayed") != "" || docs() != 1 {
				t.Fatalf("JSON com membros repetidos: %s (docs %d)", r.Body, docs())
			}
		}
	}

	// corpo diferente com a mesma chave: 422, e nada é criado
	r := c.doChave("POST", "/v1/orcamentos", "campo-0001", orc("2"))
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "Idempotency-Key") || docs() != 1 {
		t.Fatalf("422: %s (docs %d)", r.Body, docs())
	}
	// a chave vale por operação: a mesma chave em /vendas cria uma venda
	expect(t, c.doChave("POST", "/v1/vendas", "campo-0001", orc("1")), 201)
	// sem chave, cada chamada cria o seu
	expect(t, c.doChave("POST", "/v1/orcamentos", "", orc("1")), 201)
	expect(t, c.doChave("POST", "/v1/orcamentos", "", orc("1")), 201)
	if docs() != 3 {
		t.Fatalf("esperava 3 orçamentos, tem %d", docs())
	}

	// resposta de erro não fica guardada: corrige o corpo e repete com a mesma chave
	ruim := map[string]any{"cliente_id": x.cliente, "data": "2026-11-09", "itens": []map[string]any{}}
	if r := c.doChave("POST", "/v1/orcamentos", "campo-erro", ruim); r.Status < 400 {
		t.Fatalf("pedido sem itens foi aceito: %d", r.Status)
	}
	expect(t, c.doChave("POST", "/v1/orcamentos", "campo-erro", orc("1")), 201)

	expect(t, c.doRaw("POST", "/v1/orcamentos", "application/json", "campo-duplicado", reordenado), 201)
	if docs() != 5 {
		t.Fatal("o JSON recusado não deve reservar a chave")
	}

	// chave inválida (tamanho e caracteres) é 422
	expect(t, c.doChave("POST", "/v1/orcamentos", strings.Repeat("k", 65), orc("1")), 422)
	expect(t, c.doChave("POST", "/v1/orcamentos", "com espaço", orc("1")), 422)
	// o cabeçalho aparece no OpenAPI
	spec := c.do("GET", "/v1/openapi.json", nil)
	if !bytes.Contains(spec.Body, []byte(`"Idempotency-Key"`)) {
		t.Fatal("Idempotency-Key ausente do OpenAPI")
	}
}

func TestIdempotencyKeyCompras(t *testing.T) {
	h := setup(t)
	c, email := h.empresa("Atacado Idem Compras")
	tid := tenantDe(t, h, email)
	b := carregarBase(t, c)
	forn := fornecedor(t, c, "04221987000125", "Espumil")
	r := c.do("POST", "/v1/produtos", produto(b, "Esponja", nil))
	expect(t, r, 201)
	esponja := r.M()["id"].(string)
	compra := func(qtd string) map[string]any {
		return map[string]any{"fornecedor_id": forn, "data_emissao": "2026-11-05", "itens": []map[string]any{{"item_id": esponja, "quantidade": qtd, "custo_unit": "5,00"}}}
	}
	r1 := c.doChave("POST", "/v1/compras-produtos", "compra-77", compra("10"))
	expect(t, r1, 201)
	r2 := c.doChave("POST", "/v1/compras-produtos", "compra-77", compra("10"))
	expect(t, r2, 201)
	if r1.M()["id"] != r2.M()["id"] || r2.Header.Get("Idempotent-Replayed") != "true" {
		t.Fatalf("compra repetida: %s | %s", r1.Body, r2.Body)
	}
	expect(t, c.doChave("POST", "/v1/compras-produtos", "compra-77", compra("11")), 422)
	if n := contar(t, h, `SELECT count(*) FROM compras WHERE tenant_id = $1 AND deleted_at IS NULL`, tid); n != 1 {
		t.Fatalf("compras: %d", n)
	}
	// o estoque entrou uma vez só (saldo inicial 8 + 10)
	if s := saldo(t, c, b.loja, esponja); s != "18" {
		t.Fatalf("saldo %s", s)
	}
}

// Várias chamadas simultâneas com a mesma chave: um só documento; as outras recebem o mesmo documento ou 409.
func TestIdempotencyKeySimultaneas(t *testing.T) {
	h := setup(t)
	c, email := h.empresa("Loja Idem Corrida")
	tid := tenantDe(t, h, email)
	x := montarVendas(t, c)
	corpo := map[string]any{"cliente_id": x.cliente, "data": "2026-11-09", "itens": []map[string]any{{"item_id": x.arroz, "quantidade": "1"}}}

	const n = 8
	var wg sync.WaitGroup
	res := make([]resp, n)
	start := make(chan struct{})
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			res[i] = c.doChave("POST", "/v1/orcamentos", "corrida-1", corpo)
		}()
	}
	close(start)
	wg.Wait()
	ids := map[string]bool{}
	criadas := 0
	for _, r := range res {
		switch r.Status {
		case 201:
			ids[r.M()["id"].(string)] = true
			if r.Header.Get("Idempotent-Replayed") == "" {
				criadas++
			}
		case 409:
		default:
			t.Fatalf("status inesperado %d: %s", r.Status, r.Body)
		}
	}
	if len(ids) != 1 || criadas != 1 {
		t.Fatalf("ids distintos %d, execuções %d", len(ids), criadas)
	}
	if got := contar(t, h, `SELECT count(*) FROM pedidos WHERE tenant_id = $1 AND etapa = 'orcamento'`, tid); got != 1 {
		t.Fatalf("documentos criados: %d", got)
	}
	// depois que terminou, a repetição devolve o original
	r := c.doChave("POST", "/v1/orcamentos", "corrida-1", corpo)
	expect(t, r, 201)
	if !ids[r.M()["id"].(string)] {
		t.Fatal("repetição devolveu outro documento")
	}
}

// O bloqueio transacional dá 409 até o fim da transação; o expurgo remove apenas chaves vencidas.
func TestIdempotencyKeyEstadosEExpurgo(t *testing.T) {
	h := setup(t)
	c, email := h.empresa("Loja Idem Estados")
	tid := tenantDe(t, h, email)
	x := montarVendas(t, c)
	corpo := map[string]any{"cliente_id": x.cliente, "data": "2026-11-09", "itens": []map[string]any{{"item_id": x.arroz, "quantidade": "1"}}}
	me := c.do("GET", "/v1/auth/me", nil).M()
	loja := me["loja_atual"].(map[string]any)["id"].(string)
	var ator uuid.UUID
	ctx := context.Background()
	if err := h.db.Sys.QueryRow(ctx, "SELECT id FROM users WHERE email = $1", email).Scan(&ator); err != nil {
		t.Fatal(err)
	}
	tx, err := h.db.Sys.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	escopo := strings.Join([]string{tid.String(), ator.String(), loja, "criar-orcamento", "ocupada"}, "/")
	if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1, 0))", escopo); err != nil {
		t.Fatal(err)
	}
	docs := func() int {
		return contar(t, h, `SELECT count(*) FROM pedidos WHERE tenant_id = $1 AND etapa = 'orcamento'`, tid)
	}

	expect(t, c.doChave("POST", "/v1/orcamentos", "ocupada", corpo), 409)
	if docs() != 0 {
		t.Fatal("chamada em andamento não pode criar")
	}
	if err := tx.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	expect(t, c.doChave("POST", "/v1/orcamentos", "ocupada", corpo), 201)

	// vencida: a mesma chave volta a valer e cria outro documento
	r1 := c.doChave("POST", "/v1/orcamentos", "vence", corpo)
	expect(t, r1, 201)
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE chaves_idempotencia SET expira_em = now() - interval '1 minute' WHERE chave = 'vence'`); err != nil {
		t.Fatal(err)
	}
	r2 := c.doChave("POST", "/v1/orcamentos", "vence", corpo)
	expect(t, r2, 201)
	if r1.M()["id"] == r2.M()["id"] || docs() != 3 {
		t.Fatalf("chave vencida não liberou (docs %d)", docs())
	}
	// retenção de 24 h
	var horas float64
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT extract(epoch FROM expira_em - criada_em)/3600 FROM chaves_idempotencia WHERE chave = 'vence'`).Scan(&horas); err != nil || horas < 23.9 || horas > 24.1 {
		t.Fatalf("retenção: %v (%v)", horas, err)
	}

	// expurgo (nitrous_sys, entre empresas): só as vencidas saem
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE chaves_idempotencia SET expira_em = now() - interval '1 minute' WHERE chave = 'ocupada'`); err != nil {
		t.Fatal(err)
	}
	apagadas, err := idempotencia.Expurgar(context.Background(), h.api)
	if err != nil || apagadas != 1 {
		t.Fatalf("expurgo: %d, %v", apagadas, err)
	}
	if n := contar(t, h, `SELECT count(*) FROM chaves_idempotencia`); n != 1 {
		t.Fatalf("sobraram %d chaves (esperava só a válida)", n)
	}
}

// Uma chave é de um ator e de uma empresa: outra empresa, ou outro ator na mesma empresa, usa a mesma chave sem esbarrar.
func TestIsolamentoChavesIdempotencia(t *testing.T) {
	h := setup(t)
	a, emailA := h.empresa("Loja Idem Iso A")
	b, emailB := h.empresa("Loja Idem Iso B")
	tA, tB := tenantDe(t, h, emailA), tenantDe(t, h, emailB)
	xa, xb := montarVendas(t, a), montarVendas(t, b)
	corpo := func(x cenarioVenda) map[string]any {
		return map[string]any{"cliente_id": x.cliente, "data": "2026-11-09", "itens": []map[string]any{{"item_id": x.arroz, "quantidade": "1"}}}
	}
	ra := a.doChave("POST", "/v1/orcamentos", "mesma-chave", corpo(xa))
	expect(t, ra, 201)
	rb := b.doChave("POST", "/v1/orcamentos", "mesma-chave", corpo(xb))
	expect(t, rb, 201)
	if rb.Header.Get("Idempotent-Replayed") != "" || ra.M()["id"] == rb.M()["id"] {
		t.Fatal("a chave da empresa A valeu na B")
	}
	// Outro ator na mesma loja pode criar com a mesma chave.
	me := a.do("GET", "/v1/auth/me", nil).M()
	loja := me["loja_atual"].(map[string]any)["id"].(string)
	outro := usuarioComLojas(t, h, a, "Outro criador W04", []string{"vendas.orcamentos.criar"}, []string{loja})
	rc := outro.doChave("POST", "/v1/orcamentos", "mesma-chave", corpo(xa))
	expect(t, rc, 201)
	if rc.Header.Get("Idempotent-Replayed") != "" || rc.M()["id"] == ra.M()["id"] {
		t.Fatal("a chave de um ator valeu para outro")
	}

	for _, quem := range []struct {
		t    uuid.UUID
		outr uuid.UUID
	}{{tA, tB}, {tB, tA}} {
		txEmpresa(t, h, quem.t, false, func(ctx context.Context, tx pgx.Tx) error {
			var n, fora int
			if err := tx.QueryRow(ctx, `SELECT count(*), count(*) FILTER (WHERE tenant_id = $1) FROM chaves_idempotencia`, quem.outr).Scan(&n, &fora); err != nil {
				return err
			}
			if n == 0 || fora != 0 {
				return fmt.Errorf("a empresa vê %d chave(s), %d de outra empresa", n, fora)
			}
			if _, err := tx.Exec(ctx, `INSERT INTO chaves_idempotencia (id, tenant_id, usuario_id, loja_id, chave, rota, hash_corpo, resposta)
					SELECT $1, $2, $1, loja_id, 'x', 'x', 'x', resposta FROM chaves_idempotencia LIMIT 1`, uuid.New(), quem.outr); err == nil {
				return fmt.Errorf("a empresa gravou chave em nome de outra")
			}
			return nil
		})
	}
}

func xmlEntradaInvalidos(xml []byte, numero int) map[string][]byte {
	const cnpj = "22333444000181"
	protocolo := func(numero int) []byte {
		return []byte("<chNFe>" + chaveTeste(cnpj, 55, 1, numero) + "</chNFe>")
	}
	repor := func(de, por string) []byte {
		return bytes.Replace(xml, []byte(de), []byte(por), 1)
	}
	chave := string(protocolo(numero))
	return map[string][]byte{
		"protocolo de outra NF-e": bytes.Replace(xml, protocolo(numero), protocolo(numero+1), 1),
		"protocolo em branco":     bytes.Replace(xml, []byte("135000000000001"), []byte("  "), 1),
		"DTD":                     bytes.Replace(xml, []byte("<nfeProc "), []byte("<!DOCTYPE nfeProc><nfeProc "), 1),
		"diretiva na raiz":        bytes.Replace(xml, []byte("<NFe>"), []byte("<!DIRETIVA><NFe>"), 1),
		"segunda raiz":            bytes.Join([][]byte{xml, []byte("<NFe/>")}, nil),
		"texto após a raiz":       bytes.Join([][]byte{xml, []byte("sobrou")}, nil),
		"diretiva após a raiz":    append(bytes.Clone(xml), "<!DIRETIVA>"...),
		"NFe repetido":            repor("<NFe>", "<NFe/><NFe>"),
		"infNFe repetido":         repor("<infNFe Id=", "<infNFe/><infNFe Id="),
		"Id repetido":             repor("<infNFe Id=", "<infNFe Id=\"NFe\" Id="),
		"emit repetido":           repor("<emit>", "<emit/><emit>"),
		"vNF repetido":            repor("<vNF>", "<vNF>0</vNF><vNF>"),
		"prod repetido no item":   repor("<prod>", "<prod/><prod>"),
		"dhRecbto repetido":       repor("<dhRecbto>", "<dhRecbto/><dhRecbto>"),
		"protNFe repetido":        repor("<cStat>100", "</infProt></protNFe><protNFe><infProt><cStat>100"),
		"infProt repetido":        repor("<cStat>100", "</infProt><infProt><cStat>100"),
		"chNFe repetido":          repor(chave, chave+chave),
		"cStat repetido":          repor("<cStat>100", "<cStat>110</cStat><cStat>100"),
		"nProt repetido":          repor("<nProt>135", "<nProt>1</nProt><nProt>135"),
		"XML truncado":            bytes.Join([][]byte{xml, []byte("<")}, nil),
	}
}

func TestEntradaXMLFalhaNaGravacao(t *testing.T) {
	h := setup(t)
	c, email := h.empresa("Loja Falha XML")
	tid := tenantDe(t, h, email)
	ctx := context.Background()
	xml := xmlNFeTeste("22333444000181", "Fornecedor XML", cnpjLoja, "Mercado", 8050, true)
	enviar := func() resp {
		return c.doRaw("POST", "/v1/fiscal/notas-compras/xml", "application/xml", "", xml)
	}
	for _, caso := range []struct{ tabela, restricao string }{
		{"notas_compras", "FOREIGN KEY (id) REFERENCES lojas(id)"},
		{"audit_log", "CHECK (entidade <> 'nota_compra' OR acao <> 'importada')"},
		{"eventos", "CHECK (tipo <> 'nota_compra.recebida')"},
	} {
		t.Run(caso.tabela, func(t *testing.T) {
			prefixo := "ALTER TABLE " + caso.tabela
			if _, err := h.db.Sys.Exec(ctx, prefixo+" ADD CONSTRAINT w04_falha_gravacao "+caso.restricao+" NOT VALID"); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if _, err := h.db.Sys.Exec(ctx, prefixo+" DROP CONSTRAINT w04_falha_gravacao"); err != nil {
					t.Error(err)
				}
			})
			expect(t, enviar(), 500)
			if n := contar(t, h, `SELECT count(*) FROM notas_compras WHERE tenant_id = $1`, tid); n != 0 {
				t.Fatalf("a nota sobreviveu à falha de gravação: %d", n)
			}
		})
	}
	r := enviar()
	expect(t, r, 200)
	if r.M()["criada"] != true {
		t.Fatalf("a tentativa após recuperar a gravação deve criar a nota: %s", r.Body)
	}
}

// XML de NF-e de fornecedor pela API: idempotente pela chave de acesso, mesmo caminho do «Importar XML».
func TestEntradaXMLNotaCompra(t *testing.T) {
	h := setup(t)
	c, email := h.empresa("Loja Entrada XML")
	tid := tenantDe(t, h, email)
	xml := xmlNFeTeste("22333444000181", "Fornecedor XML", cnpjLoja, "Mercado", 8001, true)
	notas := func() int {
		return contar(t, h, `SELECT count(*) FROM notas_compras WHERE tenant_id = $1 AND deleted_at IS NULL`, tid)
	}

	r1 := c.doRaw("POST", "/v1/fiscal/notas-compras/xml", "application/xml", "", xml)
	expect(t, r1, 200)
	if r1.M()["criada"] != true {
		t.Fatalf("1ª chamada: %s", r1.Body)
	}
	id := r1.M()["nota"].(map[string]any)["id"].(string)
	chave := r1.M()["nota"].(map[string]any)["chave"].(string)
	if v, ok := r1.M()["nota"].(map[string]any)["verificacao_xml"].(map[string]any); !ok || v["status"] != "sem_assinatura" || v["motivo"] == "" {
		t.Fatalf("verificação do XML recebido: %s", r1.Body)
	}
	if len(chave) != 44 {
		t.Fatalf("chave: %q", chave)
	}
	// mesma nota de novo (XML e JSON): 200, a existente
	r2 := c.doRaw("POST", "/v1/fiscal/notas-compras/xml", "application/xml", "", xml)
	expect(t, r2, 200)
	if r2.M()["criada"] != false || r2.M()["nota"].(map[string]any)["id"] != id {
		t.Fatalf("2ª chamada: %s", r2.Body)
	}
	j, _ := json.Marshal(map[string]any{"xml": string(xml)})
	r3 := c.doRaw("POST", "/v1/fiscal/notas-compras/xml", "application/json", "", j)
	expect(t, r3, 200)
	if r3.M()["nota"].(map[string]any)["id"] != id || notas() != 1 {
		t.Fatalf("JSON: %s (notas %d)", r3.Body, notas())
	}
	// o fim de linha do Windows não é "conteúdo diferente"
	crlf := bytes.ReplaceAll(xml, []byte("\n"), []byte("\r\n"))
	expect(t, c.doRaw("POST", "/v1/fiscal/notas-compras/xml", "application/xml", "", crlf), 200)

	// mesma chave, outro conteúdo: 409
	outro := bytes.ReplaceAll(xml, []byte("Fornecedor XML"), []byte("Fornecedor Alterado"))
	r := c.doRaw("POST", "/v1/fiscal/notas-compras/xml", "application/xml", "", outro)
	expect(t, r, 409)
	if notas() != 1 {
		t.Fatal("conflito criou nota")
	}
	// inválidos: 422 no formato Problem Details
	semProtocolo := xmlNFeTeste("22333444000181", "Sem protocolo", cnpjLoja, "Mercado", 8002, false)
	bare := semProtocolo[bytes.Index(semProtocolo, []byte("<NFe>")):bytes.Index(semProtocolo, []byte("</nfeProc>"))]
	for _, ruim := range [][]byte{[]byte("isto não é xml"), semProtocolo, bare,
		bytes.Replace(xml, []byte("<cStat>100</cStat>"), []byte("<cStat>110</cStat>"), 1),
		bytes.ReplaceAll(xml, []byte("nfeProc"), []byte("outroEnvelope"))} {
		r := c.doRaw("POST", "/v1/fiscal/notas-compras/xml", "application/xml", "", ruim)
		if r.Status != 422 || r.M()["title"] == nil {
			t.Fatalf("XML inválido: %d %s", r.Status, r.Body)
		}
	}
	for nome, ruim := range xmlEntradaInvalidos(xml, 8001) {
		t.Run(nome, func(t *testing.T) {
			r := c.doRaw("POST", "/v1/fiscal/notas-compras/xml", "application/xml", "", ruim)
			expect(t, r, 422)
		})
	}
	expect(t, c.doRaw("POST", "/v1/fiscal/notas-compras/xml", "application/json", "", []byte(`{"xml":`)), 422)
	expect(t, c.doRaw("POST", "/v1/fiscal/notas-compras/xml", "application/xml", "", nil), 400) // corpo vazio: o Huma recusa antes do service
	expect(t, h.anon().doRaw("POST", "/v1/fiscal/notas-compras/xml", "application/xml", "", xml), 401)

	// o evento nota_compra.recebida saiu uma vez só
	var ev struct{ Total int }
	c.do("GET", "/v1/eventos?tipo=nota_compra.recebida", nil).JSON(&ev)
	if ev.Total != 1 {
		t.Fatalf("eventos nota_compra.recebida: %d", ev.Total)
	}

	// quem não pode importar notas de compra leva 403
	var me map[string]any
	c.do("GET", "/v1/auth/me", nil).JSON(&me)
	loja := me["loja_atual"].(map[string]any)["id"].(string)
	g := c.do("POST", "/v1/grupos-acesso", map[string]any{"nome": "Só vê compras", "permissoes": []string{"fiscal.compras.ver"}})
	expect(t, g, 201)
	expect(t, c.do("POST", "/v1/funcionarios", map[string]any{"nome": "Leitor", "email": "leitor@w04.nitrous.test", "lojas": []string{loja},
		"acesso": map[string]any{"permitir": true, "grupo_id": g.M()["id"], "senha": "leitor-w04-123"}}), 201)
	l := h.anon().do("POST", "/v1/auth/login", map[string]any{"email": "leitor@w04.nitrous.test", "senha": "leitor-w04-123"})
	expect(t, l, 200)
	leitor := &client{h: h, token: l.M()["access_token"].(string)}
	expect(t, leitor.doRaw("POST", "/v1/fiscal/notas-compras/xml", "application/xml", "", xmlNFeTeste("22333444000181", "Fornecedor XML", cnpjLoja, "Mercado", 8003, true)), 403)
	if notas() != 1 {
		t.Fatal("sem permissão criou nota")
	}
	for _, sufixo := range []string{"<NFe/>", "texto", "<!DIRETIVA>", "<?xml version='1.0'?>"} {
		manualInvalido := c.uploadXMLs("/v1/fiscal/notas-compras/importar-xml", []arquivoXML{{"nfe.xml", append(bytes.Clone(bare), sufixo...)}})
		expect(t, manualInvalido, 200)
		if manualInvalido.M()["erros"] != float64(1) {
			t.Fatalf("a importação manual deve recusar %q após a raiz: %s", sufixo, manualInvalido.Body)
		}
	}
	comEpilogo := append(bytes.Clone(bare), " \n<!-- rodapé --><?integracao concluida?>\t"...)
	manual := c.uploadXMLs("/v1/fiscal/notas-compras/importar-xml", []arquivoXML{{"nfe.xml", comEpilogo}})
	expect(t, manual, 200)
	if manual.M()["importadas"] != float64(1) {
		t.Fatalf("a importação manual deve aceitar NF-e sem protocolo: %s", manual.Body)
	}
	expect(t, c.doRaw("POST", "/v1/fiscal/notas-compras/xml", "application/xml", "", bare), 422)
}

// Duas empresas recebem a mesma chave de acesso: cada uma tem a sua nota. Chamadas simultâneas criam uma só.
func TestEntradaXMLSimultaneaEIsolamento(t *testing.T) {
	h := setup(t)
	a, emailA := h.empresa("Loja XML A")
	b, _ := h.empresa("Loja XML B")
	tA := tenantDe(t, h, emailA)
	xml := xmlNFeTeste("22333444000181", "Fornecedor XML", cnpjLoja, "Mercado", 8101, true)

	const n = 6
	var wg sync.WaitGroup
	res := make([]resp, n)
	start := make(chan struct{})
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			res[i] = a.doRaw("POST", "/v1/fiscal/notas-compras/xml", "application/xml", "", xml)
		}()
	}
	close(start)
	wg.Wait()
	ids, criadas := map[string]bool{}, 0
	for _, r := range res {
		if r.Status != 200 {
			t.Fatalf("simultânea: %d %s", r.Status, r.Body)
		}
		if r.M()["criada"] == true {
			criadas++
		}
		ids[r.M()["nota"].(map[string]any)["id"].(string)] = true
	}
	if criadas != 1 || len(ids) != 1 {
		t.Fatalf("criadas %d, ids %d", criadas, len(ids))
	}
	if n := contar(t, h, `SELECT count(*) FROM notas_compras WHERE tenant_id = $1`, tA); n != 1 {
		t.Fatalf("notas da empresa A: %d", n)
	}
	rb := b.doRaw("POST", "/v1/fiscal/notas-compras/xml", "application/xml", "", xml)
	expect(t, rb, 200)
	if ids[rb.M()["nota"].(map[string]any)["id"].(string)] {
		t.Fatal("a nota da empresa A apareceu na B")
	}
}

// O MCP chama os mesmos services: receber_xml_nota_compra e criar_orcamento/lancar_compra com idempotency_key.
func TestMCPEntradaXMLEIdempotencia(t *testing.T) {
	h := setup(t)
	c, email := h.empresa("Loja MCP Idem")
	tid := tenantDe(t, h, email)
	x := montarVendas(t, c)
	regrasMCP(t, c, true, map[string]string{"fiscal": "liberar"}) // P-01b: o padrão fiscal é bloquear; aqui a empresa libera para testar a ferramenta
	chaveAPI, _ := h.chaveMCP(t, c, "Agente", "mcp:read", "mcp:write")
	s, err := mcpSession(t, h, chaveAPI)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ctx := context.Background()
	chamar := func(nome string, args map[string]any) (map[string]any, *mcp.CallToolResult) {
		res, err := s.CallTool(ctx, &mcp.CallToolParams{Name: nome, Arguments: args})
		if err != nil {
			t.Fatal(err)
		}
		var m map[string]any
		_ = json.Unmarshal([]byte(textoMCP(res)), &m)
		return m, res
	}

	// XML: primeiro pela API HTTP, depois pelo MCP (mesma nota, criada=false); outra nota pelo MCP e de novo pela API
	xml1 := xmlNFeTeste("22333444000181", "Fornecedor MCP", cnpjLoja, "Mercado", 8201, true)
	rh := c.doRaw("POST", "/v1/fiscal/notas-compras/xml", "application/xml", "", xml1)
	expect(t, rh, 200)
	m, res := chamar("receber_xml_nota_compra", map[string]any{"xml": string(xml1)})
	if res.IsError || m["criada"] != false || m["nota"].(map[string]any)["id"] != rh.M()["nota"].(map[string]any)["id"] {
		t.Fatalf("MCP após HTTP: %s", textoMCP(res))
	}
	xml2 := xmlNFeTeste("22333444000181", "Fornecedor MCP", cnpjLoja, "Mercado", 8202, true)
	// Os campos de um item se repetem em outros itens, sem ambiguidade.
	inicio := bytes.Index(xml2, []byte("<det "))
	fim := bytes.Index(xml2, []byte("</det>")) + len("</det>")
	item := xml2[inicio:fim]
	doisItens := bytes.Join([][]byte{item, bytes.Replace(item, []byte(`nItem="1"`), []byte(`nItem="2"`), 1)}, nil)
	xml2 = bytes.Replace(xml2, item, doisItens, 1)
	m, res = chamar("receber_xml_nota_compra", map[string]any{"xml": string(xml2), "nome": "nota-8202.xml"})
	if res.IsError || m["criada"] != true {
		t.Fatalf("MCP novo: %s", textoMCP(res))
	}
	rh = c.doRaw("POST", "/v1/fiscal/notas-compras/xml", "application/xml", "", xml2)
	expect(t, rh, 200)
	if rh.M()["nota"].(map[string]any)["id"] != m["nota"].(map[string]any)["id"] {
		t.Fatal("HTTP após MCP devolveu outra nota")
	}
	outro := strings.ReplaceAll(string(xml2), "Fornecedor MCP", "Fornecedor Trocado")
	if _, res = chamar("receber_xml_nota_compra", map[string]any{"xml": outro}); !res.IsError {
		t.Fatal("conflito de chave com XML diferente deveria ser erro no MCP")
	}
	if _, res = chamar("receber_xml_nota_compra", map[string]any{"xml": "lixo"}); !res.IsError {
		t.Fatal("XML inválido deveria ser erro no MCP")
	}
	if n := contar(t, h, `SELECT count(*) FROM notas_compras WHERE tenant_id = $1`, tid); n != 2 {
		t.Fatalf("notas: %d", n)
	}

	xmlInvalido := xmlNFeTeste("22333444000181", "Fornecedor MCP", cnpjLoja, "Mercado", 8204, true)
	for nome, ruim := range xmlEntradaInvalidos(xmlInvalido, 8204) {
		if _, res = chamar("receber_xml_nota_compra", map[string]any{"xml": string(ruim)}); !res.IsError {
			t.Fatalf("MCP aceitou XML inválido (%s)", nome)
		}
	}

	// A API REST acomoda os escapes de um XML de 5 MiB. O MCP limita o XML
	// decodificado a 3 MiB e o corpo JSON-RPC inteiro a 4 MiB.
	xmlGrande := func(numero, tamanho int, preenchimento string) string {
		base := string(xmlNFeTeste("22333444000181", "Fornecedor MCP", cnpjLoja, "Mercado", numero, true))
		comentario := "<!--" + strings.Repeat(preenchimento, tamanho-len(base)-len("<!---->")) + "-->"
		return strings.Replace(base, "</nfeProc>", comentario+"</nfeProc>", 1)
	}
	noLimite := xmlGrande(8203, notas.MaxTamanhoXML, "<")
	corpo, err := json.Marshal(map[string]string{"xml": noLimite})
	if err != nil {
		t.Fatal(err)
	}
	expect(t, c.doRaw("POST", "/v1/fiscal/notas-compras/xml", "application/json", "", corpo), 200)
	acimaDoLimite := xmlGrande(8203, notas.MaxTamanhoXML+1, "x")
	expect(t, c.doRaw("POST", "/v1/fiscal/notas-compras/xml", "application/xml", "", []byte(acimaDoLimite)), 422)

	const limiteXMLMCP = 3 << 20
	m, res = chamar("receber_xml_nota_compra", map[string]any{"xml": xmlGrande(8205, limiteXMLMCP, "x")})
	if res.IsError || m["criada"] != true {
		t.Fatalf("MCP não aceitou o XML no limite: %.300s", textoMCP(res))
	}
	if _, res = chamar("receber_xml_nota_compra", map[string]any{"xml": xmlGrande(8206, limiteXMLMCP+1, "x")}); !res.IsError || !strings.Contains(textoMCP(res), "3 MiB") {
		t.Fatalf("MCP deve recusar XML acima do limite: %.300s", textoMCP(res))
	}

	postMCP := func(corpo []byte) resp {
		req, err := http.NewRequest("POST", h.srv.URL+"/mcp", bytes.NewReader(corpo))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+chaveAPI)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		return c.send(req)
	}
	corpo, err = json.Marshal(map[string]any{
		"jsonrpc": "2.0", "id": 1, "method": "tools/call",
		"params": map[string]any{
			"name": "receber_xml_nota_compra", "arguments": map[string]string{"xml": xmlGrande(8206, 1<<20, "<")},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	expect(t, postMCP(corpo), 413)

	// O limite de transporte também vale para chamadas sem XML.
	listar := []byte(`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"listar_notas_compras","arguments":{}}`)
	const limiteCorpoMCP = 4 << 20
	listar = append(listar, bytes.Repeat([]byte(" "), limiteCorpoMCP-len(listar)-1)...)
	listar = append(listar, '}')
	expect(t, postMCP(listar), 200)
	expect(t, postMCP(append([]byte(" "), listar...)), 413)
	if n := contar(t, h, `SELECT count(*) FROM notas_compras WHERE tenant_id = $1`, tid); n != 4 {
		t.Fatalf("notas após testar os limites: %d", n)
	}

	// criar_orcamento com idempotency_key: a repetição devolve o mesmo documento, o outro corpo dá erro
	args := func(qtd string) map[string]any {
		return map[string]any{"cliente_id": x.cliente, "data": "2026-11-09", "idempotency_key": "mcp-1", "itens": []map[string]any{{"item_id": x.arroz, "quantidade": qtd}}}
	}
	o1, res := chamar("criar_orcamento", args("1"))
	if res.IsError {
		t.Fatalf("criar_orcamento: %s", textoMCP(res))
	}
	o2, res := chamar("criar_orcamento", args("1"))
	if res.IsError || o1["id"] != o2["id"] || o1["id"] == nil {
		t.Fatalf("repetição pelo MCP: %v | %v", o1, o2)
	}
	if _, res = chamar("criar_orcamento", args("2")); !res.IsError {
		t.Fatal("corpo diferente com a mesma chave deveria falhar")
	}
	if n := contar(t, h, `SELECT count(*) FROM pedidos WHERE tenant_id = $1 AND etapa = 'orcamento'`, tid); n != 1 {
		t.Fatalf("orçamentos: %d", n)
	}
	// sem a chave, cada chamada cria o seu (comportamento de antes)
	a3 := args("1")
	delete(a3, "idempotency_key")
	chamar("criar_orcamento", a3)
	chamar("criar_orcamento", a3)
	if n := contar(t, h, `SELECT count(*) FROM pedidos WHERE tenant_id = $1 AND etapa = 'orcamento'`, tid); n != 3 {
		t.Fatalf("orçamentos sem chave: %d", n)
	}
}

func TestEntradaXMLCredenciaisIntegracaoW04(t *testing.T) {
	h := setup(t)
	admin, _ := h.empresa("Loja Integração XML")
	chave := func(escopo string) string {
		r := admin.do("POST", "/v1/chaves-api", map[string]any{"nome": escopo, "escopos": []string{escopo}})
		expect(t, r, 201)
		return r.M()["chave"].(string)
	}
	pedido := oauthPedido(t, admin)
	pedido["scope"] = "mcp:write"
	oauth := oauthAccess(t, admin, pedido)["access_token"].(string)
	xml := bytes.Replace(xmlNFeTeste("22333444000181", "Fornecedor Integração", cnpjLoja, "Mercado", 8301, true), []byte("<cStat>100</cStat>"), []byte("<cStat>150</cStat>"), 1)
	const rota = "/v1/fiscal/notas-compras/xml"
	leitor := &client{h: h, token: chave("mcp:read")}
	expect(t, leitor.doRaw("POST", rota, "application/xml", "", xml), 403)

	// Um erro ou bloqueio na leitura jamais deve tomar precedência sobre a permissão.
	req := httptest.NewRequest(http.MethodPost, rota, iotest.ErrReader(fmt.Errorf("o corpo foi lido")))
	req.Header.Set("Authorization", "Bearer "+leitor.token)
	req.Header.Set("Content-Type", "application/xml")
	rec := httptest.NewRecorder()
	h.app.Router.ServeHTTP(rec, req)
	expect(t, resp{Status: rec.Code, Body: rec.Body.Bytes()}, 403)
	var id any
	for _, token := range []string{chave("mcp:write"), oauth} {
		c := &client{h: h, token: token}
		r := c.doRaw("POST", rota, "application/xml", "", xml)
		expect(t, r, 200)
		recebida := r.M()["nota"].(map[string]any)["id"]
		if id != nil && recebida != id {
			t.Fatal("a integração duplicou a nota")
		}
		id = recebida
		expect(t, c.do("GET", "/v1/auth/me", nil), 401)
	}
}

func TestIdempotencyKeyPermissaoELojaW04(t *testing.T) {
	h := setup(t)
	x := novoCenarioLojas(t, h, "Lojas W04")
	dados := montarVendas(t, x.admin)
	const rota = "/v1/orcamentos"
	corpo := map[string]any{"cliente_id": dados.cliente, "data": "2026-11-09", "itens": []map[string]any{{"item_id": dados.arroz, "quantidade": "1"}}}
	a := x.admin.doChave("POST", rota, "mesma-chave", corpo)
	b := x.adminB.doChave("POST", rota, "mesma-chave", corpo)
	expect(t, a, 201)
	expect(t, b, 201)
	if a.M()["id"] == b.M()["id"] || b.Header.Get("Idempotent-Replayed") != "" || b.M()["loja_id"] != x.lojaB {
		t.Fatalf("a chave da primeira loja valeu na filial: %s", b.Body)
	}

	operador := usuarioComLojas(t, h, x.admin, "Criador W04", []string{"vendas.orcamentos.criar"}, []string{x.lojaA})
	expect(t, operador.doChave("POST", rota, "revogada", corpo), 201)
	ctx := context.Background()
	p, err := h.app.IAM.Verify(ctx, operador.token)
	if err != nil {
		t.Fatal(err)
	}
	var grupo string
	if err := h.db.Sys.QueryRow(ctx, "SELECT grupo_id FROM users WHERE id=$1", p.UserID).Scan(&grupo); err != nil {
		t.Fatal(err)
	}
	expect(t, x.admin.do("PUT", "/v1/grupos-acesso/"+grupo, map[string]any{"nome": "Criador W04", "permissoes": []string{"vendas.orcamentos.ver"}}), 200)
	expect(t, operador.doChave("POST", rota, "revogada", corpo), 403)
	expect(t, x.admin.do("PUT", "/v1/grupos-acesso/"+grupo, map[string]any{"nome": "Criador W04", "permissoes": []string{"vendas.orcamentos.criar"}}), 200)
	if _, err := h.db.Sys.Exec(ctx, "DELETE FROM user_lojas WHERE user_id=$1 AND loja_id=$2", p.UserID, p.LojaID); err != nil {
		t.Fatal(err)
	}
	expect(t, operador.doChave("POST", rota, "revogada", corpo), 403)
}

type emissorW04 func(uuid.UUID)

func (f emissorW04) NotaDaSituacao(_ context.Context, id uuid.UUID, _ bool) string {
	f(id)
	return ""
}

func TestIdempotencyKeySobrevivePanicoPosCommitW04(t *testing.T) {
	h := setup(t)
	c, email := h.empresa("Venda W04 com automação")
	tid := tenantDe(t, h, email)
	x := montarVendas(t, c)
	sit := c.do("POST", "/v1/situacoes-pedido/venda", map[string]any{"nome": "Preparar NF-e", "cor": "azul", "nota_produto": "gerar"})
	expect(t, sit, 201)
	automacao := make(chan uuid.UUID, 1)
	liberar := make(chan struct{})
	var umaVez sync.Once
	finalizar := func() { umaVez.Do(func() { close(liberar) }) }
	defer finalizar()
	h.app.Vendas.ConfigurarNotas(emissorW04(func(id uuid.UUID) {
		select {
		case automacao <- id:
		default:
		}
		<-liberar
		panic("simula queda depois do commit")
	}))
	corpo := map[string]any{"cliente_id": x.cliente, "data": "2026-11-09", "situacao_id": sit.M()["id"],
		"itens": []map[string]any{{"item_id": x.arroz, "quantidade": "1"}}}
	primeira := make(chan resp, 1)
	go func() { primeira <- c.doChave("POST", "/v1/vendas", "pos-commit", corpo) }()
	var id uuid.UUID
	select {
	case id = <-automacao:
	case r := <-primeira:
		t.Fatalf("a automação não rodou: %d %s", r.Status, r.Body)
	case <-time.After(10 * time.Second):
		t.Fatal("tempo esgotado aguardando a automação")
	}
	conferir := func() {
		r := c.doChave("POST", "/v1/vendas", "pos-commit", corpo)
		expect(t, r, 201)
		if r.M()["id"] != id.String() || r.Header.Get("Idempotent-Replayed") != "true" {
			t.Fatalf("replay criou uma venda: %s", r.Body)
		}
	}
	conferir() // enquanto a automação ainda está bloqueada
	finalizar()
	select {
	case r := <-primeira:
		expect(t, r, 500)
	case <-time.After(10 * time.Second):
		t.Fatal("tempo esgotado aguardando o pânico simulado")
	}
	conferir()
	if n := contar(t, h, "SELECT count(*) FROM pedidos WHERE tenant_id=$1 AND etapa='venda'", tid); n != 1 {
		t.Fatalf("foram criadas %d vendas", n)
	}
}

func TestIdempotencyKeyPrazoDeLeituraW04(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Prazo de leitura W04")
	conn, err := net.Dial("tcp", strings.TrimPrefix(h.srv.URL, "http://"))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if err := conn.SetDeadline(time.Now().Add(12 * time.Second)); err != nil {
		t.Fatal(err)
	}
	if _, err := fmt.Fprintf(conn, "POST /v1/orcamentos HTTP/1.1\r\nHost: localhost\r\nAuthorization: Bearer %s\r\nIdempotency-Key: lento\r\nContent-Type: application/json\r\nContent-Length: 20\r\n\r\n{", c.token); err != nil {
		t.Fatal(err)
	}
	res, err := http.ReadResponse(bufio.NewReader(conn), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != 408 {
		t.Fatalf("corpo incompleto: %d", res.StatusCode)
	}
}
