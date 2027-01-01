package app_test

import (
	"context"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

// VC-01, correções da revisão: sincronização por cursor, versão do catálogo, removidos, visibilidade, configuração e custo do delta.

func idsItensCampo(r resp) []string {
	var ids []string
	for _, it := range r.M()["items"].([]any) {
		ids = append(ids, it.(map[string]any)["id"].(string))
	}
	return ids
}

func contemID(ids []string, id string) bool {
	for _, x := range ids {
		if x == id {
			return true
		}
	}
	return false
}

// A sincronização anda por cursor (atualizado_em, id) até um corte fixo: renomear itens no meio do caminho não faz nenhum sumir
// (com offset sobre a ordem por nome, o item que passa para o outro lado da página some), e o que mudou depois do corte vem no delta.
func TestCampoSincronizacaoPorCursorNaoPerdeItens(t *testing.T) {
	h := setup(t)
	k := montarCampo(t, h, "Campo Cursor")
	ctx := context.Background()
	todos := idsItensCampo(func() resp {
		r := k.dono.do("GET", "/v1/campo/catalogo?per_page=500", nil)
		expect(t, r, 200)
		return r
	}())
	if len(todos) < 8 {
		t.Fatalf("o cenário deveria ter itens de sobra: %d", len(todos))
	}
	base := "/v1/campo/catalogo?sincronizar=true&per_page=3"
	r := k.dono.do("GET", base, nil)
	expect(t, r, 200)
	ate, cursor, sinc := r.M()["ate"].(string), r.M()["proximo"].(string), r.M()["sincronizado_em"].(string)
	if ate == "" || cursor == "" || len(r.M()["items"].([]any)) != 3 || r.M()["total"].(float64) != float64(len(todos)) || len(r.M()["grupos"].([]any)) != 0 {
		t.Fatalf("primeira página: %s", r.Body)
	}
	vistos := idsItensCampo(r)
	// no meio da sincronização: um item que já veio e outro que ainda não veio mudam (e passam do corte)
	entregue, pendente := vistos[0], ""
	for _, id := range todos {
		if !contemID(vistos, id) {
			pendente = id
			break
		}
	}
	time.Sleep(20 * time.Millisecond)
	for _, id := range []string{entregue, pendente} {
		if _, err := h.db.Sys.Exec(ctx, `UPDATE itens SET nome = 'Renomeado ' || nome WHERE id = $1`, id); err != nil {
			t.Fatal(err)
		}
	}
	for cursor != "" {
		r = k.dono.do("GET", base+"&ate="+url.QueryEscape(ate)+"&apos="+url.QueryEscape(cursor), nil)
		expect(t, r, 200)
		if r.M()["total"].(float64) != 0 {
			t.Fatalf("o total só vem na primeira página: %s", r.Body)
		}
		vistos = append(vistos, idsItensCampo(r)...)
		cursor, _ = r.M()["proximo"].(string)
	}
	for _, id := range todos {
		if id != pendente && !contemID(vistos, id) {
			t.Fatalf("o item %s sumiu da sincronização (vistos %d de %d)", id, len(vistos), len(todos))
		}
	}
	if contemID(vistos, pendente) {
		t.Fatalf("o item que mudou depois do corte não devia vir nesta rodada")
	}
	// o delta da rodada seguinte (desde = sincronizado_em da primeira página) pega os dois
	r = k.dono.do("GET", "/v1/campo/catalogo?sincronizar=true&desde="+url.QueryEscape(sinc), nil)
	expect(t, r, 200)
	d := idsItensCampo(r)
	if !contemID(d, entregue) || !contemID(d, pendente) {
		t.Fatalf("delta: %v (esperava %s e %s)", d, entregue, pendente)
	}
	// parâmetros do cursor inválidos
	expect(t, k.dono.do("GET", base+"&apos=lixo&ate="+url.QueryEscape(ate), nil), 422)
	expect(t, k.dono.do("GET", base+"&apos="+url.QueryEscape("2026-01-01T00:00:00Z|"+uuid.NewString()), nil), 422) // sem o ate
}

// O cursor do delta não passa do início da transação aberta mais antiga do banco: quem confirma depois da leitura ainda cai no
// próximo delta (o updated_at é o início da transação, não a confirmação).
func TestCampoSincronizadoEmRespeitaTransacaoAberta(t *testing.T) {
	h := setup(t)
	k := montarCampo(t, h, "Campo Cursor Tx")
	ctx := context.Background()
	lido := func() time.Time {
		r := k.dono.do("GET", "/v1/campo/catalogo?per_page=1", nil)
		expect(t, r, 200)
		ts, err := time.Parse(time.RFC3339Nano, r.M()["sincronizado_em"].(string))
		if err != nil {
			t.Fatal(err)
		}
		return ts
	}
	livre := lido()
	if d := time.Since(livre); d < 9*time.Second || d > 30*time.Second {
		t.Fatalf("sem transação aberta o cursor é agora - 10 s, veio %v atrás", d)
	}
	tx, err := h.db.Sys.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var inicio time.Time
	if err := tx.QueryRow(ctx, `SELECT now()`).Scan(&inicio); err != nil {
		t.Fatal(err)
	}
	time.Sleep(1500 * time.Millisecond) // espera:ok a idade da transação aberta é tempo real: o cursor tem de ficar mais de 1 s antes de agora para a janela de 9 a 11 s distinguir
	preso := lido()
	_ = tx.Rollback(ctx)
	if preso.After(inicio.Add(-9*time.Second)) || preso.Before(inicio.Add(-11*time.Second)) {
		t.Fatalf("o cursor devia ficar 10 s antes do início da transação aberta (%v), veio %v", inicio, preso)
	}
	if depois := lido(); !depois.After(preso.Add(time.Second)) {
		t.Fatalf("sem a transação o cursor volta a andar: %v depois de %v", depois, preso)
	}
}

// Tudo o que o delta por item não enxerga sobe a versão do catálogo; o cache com a versão velha recebe o catálogo inteiro e `reiniciar`.
func TestCampoVersaoDoCatalogoReiniciaOCache(t *testing.T) {
	h := setup(t)
	k := montarCampo(t, h, "Campo Versao")
	ctx := context.Background()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := h.db.Sys.Exec(ctx, sql, args...); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
	}
	r := k.vendedor.do("GET", "/v1/campo/catalogo?per_page=500", nil)
	expect(t, r, 200)
	visiveis := len(r.M()["items"].([]any))
	versao := int64(r.M()["versao"].(float64))
	if versao < 1 {
		t.Fatalf("versão: %s", r.Body)
	}
	var tenant, tabela string
	if err := h.db.Sys.QueryRow(ctx, `SELECT tenant_id::text FROM lojas WHERE id = $1`, k.loja).Scan(&tenant); err != nil {
		t.Fatal(err)
	}
	if err := h.db.Sys.QueryRow(ctx, `SELECT id::text FROM tabelas_preco WHERE tenant_id = $1 AND padrao`, tenant).Scan(&tabela); err != nil {
		t.Fatal(err)
	}
	config := k.dono.do("GET", "/v1/campo/config", nil)
	expect(t, config, 200)
	versaoEditor := config.M()["atualizado_em"]
	casos := []struct {
		nome string
		fn   func()
	}{
		{"renomear a tabela de preço", func() { exec(`UPDATE tabelas_preco SET nome = nome || ' nova' WHERE id = $1`, tabela) }},
		{"criar uma tabela de preço", func() {
			exec(`INSERT INTO tabelas_preco (id, tenant_id, nome) VALUES ($1, $2, 'Atacado campo')`, uuid.NewString(), tenant)
		}},
		{"tirar uma loja da tabela de preço", func() {
			exec(`DELETE FROM tabela_preco_lojas WHERE tabela_id = $1 AND loja_id = $2`, tabela, k.filial)
		}},
		{"desativar uma tabela de preço", func() { exec(`UPDATE tabelas_preco SET ativo = false WHERE nome = 'Atacado campo'`) }},
		{"interruptor geral do estoque", func() {
			expect(t, k.dono.do("PUT", "/v1/campo/config", map[string]any{
				"filtrar_estoque": false, "grupos_sem_estoque": []string{}, "versao": versaoEditor,
			}), 200)
		}},
	}
	for _, c := range casos {
		marca := time.Now().UTC().Add(-time.Second).Format(time.RFC3339Nano)
		c.fn()
		time.Sleep(20 * time.Millisecond)
		// sem a versão o delta é o de sempre (compatível com quem ainda não manda)
		if r := k.vendedor.do("GET", "/v1/campo/catalogo?desde="+url.QueryEscape(marca), nil); r.M()["reiniciar"] == true {
			t.Fatalf("%s: sem versao não se reinicia", c.nome)
		}
		r := k.vendedor.do("GET", "/v1/campo/catalogo?per_page=500&versao="+strconv.FormatInt(versao, 10)+"&desde="+url.QueryEscape(time.Now().UTC().Format(time.RFC3339Nano)), nil)
		expect(t, r, 200)
		nova := int64(r.M()["versao"].(float64))
		if r.M()["reiniciar"] != true || nova <= versao || len(r.M()["items"].([]any)) < visiveis || len(r.M()["removidos"].([]any)) != 0 {
			t.Fatalf("%s: esperava reiniciar com o catálogo inteiro (versão %d -> %d): %s", c.nome, versao, nova, r.Body)
		}
		versao = nova
		visiveis = len(r.M()["items"].([]any))
		// com a versão em dia é delta de novo
		r = k.vendedor.do("GET", "/v1/campo/catalogo?versao="+strconv.FormatInt(versao, 10)+"&desde="+url.QueryEscape(time.Now().UTC().Format(time.RFC3339Nano)), nil)
		if r.M()["reiniciar"] == true || r.M()["versao"].(float64) != float64(versao) {
			t.Fatalf("%s: versão em dia: %s", c.nome, r.Body)
		}
	}
	// ligar o interruptor de novo, sem mudar nada, não sobe a versão duas vezes
	expect(t, k.dono.do("PUT", "/v1/campo/config", map[string]any{"filtrar_estoque": false, "grupos_sem_estoque": []string{}}), 200)
	if r := k.vendedor.do("GET", "/v1/campo/catalogo?per_page=1", nil); r.M()["versao"].(float64) != float64(versao) {
		t.Fatalf("salvar sem mudar não sobe a versão: %s", r.Body)
	}
}

