package app_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/cadastros"
	"nitrous/api/internal/platform/br"
)

// CAD-01: mesclar cadastros duplicados.

func (h *harness) sysExec(t *testing.T, q string, args ...any) {
	t.Helper()
	if _, err := h.db.Sys.Exec(context.Background(), q, args...); err != nil {
		t.Fatalf("%s: %v", q, err)
	}
}

func (h *harness) sysInt(t *testing.T, q string, args ...any) int {
	t.Helper()
	var n int
	if err := h.db.Sys.QueryRow(context.Background(), q, args...).Scan(&n); err != nil {
		t.Fatalf("%s: %v", q, err)
	}
	return n
}

func (h *harness) tenantDe(t *testing.T, empresa string) string {
	t.Helper()
	var id string
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT id::text FROM tenants WHERE nome = $1`, empresa).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

func liberaDocumentoRepetido(t *testing.T, c *client, bloquear bool) {
	t.Helper()
	expect(t, c.do("PUT", "/v1/configuracoes/gerais", map[string]any{"registros_por_pagina": 20, "bloquear_documento_repetido": bloquear}), 200)
}

func novaPessoa(t *testing.T, c *client, rota string, corpo map[string]any) string {
	t.Helper()
	r := c.do("POST", "/v1/"+rota, corpo)
	expect(t, r, 201)
	return r.M()["id"].(string)
}

type grupoDup struct {
	Motivo  string
	Chave   string
	Pessoas []struct {
		ID   string
		Nome string
	}
}

func duplicados(t *testing.T, c *client, rota string) []grupoDup {
	t.Helper()
	r := c.do("GET", "/v1/"+rota+"/duplicados", nil)
	expect(t, r, 200)
	var out struct{ Grupos []grupoDup }
	r.JSON(&out)
	return out.Grupos
}

func (g grupoDup) tem(ids ...string) bool {
	for _, id := range ids {
		achou := false
		for _, p := range g.Pessoas {
			achou = achou || p.ID == id
		}
		if !achou {
			return false
		}
	}
	return true
}

func acha(gs []grupoDup, motivo string, ids ...string) bool {
	for _, g := range gs {
		if g.Motivo == motivo && g.tem(ids...) {
			return true
		}
	}
	return false
}

func TestMesclaDetectaDuplicados(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Mescla Detecta")
	liberaDocumentoRepetido(t, c, false)
	a := novaPessoa(t, c, "clientes", map[string]any{"tipo_pessoa": "PJ", "nome": "Mercado Serra", "documento": "11222333000181"})
	b := novaPessoa(t, c, "clientes", map[string]any{"tipo_pessoa": "PJ", "nome": "Supermercado da Serra Azul", "documento": "11.222.333/0001-81"})
	m1 := novaPessoa(t, c, "clientes", map[string]any{"tipo_pessoa": "PF", "nome": "Maria da Silva Souza"})
	m2 := novaPessoa(t, c, "clientes", map[string]any{"tipo_pessoa": "PF", "nome": "SOUZA, Maria da Silva"})
	j1 := novaPessoa(t, c, "clientes", map[string]any{"tipo_pessoa": "PF", "nome": "Joaquim Pereira Lima"})
	j2 := novaPessoa(t, c, "clientes", map[string]any{"tipo_pessoa": "PF", "nome": "Joaquim Pereira Lina"})
	t1 := novaPessoa(t, c, "clientes", map[string]any{"tipo_pessoa": "PF", "nome": "Antonio Carlos Neves", "telefone": "(75) 98888-7777"})
	t2 := novaPessoa(t, c, "clientes", map[string]any{"tipo_pessoa": "PF", "nome": "Beatriz Fontes Rocha", "celular": "+55 75 98888-7777"})
	unico := novaPessoa(t, c, "clientes", map[string]any{"tipo_pessoa": "PF", "nome": "Ricardo Alvarenga Tavares", "telefone": "(75) 3333-1000"})
	curto := novaPessoa(t, c, "clientes", map[string]any{"tipo_pessoa": "PF", "nome": "Ana Lima"})
	curto2 := novaPessoa(t, c, "clientes", map[string]any{"tipo_pessoa": "PF", "nome": "Ana Lina"})

	gs := duplicados(t, c, "clientes")
	if !acha(gs, "documento", a, b) {
		t.Fatalf("mesmo CNPJ (com e sem máscara) deveria agrupar: %+v", gs)
	}
	if !acha(gs, "nome", m1, m2) {
		t.Fatalf("mesmo nome em outra ordem deveria agrupar: %+v", gs)
	}
	if !acha(gs, "nome", j1, j2) {
		t.Fatalf("nome com uma letra trocada deveria agrupar: %+v", gs)
	}
	if !acha(gs, "telefone", t1, t2) {
		t.Fatalf("mesmo telefone (com e sem +55) deveria agrupar: %+v", gs)
	}
	for _, g := range gs {
		if g.tem(unico) || g.tem(curto) || g.tem(curto2) {
			t.Fatalf("cadastro único ou nome curto demais não deveria aparecer: %+v", g)
		}
	}

	// quem já foi absorvido sai da lista; o outro cadastro do par também (fica sozinho)
	expect(t, c.do("POST", "/v1/clientes/mesclar", map[string]any{"destino_id": m1, "origem_id": m2}), 200)
	if acha(duplicados(t, c, "clientes"), "nome", m1, m2) {
		t.Fatal("o par já mesclado não deveria continuar na lista")
	}
	// outros papéis têm a própria lista (e ela começa vazia)
	if len(duplicados(t, c, "fornecedores")) != 0 {
		t.Fatal("fornecedores não deveriam ter duplicados")
	}
	// permissão de ver o cadastro
	semVer, _ := usuarioNoGrupo(t, h, c, "Sem clientes", []string{"cadastros.fornecedores.ver"})
	expect(t, semVer.do("GET", "/v1/clientes/duplicados", nil), 403)
	expect(t, h.anon().do("GET", "/v1/clientes/duplicados", nil), 401)
}

type cenMescla struct {
	c       *client
	x       cenarioVenda
	destino string
	origem  string
	tenant  string
}

func (k cenMescla) venda(t *testing.T, cliente string) string {
	t.Helper()
	hoje := br.Hoje()
	r := k.c.do("POST", "/v1/vendas", map[string]any{"cliente_id": cliente, "data": hoje,
		"itens":    []map[string]any{{"item_id": k.x.arroz, "quantidade": "2"}},
		"parcelas": []map[string]any{{"vencimento": hoje, "valor": "31,20", "forma_id": k.x.formaDinheiro}}})
	expect(t, r, 201)
	return r.M()["id"].(string)
}

func novoCenMescla(t *testing.T, h *harness, nome string) cenMescla {
	t.Helper()
	var k cenMescla
	k.c, _ = h.empresa(nome)
	k.tenant = h.tenantDe(t, nome)
	k.x = montarVendas(t, k.c) // cria o cliente «Mercado Serra» (11222333000181)
	liberaDocumentoRepetido(t, k.c, false)
	k.destino = k.x.cliente
	k.origem = novaPessoa(t, k.c, "clientes", map[string]any{"tipo_pessoa": "PJ", "nome": "Mercado da Serra", "documento": "11222333000181",
		"email": "origem@serra.nitrous.test", "telefone": "(75) 3221-0000", "observacoes": "Paga sempre no dia 10.",
		"enderecos": []map[string]any{{"cep": "44001-000", "logradouro": "Rua das Flores", "numero": "120", "cidade": "Feira de Santana", "uf": "BA"},
			{"cep": "44002-111", "logradouro": "Avenida Getúlio Vargas", "numero": "900", "cidade": "Feira de Santana", "uf": "BA"}},
		"contatos": []map[string]any{{"nome": "Marcos", "valor": "(75) 99999-0000"}, {"nome": "Financeiro", "valor": "financeiro@serra.nitrous.test"}}})
	return k
}

func (k cenMescla) mescla(escolhas map[string]string) resp {
	return k.c.do("POST", "/v1/clientes/mesclar", map[string]any{"destino_id": k.destino, "origem_id": k.origem, "escolhas": escolhas})
}

func TestMesclaClienteReligaTudo(t *testing.T) {
	h := setup(t)
	k := novoCenMescla(t, h, "Mescla Completa")
	ctx := context.Background()

	// o destino tem 1 contato (o mesmo de Marcos) e 1 endereço (o mesmo da Rua das Flores); o resto vem do absorvido
	expect(t, k.c.do("PUT", "/v1/clientes/"+k.destino, map[string]any{"tipo_pessoa": "PJ", "nome": "Mercado Serra", "razao_social": "Comercial Serra Ltda", "documento": "11222333000181",
		"email": "compras@serra.nitrous.test", "telefone": "(75) 3221-6181",
		"contatos":  []map[string]any{{"nome": "Marcos Serra", "valor": "75999990000"}},
		"enderecos": []map[string]any{{"principal": true, "cep": "44001000", "logradouro": "Rua das Flores", "numero": "120", "cidade": "Feira de Santana", "uf": "BA"}}}), 200)

	vendaO := k.venda(t, k.origem)
	vendaD := k.venda(t, k.destino)
	semOrigem := func(tabela, coluna string) int {
		return h.sysInt(t, fmt.Sprintf(`SELECT count(*) FROM %s WHERE %s = $1`, tabela, coluna), k.origem)
	}
	if semOrigem("pedidos", "cliente_id") != 1 || semOrigem("lancamentos", "pessoa_id") == 0 {
		t.Fatal("a venda do absorvido deveria ter pedido e conta a receber")
	}
	lancO := semOrigem("lancamentos", "pessoa_id")

	// etiquetas: a VIP nos dois, a Atacado só no absorvido
	vip := k.c.do("POST", "/v1/clientes/etiquetas", map[string]any{"nome": "VIP"}).M()["id"].(string)
	atacado := k.c.do("POST", "/v1/clientes/etiquetas", map[string]any{"nome": "Atacado"}).M()["id"].(string)
	expect(t, k.c.do("PUT", "/v1/clientes/"+k.destino+"/etiquetas", map[string]any{"etiquetas": []string{vip}}), 200)
	expect(t, k.c.do("PUT", "/v1/clientes/"+k.origem+"/etiquetas", map[string]any{"etiquetas": []string{vip, atacado}}), 200)

	// chaves únicas: pedido de não receber cobrança só no absorvido (passa para o destino); âncora nos dois (a do destino vale)
	h.sysExec(t, `INSERT INTO cobranca_optout (tenant_id, pessoa_id, motivo) VALUES ($1, $2, 'pediu')`, k.tenant, k.origem)
	h.sysExec(t, `INSERT INTO cliente_ancoras (tenant_id, pessoa_id, lat, lng, origem) VALUES ($1, $2, -12.25, -38.95, 'manual'), ($1, $3, -12.26, -38.96, 'manual')`, k.tenant, k.destino, k.origem)
	h.sysExec(t, `INSERT INTO mk_bloqueios (tenant_id, email_normalizado, motivo, cliente_id) VALUES ($1, 'bloqueado@serra.nitrous.test', 'manual', $2)`, k.tenant, k.origem)

	// comparativo antes de mesclar: não grava nada
	r := k.c.do("GET", "/v1/clientes/mesclar/comparar?destino_id="+k.destino+"&origem_id="+k.origem, nil)
	expect(t, r, 200)
	var cmp struct {
		Campos []struct {
			Chave, Destino, Origem, Padrao string
			Diferente                      bool
		}
		Vinculos []struct {
			Tabela     string
			Quantidade int
			Acao       string
		}
	}
	r.JSON(&cmp)
	campo := map[string]string{}
	for _, f := range cmp.Campos {
		campo[f.Chave] = f.Padrao
		if f.Chave == "nome" && (!f.Diferente || f.Origem != "Mercado da Serra") {
			t.Fatalf("comparativo do nome: %+v", f)
		}
	}
	if campo["nome"] != "destino" || campo["telefone"] != "destino" {
		t.Fatalf("o padrão é o valor do destino quando ele está preenchido: %v", campo)
	}
	vinc := map[string]int{}
	for _, v := range cmp.Vinculos {
		vinc[v.Tabela] = v.Quantidade
	}
	if vinc["pedidos"] != 1 || vinc["lancamentos"] != lancO || vinc["cobranca_optout"] != 1 || vinc["cliente_etiqueta_vinculos"] != 2 {
		t.Fatalf("o comparativo deveria contar o que será religado: %+v", vinc)
	}
	if semOrigem("pedidos", "cliente_id") != 1 {
		t.Fatal("o comparativo não pode mexer em nada")
	}

	// escolhas inválidas não gravam nada
	expect(t, k.mescla(map[string]string{"banana": "origem"}), 422)
	expect(t, k.mescla(map[string]string{"nome": "meio"}), 422)

	r = k.mescla(map[string]string{"nome": "origem"})
	expect(t, r, 200)
	var res struct {
		MesclagemID string `json:"mesclagem_id"`
		Destino     map[string]any
		Resumo      struct {
			Linhas []struct {
				Tabela    string
				Religadas int
				Mantidas  int
			}
			ContatosJuntados  int  `json:"contatos_juntados"`
			EnderecosJuntados int  `json:"enderecos_juntados"`
			EtiquetasJuntadas int  `json:"etiquetas_juntadas"`
			DocumentoLiberado bool `json:"documento_liberado"`
			ObservacoesJuntas bool `json:"observacoes_juntas"`
		}
	}
	r.JSON(&res)
	if res.Destino["nome"] != "Mercado da Serra" || res.Destino["id"] != k.destino {
		t.Fatalf("o nome escolhido do absorvido deveria valer: %v", res.Destino["nome"])
	}
	if res.Destino["documento"] != "11222333000181" || res.Destino["email"] != "compras@serra.nitrous.test" || res.Destino["telefone"] == "" {
		t.Fatalf("o resto fica com o destino: %v", res.Destino)
	}
	if obs, _ := res.Destino["observacoes"].(string); !strings.Contains(obs, "Paga sempre no dia 10.") {
		t.Fatalf("observações do destino vazio recebem as do absorvido: %q", obs)
	}
	if len(res.Destino["contatos"].([]any)) != 2 || res.Resumo.ContatosJuntados != 1 {
		t.Fatalf("contatos: o repetido não duplica e o novo entra: %v %+v", res.Destino["contatos"], res.Resumo)
	}
	if len(res.Destino["enderecos"].([]any)) != 2 || res.Resumo.EnderecosJuntados != 1 {
		t.Fatalf("endereços: o repetido não duplica e o novo entra: %v %+v", res.Destino["enderecos"], res.Resumo)
	}
	principais := 0
	for _, e := range res.Destino["enderecos"].([]any) {
		if e.(map[string]any)["principal"] == true {
			principais++
		}
	}
	if principais != 1 {
		t.Fatalf("só um endereço principal: %v", res.Destino["enderecos"])
	}
	if !res.Resumo.DocumentoLiberado || res.Resumo.EtiquetasJuntadas != 1 {
		t.Fatalf("resumo: %+v", res.Resumo)
	}

	// tudo religado
	if semOrigem("pedidos", "cliente_id") != 0 || h.sysInt(t, `SELECT count(*) FROM pedidos WHERE cliente_id = $1`, k.destino) != 2 {
		t.Fatal("os pedidos do absorvido deveriam ir para o destino")
	}
	if semOrigem("lancamentos", "pessoa_id") != 0 {
		t.Fatal("as contas do absorvido deveriam ir para o destino")
	}
	if semOrigem("mk_bloqueios", "cliente_id") != 0 {
		t.Fatal("o bloqueio de promoção deveria ir para o destino")
	}
	if semOrigem("cobranca_optout", "pessoa_id") != 0 || h.sysInt(t, `SELECT count(*) FROM cobranca_optout WHERE pessoa_id = $1`, k.destino) != 1 {
		t.Fatal("o pedido de não receber cobrança deveria ir para o destino")
	}
	if semOrigem("cliente_ancoras", "pessoa_id") != 1 || h.sysInt(t, `SELECT count(*) FROM cliente_ancoras WHERE pessoa_id = $1`, k.destino) != 1 {
		t.Fatal("a âncora do destino vale; a do absorvido fica onde estava")
	}
	if n := h.sysInt(t, `SELECT count(*) FROM cliente_etiqueta_vinculos WHERE cliente_id = $1`, k.destino); n != 2 {
		t.Fatalf("as etiquetas dos dois deveriam ficar no destino: %d", n)
	}
	var mantidas int
	for _, l := range res.Resumo.Linhas {
		if l.Tabela == "cliente_ancoras" {
			mantidas = l.Mantidas
		}
	}
	if mantidas != 1 {
		t.Fatalf("o resumo deveria dizer o que ficou: %+v", res.Resumo.Linhas)
	}
	// os pedidos continuam existindo e a venda do destino segue igual
	if h.sysInt(t, `SELECT count(*) FROM pedidos WHERE id = ANY($1)`, []string{vendaO, vendaD}) != 2 {
		t.Fatal("pedidos não podem sumir")
	}

	// o absorvido: inativo, nunca apagado, sem o documento (agora do destino) e com «mesclado em …»
	var ficha struct {
		Ativo      bool
		Documento  string
		MescladoEm struct {
			DestinoID     string `json:"destino_id"`
			DestinoCodigo int    `json:"destino_codigo"`
			DestinoNome   string `json:"destino_nome"`
		} `json:"mesclado_em"`
	}
	r = k.c.do("GET", "/v1/clientes/"+k.origem, nil)
	expect(t, r, 200)
	r.JSON(&ficha)
	if ficha.Ativo || ficha.Documento != "" || ficha.MescladoEm.DestinoID != k.destino || ficha.MescladoEm.DestinoNome != "Mercado da Serra" || ficha.MescladoEm.DestinoCodigo == 0 {
		t.Fatalf("ficha do absorvido: %s", r.Body)
	}
	if r := k.c.do("GET", "/v1/clientes/"+k.destino, nil); r.M()["mesclado_em"] != nil {
		t.Fatalf("o destino não é mesclado em ninguém: %s", r.Body)
	}
	if h.sysInt(t, `SELECT count(*) FROM pessoas WHERE id = $1 AND deleted_at IS NULL AND NOT ativo`, k.origem) != 1 {
		t.Fatal("o absorvido fica inativo e não é apagado")
	}

	// registro da mesclagem (só inclusão) e auditoria dos dois lados com antes e depois
	if n := h.sysInt(t, `SELECT count(*) FROM cadastro_mesclagens WHERE origem_id = $1 AND destino_id = $2 AND por_nome <> '' AND resumo->>'origem_codigo' IS NOT NULL`, k.origem, k.destino); n != 1 {
		t.Fatalf("registro da mesclagem: %d", n)
	}
	for id, acao := range map[string]string{k.destino: "mesclado", k.origem: "mesclado_em"} {
		r = k.c.do("GET", "/v1/clientes/"+id+"/eventos", nil)
		expect(t, r, 200)
		if !strings.Contains(string(r.Body), `"acao":"`+acao+`"`) {
			t.Fatalf("auditoria %s: %s", acao, r.Body)
		}
	}
	var ev []struct {
		Acao  string
		Dados map[string]any
	}
	k.c.do("GET", "/v1/clientes/"+k.destino+"/eventos", nil).JSON(&ev)
	achou := false
	for _, e := range ev {
		if e.Acao == "mesclado" {
			achou = e.Dados["antes"] != nil && e.Dados["depois"] != nil && e.Dados["origem"] != nil
		}
	}
	if !achou {
		t.Fatalf("a auditoria guarda antes, depois e a origem: %+v", ev)
	}
	// o registro só aceita inclusão
	if _, err := h.db.App.Exec(ctx, `DELETE FROM cadastro_mesclagens`); err == nil {
		t.Fatal("nitrous_app não pode apagar mesclagens")
	}

	// não dá para mesclar de novo: absorvido não recebe nem é absorvido outra vez
	expect(t, k.mescla(nil), 422)
	expect(t, k.c.do("POST", "/v1/clientes/mesclar", map[string]any{"destino_id": k.origem, "origem_id": k.destino}), 422)
	expect(t, k.c.do("POST", "/v1/clientes/mesclar", map[string]any{"destino_id": k.destino, "origem_id": k.destino}), 422)
	// outro papel e cadastro inexistente
	forn := novaPessoa(t, k.c, "fornecedores", map[string]any{"tipo_pessoa": "PF", "nome": "Fornecedor Qualquer"})
	expect(t, k.c.do("POST", "/v1/clientes/mesclar", map[string]any{"destino_id": k.destino, "origem_id": forn}), 404)
	expect(t, k.c.do("POST", "/v1/clientes/mesclar", map[string]any{"destino_id": k.destino, "origem_id": "00000000-0000-4000-8000-000000000000"}), 404)
}

func TestMesclaPermissoes(t *testing.T) {
	h := setup(t)
	k := novoCenMescla(t, h, "Mescla Permissoes")
	corpo := map[string]any{"destino_id": k.destino, "origem_id": k.origem}
	soEditar, _ := usuarioNoGrupo(t, h, k.c, "So editar", []string{"cadastros.clientes.ver", "cadastros.clientes.editar"})
	expect(t, soEditar.do("POST", "/v1/clientes/mesclar", corpo), 403)
	expect(t, soEditar.do("GET", "/v1/clientes/mesclar/comparar?destino_id="+k.destino+"&origem_id="+k.origem, nil), 403)
	soMesclar, _ := usuarioNoGrupo(t, h, k.c, "So mesclar", []string{"cadastros.clientes.ver", "cadastros.mesclar"})
	expect(t, soMesclar.do("POST", "/v1/clientes/mesclar", corpo), 403)
	completo, _ := usuarioNoGrupo(t, h, k.c, "Mescla completo", []string{"cadastros.clientes.ver", "cadastros.clientes.editar", "cadastros.mesclar"})
	expect(t, completo.do("POST", "/v1/clientes/mesclar", corpo), 200)
	expect(t, h.anon().do("POST", "/v1/clientes/mesclar", corpo), 401)
	// fornecedor exige a permissão do fornecedor
	outro, _ := h.empresa("Mescla Perm Outra")
	f1 := novaPessoa(t, outro, "fornecedores", map[string]any{"tipo_pessoa": "PF", "nome": "Fornecedor Um"})
	f2 := novaPessoa(t, outro, "fornecedores", map[string]any{"tipo_pessoa": "PF", "nome": "Fornecedor Dois"})
	soClientes, _ := usuarioNoGrupo(t, h, outro, "Mescla so clientes", []string{"cadastros.clientes.editar", "cadastros.mesclar", "cadastros.fornecedores.ver"})
	expect(t, soClientes.do("POST", "/v1/fornecedores/mesclar", map[string]any{"destino_id": f1, "origem_id": f2}), 403)
}

// Consentimento de promoção por e-mail: vale o mais restritivo.
func TestMesclaConsentimentoMaisRestritivo(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Mescla Consentimento")
	liberaDocumentoRepetido(t, c, false)
	cria := func(nome, email string) string {
		return novaPessoa(t, c, "clientes", map[string]any{"tipo_pessoa": "PF", "nome": nome, "email": email, "documento": "52998224725"})
	}
	consente := func(id string, ativo bool) {
		t.Helper()
		expect(t, c.do("PUT", "/v1/clientes/"+id+"/consentimento-email", map[string]any{"ativo": ativo, "origem": "balcao"}), 200)
	}
	ativo := func(id string) bool {
		return c.do("GET", "/v1/clientes/"+id+"/consentimento-email", nil).M()["ativo"] == true
	}
	mescla := func(d, o string) {
		t.Helper()
		expect(t, c.do("POST", "/v1/clientes/mesclar", map[string]any{"destino_id": d, "origem_id": o}), 200)
	}

	// os dois consentem o mesmo e-mail: continua consentindo, e o absorvido deixa de receber
	d1, o1 := cria("Cliente Um", "um@nitrous.test"), cria("Cliente Um B", "um@nitrous.test")
	consente(d1, true)
	consente(o1, true)
	mescla(d1, o1)
	if !ativo(d1) || ativo(o1) {
		t.Fatalf("destino mantém e absorvido sai das promoções: %v %v", ativo(d1), ativo(o1))
	}

	// o absorvido revogou: vale a revogação
	liberaDocumentoRepetido(t, c, false)
	d2, o2 := cria("Cliente Dois", "dois@nitrous.test"), cria("Cliente Dois B", "dois@nitrous.test")
	consente(d2, true)
	consente(o2, true)
	consente(o2, false)
	mescla(d2, o2)
	if ativo(d2) {
		t.Fatal("quem revogou vence: o destino não pode ficar consentindo")
	}

	// o destino revogou e o absorvido consente o mesmo e-mail: continua revogado
	liberaDocumentoRepetido(t, c, false)
	d3, o3 := cria("Cliente Tres", "tres@nitrous.test"), cria("Cliente Tres B", "tres@nitrous.test")
	consente(d3, true)
	consente(d3, false)
	consente(o3, true)
	mescla(d3, o3)
	if ativo(d3) {
		t.Fatal("revogação do destino não pode ser desfeita pela mesclagem")
	}

	// só o absorvido consente, com o MESMO e-mail do destino que nunca decidiu: o consentimento passa
	liberaDocumentoRepetido(t, c, false)
	d4, o4 := cria("Cliente Quatro", "quatro@nitrous.test"), cria("Cliente Quatro B", "quatro@nitrous.test")
	consente(o4, true)
	mescla(d4, o4)
	if !ativo(d4) || ativo(o4) {
		t.Fatalf("o consentimento do mesmo e-mail passa para o destino: %v %v", ativo(d4), ativo(o4))
	}

	// só o absorvido consente, mas o e-mail é outro: o destino NÃO herda (o consentimento era de outro endereço)
	liberaDocumentoRepetido(t, c, false)
	d5, o5 := cria("Cliente Cinco", "cinco@nitrous.test"), cria("Cliente Cinco B", "cinco.b@nitrous.test")
	consente(o5, true)
	mescla(d5, o5)
	if ativo(d5) || ativo(o5) {
		t.Fatalf("consentimento de outro e-mail não vale: %v %v", ativo(d5), ativo(o5))
	}
	// o histórico do absorvido continua com ele (registro só de inclusão) e o destino ganha o registro da mesclagem
	if n := h.sysInt(t, `SELECT count(*) FROM cliente_consentimentos WHERE cliente_id = $1`, o5); n < 2 {
		t.Fatalf("o histórico do absorvido deve ficar: %d", n)
	}
}

// Chaves únicas: o que colide fica com o absorvido e o resto passa.
func TestMesclaFornecedorChavesUnicas(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Mescla Fornecedor")
	tenant := h.tenantDe(t, "Mescla Fornecedor")
	b := carregarBase(t, c)
	p1 := c.do("POST", "/v1/produtos", produto(b, "Produto A", nil)).M()["id"].(string)
	p2 := c.do("POST", "/v1/produtos", produto(b, "Produto B", nil)).M()["id"].(string)
	d := novaPessoa(t, c, "fornecedores", map[string]any{"tipo_pessoa": "PJ", "nome": "Distribuidora Norte", "documento": "11222333000181"})
	liberaDocumentoRepetido(t, c, false)
	o := novaPessoa(t, c, "fornecedores", map[string]any{"tipo_pessoa": "PJ", "nome": "Distribuidora Norte Ltda", "documento": "11222333000181"})
	// P1 é dos dois (colide); P2 só do absorvido
	h.sysExec(t, `INSERT INTO item_fornecedores (tenant_id, item_id, fornecedor_id, preco) VALUES ($1,$2,$3,10), ($1,$2,$4,11), ($1,$5,$4,12)`, tenant, p1, d, o, p2)
	r := c.do("POST", "/v1/fornecedores/mesclar", map[string]any{"destino_id": d, "origem_id": o})
	expect(t, r, 200)
	if n := h.sysInt(t, `SELECT count(*) FROM item_fornecedores WHERE fornecedor_id = $1`, d); n != 2 {
		t.Fatalf("o destino fica com P1 (a dele) e ganha P2: %d", n)
	}
	if n := h.sysInt(t, `SELECT count(*) FROM item_fornecedores WHERE fornecedor_id = $1`, o); n != 1 {
		t.Fatalf("a linha que colidiu fica com o absorvido: %d", n)
	}
	if n := h.sysInt(t, `SELECT preco::int FROM item_fornecedores WHERE fornecedor_id = $1 AND item_id = $2`, d, p1); n != 10 {
		t.Fatalf("vale o preço do destino: %d", n)
	}
	if strings.Contains(string(r.Body), `"consentimento"`) {
		t.Fatalf("consentimento é só de cliente: %s", r.Body)
	}
}

// Tudo ou nada: se uma tabela recusar, nada fica pela metade.
func TestMesclaAtomica(t *testing.T) {
	h := setup(t)
	k := novoCenMescla(t, h, "Mescla Atomica")
	k.venda(t, k.origem)
	h.sysExec(t, `CREATE OR REPLACE FUNCTION mescla_teste_barra() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'barrado pelo teste'; END $$`)
	h.sysExec(t, `CREATE TRIGGER mescla_teste_barra BEFORE UPDATE ON lancamentos FOR EACH ROW EXECUTE FUNCTION mescla_teste_barra()`)
	barrado := true
	defer func() {
		if barrado {
			h.sysExec(t, `DROP TRIGGER mescla_teste_barra ON lancamentos`)
			h.sysExec(t, `DROP FUNCTION mescla_teste_barra()`)
		}
	}()
	r := k.mescla(nil)
	if r.Status < 400 {
		t.Fatalf("deveria falhar: %d %s", r.Status, r.Body)
	}
	if h.sysInt(t, `SELECT count(*) FROM pedidos WHERE cliente_id = $1`, k.origem) != 1 {
		t.Fatal("os pedidos já religados têm de voltar (transação única)")
	}
	if h.sysInt(t, `SELECT count(*) FROM pessoas WHERE id = $1 AND ativo`, k.origem) != 1 || h.sysInt(t, `SELECT count(*) FROM cadastro_mesclagens`) != 0 {
		t.Fatal("o absorvido continua ativo e nada foi registrado")
	}
	h.sysExec(t, `DROP TRIGGER mescla_teste_barra ON lancamentos`)
	h.sysExec(t, `DROP FUNCTION mescla_teste_barra()`)
	barrado = false
	expect(t, k.mescla(nil), 200)
}

// Guarda: tabela nova que aponta para pessoas precisa entrar no mapa da mesclagem.
func TestMesclaMapaCompleto(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	mapa := map[string]cadastros.VinculoPessoa{}
	for _, v := range cadastros.VinculosPessoa() {
		mapa[v.Tabela+"."+v.Coluna] = v
		if v.Politica == cadastros.MesclaReligarSemConflito && v.Colisao == "" {
			t.Errorf("%s.%s: religar sem conflito precisa dizer o que colide", v.Tabela, v.Coluna)
		}
	}
	noBanco := map[string]bool{}
	// 1) toda FK de coluna única para pessoas
	rows, err := h.db.Sys.Query(ctx, `SELECT c.relname, a.attname FROM pg_constraint k JOIN pg_class c ON c.oid = k.conrelid JOIN pg_class r ON r.oid = k.confrelid
		JOIN pg_attribute a ON a.attrelid = c.oid AND a.attnum = k.conkey[1]
		WHERE k.contype = 'f' AND r.relname = 'pessoas' AND array_length(k.conkey, 1) = 1 AND c.relname <> 'pessoas' AND c.relnamespace = 'public'::regnamespace`)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var tab, col string
		if err := rows.Scan(&tab, &col); err != nil {
			t.Fatal(err)
		}
		noBanco[tab+"."+col] = true
		if _, ok := mapa[tab+"."+col]; !ok {
			t.Errorf("%s.%s aponta para pessoas e não está no mapa da mesclagem (api/internal/cadastros/mesclar_vinculos.go)", tab, col)
		}
	}
	rows.Close()
	// 2) coluna chamada pessoa_id / cliente_id / fornecedor_id... mesmo sem FK declarada
	rows, err = h.db.Sys.Query(ctx, `SELECT table_name, column_name FROM information_schema.columns WHERE table_schema = 'public' AND table_name <> 'pessoas'
		AND column_name IN ('pessoa_id', 'cliente_id', 'fornecedor_id', 'transportadora_id', 'destinatario_id', 'tomador_id', 'origem_pessoa_id', 'destino_pessoa_id')`)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var tab, col string
		if err := rows.Scan(&tab, &col); err != nil {
			t.Fatal(err)
		}
		// uuidNaoEPessoa vale aqui também: grupo_vinculos.pessoa_id é a pessoa do grupo econômico (da plataforma), não um cadastro da empresa.
		if _, ok := mapa[tab+"."+col]; !ok && !noBanco[tab+"."+col] && !uuidNaoEPessoa[tab+"."+col] {
			t.Errorf("%s.%s parece apontar para pessoas e não está no mapa da mesclagem", tab, col)
		}
	}
	rows.Close()
	// 3) o mapa não pode citar coluna que não existe mais
	for k := range mapa {
		if !noBanco[k] {
			t.Errorf("o mapa cita %s, que não é mais uma FK para pessoas", k)
		}
	}
	// 4) tabela que religa tudo não pode ter chave única com a coluna (a mesclagem bateria nela): precisa ser «religar sem conflito»
	rows, err = h.db.Sys.Query(ctx, `SELECT c.relname, a.attname FROM pg_index i JOIN pg_class c ON c.oid = i.indrelid
		JOIN pg_attribute a ON a.attrelid = c.oid AND a.attnum = ANY (i.indkey) WHERE i.indisunique AND c.relnamespace = 'public'::regnamespace`)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var tab, col string
		if err := rows.Scan(&tab, &col); err != nil {
			t.Fatal(err)
		}
		if v, ok := mapa[tab+"."+col]; ok && v.Politica == cadastros.MesclaReligar {
			t.Errorf("%s.%s está numa chave única e a política é «religar»: use «religar_sem_conflito» com a condição de colisão", tab, col)
		}
	}
	rows.Close()
}

func TestIsolamentoMesclagens(t *testing.T) {
	h := setup(t)
	k := novoCenMescla(t, h, "Mescla Isola A")
	b, _ := h.empresa("Mescla Isola B")
	expect(t, k.mescla(nil), 200)
	// B não vê nem mescla cadastros da A
	expect(t, b.do("POST", "/v1/clientes/mesclar", map[string]any{"destino_id": k.destino, "origem_id": k.origem}), 404)
	expect(t, b.do("GET", "/v1/clientes/mesclar/comparar?destino_id="+k.destino+"&origem_id="+k.origem, nil), 404)
	if len(duplicados(t, b, "clientes")) != 0 {
		t.Fatal("B viu duplicados da A")
	}
	ctx := context.Background()
	var n int
	if err := h.db.App.QueryRow(ctx, `SELECT count(*) FROM cadastro_mesclagens`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatalf("RLS falhou em cadastro_mesclagens: %d linhas sem tenant", n)
	}
	// FK composta: nada de gravar mesclagem de B apontando para cadastros da A
	tenantB := h.tenantDe(t, "Mescla Isola B")
	_, err := h.db.Sys.Exec(ctx, `INSERT INTO cadastro_mesclagens (tenant_id, papel, origem_id, destino_id) VALUES ($1, 'cliente', $2, $3)`, tenantB, k.origem, k.destino)
	if err == nil || !strings.Contains(err.Error(), "tenant_fk") {
		t.Fatalf("FK composta deveria barrar: %v", err)
	}
}

func TestMCPMesclarCadastros(t *testing.T) {
	h := setup(t)
	k := novoCenMescla(t, h, "Mescla MCP")
	// mesmo com a classe «cadastros» liberada, mesclar (sem desfazer) sempre espera uma pessoa
	regrasMCP(t, k.c, true, map[string]string{"cadastros": "liberar"})
	ag, _ := novoAgente(t, h, k.c, "Agente de cadastros")

	res := ag.chama("listar_duplicados_cadastro", map[string]any{"papel": "cliente"})
	if res.IsError || !strings.Contains(textoMCP(res), k.destino) || !strings.Contains(textoMCP(res), k.origem) {
		t.Fatalf("listar_duplicados_cadastro: %s", textoMCP(res))
	}
	if r := ag.chama("listar_duplicados_cadastro", map[string]any{"papel": "banana"}); !r.IsError {
		t.Fatal("papel inválido deveria falhar")
	}
	res = ag.chama("mesclar_cadastros", map[string]any{"papel": "cliente", "destino_id": k.destino, "origem_id": k.origem, "justificativa_pedido": "Mesmo CNPJ"})
	id := pendenteDe(t, res)
	if h.sysInt(t, `SELECT count(*) FROM pessoas WHERE id = $1 AND ativo`, k.origem) != 1 {
		t.Fatal("o pedido não pode mesclar antes da aprovação")
	}
	expect(t, k.c.do("POST", "/v1/aprovacoes-mcp/"+id+"/aprovar", map[string]any{}), 200)
	if h.sysInt(t, `SELECT count(*) FROM pessoas WHERE id = $1 AND NOT ativo`, k.origem) != 1 || h.sysInt(t, `SELECT count(*) FROM cadastro_mesclagens WHERE canal = 'mcp' OR por_nome <> ''`) != 1 {
		t.Fatal("aprovado, a mesclagem deveria ter acontecido e ficado registrada")
	}
}

// H1: documentos diferentes não são duplicados: recusa mesmo com «escolhas».
func TestMesclaRecusaDocumentosDiferentes(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Mescla Docs Diferentes")
	a := novaPessoa(t, c, "clientes", map[string]any{"tipo_pessoa": "PJ", "nome": "Empresa Alfa", "documento": "11222333000181"})
	b := novaPessoa(t, c, "clientes", map[string]any{"tipo_pessoa": "PJ", "nome": "Empresa Alfa Filial", "documento": "11444777000161"})
	semDoc := novaPessoa(t, c, "clientes", map[string]any{"tipo_pessoa": "PJ", "nome": "Empresa Alfa Sem Doc"})
	corpo := map[string]any{"destino_id": a, "origem_id": b, "escolhas": map[string]string{"documento": "origem"}}
	r := c.do("POST", "/v1/clientes/mesclar", corpo)
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "Documentos diferentes") {
		t.Fatalf("a mensagem deveria explicar: %s", r.Body)
	}
	expect(t, c.do("POST", "/v1/clientes/mesclar", map[string]any{"destino_id": a, "origem_id": b}), 422)
	cmp := c.do("GET", "/v1/clientes/mesclar/comparar?destino_id="+a+"&origem_id="+b, nil)
	expect(t, cmp, 200)
	if !strings.Contains(cmp.M()["bloqueio"].(string), "Documentos diferentes") {
		t.Fatalf("o comparativo deveria sinalizar o bloqueio: %s", cmp.Body)
	}
	if h.sysInt(t, `SELECT count(*) FROM pessoas WHERE id = $1 AND ativo`, b) != 1 {
		t.Fatal("nada pode ter sido mesclado")
	}
	// um lado sem documento pode
	if r := c.do("GET", "/v1/clientes/mesclar/comparar?destino_id="+a+"&origem_id="+semDoc, nil); r.M()["bloqueio"] != nil {
		t.Fatalf("sem documento de um lado não bloqueia: %s", r.Body)
	}
	expect(t, c.do("POST", "/v1/clientes/mesclar", map[string]any{"destino_id": a, "origem_id": semDoc}), 200)
}

// L1: o cadastro que fica precisa estar ativo, e quem foi absorvido não entra em documentos novos.
func TestMesclaDestinoAtivoEAbsorvidoRecusado(t *testing.T) {
	h := setup(t)
	k := novoCenMescla(t, h, "Mescla Ativo")
	expect(t, k.c.do("POST", "/v1/clientes/acoes-em-massa", map[string]any{"ids": []string{k.destino}, "acao": "inativar"}), 200)
	r := k.mescla(nil)
	expect(t, r, 422)
	expect(t, k.c.do("POST", "/v1/clientes/acoes-em-massa", map[string]any{"ids": []string{k.destino}, "acao": "ativar"}), 200)
	expect(t, k.mescla(nil), 200)
	hoje := br.Hoje()
	r = k.c.do("POST", "/v1/vendas", map[string]any{"cliente_id": k.origem, "data": hoje,
		"itens":    []map[string]any{{"item_id": k.x.arroz, "quantidade": "1"}},
		"parcelas": []map[string]any{{"vencimento": hoje, "valor": "15,60", "forma_id": k.x.formaDinheiro}}})
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "mesclado") {
		t.Fatalf("a mensagem deveria apontar o cadastro que ficou: %s", r.Body)
	}
	expect(t, k.c.do("POST", "/v1/vendas", map[string]any{"cliente_id": k.destino, "data": hoje,
		"itens":    []map[string]any{{"item_id": k.x.arroz, "quantidade": "1"}},
		"parcelas": []map[string]any{{"vencimento": hoje, "valor": "15,60", "forma_id": k.x.formaDinheiro}}}), 201)
}

// M1 + M3: anexos, anotações, agenda e ids da migração acompanham; a foto passa se o destino não tem; a busca dos documentos é refeita.
func TestMesclaMoveAnexosFotoEBusca(t *testing.T) {
	h := setup(t)
	k := novoCenMescla(t, h, "Mescla Anexos")
	up := k.c.upload("/v1/anexos?entidade=cliente&entidade_id="+k.origem, "contrato.txt", []byte("contrato do absorvido"))
	expect(t, up, 201)
	anexo := up.M()["id"].(string)
	h.sysExec(t, `UPDATE pessoas SET foto_key = $2 WHERE id = $1`, k.origem, anexo)
	h.sysExec(t, `INSERT INTO anotacoes (id, tenant_id, entidade, entidade_id, texto) VALUES (gen_random_uuid(), $1, 'cliente', $2, 'ligou pedindo prazo')`, k.tenant, k.origem)
	h.sysExec(t, `INSERT INTO migracao_gc_ids (tenant_id, recurso, externo_id, nitrous_id) VALUES ($1, 'clientes', 'gc-123', $2)`, k.tenant, k.origem)
	k.venda(t, k.origem)
	expect(t, k.mescla(nil), 200)
	for _, q := range []string{
		`SELECT count(*) FROM anexos WHERE entidade = 'cliente' AND entidade_id = $1`,
		`SELECT count(*) FROM anotacoes WHERE entidade = 'cliente' AND entidade_id = $1`,
		`SELECT count(*) FROM migracao_gc_ids WHERE recurso = 'clientes' AND nitrous_id = $1`,
	} {
		if h.sysInt(t, q, k.destino) != 1 || h.sysInt(t, q, k.origem) != 0 {
			t.Fatalf("deveria ter ido para o destino: %s", q)
		}
	}
	if h.sysInt(t, `SELECT count(*) FROM pessoas WHERE id = $1 AND foto_key = $2`, k.destino, anexo) != 1 {
		t.Fatal("a foto do absorvido passa quando o destino não tem")
	}
	// a busca dos pedidos religados traz o nome e o documento do cadastro que ficou
	var busca string
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT busca FROM pedidos WHERE cliente_id = $1 ORDER BY created_at DESC LIMIT 1`, k.destino).Scan(&busca); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(busca, "comercial serra") || !strings.Contains(busca, "11222333000181") || strings.Contains(busca, "mercado da serra") {
		t.Fatalf("busca do pedido religado: %q", busca)
	}
}

