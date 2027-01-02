package app_test

import (
	"context"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

// VC-08: clientes no cache do Modo vendedor (delta com removidos, carteira) e cadastro feito sem sinal com checagem de CPF/CNPJ.

const (
	cpfA = "123.456.789-09"
	cnpj = "04.221.987/0001-25"
)

// envelheceClientes é a passagem do tempo sem esperar (TEST-86): recua `d` o created_at e o updated_at dos clientes da empresa, como se
// eles tivessem sido gravados há `d` a mais. O sincronizado_em tem folga de 10 s e só entrega no delta o que mudou depois dela; dormir
// 11 s para isso custava 22 s por execução. O gatilho pessoas_updated_at devolveria o updated_at para now(), então a transação desliga
// os gatilhos (session_replication_role = replica, só o superusuário de h.db.Sys pode).
func envelheceClientes(t *testing.T, h *harness, tenant uuid.UUID, d time.Duration) {
	t.Helper()
	ctx := context.Background()
	tx, err := h.db.Sys.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `SET LOCAL session_replication_role = replica`); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `UPDATE pessoas SET created_at = created_at - make_interval(secs => $2), updated_at = updated_at - make_interval(secs => $2) WHERE tenant_id = $1 AND papel = 'cliente'`,
		tenant, d.Seconds()); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
}

func idsCampo(r resp, campo string) []string {
	var ids []string
	for _, it := range r.M()[campo].([]any) {
		switch v := it.(type) {
		case string:
			ids = append(ids, v)
		case map[string]any:
			ids = append(ids, v["id"].(string))
		}
	}
	return ids
}

