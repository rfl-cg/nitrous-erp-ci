package app_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	gcapi "nitrous/api/internal/migracao/gestaoclick"
	"nitrous/api/internal/platform/config"
	"nitrous/api/internal/platform/db/dbtest"
)

// I-21: migração pela API oficial do GestãoClick, contra um GestãoClick falso (httptest) que segue os formatos da documentação
// (https://api.gestaoclick.com/docs): envelope {code, status, meta, data}, paginação por pagina/limite, tokens nos cabeçalhos.

const (
	gcToken   = "tok-acesso-123456"
	gcSegredo = "tok-segredo-654321"
)

type fakeGC struct {
	srv       *httptest.Server
	porPagina int
	mu        sync.Mutex
	dados     map[string][]map[string]any // "recurso?chave=valor" → registros
	objeto    map[string]bool             // recursos cujo data é {itens: [...]}
	falhar    atomic.Bool                 // /vendas página 2 devolve 500
	quebra    string                      // outra chave que devolve 500 numa página (falharEm)
	quebraPag int
	trava     string // chave cujas respostas esperam solta fechar (travarEm)
	solta     chan struct{}
	pedidos   atomic.Int64
}

func novoFakeGC(t *testing.T) *fakeGC {
	f := &fakeGC{porPagina: 2, dados: map[string][]map[string]any{}, objeto: map[string]bool{"relatorios/estoque": true, "notas_fiscais_compras": true}}
	f.srv = httptest.NewServer(http.HandlerFunc(f.servir))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeGC) set(chave string, regs ...map[string]any) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.dados[chave] = regs
}

func (f *fakeGC) servir(w http.ResponseWriter, r *http.Request) {
	f.pedidos.Add(1)
	w.Header().Set("Content-Type", "application/json")
	if r.Header.Get("access-token") != gcToken || r.Header.Get("secret-access-token") != gcSegredo {
		w.WriteHeader(401)
		w.Write([]byte(`{"code":401,"status":"error","data":{"erro":"Unauthorized","mensagem":"Access Token inválido!"}}`))
		return
	}
	rec := strings.Trim(r.URL.Path, "/")
	q := r.URL.Query()
	pagina, _ := strconv.Atoi(q.Get("pagina"))
	if pagina < 1 {
		pagina = 1
	}
	if rec == "vendas" && pagina == 2 && f.falhar.Load() {
		w.WriteHeader(500)
		w.Write([]byte(`{"code":500,"status":"error","data":{"mensagem":"erro interno"}}`))
		return
	}
	if rec == "lojas" {
		json.NewEncoder(w).Encode(map[string]any{"code": 200, "status": "success", "meta": []any{}, "data": []map[string]any{{"id": "10", "nome": "Luxus"}, {"id": "20", "nome": "RDM"}}})
		return
	}
	// a chave do conjunto: o recurso mais os filtros que mudam o resultado (loja, tipo, liquidado)
	chave := rec
	for _, k := range []string{"loja_id", "tipo", "liquidado"} {
		if v := q.Get(k); v != "" {
			chave += "?" + k + "=" + v
		}
	}
	f.mu.Lock()
	regs, quebrou := f.dados[chave], chave == f.quebra && pagina == f.quebraPag
	trava, solta := f.trava, f.solta
	f.mu.Unlock()
	if trava != "" && chave == trava {
		select {
		case <-solta:
		case <-r.Context().Done():
			return
		}
	}
	if quebrou {
		w.WriteHeader(500)
		w.Write([]byte(`{"code":500,"status":"error","data":{"mensagem":"erro interno"}}`))
		return
	}
	// Como na API real, /recebimentos e /pagamentos sem data_inicio e data_fim respondem só o mês atual; com as duas, o que
	// vence no período.
	if rec == "recebimentos" || rec == "pagamentos" {
		inicio, fim := q.Get("data_inicio"), q.Get("data_fim")
		mes := relogioDia().Format("2006-01")
		regs = slices.DeleteFunc(slices.Clone(regs), func(r map[string]any) bool {
			venc, _ := r["data_vencimento"].(string)
			if inicio == "" || fim == "" {
				return !strings.HasPrefix(venc, mes)
			}
			return venc != "" && (venc < inicio || venc > fim)
		})
	}
	// As notas de compra são lidas em janelas de um ano: como na API real, a janela filtra pela data (senão a mesma nota conta duas vezes).
	if inicio, fim := q.Get("data_inicio"), q.Get("data_fim"); rec == "notas_fiscais_compras" && inicio != "" {
		regs = slices.DeleteFunc(slices.Clone(regs), func(r map[string]any) bool {
			data, _ := r["data_emissao"].(string)
			return data < inicio || data > fim
		})
	}
	limite := f.porPagina
	ini := (pagina - 1) * limite
	fim := min(ini+limite, len(regs))
	pag := []map[string]any{}
	if ini < len(regs) {
		pag = regs[ini:fim]
	}
	var proxima any
	if fim < len(regs) {
		proxima = strconv.Itoa(pagina + 1)
	}
	meta := map[string]any{"total_registros": len(regs), "total_da_pagina": len(pag), "pagina_atual": pagina, "limite_por_pagina": limite, "proxima_pagina": proxima}
	var data any = pag
	if f.objeto[rec] {
		data = map[string]any{"itens": pag}
	}
	json.NewEncoder(w).Encode(map[string]any{"code": 200, "status": "success", "meta": meta, "data": data})
}