// Nome do grupo, marca «aparece sem estoque» e sigla da unidade chegam ao delta pelos itens (sem reiniciar o cache).
func TestCampoDeltaPegaGrupoUnidadeEVariacao(t *testing.T) {
	h := setup(t)
	k := montarCampo(t, h, "Campo Delta Filhos")
	ctx := context.Background()
	pos := func(sql string, args ...any) {
		t.Helper()
		if _, err := h.db.Sys.Exec(ctx, sql, args...); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
	}
	delta := func(marca string) resp {
		r := k.dono.do("GET", "/v1/campo/catalogo?desde="+url.QueryEscape(marca)+"&per_page=500", nil)
		expect(t, r, 200)
		return r
	}
	agora := func() string {
		time.Sleep(30 * time.Millisecond)
		return time.Now().UTC().Add(-time.Millisecond).Format(time.RFC3339Nano)
	}
	nomeDe := func(r resp, id string) string {
		for _, it := range r.M()["items"].([]any) {
			if m := it.(map[string]any); m["id"] == id {
				return m["grupo_nome"].(string) + "|" + m["unidade"].(string)
			}
		}
		return ""
	}
	marca := agora()
	pos(`UPDATE grupos_produtos SET nome = 'Comum 2' WHERE id = $1`, k.comum)
	if g := nomeDe(delta(marca), k.zerado); g == "" || g[:8] != "Comum 2|" {
		t.Fatalf("renomear o grupo: %q", g)
	}
	marca = agora()
	var un string
	if err := h.db.Sys.QueryRow(ctx, `SELECT unidade_id::text FROM itens WHERE id = $1`, k.zerado).Scan(&un); err != nil {
		t.Fatal(err)
	}
	pos(`UPDATE unidades SET sigla = 'ZZ' WHERE id = $1`, un)
	if g := nomeDe(delta(marca), k.zerado); g != "Comum 2|ZZ" {
		t.Fatalf("renomear a unidade: %q", g)
	}
	// mudar o que o catálogo não mostra (mínimo do estoque) não marca ninguém
	marca = agora()
	pos(`UPDATE item_lojas SET minimo = minimo + 1 WHERE item_id = $1`, k.zerado)
	pos(`UPDATE itens SET nome = nome WHERE id = $1`, k.zerado)
	if n := len(delta(marca).M()["items"].([]any)); n != 0 {
		t.Fatalf("UPDATE sem mudança de valor não marca o item (%d itens)", n)
	}
	// uma variação nova e uma variação desativada marcam o pai
	var pai string
	if err := h.db.Sys.QueryRow(ctx, `SELECT id::text FROM itens WHERE nome = 'Sabonete' AND pai_id IS NULL`).Scan(&pai); err != nil {
		t.Fatal(err)
	}
	marca = agora()
	pos(`UPDATE itens SET ativo = false WHERE pai_id = $1 AND variacao = 'Coco'`, pai)
	if ids := idsItensCampo(delta(marca)); !contemID(ids, pai) {
		t.Fatalf("desativar a variação não marcou o pai: %v", ids)
	}
	// saldo de variação (movimento de estoque) marca o pai também
	marca = agora()
	pos(`UPDATE item_lojas SET atual = atual + 1 WHERE loja_id = $1 AND item_id = (SELECT id FROM itens WHERE pai_id = $2 AND variacao = 'Limão')`, k.x.b.loja, pai)
	if ids := idsItensCampo(delta(marca)); !contemID(ids, pai) {
		t.Fatalf("saldo da variação não marcou o pai: %v", ids)
	}
}