func TestClientesCampoDeltaECarteira(t *testing.T) {
	h := setup(t)
	c, email := h.empresa("Loja Clientes Campo")
	var lojas []map[string]any
	c.do("GET", "/v1/lojas", nil).JSON(&lojas)
	g := c.do("POST", "/v1/grupos-acesso", map[string]any{"nome": "Só vê clientes", "permissoes": []string{"cadastros.clientes.ver"}})
	expect(t, g, 201)
	f := c.do("POST", "/v1/funcionarios", map[string]any{"nome": "Vendedor Carteira", "email": "carteira@campo.nitrous.test", "lojas": []string{lojas[0]["id"].(string)},
		"acesso": map[string]any{"permitir": true, "grupo_id": g.M()["id"], "senha": "senha-forte-123"}})
	expect(t, f, 201)
	vend := f.M()["id"].(string)
	sem := login(t, h, "carteira@campo.nitrous.test", "senha-forte-123")

	cria := func(nome string, extra map[string]any) string {
		corpo := map[string]any{"tipo_pessoa": "PF", "nome": nome}
		for k, v := range extra {
			corpo[k] = v
		}
		r := c.do("POST", "/v1/clientes", corpo)
		expect(t, r, 201)
		return r.M()["id"].(string)
	}
	minha := cria("Cliente da carteira", map[string]any{"vendedor_id": vend, "enderecos": []map[string]any{{"principal": true, "bairro": "Centro", "cidade": "Feira de Santana", "uf": "BA"}}})
	outra := cria("Cliente de outro vendedor", nil)
	cai := cria("Cliente que sai", map[string]any{"vendedor_id": vend})

	// o sincronizado_em tem folga de 10 s: o que foi criado antes dela só volta no delta se mudar (recuar as datas no lugar de esperar 11 s)
	envelheceClientes(t, h, tenantDe(t, h, email), 11*time.Second)
	// primeira rodada: sem `desde`, só a carteira; endereço e bairro vêm do cadastro; sem removidos
	r := sem.do("GET", "/v1/campo/clientes?vendedor_id="+vend, nil)
	expect(t, r, 200)
	ids := idsCampo(r, "items")
	if len(ids) != 2 || !contemNome(ids, minha) || !contemNome(ids, cai) || contemNome(ids, outra) {
		t.Fatalf("carteira: %v", ids)
	}
	for _, it := range r.M()["items"].([]any) {
		m := it.(map[string]any)
		if m["id"] == minha && (m["bairro"] != "Centro" || m["cidade"] != "Feira de Santana" || m["uf"] != "BA") {
			t.Fatalf("endereço: %v", m)
		}
		if _, tem := m["situacao"]; tem {
			t.Fatalf("a situação financeira não vai para o aparelho: %v", m)
		}
	}
	if len(idsCampo(r, "removidos")) != 0 {
		t.Fatalf("removidos na primeira rodada: %s", r.Body)
	}
	// sem filtro de carteira vêm todos os ativos
	todos := sem.do("GET", "/v1/campo/clientes", nil)
	expect(t, todos, 200)
	if n := len(idsCampo(todos, "items")); n != 3 {
		t.Fatalf("todos: %d", n)
	}
	desde := r.M()["sincronizado_em"].(string)

	// o que muda depois do `desde`: um cadastro editado, um excluído, um que muda de carteira e um novo
	novo := cria("Cliente novo na carteira", map[string]any{"vendedor_id": vend})
	expect(t, c.do("PUT", "/v1/clientes/"+minha, map[string]any{"tipo_pessoa": "PF", "nome": "Cliente da carteira (editado)", "vendedor_id": vend}), 200)
	expect(t, c.do("DELETE", "/v1/clientes/"+cai, nil), 204)
	expect(t, c.do("PUT", "/v1/clientes/"+outra, map[string]any{"tipo_pessoa": "PF", "nome": "Cliente de outro vendedor", "vendedor_id": vend}), 200)

	d := sem.do("GET", "/v1/campo/clientes?vendedor_id="+vend+"&desde="+url.QueryEscape(desde), nil)
	expect(t, d, 200)
	vindos := idsCampo(d, "items")
	if len(vindos) != 3 || !contemNome(vindos, novo) || !contemNome(vindos, minha) || !contemNome(vindos, outra) {
		t.Fatalf("delta: %v", vindos)
	}
	if rem := idsCampo(d, "removidos"); len(rem) != 1 || rem[0] != cai {
		t.Fatalf("removidos: %v", rem)
	}
	// agora o cliente sai da carteira por troca de vendedor e vem como removido
	desde2 := d.M()["sincronizado_em"].(string)
	envelheceClientes(t, h, tenantDe(t, h, email), 11*time.Second)
	expect(t, c.do("PUT", "/v1/clientes/"+outra, map[string]any{"tipo_pessoa": "PF", "nome": "Cliente de outro vendedor", "vendedor_id": nil}), 200)
	d = sem.do("GET", "/v1/campo/clientes?vendedor_id="+vend+"&desde="+url.QueryEscape(desde2), nil)
	expect(t, d, 200)
	if rem := idsCampo(d, "removidos"); !contemNome(rem, outra) {
		t.Fatalf("removidos por troca de carteira: %v", rem)
	}
	expect(t, sem.do("GET", "/v1/campo/clientes?desde=ontem", nil), 422)
	expect(t, sem.do("GET", "/v1/campo/clientes?vendedor_id=x", nil), 422)

	// sem permissão de ver clientes: 403
	g2 := c.do("POST", "/v1/grupos-acesso", map[string]any{"nome": "Sem clientes", "permissoes": []string{"vendas.orcamentos.ver"}})
	expect(t, g2, 201)
	expect(t, c.do("POST", "/v1/funcionarios", map[string]any{"nome": "Sem Clientes", "email": "semclientes@campo.nitrous.test", "lojas": []string{lojas[0]["id"].(string)},
		"acesso": map[string]any{"permitir": true, "grupo_id": g2.M()["id"], "senha": "senha-forte-123"}}), 201)
	expect(t, login(t, h, "semclientes@campo.nitrous.test", "senha-forte-123").do("GET", "/v1/campo/clientes", nil), 403)
}