// travarEm segura as respostas de uma chave até a função devolvida ser chamada.
func (f *fakeGC) travarEm(chave string) func() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.trava, f.solta = chave, make(chan struct{})
	solta := f.solta
	return sync.OnceFunc(func() { close(solta) })
}

// falharEm faz a página pedida de uma chave devolver 500 ("" desliga).
func (f *fakeGC) falharEm(chave string, pagina int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.quebra, f.quebraPag = chave, pagina
}

// dadosPadrao monta uma empresa com duas lojas (Luxus = 10, RDM = 20) no GestãoClick.
func (f *fakeGC) dadosPadrao() {
	f.set("grupos_produtos", map[string]any{"id": "1", "nome": "Camisetas"})
	f.set("clientes",
		map[string]any{"id": "101", "tipo_pessoa": "PJ", "nome": "Mercado Bom Preço", "razao_social": "Mercado Bom Preço Ltda", "cnpj": "42.407.426/0001-04", "email": "compras@bompreco.nitrous.test",
			"telefone": "(75) 3221-6181", "ativo": "1", "contatos": []any{map[string]any{"contato": map[string]any{"nome": "Joana", "contato": "joana@bompreco.nitrous.test"}}},
			"enderecos": []any{map[string]any{"endereco": map[string]any{"cep": "44001-000", "logradouro": "Rua A", "numero": "10", "bairro": "Centro", "nome_cidade": "Feira de Santana", "estado": "BA"}}}},
		map[string]any{"id": "102", "tipo_pessoa": "PF", "nome": "Ana Ribeiro", "cpf": "529.982.247-25", "email": "ana@nitrous.test", "ativo": 1, "data_nascimento": "1990-05-04"},
		map[string]any{"id": "103", "tipo_pessoa": "PF", "nome": "Cliente Sem Documento", "cpf": "", "cnpj": nil, "ativo": "1"})
	f.set("fornecedores", map[string]any{"id": "201", "tipo_pessoa": "PJ", "nome": "Distribuidora Norte", "razao_social": "Distribuidora Norte SA", "cnpj": "11222333000181", "ativo": "1", "contatos": map[string]any{}})
	f.set("transportadoras", map[string]any{"id": "301", "tipo_pessoa": "PJ", "nome": "Transportes Sul", "cnpj": "45997418000153", "ativo": "1"})
	f.set("funcionarios", map[string]any{"id": "7", "nome": "Ronei Vendedor"})
	camiseta := map[string]any{"id": "320", "nome": "Camiseta Básica", "codigo_interno": "CAM01", "codigo_barra": "", "possui_variacao": "0", "movimenta_estoque": "1", "ativo": "1",
		"nome_grupo": "Camisetas", "valor_custo": "20.0000", "valor_venda": "49.9000", "estoque": 10, "fiscal": map[string]any{"ncm": "6109.10.00", "cest": ""}}
	f.set("produtos?loja_id=10", camiseta,
		map[string]any{"id": "330", "nome": "Blusão Moletom", "codigo_interno": "BLU02", "possui_variacao": "1", "movimenta_estoque": "1", "ativo": "1", "valor_custo": "80.0000", "valor_venda": "120.0000",
			"variacoes": []any{
				map[string]any{"variacao": map[string]any{"id": "478", "nome": "Creme", "estoque": "3.00", "valores": []any{map[string]any{"tipo_id": "1", "nome_tipo": "Varejo", "valor_venda": "120.0000"}}}},
				map[string]any{"variacao": map[string]any{"id": "480", "nome": "Marrom", "estoque": "0.00"}},
			}, "fiscal": map[string]any{"ncm": "61102000"}})
	f.set("produtos?loja_id=20", camiseta)
	f.set("servicos", map[string]any{"id": "19", "codigo": "SV1", "nome": "Ajuste de barra", "valor_venda": "15.00"})
	f.set("relatorios/estoque?loja_id=10",
		map[string]any{"produto_id": "320", "nome": "Camiseta Básica", "variacao": nil, "estoque": 10, "valor_custo": 20},
		map[string]any{"produto_id": "330", "nome": "Blusão Moletom", "variacao": "Creme", "estoque": 3, "valor_custo": 85},
		map[string]any{"produto_id": "330", "nome": "Blusão Moletom", "variacao": "Marrom", "estoque": 0})
	f.set("relatorios/estoque?loja_id=20", map[string]any{"produto_id": "320", "nome": "Camiseta Básica", "estoque": "5.000"})
	f.set("recebimentos?loja_id=10?liquidado=ab", map[string]any{"id": "9001", "codigo": "R1", "descricao": "Venda a prazo", "valor": "150.00", "valor_total": "150.00",
		"cliente_id": "101", "liquidado": "0", "data_vencimento": diaRelogio(-16), "data_competencia": diaRelogio(-46), "loja_id": "10"})
	f.set("recebimentos?loja_id=10?liquidado=pg", map[string]any{"id": "9002", "codigo": "R2", "descricao": "Venda à vista", "valor_total": "80.00", "cliente_id": "102",
		"liquidado": "1", "data_vencimento": "2026-10-01", "data_liquidacao": "2026-10-01", "nome_plano_conta": "Vendas"})
	f.set("pagamentos?loja_id=10?liquidado=ab", map[string]any{"id": "9101", "codigo": "P1", "descricao": "Compra de mercadoria", "valor_total": "300.00", "fornecedor_id": "201",
		"liquidado": "0", "data_vencimento": diaRelogio(-6)})
	f.set("vendas?loja_id=10",
		map[string]any{"id": "5001", "codigo": "1", "cliente_id": "101", "nome_cliente": "Mercado Bom Preço", "data": "2026-10-01", "nome_situacao": "Concretizada", "valor_total": "99.80",
			"produtos": []any{map[string]any{"produto": map[string]any{"produto_id": 320, "quantidade": "2.00", "valor_venda": "49.90"}}}},
		map[string]any{"id": "5002", "codigo": "2", "cliente_id": "102", "nome_cliente": "Ana Ribeiro", "data": "2026-10-02", "nome_situacao": "Concretizada", "valor_total": "120.00"},
		map[string]any{"id": "5003", "codigo": "3", "cliente_id": "999", "nome_cliente": "Cliente que não veio", "data": "2026-10-03", "nome_situacao": "Cancelada", "valor_total": "10.00"})
	f.set("vendas?loja_id=10?tipo=vendas_balcao", map[string]any{"id": "5009", "codigo": "9", "nome_cliente": "Consumidor", "data": "2026-10-05", "valor_total": "15.00"})
	f.set("vendas?loja_id=20", map[string]any{"id": "5005", "codigo": "5", "cliente_id": "102", "data": "2026-10-06", "valor_total": "49.90"})
	f.set("orcamentos?loja_id=10", map[string]any{"id": "6001", "codigo": "1", "cliente_id": "101", "data": "2026-09-01", "valor_total": "500.00", "nome_situacao": "Em aberto"})
	f.set("compras?loja_id=10?tipo=P", map[string]any{"id": "7001", "codigo": "1", "fornecedor_id": "201", "nome_fornecedor": "Distribuidora Norte", "data_emissao": "2026-08-01", "valor_total": "300.00", "numero_nfe": "1234"})
	f.set("notas_fiscais_produtos?loja_id=10", map[string]any{"id": "8001", "chave": "29261142407426000104550010000019821000019828", "modelo": "55", "serie": "1", "numero_nf": "1982",
		"data_emissao": "2026-10-01", "destinatario_id": "101", "destinatario_nome": "Mercado Bom Preço", "valor_total_nf": "99.80", "situacao_nf": "Aprovada"})
	f.set("notas_fiscais_consumidores?loja_id=10", map[string]any{"id": "8101", "chave": "29261142407426000104650020000004331000004335", "numero_nf": "433", "serie": "2", "data_emissao": "2026-10-05", "valor_total_nf": "15.00", "situacao_nf": "Aprovada"})
	f.set("notas_fiscais_compras?loja_id=10", map[string]any{"id": "8201", "tipo": "nfe", "chave": "29261011222333000181550010000012341000012345", "data_emissao": "2026-08-01", "fornecedor": "Distribuidora Norte",
		"valor_total": 300, "nome_situacao": "Confirmada", "xml_disponivel": true})
}