// M1/M2: tabela nova com tipo + id, ou coluna uuid sem FK, precisa ser decidida (mapa ou lista de «não é pessoa»).
func TestMesclaMapaPolimorficoEUuidsSemFK(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	mapeadas := map[string]bool{}
	for _, v := range cadastros.VinculosPolimorficos() {
		mapeadas[v.Tabela+"."+v.Coluna] = true
	}
	for _, v := range cadastros.VinculosPessoa() {
		mapeadas[v.Tabela+"."+v.Coluna] = true
	}
	semMover := cadastros.SemMesclagemPolimorfica()
	// 1) entidade + entidade_id
	rows, err := h.db.Sys.Query(ctx, `SELECT a.table_name FROM information_schema.columns a JOIN information_schema.columns b
		ON a.table_schema = b.table_schema AND a.table_name = b.table_name AND b.column_name = 'entidade_id'
		WHERE a.table_schema = 'public' AND a.column_name = 'entidade'`)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var tab string
		if err := rows.Scan(&tab); err != nil {
			t.Fatal(err)
		}
		if !mapeadas[tab+".entidade_id"] && semMover[tab] == "" {
			t.Errorf("%s tem entidade/entidade_id e não está em vinculosPolimorficos nem em semMesclagemPolimorfica", tab)
		}
	}
	rows.Close()
	// 2) toda coluna uuid sem FK: mapeada, ou numa lista explícita de «não é pessoa»
	rows, err = h.db.Sys.Query(ctx, `SELECT c.table_name, c.column_name FROM information_schema.columns c
		JOIN information_schema.tables t ON t.table_schema = c.table_schema AND t.table_name = c.table_name AND t.table_type = 'BASE TABLE'
		WHERE c.table_schema = 'public' AND c.udt_name IN ('uuid', '_uuid') AND c.column_name NOT IN ('id', 'tenant_id')
		AND NOT EXISTS (SELECT 1 FROM pg_constraint k JOIN pg_class r ON r.oid = k.conrelid JOIN pg_attribute a ON a.attrelid = r.oid AND a.attnum = ANY (k.conkey)
			WHERE k.contype = 'f' AND r.relname = c.table_name AND r.relnamespace = 'public'::regnamespace AND a.attname = c.column_name)`)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var tab, col string
		if err := rows.Scan(&tab, &col); err != nil {
			t.Fatal(err)
		}
		k := tab + "." + col
		if !mapeadas[k] && !uuidNaoEPessoa[k] && semMover[tab] == "" {
			t.Errorf("%s é uuid sem FK: se guarda id de pessoa, entre no mapa da mesclagem; se não, acrescente a uuidNaoEPessoa (api/internal/app/cadastro_mesclar_test.go)", k)
		}
	}
	rows.Close()
}