func TestClienteCampoConfereDocumento(t *testing.T) {
	h := setup(t)
	c, email := h.empresa("Loja Cliente Duplicado")
	tid := tenantDe(t, h, email)
	total := func() int {
		return contar(t, h, `SELECT count(*) FROM pessoas WHERE tenant_id = $1 AND papel = 'cliente' AND deleted_at IS NULL`, tid)
	}
	pf := func(nome string) map[string]any {
		return map[string]any{"tipo_pessoa": "PF", "nome": nome, "documento": cpfA, "celular": "(75) 99999-0001"}
	}

	// documento novo: cria (idempotente com a mesma chave: uma resposta, um cliente)
	r1 := c.doChave("POST", "/v1/campo/clientes", "novo-0001", pf("Empório Boa Vista"))
	expect(t, r1, 200)
	if r1.M()["criado"] != true || r1.M()["cliente"].(map[string]any)["documento"] != "12345678909" {
		t.Fatalf("criação: %s", r1.Body)
	}
	r2 := c.doChave("POST", "/v1/campo/clientes", "novo-0001", pf("Empório Boa Vista"))
	expect(t, r2, 200)
	if r2.Header.Get("Idempotent-Replayed") != "true" || r2.M()["cliente"].(map[string]any)["id"] != r1.M()["cliente"].(map[string]any)["id"] || total() != 1 {
		t.Fatalf("repetição criou de novo: %s | %d", r2.Body, total())
	}
	existente := r1.M()["cliente"].(map[string]any)["id"].(string)

	// mesmo CPF (com máscara diferente), outra chave: não cria, devolve o cadastro existente
	d := c.doChave("POST", "/v1/campo/clientes", "novo-0002", map[string]any{"tipo_pessoa": "PF", "nome": "Emporio B. Vista", "documento": "123.456.789-09"})
	expect(t, d, 200)
	m := d.M()
	if m["criado"] == true || m["existente"] == nil || m["existente"].(map[string]any)["id"] != existente || m["pode_criar_mesmo_assim"] != false || total() != 1 {
		t.Fatalf("duplicado: %s", d.Body)
	}
	// a empresa bloqueia repetição: «criar mesmo assim» não passa por cima, devolve o existente de novo
	b := pf("Outro")
	b["criar_mesmo_assim"] = true
	expect(t, c.doChave("POST", "/v1/campo/clientes", "novo-0003", b), 200)
	if total() != 1 {
		t.Fatalf("criar mesmo assim passou por cima do bloqueio: %d", total())
	}

	// a empresa aceita repetição: o vendedor pode criar outro depois de ver o existente
	expect(t, c.do("PUT", "/v1/configuracoes/gerais", map[string]any{"registros_por_pagina": 20, "bloquear_documento_repetido": false}), 200)
	d = c.doChave("POST", "/v1/campo/clientes", "novo-0004", pf("Outro Emporio"))
	expect(t, d, 200)
	if d.M()["existente"] == nil || d.M()["pode_criar_mesmo_assim"] != true || total() != 1 {
		t.Fatalf("com repetição liberada: %s", d.Body)
	}
	b["criar_mesmo_assim"] = true
	d = c.doChave("POST", "/v1/campo/clientes", "novo-0005", b)
	expect(t, d, 200)
	if d.M()["criado"] != true || total() != 2 {
		t.Fatalf("criar mesmo assim: %s | %d", d.Body, total())
	}

	// sem documento sempre cria; PJ confere o CNPJ (a empresa segue aceitando repetição, então o existente vem com a opção de criar outro)
	expect(t, c.doChave("POST", "/v1/campo/clientes", "pj-1", map[string]any{"tipo_pessoa": "PJ", "nome": "Atacado", "razao_social": "Atacado LTDA", "documento": cnpj, "ie": "203887769", "tipo_contribuinte": 1}), 200)
	d = c.doChave("POST", "/v1/campo/clientes", "pj-2", map[string]any{"tipo_pessoa": "PJ", "nome": "Atacado de novo", "razao_social": "Atacado LTDA", "documento": "04221987000125", "ie": "203887769", "tipo_contribuinte": 1})
	expect(t, d, 200)
	if d.M()["existente"] == nil {
		t.Fatalf("CNPJ repetido: %s", d.Body)
	}
	d = c.doChave("POST", "/v1/campo/clientes", "sem-doc-1", map[string]any{"tipo_pessoa": "PF", "nome": "Sem documento"})
	expect(t, d, 200)
	if d.M()["criado"] != true {
		t.Fatalf("sem documento: %s", d.Body)
	}
	// dados inválidos continuam sendo 422 do cadastro de sempre
	expect(t, c.doChave("POST", "/v1/campo/clientes", "ruim-1", map[string]any{"tipo_pessoa": "PF", "nome": "", "documento": "999"}), 422)
}