type cenarioGC struct {
	h      *harness
	c      *client
	f      *fakeGC
	lojaA  string
	lojaB  string
	tenant string
}

func novoCenarioGC(t *testing.T, nome string) *cenarioGC {
	gcapi.RecuoBase = time.Millisecond
	t.Cleanup(func() { gcapi.RecuoBase = time.Second })
	f := novoFakeGC(t)
	f.dadosPadrao()
	h := setupCfg(t, func(c *config.Config) { c.GestaoClickURL = f.srv.URL; c.GestaoClickIntervaloMs = -1 })
	c, _ := h.empresa(nome)
	var lojas []map[string]any
	c.do("GET", "/v1/lojas", nil).JSON(&lojas)
	r := c.do("POST", "/v1/lojas", map[string]any{"nome": "RDM"})
	expect(t, r, 201)
	k := &cenarioGC{h: h, c: c, f: f, lojaA: lojas[0]["id"].(string), lojaB: r.M()["id"].(string)}
	h.db.Sys.QueryRow(context.Background(), `SELECT id::text FROM tenants WHERE nome = $1`, nome).Scan(&k.tenant)
	// a segunda loja também usa a conta bancária: sem isso a migração das contas em aberto é recusada (há teste próprio)
	if _, err := h.db.Sys.Exec(context.Background(), `INSERT INTO conta_bancaria_lojas (tenant_id, conta_id, loja_id)
		SELECT tenant_id, id, $2 FROM contas_bancarias WHERE tenant_id = $1 ON CONFLICT DO NOTHING`, k.tenant, k.lojaB); err != nil {
		t.Fatal(err)
	}
	return k
}