// Os removidos valem só pela visibilidade-base: busca, grupo e com_estoque não os filtram (o cache aplica os filtros).
func TestCampoRemovidosIgnoramFiltros(t *testing.T) {
	h := setup(t)
	k := montarCampo(t, h, "Campo Removidos")
	marca := time.Now().UTC().Add(-time.Millisecond).Format(time.RFC3339Nano)
	time.Sleep(30 * time.Millisecond)
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE item_lojas SET atual = 0 WHERE item_id = $1 AND loja_id = $2`, k.zerado, k.loja); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"", "&q=nada+parecido", "&grupo_id=" + k.promo, "&com_estoque=true"} {
		r := k.vendedor.do("GET", "/v1/campo/catalogo?desde="+url.QueryEscape(marca)+f, nil)
		expect(t, r, 200)
		rem := r.M()["removidos"].([]any)
		if len(rem) != 1 || rem[0] != k.zerado {
			t.Fatalf("filtro %q: removidos %v", f, rem)
		}
	}
}

// Variação inativa não entra no saldo do pai: sem as variações ativas o produto sai da vista do vendedor (o dono continua vendo).
func TestCampoVariacaoInativaNaoContaNoEstoque(t *testing.T) {
	h := setup(t)
	k := montarCampo(t, h, "Campo Variacao Inativa")
	ctx := context.Background()
	estoque := func(c *client) string {
		r := c.do("GET", "/v1/campo/catalogo?q=sabonete", nil)
		expect(t, r, 200)
		if len(r.M()["items"].([]any)) == 0 {
			return ""
		}
		return r.M()["items"].([]any)[0].(map[string]any)["estoque"].(string)
	}
	if e := estoque(k.vendedor); e != "7.000" {
		t.Fatalf("saldo do sabonete: %q", e)
	}
	if _, err := h.db.Sys.Exec(ctx, `UPDATE itens SET ativo = false WHERE variacao = 'Limão' AND pai_id IS NOT NULL`); err != nil {
		t.Fatal(err)
	}
	if e := estoque(k.vendedor); e != "3.000" {
		t.Fatalf("sem a variação inativa o saldo é só o da outra: %q", e)
	}
	if _, err := h.db.Sys.Exec(ctx, `UPDATE itens SET ativo = false WHERE variacao = 'Coco' AND pai_id IS NOT NULL`); err != nil {
		t.Fatal(err)
	}
	if e := estoque(k.vendedor); e != "" {
		t.Fatalf("sem nenhuma variação ativa com saldo o vendedor não vê o produto: %q", e)
	}
	if e := estoque(k.dono); e != "0.000" {
		t.Fatalf("o dono continua vendo: %q", e)
	}
}

// ROB-96: o código de barras da própria variação vai na resposta (o cache do aparelho o usa na busca sem sinal); sem barras o campo não vem.
func TestCampoVariacaoLevaOCodigoDeBarras(t *testing.T) {
	h := setup(t)
	k := montarCampo(t, h, "Campo Variacao Barras")
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE itens SET codigo_barras = '7893000000771' WHERE variacao = 'Limão' AND pai_id IS NOT NULL`); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{"?q=sabonete", "?q=7893000000771"} {
		r := k.dono.do("GET", "/v1/campo/catalogo"+q, nil)
		expect(t, r, 200)
		items := r.M()["items"].([]any)
		if len(items) != 1 {
			t.Fatalf("%s: %s", q, r.Body)
		}
		por := map[string]map[string]any{}
		for _, v := range items[0].(map[string]any)["variacoes"].([]any) {
			vm := v.(map[string]any)
			por[vm["variacao"].(string)] = vm
		}
		if por["Limão"]["codigo_barras"] != "7893000000771" {
			t.Fatalf("%s: a variação não leva o barras: %v", q, por["Limão"])
		}
		if _, tem := por["Coco"]["codigo_barras"]; tem {
			t.Fatalf("%s: variação sem barras não manda o campo: %v", q, por["Coco"])
		}
	}
}