// uuidNaoEPessoa: colunas uuid sem FK que não guardam id de cadastro (usuário, evento, lote, outro documento…). Conferidas uma a uma em 02/12/2026.
// Política de acesso e IA (lote 47): politica_versoes.autor_id e revisor_id são usuários; politica_ia(_rascunhos).sujeito_id é usuário ou grupo;
// ia_gastos.grupos são grupos de acesso; aprovacoes.offline_id e pedidos.offline_id são a chave do rascunho de campo.
var uuidNaoEPessoa = func() map[string]bool {
	m := map[string]bool{}
	for _, k := range strings.Fields(`
acoes_confirmacao.atualizado_por plataforma_equipe.incluido_por plataforma_equipe.removido_por plataforma_deteccoes.empresa_id plataforma_empresa_tamanho.empresa_id plataforma_push_aparelhos.user_id plataforma_contatos.autor_id plataforma_assinatura_pedidos.empresa_id plataforma_assinatura_pedidos.cupom_id plataforma_cadastros.empresa_id plataforma_cadastros.user_id plataforma_correio_conversas.empresa_id plataforma_correio_conversas.chamado_id plataforma_contratos.empresa_id sessoes_aparelhos.confiavel_por sessoes_aparelhos.bloqueado_por sessoes_politicas.atualizado_por stepup_desafios.familia_sessao stepup_desafios.recurso_id alcada_regras.por_id politica_campos.sujeito_id limites.sujeito_id limites.lista_livre limites.lista_aprovacao anexos.created_by anotacoes.ator_id anotacoes.mencoes aprovacao_propostas.alvo_id aprovacao_propostas.usuario_id aprovacoes.alvo_id aprovacoes.decisor_id aprovacoes.solicitante_id
aprovacoes.solicitante_usuario_id assinaturas.usuario_id audit_log.ator_id banco_api_conexoes.created_by banco_api_pix.created_by boleto_remessas.created_by
boleto_retornos.created_by mkt_etiquetas_lotes.user_id mkt_pedidos.etiqueta_lote_id plataforma_avisos.empresas plataforma_notas.empresa_id plataforma_contratos.empresa_id plataforma_liberacoes.empresa_id plataforma_liberacoes.criado_por plataforma_liberacoes.revogado_por plataforma_liberacao_observacoes.empresa_id ia_passos.registro_id titular_solicitacoes.por_id mkt_repasse_arquivos.extrato_id mkt_publicacoes.anuncio_id mkt_publicacoes.criado_por boletos.created_by cadastro_mesclagens.por_id chaves_idempotencia.usuario_id cliente_ancoras.updated_by cliente_consentimentos.usuario_id
cobranca_envios.evento_id compra_itens.linha_id compra_recebimentos.created_by compras.created_by conciliacao_lotes.created_by conciliacao_regras.created_by contab_geracoes.loja_id
contab_vinculos.autxml_lojas contab_vinculos.contador_id contab_vinculos.lojas contagem_itens.aprovado_por contagem_leituras.contador_id contagens.criada_por
contagens.desfeita_por contagens.fechada_por contas_fixas.created_by cotacoes.created_by custo_historico.ator_id custo_historico.origem_id devolucoes.created_by
devolucoes_compra.created_by email_config.atualizado_por entregas.criada_por entregas.separada_por estoque_ajustes.created_by estoque_movimento_lotes.doc_id
estoque_movimento_lotes.ref_id estoque_movimentos.ator_id estoque_movimentos.origem_id evento_entregas.agregado_id eventos.agregado_id eventos.ator_id eventos.loja_id
extratos.created_by fiscal_grupos.created_by fiscal_intermediadores.created_by fiscal_inutilizacoes.created_by fiscal_naturezas.created_by fiscal_naturezas.lojas fiscal_regras_ncm.created_by
fiscal_transacoes_pagamento.created_by funcionarios.created_by grupos_produtos.created_by importacoes.created_by integracoes_conexoes.created_by
integracoes_oauth_estados.user_id integracoes_sugestoes.user_id itens.created_by lancamento_baixas.created_by lancamentos.created_by lancamentos.grupo_id
lancamentos.origem_id lancamentos.transferencia_id mcp_aprovacoes.decisor_id mcp_aprovacoes.solicitante_id mcp_aprovacoes.solicitante_usuario_id mcp_config.por_id
mcp_regras.por_id migracao_gc_conexoes.updated_by migracao_gc_execucoes.criado_por migracoes.created_by mk_bloqueios.criado_por mk_campanhas.lojas_publico
mk_cota_diaria.ultima_empresa mkt_oauth_estados.user_id monitor_envios.criado_por monitor_gastos_ia.envio_id mp_cobrancas.baixa_id mp_cobrancas.created_by
mp_pagamentos.baixa_id mp_point_cobrancas.chave mp_point_cobrancas.created_by mp_point_cobrancas.descartada_por mp_point_cobrancas.envio_token mp_pagamentos.resolvido_por mp_relatorios.extrato_id msg_consentimentos.registrado_por_id msg_outbox.origem_id msg_outbox.reserva_token nfse_atividades.created_by
nota_eventos.created_by notas_compras.created_by notas_fiscais.created_by notas_lotes.criado_por notas_servico.created_by notificacoes.evento_id
numeracao_config.atualizado_por pacote_contador_config.atualizado_por pacote_contador_config.lojas pacotes_contador.created_by pacotes_contador.lojas pedidos.copia_de
pedidos.created_by periodo_bloqueios.por_id periodo_excecoes.criada_por_id pessoas.created_by pessoas.promo_email_por plataforma_auditoria.ator_id
plataforma_auditoria.empresa_id plataforma_sessoes.familia_id plataforma_sessoes.user_id plataforma_suporte_sessoes.ator_id plataforma_suporte_sessoes.empresa_id plataforma_suporte_sessoes.familia_id plataforma_suporte_sessoes.loja_id plataforma_suporte_sessoes.usuario_id prospeccao_eventos.ator_id prospeccoes.criado_por refresh_tokens.family_id
refresh_tokens.loja_id refresh_tokens.parent_id relatorios_personalizados.criado_por rotas_visita.criada_por rotas_visita.serie_id seguranca_alertas.destinatarios
seguranca_alertas.user_id seguranca_config.destinatarios seguranca_config.updated_by situacoes_compra.created_by situacoes_compra.grupos_bloqueados
situacoes_financeiro.grupos_bloqueados situacoes_pedido.created_by situacoes_pedido.grupos_bloqueados tenants.primeiro_acesso_user_id transferencias.created_by
users.email_troca_id vales_compra.created_by visitas.revisada_por visitas.user_id webhooks.criado_por_id
adiantamentos_fornecedor.created_by cartao_arquivos.created_by cheques.created_by cotacao_fornecedores.compra_id email_transporte.atualizado_por
entrada_xml_enderecos.criado_por entrada_xml_mensagens.decidida_por estoque_reservas.doc_id estoque_reservas_historico.ator_id estoque_reservas_historico.doc_id
grupo_convites.grupo_acesso_id grupo_vinculos.pessoa_id modelos_pedido.created_by pedido_itens.promocao_id plataforma_lgpd_pedidos.empresa_id
plataforma_recursos.empresas reajustes_preco.aplicado_por reajustes_preco.desfeito_por relatorio_agendamentos.destinatarios
transferencias.recebida_por cliente_visita_frequencia.updated_by metas_campo.updated_by crm_oportunidades.created_by crm_oport_etapas.campos_exigidos
flex_movimentos.ator_id mdfe_documentos.criado_por mdfe_eventos.criado_por creditos_cliente.created_by credito_devolucoes.created_by importacao_mapeamentos.updated_by
exportacoes_empresa.download_nonce cartoes.created_by cartao_itens.grupo_id cartao_itens.created_by comunicados.alvo_ids resumo_vendas_pedido.pedido_id limite_consumo_eventos.pedido_id limite_consumo_eventos.documento_id
resumo_vendas_pedido.loja_id resumo_vendas_pedido.vendedor_id resumo_vendas_dia.loja_id resumo_vendas_dia.vendedor_id resumo_vendas_dia_forma.loja_id plataforma_cupom_usos.empresa_id plataforma_cupom_usos.liberacao_id plataforma_cupom_usos.retirado_por
resumo_vendas_dia_forma.vendedor_id resumo_vendas_dia_forma.forma_id resumo_financeiro_dia.loja_id saldo_conta.conta_id migracao_conferencia_rodadas.criado_por
carteira_regioes.created_by carteira_lotes.criada_por carteira_movimentos.criada_por crm_cadencias.created_by crm_cadencia_inscricoes.created_by
acesso_config.atualizado_por acesso_divergencias.sujeito_id escopos_registro.sujeito_id
acesso_log.ator_id acesso_log.usuario_id acesso_log.aparelho_id acesso_log.entidade_id acesso_log.decisao_id acesso_log_config.atualizado_por
acesso_emergencia.revisado_por acesso_emergencia_config.pessoas acesso_emergencia_config.atualizado_por users.emergencia_id users.emergencia_familia anomalias_config.atualizado_por
politica_versoes.autor_id politica_versoes.revisor_id politica_ia.sujeito_id politica_ia_rascunhos.sujeito_id ia_gastos.grupos aprovacoes.offline_id pedidos.offline_id`) {
		m[k] = true
	}
	return m
}()