// conectar guarda os tokens, testa e liga as lojas.
func (k *cenarioGC) conectar(t *testing.T) {
	t.Helper()
	expect(t, k.c.do("PUT", "/v1/migracao-gestaoclick/api/conexao", map[string]any{"access_token": gcToken, "secret_access_token": gcSegredo}), 200)
	r := k.c.do("POST", "/v1/migracao-gestaoclick/api/conexao/testar", nil)
	expect(t, r, 200)
	if r.M()["teste_ok"] != true {
		t.Fatalf("teste da conexão: %s", r.Body)
	}
	expect(t, k.c.do("PUT", "/v1/migracao-gestaoclick/api/conexao/lojas", map[string]any{"mapa_lojas": map[string]string{"10": k.lojaA, "20": k.lojaB}}), 200)
}

func (k *cenarioGC) rodar(t *testing.T, recursos []string, desde string) map[string]any {
	t.Helper()
	r := k.c.do("POST", "/v1/migracao-gestaoclick/api/execucoes", map[string]any{"recursos": recursos, "opcoes": map[string]any{"historico_desde": desde}})
	expect(t, r, 202)
	return k.esperar(t, r.M()["id"].(string))
}

func (k *cenarioGC) esperar(t *testing.T, id string) map[string]any {
	t.Helper()
	var m map[string]any
	dbtest.Esperar(t, func() bool {
		r := k.c.do("GET", "/v1/migracao-gestaoclick/api/execucoes/"+id, nil)
		expect(t, r, 200)
		m = r.M()
		s := m["status"]
		return s != "pendente" && s != "executando"
	}, 60*time.Second, func() string { return "a migração não terminou" })
	return m
}

func (k *cenarioGC) contar(t *testing.T, sql string, args ...any) int {
	t.Helper()
	var n int
	if err := k.h.db.Sys.QueryRow(context.Background(), sql, append([]any{k.tenant}, args...)...).Scan(&n); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	return n
}

func progressoDe(m map[string]any, recurso string) map[string]any {
	for _, p := range m["progresso"].([]any) {
		if p.(map[string]any)["recurso"] == recurso {
			return p.(map[string]any)
		}
	}
	return nil
}

var todosRecursosGC = []string{"categorias", "clientes", "fornecedores", "transportadoras", "funcionarios", "produtos", "servicos", "estoque", "contas_receber", "contas_pagar",
	"vendas", "orcamentos", "compras", "nfe", "nfce", "nfse", "notas_entrada", "recebimentos_quitados", "pagamentos_quitados"}