// ROB-100: o NCM e a marca do item vão em `busca_extra` (o cache do aparelho os usa na busca sem sinal, como o `buscaTexto` do pai); sem nenhum dos dois o campo não vem.
func TestCampoItemLevaNCMEMarcaParaABusca(t *testing.T) {
	h := setup(t)
	k := montarCampo(t, h, "Campo Busca Extra")
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE itens SET ncm = '34011190', campos_extras = '{"marca":"Elgin"}' WHERE nome ILIKE 'sabonete%' AND pai_id IS NULL`); err != nil {
		t.Fatal(err)
	}
	r := k.dono.do("GET", "/v1/campo/catalogo?per_page=100", nil)
	expect(t, r, 200)
	var com int
	for _, it := range r.M()["items"].([]any) {
		im := it.(map[string]any)
		extra, tem := im["busca_extra"]
		if strings.HasPrefix(strings.ToLower(im["nome"].(string)), "sabonete") {
			com++
			if extra != "34011190 Elgin" {
				t.Fatalf("busca_extra do sabonete: %v", im)
			}
		} else if tem {
			t.Fatalf("item sem NCM nem marca não manda o campo: %v", im)
		}
	}
	if com == 0 {
		t.Fatalf("o sabonete não veio: %s", r.Body)
	}
}

// PUT /campo/config devolve a configuração mesmo para quem só pode editar (a leitura é feita dentro da mesma transação).
func TestCampoConfigSalvarSoComEditarAuxiliares(t *testing.T) {
	h := setup(t)
	k := montarCampo(t, h, "Campo Config Perm")
	g := k.dono.do("POST", "/v1/grupos-acesso", map[string]any{"nome": "Só edita aux", "permissoes": []string{"vendas.auxiliares.editar"}})
	expect(t, g, 201)
	expect(t, k.dono.do("POST", "/v1/funcionarios", map[string]any{"nome": "Editor", "email": "editor@campo.nitrous.test", "lojas": []string{k.loja},
		"acesso": map[string]any{"permitir": true, "grupo_id": g.M()["id"], "senha": "senha-forte-123"}}), 201)
	ed := login(t, h, "editor@campo.nitrous.test", "senha-forte-123")
	expect(t, ed.do("GET", "/v1/campo/config", nil), 403) // não pode ler...
	r := ed.do("PUT", "/v1/campo/config", map[string]any{"filtrar_estoque": true, "grupos_sem_estoque": []string{k.comum}})
	expect(t, r, 200) // ...mas o que gravou volta na resposta
	if r.M()["filtrar_estoque"] != true || len(r.M()["grupos_sem_estoque"].([]any)) != 1 {
		t.Fatalf("config: %s", r.Body)
	}
	if c := k.dono.do("GET", "/v1/campo/config", nil); len(c.M()["grupos_sem_estoque"].([]any)) != 1 {
		t.Fatalf("não gravou: %s", c.Body)
	}
}

// Quem acessa todas as lojas não consegue pedir o catálogo de uma loja que não é da empresa.
func TestCampoCatalogoLojaDeOutraEmpresa(t *testing.T) {
	h := setup(t)
	k := montarCampo(t, h, "Campo Loja Alheia")
	o, _ := h.empresa("Campo Loja Alheia 2")
	var lojas []map[string]any
	o.do("GET", "/v1/lojas", nil).JSON(&lojas)
	expect(t, k.dono.do("GET", "/v1/campo/catalogo?loja_id="+lojas[0]["id"].(string), nil), 422)
	expect(t, k.dono.do("GET", "/v1/campo/catalogo?loja_id="+uuid.NewString(), nil), 422)
	expect(t, k.dono.do("GET", "/v1/campo/catalogo?loja_id="+k.filial, nil), 200)
}