// ROB-132: com o CNPJ alfanumérico, a conferência de repetido compara o documento inteiro. 12.AHD.345/0001-98 só com os números é
// «12345000198», um CPF válido: o cadastro dessa pessoa não pode ser oferecido como «o mesmo cliente».
func TestClienteCampoDocumentoAlfanumerico(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Loja Campo CNPJ Letras")
	cadastrar := func(chave string, corpo map[string]any) map[string]any {
		t.Helper()
		r := c.doChave("POST", "/v1/campo/clientes", chave, corpo)
		expect(t, r, 200)
		return r.M()
	}
	pj := func(doc string) map[string]any {
		return map[string]any{"tipo_pessoa": "PJ", "nome": "Atacado Letras", "razao_social": "Atacado Letras LTDA", "documento": doc, "ie": "203887769", "tipo_contribuinte": 1}
	}

	if m := cadastrar("alfa-pf", map[string]any{"tipo_pessoa": "PF", "nome": "Dona do CPF", "documento": "123.450.001-98"}); m["criado"] != true {
		t.Fatalf("CPF: %v", m)
	}
	m := cadastrar("alfa-pj-1", pj("12.AHD.345/0001-98"))
	if m["criado"] != true || m["cliente"].(map[string]any)["documento"] != "12AHD345000198" {
		t.Fatalf("CNPJ com letras: %v", m)
	}
	id := m["cliente"].(map[string]any)["id"]

	m = cadastrar("alfa-pj-2", pj("12ahd345000198"))
	if m["criado"] == true || m["existente"] == nil || m["existente"].(map[string]any)["id"] != id {
		t.Fatalf("CNPJ com letras repetido: %v", m)
	}

	// ROB-138: o mesmo CNPJ mandado como pessoa física é recusado; só com os números ele é o CPF de «Dona do CPF».
	recusa := func(r resp) {
		t.Helper()
		expect(t, r, 422)
		if !strings.Contains(string(r.Body), "O CPF deve conter apenas números.") {
			t.Fatalf("recusa: %s", r.Body)
		}
	}
	comoPF := map[string]any{"tipo_pessoa": "PF", "nome": "Atacado como PF", "documento": "12.AHD.345/0001-98"}
	recusa(c.doChave("POST", "/v1/campo/clientes", "alfa-pf-letras", comoPF))
	recusa(c.do("POST", "/v1/clientes", comoPF))
	// com o rótulo e o texto solto segue como antes
	r := c.do("POST", "/v1/clientes", map[string]any{"tipo_pessoa": "PF", "nome": "Com rótulo", "documento": "CPF: 529.982.247-25 (meu)"})
	expect(t, r, 201)
	if r.M()["documento"] != "52998224725" {
		t.Fatalf("CPF com rótulo: %s", r.Body)
	}
}

func TestIsolamentoClientesCampo(t *testing.T) {
	h := setup(t)
	a, _ := h.empresa("Loja Campo Clientes A")
	b, _ := h.empresa("Loja Campo Clientes B")
	expect(t, a.doChave("POST", "/v1/campo/clientes", "iso-1", map[string]any{"tipo_pessoa": "PF", "nome": "Só da A", "documento": cpfA}), 200)
	r := b.do("GET", "/v1/campo/clientes", nil)
	expect(t, r, 200)
	if n := len(idsCampo(r, "items")); n != 0 {
		t.Fatalf("a empresa B enxergou clientes da A: %s", r.Body)
	}
	// o mesmo CPF na empresa B é um cliente novo (a checagem é por empresa)
	d := b.doChave("POST", "/v1/campo/clientes", "iso-2", map[string]any{"tipo_pessoa": "PF", "nome": "Da B", "documento": cpfA})
	expect(t, d, 200)
	if d.M()["criado"] != true {
		t.Fatalf("a checagem vazou entre empresas: %s", d.Body)
	}
}