func TestMigracaoGCSegredosNuncaVoltam(t *testing.T) {
	k := novoCenarioGC(t, "GC Segredos")
	r := k.c.do("GET", "/v1/migracao-gestaoclick/api/conexao", nil)
	expect(t, r, 200)
	if r.M()["configurada"] != false {
		t.Fatalf("sem tokens: %s", r.Body)
	}
	// sem tokens não dá para testar nem migrar
	expect(t, k.c.do("POST", "/v1/migracao-gestaoclick/api/conexao/testar", nil), 422)
	expect(t, k.c.do("PUT", "/v1/migracao-gestaoclick/api/conexao", map[string]any{"access_token": "curto", "secret_access_token": gcSegredo}), 422)

	// tokens errados: guarda, mas o teste diz que o GestãoClick recusou
	expect(t, k.c.do("PUT", "/v1/migracao-gestaoclick/api/conexao", map[string]any{"access_token": "errado-123456789", "secret_access_token": "errado-987654321"}), 200)
	r = k.c.do("POST", "/v1/migracao-gestaoclick/api/conexao/testar", nil)
	expect(t, r, 200)
	if r.M()["teste_ok"] != false || !strings.Contains(r.M()["teste_mensagem"].(string), "recusou os tokens") {
		t.Fatalf("tokens errados: %s", r.Body)
	}
	expect(t, k.c.do("POST", "/v1/migracao-gestaoclick/api/execucoes", map[string]any{"recursos": []string{"clientes"}}), 422)

	k.conectar(t)
	corpos := []resp{k.c.do("GET", "/v1/migracao-gestaoclick/api/conexao", nil), k.c.do("PUT", "/v1/migracao-gestaoclick/api/conexao", map[string]any{"access_token": gcToken, "secret_access_token": gcSegredo})}
	k.c.do("POST", "/v1/migracao-gestaoclick/api/conexao/testar", nil)
	k.c.do("PUT", "/v1/migracao-gestaoclick/api/conexao/lojas", map[string]any{"mapa_lojas": map[string]string{"10": k.lojaA, "20": k.lojaB}})
	m := corpos[0].M()
	if m["final_access"] != "3456" || len(m["lojas_gc"].([]any)) != 2 {
		t.Fatalf("conexão: %s", corpos[0].Body)
	}
	x := k.rodar(t, []string{"clientes"}, "")
	corpos = append(corpos, k.c.do("GET", "/v1/migracao-gestaoclick/api/execucoes", nil), k.c.do("GET", "/v1/migracao-gestaoclick/api/execucoes/"+x["id"].(string), nil),
		k.c.do("POST", "/v1/migracao-gestaoclick/api/previa", map[string]any{"recursos": []string{"clientes"}}))
	for _, c := range corpos {
		if strings.Contains(string(c.Body), gcToken) || strings.Contains(string(c.Body), gcSegredo) {
			t.Fatalf("token apareceu numa resposta: %s", c.Body)
		}
	}
	// no banco: cifrado (o texto não aparece em lugar nenhum, nem na auditoria)
	if n := k.contar(t, `SELECT count(*) FROM migracao_gc_conexoes WHERE tenant_id = $1 AND position(convert_to($2, 'UTF8') in access_token) = 0 AND position(convert_to($3, 'UTF8') in secret_token) = 0`, gcToken, gcSegredo); n != 1 {
		t.Fatal("os tokens precisam ficar cifrados no banco")
	}
	if n := k.contar(t, `SELECT count(*) FROM audit_log a WHERE a.tenant_id = $1 AND (a::text LIKE '%' || $2 || '%' OR a::text LIKE '%' || $3 || '%')`, gcToken, gcSegredo); n != 0 {
		t.Fatal("token na auditoria")
	}
	// o OpenAPI não tem campo de leitura dos tokens
	spec := k.c.do("GET", "/openapi.json", nil)
	if spec.Status == 200 && strings.Contains(string(spec.Body), `"ConexaoGC"`) {
		var s map[string]any
		spec.JSON(&s)
		props := s["components"].(map[string]any)["schemas"].(map[string]any)["ConexaoGC"].(map[string]any)["properties"].(map[string]any)
		if props["access_token"] != nil || props["secret_access_token"] != nil {
			t.Fatal("ConexaoGC não pode ter os tokens")
		}
	}
	// remover apaga os tokens
	expect(t, k.c.do("DELETE", "/v1/migracao-gestaoclick/api/conexao", nil), 204)
	if k.c.do("GET", "/v1/migracao-gestaoclick/api/conexao", nil).M()["configurada"] != false {
		t.Fatal("a conexão deveria ter sido apagada")
	}
}