// M4: cada passo da mesclagem (UPDATE e count por coluna) tem índice que serve à coluna: (tenant_id, coluna) ou (coluna) no início.
// Confere no catálogo e não pelo EXPLAIN: com as tabelas vazias do teste o planejador escolhe qualquer índice por tenant_id
// (custo igual), e o plano oscilava entre execuções.
func TestMesclaPassosUsamIndice(t *testing.T) {
	h := setup(t)
	h.empresa("Mescla Explain")
	err := h.comTenant(t, "Mescla Explain", func(ctx context.Context, tx pgx.Tx) error {
		vistos := map[string]bool{}
		for _, v := range cadastros.VinculosPessoa() {
			if v.Politica == cadastros.MesclaIgnorar || vistos[v.Tabela+"."+v.Coluna] {
				continue
			}
			vistos[v.Tabela+"."+v.Coluna] = true
			var tem bool
			err := tx.QueryRow(ctx, `
				SELECT EXISTS (
				  SELECT 1 FROM pg_index i
				  JOIN pg_class c ON c.oid = i.indrelid AND c.relname = $1
				  JOIN pg_namespace n ON n.oid = c.relnamespace AND n.nspname = current_schema()
				  WHERE (SELECT array_agg(a.attname ORDER BY k.ord)
				         FROM unnest(i.indkey[0:1]) WITH ORDINALITY AS k(attnum, ord)
				         JOIN pg_attribute a ON a.attrelid = c.oid AND a.attnum = k.attnum) IN (ARRAY['tenant_id', $2]::name[], ARRAY[$2, 'tenant_id']::name[])
				     OR (SELECT a.attname FROM pg_attribute a WHERE a.attrelid = c.oid AND a.attnum = i.indkey[0]) = $2
				)`, v.Tabela, v.Coluna).Scan(&tem)
			if err != nil {
				return fmt.Errorf("%s.%s: %w", v.Tabela, v.Coluna, err)
			}
			if !tem {
				t.Errorf("%s.%s: falta índice em (tenant_id, %s) — a mesclagem varreria a tabela inteira", v.Tabela, v.Coluna, v.Coluna)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// Conta e rascunho de NF-e novos recusam um cadastro já mesclado, apontando o que ficou.
func TestMesclaRecusadaEmContaENFe(t *testing.T) {
	_, c, _ := prepararHomologacao(t, "Mescla Conta NFe", 1)
	destino := novaPessoa(t, c, "clientes", map[string]any{"tipo_pessoa": "PJ", "nome": "Comercial Beta Ltda", "documento": "11222333000181"})
	origem := novaPessoa(t, c, "clientes", map[string]any{"tipo_pessoa": "PJ", "nome": "Comercial Beta"})
	expect(t, c.do("POST", "/v1/clientes/mesclar", map[string]any{"destino_id": destino, "origem_id": origem}), 200)

	b := montarFin(t, c)
	r := c.do("POST", "/v1/financeiro/contas-a-receber", b.receber(map[string]any{"pessoa_id": origem}))
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "mesclado") {
		t.Fatalf("a conta deveria apontar o cadastro que ficou: %s", r.Body)
	}
	expect(t, c.do("POST", "/v1/financeiro/contas-a-receber", b.receber(map[string]any{"pessoa_id": destino})), 201)

	var naturezas struct{ Items []map[string]any }
	c.do("GET", "/v1/fiscal/naturezas?per_page=100", nil).JSON(&naturezas)
	var natureza string
	for _, n := range naturezas.Items {
		if n["nome"] == "Venda balcão" {
			natureza = n["id"].(string)
		}
	}
	nota := map[string]any{"natureza_id": natureza, "destinatario": map[string]any{"pessoa_id": origem},
		"itens":      []map[string]any{{"descricao": "Produto avulso de teste", "ncm": "61091000", "unidade": "UN", "quantidade": "1", "valor_unit": "1.00"}},
		"pagamentos": []map[string]any{{"meio": "01", "valor": "1.00"}}}
	r = c.do("POST", "/v1/fiscal/nfe", nota)
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "mesclado") {
		t.Fatalf("o rascunho de NF-e deveria apontar o cadastro que ficou: %s", r.Body)
	}
}