// W-04: o cadastro de cliente do campo é idempotente de verdade (conferência, criação e resposta guardada na mesma transação) e a
// permissão vem antes do corpo (403 vence 422). Antes o service abria duas transações e o cabeçalho era ignorado em silêncio.
func TestClienteCampoIdempotenteW04(t *testing.T) {
	h := setup(t)
	c, email := h.empresa("Loja Cliente Idempotente")
	tid := tenantDe(t, h, email)
	total := func() int {
		return contar(t, h, `SELECT count(*) FROM pessoas WHERE tenant_id = $1 AND papel = 'cliente' AND deleted_at IS NULL`, tid)
	}
	corpo := map[string]any{"tipo_pessoa": "PF", "nome": "Mercadinho Repetido", "documento": cpfA, "celular": "(75) 99999-0002"}

	// a mesma chave e o mesmo corpo, duas vezes (o envio repetiu porque a resposta se perdeu): um cliente só, resposta idêntica
	r1 := c.doChave("POST", "/v1/campo/clientes", "idem-w04-1", corpo)
	expect(t, r1, 200)
	if r1.Header.Get("Idempotent-Replayed") != "" || r1.M()["criado"] != true {
		t.Fatalf("primeira chamada: %v %s", r1.Header, r1.Body)
	}
	r2 := c.doChave("POST", "/v1/campo/clientes", "idem-w04-1", corpo)
	expect(t, r2, 200)
	if r2.Header.Get("Idempotent-Replayed") != "true" || total() != 1 {
		t.Fatalf("a repetição não foi reconhecida: %v %s | %d clientes", r2.Header, r2.Body, total())
	}
	if r2.M()["cliente"].(map[string]any)["id"] != r1.M()["cliente"].(map[string]any)["id"] || r2.M()["criado"] != true {
		t.Fatalf("a repetição devolveu outra resposta: %s", r2.Body)
	}
	if n := contar(t, h, `SELECT count(*) FROM chaves_idempotencia WHERE tenant_id = $1 AND rota = 'cadastrar-cliente-campo'`, tid); n != 1 {
		t.Fatalf("chaves guardadas: %d", n)
	}

	// mesma chave com outro conteúdo: 422, nada novo
	outro := map[string]any{"tipo_pessoa": "PF", "nome": "Outro Nome", "documento": cpfA}
	expect(t, c.doChave("POST", "/v1/campo/clientes", "idem-w04-1", outro), 422)

	// documento já cadastrado: a resposta «existente» também fica guardada e repete igual, sem criar nada
	e1 := c.doChave("POST", "/v1/campo/clientes", "idem-w04-2", map[string]any{"tipo_pessoa": "PF", "nome": "Mesmo CPF", "documento": "123.456.789-09"})
	expect(t, e1, 200)
	e2 := c.doChave("POST", "/v1/campo/clientes", "idem-w04-2", map[string]any{"tipo_pessoa": "PF", "nome": "Mesmo CPF", "documento": "123.456.789-09"})
	expect(t, e2, 200)
	if e1.M()["existente"] == nil || e2.Header.Get("Idempotent-Replayed") != "true" || e2.M()["existente"] == nil || total() != 1 {
		t.Fatalf("existente: %s | %s | %d", e1.Body, e2.Body, total())
	}

	// quem pode ver mas não criar cliente: 403 mesmo com corpo inválido (a permissão vem antes da validação)
	g := c.do("POST", "/v1/grupos-acesso", map[string]any{"nome": "Só vê clientes", "permissoes": []string{"cadastros.clientes.ver"}})
	expect(t, g, 201)
	var lojas []map[string]any
	c.do("GET", "/v1/lojas", nil).JSON(&lojas)
	loja := lojas[0]["id"].(string)
	expect(t, c.do("POST", "/v1/funcionarios", map[string]any{"nome": "Só Vê", "email": "sove@campo.nitrous.test", "lojas": []string{loja},
		"acesso": map[string]any{"permitir": true, "grupo_id": g.M()["id"], "senha": "senha-forte-123"}}), 201)
	sove := login(t, h, "sove@campo.nitrous.test", "senha-forte-123")
	expect(t, sove.doChave("POST", "/v1/campo/clientes", "idem-w04-3", map[string]any{"tipo_pessoa": "PF", "nome": "", "documento": "999"}), 403)
	expect(t, sove.doChave("POST", "/v1/campo/clientes", "idem-w04-4", corpo), 403)
	if total() != 1 {
		t.Fatalf("o usuário sem permissão criou cliente: %d", total())
	}
}