func TestMigracaoGCCompletaEIdempotente(t *testing.T) {
	k := novoCenarioGC(t, "GC Completa")
	k.conectar(t)

	// prévia: conta e confere, sem gravar nada
	r := k.c.do("POST", "/v1/migracao-gestaoclick/api/previa", map[string]any{"recursos": []string{"clientes", "produtos", "estoque"}})
	expect(t, r, 200)
	var pv struct {
		Recursos []struct {
			Recurso                                  string
			Total, Amostra, Criar, Aguardam, ComErro int
		} `json:"recursos"`
	}
	r.JSON(&pv)
	if len(pv.Recursos) != 3 || pv.Recursos[0].Total != 3 || pv.Recursos[0].Criar != 2 || pv.Recursos[1].Total != 2 || pv.Recursos[2].Total != 4 {
		t.Fatalf("prévia: %s", r.Body)
	}
	if n := k.contar(t, `SELECT count(*) FROM pessoas WHERE tenant_id = $1`); n != 0 {
		t.Fatalf("a prévia gravou %d pessoas", n)
	}
	if n := k.contar(t, `SELECT count(*) FROM migracao_gc_ids WHERE tenant_id = $1`); n != 0 {
		t.Fatal("a prévia gravou o mapa de ids")
	}

	x := k.rodar(t, todosRecursosGC, "2026-01-01")
	if x["status"] != "concluida" || x["qtd_erros"].(float64) != 0 {
		t.Fatalf("migração: %v", x)
	}
	checar := func(sql string, quer int, args ...any) {
		t.Helper()
		if n := k.contar(t, sql, args...); n != quer {
			t.Fatalf("%s: %d, esperava %d", sql, n, quer)
		}
	}
	checar(`SELECT count(*) FROM pessoas WHERE tenant_id = $1 AND papel = 'cliente'`, 3)
	checar(`SELECT count(*) FROM pessoas WHERE tenant_id = $1 AND papel = 'fornecedor'`, 1)
	checar(`SELECT count(*) FROM pessoas WHERE tenant_id = $1 AND papel = 'transportadora'`, 1)
	checar(`SELECT count(*) FROM funcionarios WHERE tenant_id = $1 AND nome = 'Ronei Vendedor' AND user_id IS NULL`, 1)
	checar(`SELECT count(*) FROM itens WHERE tenant_id = $1 AND codigo = 'CAM01' AND ncm = '61091000'`, 1)
	checar(`SELECT count(*) FROM itens f JOIN itens p ON p.id = f.pai_id WHERE f.tenant_id = $1 AND p.codigo = 'BLU02'`, 2)
	checar(`SELECT count(*) FROM itens WHERE tenant_id = $1 AND tipo = 'servico' AND codigo = 'SV1'`, 1)
	checar(`SELECT count(*) FROM grupos_produtos WHERE tenant_id = $1 AND nome = 'Camisetas'`, 1)
	// estoque: só as entradas de migração, uma por produto/variação e loja com saldo (o Marrom zerado fica de fora)
	checar(`SELECT count(*) FROM estoque_movimentos WHERE tenant_id = $1 AND origem = 'migracao'`, 3)
	checar(`SELECT count(*) FROM estoque_movimentos WHERE tenant_id = $1 AND origem <> 'migracao'`, 0)
	checar(`SELECT count(*) FROM estoque_movimentos m JOIN itens i ON i.id = m.item_id WHERE m.tenant_id = $1 AND i.codigo = 'CAM01' AND m.loja_id = $2 AND m.quantidade = 5`, 1, k.lojaB)
	// financeiro: só as duas contas em aberto; venda, compra e recebimento quitado não viram lançamento
	checar(`SELECT count(*) FROM lancamentos WHERE tenant_id = $1`, 2)
	checar(`SELECT count(*) FROM lancamentos WHERE tenant_id = $1 AND tipo = 'receber' AND valor = 150 AND valor_pago = 0 AND loja_id = $2 AND pessoa_id IS NOT NULL`, 1, k.lojaA)
	checar(`SELECT count(*) FROM lancamentos WHERE tenant_id = $1 AND tipo = 'pagar' AND valor = 300 AND valor_pago = 0`, 1)
	// histórico: só consulta
	checar(`SELECT count(*) FROM migracao_gc_historico WHERE tenant_id = $1 AND tipo = 'venda'`, 5)
	checar(`SELECT count(*) FROM migracao_gc_historico WHERE tenant_id = $1 AND tipo = 'venda' AND pessoa_id IS NOT NULL`, 3)
	for tipo, n := range map[string]int{"orcamento": 1, "compra": 1, "nfe": 1, "nfce": 1, "nfse": 0, "nfe_entrada": 1, "recebimento": 1, "pagamento": 0} {
		checar(`SELECT count(*) FROM migracao_gc_historico WHERE tenant_id = $1 AND tipo = $2`, n, tipo)
	}
	checar(`SELECT count(*) FROM pedidos WHERE tenant_id = $1`, 0)
	checar(`SELECT count(*) FROM notas_fiscais WHERE tenant_id = $1`, 0)

	var hist struct {
		Items []map[string]any `json:"items"`
		Total int              `json:"total"`
	}
	k.c.do("GET", "/v1/migracao-gestaoclick/api/historico?tipo=nfe", nil).JSON(&hist)
	if hist.Total != 1 || hist.Items[0]["chave"] != "29261142407426000104550010000019821000019828" || hist.Items[0]["loja_nome"] == "" {
		t.Fatalf("histórico de NF-e: %v", hist)
	}

	// reexecutar não duplica nada
	y := k.rodar(t, todosRecursosGC, "2026-01-01")
	if y["status"] != "concluida" {
		t.Fatalf("segunda execução: %v", y)
	}
	for _, p := range y["progresso"].([]any) {
		pm := p.(map[string]any)
		if pm["criados"].(float64) != 0 || pm["atualizados"].(float64) != 0 {
			t.Fatalf("a reexecução gravou de novo: %v", pm)
		}
	}
	checar(`SELECT count(*) FROM pessoas WHERE tenant_id = $1`, 5)
	checar(`SELECT count(*) FROM estoque_movimentos WHERE tenant_id = $1`, 3)
	checar(`SELECT count(*) FROM lancamentos WHERE tenant_id = $1`, 2)
	checar(`SELECT count(*) FROM migracao_gc_historico WHERE tenant_id = $1`, 11)

	// um cadastro que mudou no GestãoClick é atualizado (pelo CPF), sem virar outro
	k.f.set("clientes", map[string]any{"id": "102", "tipo_pessoa": "PF", "nome": "Ana Ribeiro", "cpf": "52998224725", "email": "ana.nova@nitrous.test", "ativo": "1"})
	z := k.rodar(t, []string{"clientes"}, "")
	if p := progressoDe(z, "clientes"); p["atualizados"].(float64) != 1 || p["criados"].(float64) != 0 {
		t.Fatalf("atualização: %v", p)
	}
	checar(`SELECT count(*) FROM pessoas WHERE tenant_id = $1 AND papel = 'cliente' AND email = 'ana.nova@nitrous.test'`, 1)
	checar(`SELECT count(*) FROM pessoas WHERE tenant_id = $1 AND papel = 'cliente'`, 3)

	// MCP: status (sem tokens) e prévia pelas ferramentas de leitura
	s := k.h.sessaoMCP(t, k.c, "mcp:read", "mcp:write")
	res, err := s.CallTool(context.Background(), &mcp.CallToolParams{Name: "status_migracao_gestaoclick_api", Arguments: map[string]any{}})
	if err != nil || res.IsError {
		t.Fatalf("status MCP: %v %v", err, res)
	}
	txt := textoMCP(res)
	if !strings.Contains(txt, `"final_access":"3456"`) || strings.Contains(txt, gcToken) || strings.Contains(txt, gcSegredo) {
		t.Fatalf("status MCP: %s", txt)
	}
	res, err = s.CallTool(context.Background(), &mcp.CallToolParams{Name: "previa_migracao_gestaoclick_api", Arguments: map[string]any{"recursos": []string{"clientes"}}})
	if err != nil || res.IsError || !strings.Contains(textoMCP(res), `"ja_migrados":3`) {
		t.Fatalf("prévia MCP: %v %v", err, res)
	}
}

func TestMigracaoGCRetomaDepoisDeFalha(t *testing.T) {
	k := novoCenarioGC(t, "GC Retomada")
	k.conectar(t)
	k.f.falhar.Store(true)
	x := k.rodar(t, []string{"vendas"}, "")
	if x["status"] != "interrompida" || !strings.Contains(x["mensagem"].(string), "não respondeu") {
		t.Fatalf("esperava interrompida: %v", x)
	}
	if n := k.contar(t, `SELECT count(*) FROM migracao_gc_historico WHERE tenant_id = $1`); n != 2 {
		t.Fatalf("a primeira página deveria ter ficado: %d", n)
	}
	// só uma por vez: a interrompida não trava uma nova, mas a retomada continua de onde parou
	k.f.falhar.Store(false)
	r := k.c.do("POST", "/v1/migracao-gestaoclick/api/execucoes/"+x["id"].(string)+"/retomar", nil)
	expect(t, r, 202)
	y := k.esperar(t, x["id"].(string))
	if y["status"] != "concluida" {
		t.Fatalf("retomada: %v", y)
	}
	if n := k.contar(t, `SELECT count(*) FROM migracao_gc_historico WHERE tenant_id = $1 AND tipo = 'venda'`); n != 5 {
		t.Fatalf("vendas depois da retomada: %d", n)
	}
	if p := progressoDe(y, "vendas"); p["criados"].(float64) != 5 {
		t.Fatalf("progresso: %v", p)
	}
	expect(t, k.c.do("POST", "/v1/migracao-gestaoclick/api/execucoes/"+x["id"].(string)+"/retomar", nil), 409)
	// relatório de erros (vazio) em CSV
	rel := k.c.do("GET", "/v1/migracao-gestaoclick/api/execucoes/"+x["id"].(string)+"/relatorio", nil)
	expect(t, rel, 200)
	if !strings.Contains(string(rel.Body), "Recurso;") {
		t.Fatalf("relatório: %q", rel.Body)
	}
}

func TestMigracaoGCErrosNoRelatorio(t *testing.T) {
	k := novoCenarioGC(t, "GC Erros")
	k.conectar(t)
	// estoque sem os produtos migrados: cada linha vai para o relatório, e a execução termina
	x := k.rodar(t, []string{"estoque"}, "")
	if x["status"] != "concluida" || x["qtd_erros"].(float64) != 3 {
		t.Fatalf("estoque sem produtos: %v", x)
	}
	rel := k.c.do("GET", "/v1/migracao-gestaoclick/api/execucoes/"+x["id"].(string)+"/relatorio", nil)
	expect(t, rel, 200)
	if !strings.Contains(string(rel.Body), "Produto ainda não migrado") || !strings.Contains(string(rel.Body), "Estoque por loja") {
		t.Fatalf("relatório: %s", rel.Body)
	}
	// depois dos produtos, o estoque entra (os que deram erro não ficaram no mapa)
	k.rodar(t, []string{"produtos"}, "")
	y := k.rodar(t, []string{"estoque"}, "")
	if p := progressoDe(y, "estoque"); p["criados"].(float64) != 3 {
		t.Fatalf("estoque depois dos produtos: %v", p)
	}
	// cancelar uma que já terminou
	expect(t, k.c.do("POST", "/v1/migracao-gestaoclick/api/execucoes/"+y["id"].(string)+"/cancelar", nil), 409)
}

func TestIsolamentoMigracaoGC(t *testing.T) {
	k := novoCenarioGC(t, "GC Isola A")
	k.conectar(t)
	x := k.rodar(t, []string{"clientes", "vendas"}, "")
	if x["status"] != "concluida" {
		t.Fatalf("migração: %v", x)
	}
	b, _ := k.h.empresa("GC Isola B")
	if b.do("GET", "/v1/migracao-gestaoclick/api/conexao", nil).M()["configurada"] != false {
		t.Fatal("B viu a conexão da A")
	}
	var lista []any
	b.do("GET", "/v1/migracao-gestaoclick/api/execucoes", nil).JSON(&lista)
	if len(lista) != 0 {
		t.Fatal("B viu execuções da A")
	}
	expect(t, b.do("GET", "/v1/migracao-gestaoclick/api/execucoes/"+x["id"].(string), nil), 404)
	if b.do("GET", "/v1/migracao-gestaoclick/api/historico", nil).M()["total"].(float64) != 0 {
		t.Fatal("B viu o histórico da A")
	}
	// B não testa com os tokens da A (não tem tokens)
	expect(t, b.do("POST", "/v1/migracao-gestaoclick/api/conexao/testar", nil), 422)
	// B não liga loja da A no mapa
	expect(t, b.do("PUT", "/v1/migracao-gestaoclick/api/conexao", map[string]any{"access_token": gcToken, "secret_access_token": gcSegredo}), 200)
	expect(t, b.do("PUT", "/v1/migracao-gestaoclick/api/conexao/lojas", map[string]any{"mapa_lojas": map[string]string{"10": k.lojaA}}), 422)

	ctx := context.Background()
	var tenantB string
	k.h.db.Sys.QueryRow(ctx, `SELECT id::text FROM tenants WHERE nome = 'GC Isola B'`).Scan(&tenantB)
	_, err := k.h.db.Sys.Exec(ctx, `INSERT INTO migracao_gc_historico (tenant_id, tipo, externo_id, loja_id) VALUES ($1, 'venda', 'x', $2)`, tenantB, k.lojaA)
	if err == nil || !strings.Contains(err.Error(), "tenant_fk") {
		t.Fatalf("FK composta deveria barrar: %v", err)
	}
	_, err = k.h.db.Sys.Exec(ctx, `INSERT INTO migracao_gc_erros (tenant_id, execucao_id, recurso, mensagem) VALUES ($1, $2, 'x', 'x')`, tenantB, x["id"])
	if err == nil || !strings.Contains(err.Error(), "tenant_fk") {
		t.Fatalf("FK composta deveria barrar o erro: %v", err)
	}
	for _, tabela := range []string{"migracao_gc_conexoes", "migracao_gc_execucoes", "migracao_gc_erros", "migracao_gc_ids", "migracao_gc_historico"} {
		var n int
		if err := k.h.db.App.QueryRow(ctx, `SELECT count(*) FROM `+tabela).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n != 0 {
			t.Fatalf("RLS falhou em %s: %d linhas sem tenant", tabela, n)
		}
	}
}
