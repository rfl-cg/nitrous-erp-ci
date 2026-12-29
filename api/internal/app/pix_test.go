package app_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/platform/mail"
	"nitrous/api/internal/platform/pix"
)

// pixUsuario cria um funcionário com acesso e só as permissões dadas.
func pixUsuario(t *testing.T, h *harness, c *client, nome string, permissoes ...string) *client {
	t.Helper()
	loja := c.do("GET", "/v1/auth/me", nil).M()["loja_atual"].(map[string]any)["id"]
	r := c.do("POST", "/v1/grupos-acesso", map[string]any{"nome": "Grupo " + nome, "permissoes": permissoes})
	expect(t, r, 201)
	email := strings.ToLower(nome) + "@nitrous.test"
	expect(t, c.do("POST", "/v1/funcionarios", map[string]any{"nome": nome, "email": email, "lojas": []any{loja}, "acesso": map[string]any{"permitir": true, "grupo_id": r.M()["id"], "senha": "senha-" + nome + "-123"}}), 201)
	l := h.anon().do("POST", "/v1/auth/login", map[string]any{"email": email, "senha": "senha-" + nome + "-123"})
	expect(t, l, 200)
	return &client{h: h, token: l.M()["access_token"].(string)}
}

func pixCampos(t *testing.T, copiaECola string) map[string]string {
	t.Helper()
	c, err := pix.Campos(copiaECola)
	if err != nil {
		t.Fatalf("BR Code inválido: %v\n%s", err, copiaECola)
	}
	return c
}

func TestPixChavesDaConta(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Pix Chaves")
	b := montarFin(t, c)
	put := func(tipo, chave string) resp {
		return c.do("PUT", "/v1/financeiro/contas-bancarias/"+b.conta2, map[string]any{"nome": "Banco Teste PJ", "pix_tipo": tipo, "pix_chave": chave})
	}
	// chave inválida para o tipo
	for _, ruim := range [][2]string{{"cpf", "123"}, {"cpf", "111.111.111-11"}, {"cnpj", "42.407.426/0001-05"}, {"email", "sem-arroba"}, {"telefone", "9104-996"}, {"aleatoria", "abc"}, {"", "52998224725"}} {
		expect(t, put(ruim[0], ruim[1]), 422)
	}
	// válidas, guardadas normalizadas
	casos := [][3]string{
		{"cpf", "529.982.247-25", "52998224725"},
		{"cnpj", "42.407.426/0001-04", "42407426000104"},
		{"email", "Financeiro@Loja.com.br", "financeiro@loja.com.br"},
		{"telefone", "(75) 99104-9960", "+5575991049960"},
		{"aleatoria", "123E4567-E89B-12D3-A456-426655440000", "123e4567-e89b-12d3-a456-426655440000"},
	}
	for _, k := range casos {
		r := put(k[0], k[1])
		expect(t, r, 200)
		m := r.M()
		if m["pix_chave"] != k[2] || m["pix_chave_definida"] != true || m["pix_chave_mascarada"] == k[2] || m["pix_chave_mascarada"] == "" {
			t.Fatalf("%s: %v", k[0], m)
		}
	}
}

func TestPixChaveSoParaQuemPode(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Pix Permissao")
	b := montarFin(t, c)
	expect(t, c.do("PUT", "/v1/financeiro/contas-bancarias/"+b.conta2, map[string]any{"nome": "Banco Teste PJ", "pix_tipo": "cnpj", "pix_chave": "42.407.426/0001-04"}), 200)

	chave := func(u *client) (string, string, bool) {
		r := u.do("GET", "/v1/financeiro/contas-bancarias/"+b.conta2, nil)
		expect(t, r, 200)
		m := r.M()
		return m["pix_chave"].(string), m["pix_chave_mascarada"].(string), m["pix_chave_definida"].(bool)
	}
	// quem só lança contas a receber vê a conta, mas não a chave
	lanca := pixUsuario(t, h, c, "Lanca", "financeiro.receber.ver")
	k, mascarada, def := chave(lanca)
	if k != "" || mascarada != "**.407.426/****-**" || !def {
		t.Fatalf("sem permissão: chave=%q mascarada=%q definida=%v", k, mascarada, def)
	}
	r := lanca.do("GET", "/v1/financeiro/contas-bancarias", nil)
	expect(t, r, 200)
	if strings.Contains(string(r.Body), "42407426000104") {
		t.Fatalf("a lista vazou a chave: %s", r.Body)
	}
	// quem vê as opções auxiliares vê a chave inteira
	aux := pixUsuario(t, h, c, "Aux", "financeiro.auxiliares.ver")
	if k, _, _ := chave(aux); k != "42407426000104" {
		t.Fatalf("com permissão: %q", k)
	}
	if k, _, _ := chave(c); k != "42407426000104" {
		t.Fatalf("administrador: %q", k)
	}
	// só quem edita as opções auxiliares troca a chave
	expect(t, lanca.do("PUT", "/v1/financeiro/contas-bancarias/"+b.conta2, map[string]any{"nome": "Banco Teste PJ", "pix_tipo": "email", "pix_chave": "x@y.com"}), 403)

	// quem edita mas não vê a chave recebe pix_chave vazia; salvar a conta assim não apaga a chave gravada
	edita := pixUsuario(t, h, c, "Edita", "financeiro.receber.ver", "financeiro.auxiliares.editar")
	r = edita.do("GET", "/v1/financeiro/contas-bancarias/"+b.conta2, nil)
	expect(t, r, 200)
	conta := map[string]any{"banco": "Banco Renomeado"} // o formulário devolve o que leu, com a chave vazia
	for _, k := range []string{"nome", "agencia", "conta", "modalidade", "integracao", "pix_tipo", "pix_chave", "saldo_inicial", "ativo", "loja_ids"} {
		conta[k] = r.M()[k]
	}
	expect(t, edita.do("PUT", "/v1/financeiro/contas-bancarias/"+b.conta2, conta), 200)
	r = c.do("GET", "/v1/financeiro/contas-bancarias/"+b.conta2, nil)
	if m := r.M(); m["pix_chave"] != "42407426000104" || m["pix_tipo"] != "cnpj" || m["banco"] != "Banco Renomeado" {
		t.Fatalf("a chave sumiu ao salvar sem vê-la: %v", m)
	}
	// e ainda pode trocar por outra, informando-a
	expect(t, edita.do("PUT", "/v1/financeiro/contas-bancarias/"+b.conta2, map[string]any{"nome": "Banco Teste PJ", "pix_tipo": "email", "pix_chave": "novo@nitrous.test"}), 200)
	if k, _, _ := chave(c); k != "novo@nitrous.test" {
		t.Fatalf("troca da chave: %q", k)
	}
	// quem vê a chave e a manda vazia, apaga
	expect(t, c.do("PUT", "/v1/financeiro/contas-bancarias/"+b.conta2, map[string]any{"nome": "Banco Teste PJ"}), 200)
	if k, _, def := chave(c); k != "" || def {
		t.Fatalf("apagar a chave: %q %v", k, def)
	}
}

// O Pix de uma conta a receber usa a conta e o nome da loja do lançamento, não os da loja de quem está gerando.
func TestPixContaDaLojaDoLancamento(t *testing.T) {
	h := setup(t)
	c, email := h.empresa("Pix Duas Lojas")
	b := montarFin(t, c)
	loja1 := c.do("GET", "/v1/auth/me", nil).M()["loja_atual"].(map[string]any)["id"].(string)
	expect(t, c.do("PUT", "/v1/financeiro/contas-bancarias/"+b.conta2, map[string]any{"nome": "Banco Teste PJ", "pix_tipo": "cnpj", "pix_chave": "42407426000104", "loja_ids": []string{loja1}}), 200)
	r := c.do("POST", "/v1/financeiro/contas-a-receber", b.receber(nil))
	expect(t, r, 201)
	id := r.M()["id"].(string)

	r = c.do("POST", "/v1/lojas", map[string]any{"nome": "Filial Pix Norte"})
	expect(t, r, 201)
	loja2 := r.M()["id"].(string)
	expect(t, c.do("POST", "/v1/financeiro/contas-bancarias", map[string]any{"nome": "Conta da Filial", "pix_tipo": "email", "pix_chave": "filial@nitrous.test", "loja_ids": []string{loja2}}), 201)

	// troca a sessão para a filial
	l := h.anon().do("POST", "/v1/auth/login?modo=token", map[string]any{"email": email, "senha": "senha-forte-123"})
	expect(t, l, 200)
	r = h.anon().do("POST", "/v1/auth/refresh?modo=token", map[string]any{"refresh_token": l.M()["refresh_token"], "loja_id": loja2})
	expect(t, r, 200)
	filial := &client{h: h, token: r.M()["access_token"].(string)}
	if filial.do("GET", "/v1/auth/me", nil).M()["loja_atual"].(map[string]any)["id"] != loja2 {
		t.Fatal("a sessão não trocou de loja")
	}

	r = filial.do("POST", "/v1/financeiro/pix", map[string]any{"lancamento_id": id})
	expect(t, r, 200)
	p := r.M()
	campos := pixCampos(t, p["copia_e_cola"].(string))
	if p["conta_id"] != b.conta2 || !strings.Contains(campos["26"], "42407426000104") || strings.Contains(campos["59"], "Filial") {
		t.Fatalf("usou a loja de quem gerou, não a do lançamento: %v %v", p, campos)
	}
}

func TestPixContaAReceber(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Pix Receber")
	b := montarFin(t, c)
	r := c.do("POST", "/v1/clientes", clientePJ("11222333000181", "Cliente Pix"))
	expect(t, r, 201)
	cliente := r.M()["id"].(string)
	r = c.do("POST", "/v1/financeiro/contas-a-receber", b.receber(map[string]any{"pessoa_id": cliente}))
	expect(t, r, 201)
	id, numero := r.M()["id"].(string), int(r.M()["numero"].(float64))

	// nenhuma conta da loja tem chave Pix ainda
	r = c.do("POST", "/v1/financeiro/pix", map[string]any{"lancamento_id": id})
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "chave Pix") {
		t.Fatalf("mensagem: %s", r.Body)
	}

	// a conta do lançamento não tem chave: usa a primeira da loja que tenha
	expect(t, c.do("PUT", "/v1/financeiro/contas-bancarias/"+b.conta2, map[string]any{"nome": "Banco Teste PJ", "pix_tipo": "cnpj", "pix_chave": "42407426000104", "saldo_inicial": "1000,00"}), 200)
	r = c.do("POST", "/v1/financeiro/pix", map[string]any{"lancamento_id": id})
	expect(t, r, 200)
	p := r.M()
	if p["valor"] != "500.00" || p["conta_id"] != b.conta2 || p["lancamento_id"] != id || p["txid"] != fmt.Sprintf("REC%d", numero) || p["chave_tipo"] != "cnpj" {
		t.Fatalf("cobrança: %v", p)
	}
	if strings.Contains(p["chave_mascarada"].(string), "42407426000104") {
		t.Fatalf("a chave mascarada não pode ser a chave: %v", p)
	}
	campos := pixCampos(t, p["copia_e_cola"].(string))
	if campos["54"] != "500.00" || campos["58"] != "BR" || campos["53"] != "986" || campos["52"] != "0000" || !strings.Contains(campos["26"], "br.gov.bcb.pix0114"+"42407426000104") {
		t.Fatalf("campos do BR Code: %v", campos)
	}
	if campos["59"] == "" || len(campos["59"]) > 25 || campos["60"] != "BRASIL" || campos["62"] != fmt.Sprintf("%02d%02d%s", 5, len(fmt.Sprintf("REC%d", numero)), fmt.Sprintf("REC%d", numero)) {
		t.Fatalf("recebedor/txid: %v", campos)
	}

	// com chave na conta do próprio lançamento, ela tem prioridade sobre a "primeira da loja"
	expect(t, c.do("PUT", "/v1/financeiro/contas-bancarias/"+b.conta, map[string]any{"nome": "Conta bancária", "pix_tipo": "email", "pix_chave": "contato@loja.com.br"}), 200)
	r = c.do("POST", "/v1/financeiro/pix", map[string]any{"lancamento_id": id})
	expect(t, r, 200)
	if r.M()["conta_id"] != b.conta || r.M()["chave_tipo"] != "email" {
		t.Fatalf("conta do lançamento: %v", r.M())
	}
	// conta escolhida à mão precisa ter chave
	expect(t, c.do("POST", "/v1/financeiro/pix", map[string]any{"lancamento_id": id, "conta_id": b.conta2}), 200)
	r = c.do("POST", "/v1/financeiro/contas-bancarias", map[string]any{"nome": "Sem chave"})
	expect(t, r, 201)
	expect(t, c.do("POST", "/v1/financeiro/pix", map[string]any{"lancamento_id": id, "conta_id": r.M()["id"]}), 422)

	// baixa parcial: o QR cobra só o saldo
	expect(t, c.do("POST", "/v1/financeiro/contas-a-receber/"+id+"/baixas", map[string]any{"valor": "200,00"}), 200)
	r = c.do("POST", "/v1/financeiro/pix", map[string]any{"lancamento_id": id})
	expect(t, r, 200)
	if r.M()["valor"] != "300.00" || pixCampos(t, r.M()["copia_e_cola"].(string))["54"] != "300.00" {
		t.Fatalf("saldo: %v", r.M())
	}
	// o histórico do lançamento guarda quem gerou o Pix
	var ev []map[string]any
	c.do("GET", "/v1/financeiro/contas-a-receber/"+id+"/eventos", nil).JSON(&ev)
	achou := false
	for _, e := range ev {
		achou = achou || e["acao"] == "pix_gerado"
	}
	if !achou {
		t.Fatalf("sem evento pix_gerado: %v", ev)
	}
	// quitado e cancelado não geram QR
	expect(t, c.do("POST", "/v1/financeiro/contas-a-receber/"+id+"/baixas", map[string]any{}), 200)
	expect(t, c.do("POST", "/v1/financeiro/pix", map[string]any{"lancamento_id": id}), 409)
	r = c.do("POST", "/v1/financeiro/contas-a-receber", b.receber(nil))
	expect(t, r, 201)
	expect(t, c.do("POST", "/v1/financeiro/contas-a-receber/"+r.M()["id"].(string)+"/cancelar", nil), 200)
	expect(t, c.do("POST", "/v1/financeiro/pix", map[string]any{"lancamento_id": r.M()["id"]}), 409)
	// conta a pagar não recebe Pix
	r = c.do("POST", "/v1/financeiro/contas-a-pagar", b.pagar(nil))
	expect(t, r, 201)
	expect(t, c.do("POST", "/v1/financeiro/pix", map[string]any{"lancamento_id": r.M()["id"]}), 404)
}

// O Pix é sempre de uma conta a receber: sem lançamento não há o que cobrar.
func TestPixExigeLancamento(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Pix Sem Lancamento")
	b := montarFin(t, c)
	expect(t, c.do("PUT", "/v1/financeiro/contas-bancarias/"+b.conta2, map[string]any{"nome": "Banco Teste PJ", "pix_tipo": "telefone", "pix_chave": "(75) 99104-9960"}), 200)
	expect(t, c.do("POST", "/v1/financeiro/pix", map[string]any{}), 422)
	expect(t, c.do("POST", "/v1/financeiro/pix", map[string]any{"valor": "10"}), 422)
	r := c.do("POST", "/v1/financeiro/contas-a-receber", b.receber(nil))
	expect(t, r, 201)
	r = c.do("POST", "/v1/financeiro/pix", map[string]any{"lancamento_id": r.M()["id"]})
	expect(t, r, 200)
	if campos := pixCampos(t, r.M()["copia_e_cola"].(string)); !strings.Contains(campos["26"], "+5575991049960") || campos["54"] != "500.00" {
		t.Fatalf("BR Code: %v", campos)
	}
}

func TestPixPermissoes(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Pix Perms")
	b := montarFin(t, c)
	expect(t, c.do("PUT", "/v1/financeiro/contas-bancarias/"+b.conta2, map[string]any{"nome": "Banco Teste PJ", "pix_tipo": "cnpj", "pix_chave": "42407426000104"}), 200)
	r := c.do("POST", "/v1/financeiro/contas-a-receber", b.receber(nil))
	expect(t, r, 201)
	id := r.M()["id"]

	vendedor := pixUsuario(t, h, c, "Vendedor", "vendas.vendas.ver")
	expect(t, vendedor.do("POST", "/v1/financeiro/pix", map[string]any{"lancamento_id": id}), 403)                      // não gera Pix de lançamento
	expect(t, vendedor.do("POST", "/v1/financeiro/contas-a-receber/"+id.(string)+"/enviar-pix", map[string]any{}), 403) // nem envia e-mail
	pagar := pixUsuario(t, h, c, "SoPagar", "financeiro.pagar.ver")
	expect(t, pagar.do("POST", "/v1/financeiro/pix", map[string]any{"lancamento_id": id}), 403)
	receber := pixUsuario(t, h, c, "Recebe", "financeiro.receber.ver")
	expect(t, receber.do("POST", "/v1/financeiro/pix", map[string]any{"lancamento_id": id}), 200)
	// SEG-44: ver gera o código, mas enviar o e-mail exige cobrar ou editar contas a receber
	enviar := "/v1/financeiro/contas-a-receber/" + id.(string) + "/enviar-pix"
	para := map[string]any{"para": "cobranca@nitrous.test"}
	expect(t, receber.do("POST", enviar, para), 403)
	cobra := pixUsuario(t, h, c, "Cobra", "financeiro.receber.ver", "financeiro.receber.cobrar")
	expect(t, cobra.do("POST", enviar, para), 200)
	edita := pixUsuario(t, h, c, "Edita", "financeiro.receber.ver", "financeiro.receber.editar")
	expect(t, edita.do("POST", enviar, para), 200)
	expect(t, h.anon().do("POST", "/v1/financeiro/pix", map[string]any{"lancamento_id": id}), 401)
}

func TestPixEmail(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Pix Email")
	b := montarFin(t, c)
	expect(t, c.do("PUT", "/v1/financeiro/contas-bancarias/"+b.conta2, map[string]any{"nome": "Banco Teste PJ", "pix_tipo": "cnpj", "pix_chave": "42407426000104"}), 200)
	r := c.do("POST", "/v1/clientes", clientePJ("11222333000181", "Cliente Pix"))
	expect(t, r, 201)
	r = c.do("POST", "/v1/financeiro/contas-a-receber", b.receber(map[string]any{"pessoa_id": r.M()["id"], "vencimento": "2026-12-10", "valor": "1.234,50"}))
	expect(t, r, 201)
	id := r.M()["id"].(string)

	// o modelo "pix" já vem na lista, com o padrão
	var modelos []map[string]any
	c.do("GET", "/v1/financeiro/modelos-email", nil).JSON(&modelos)
	var pixModelo map[string]any
	for _, m := range modelos {
		if m["modelo"] == "pix" {
			pixModelo = m
		}
	}
	if pixModelo == nil || !strings.Contains(pixModelo["corpo"].(string), "[pix]") {
		t.Fatalf("modelos: %v", modelos)
	}

	antes := len(h.app.Mail.(*mail.Memoria).Todas())
	r = c.do("POST", "/v1/financeiro/contas-a-receber/"+id+"/enviar-pix", map[string]any{})
	expect(t, r, 200)
	msgs := h.app.Mail.(*mail.Memoria).Todas()
	if r.M()["enviado"] != true || len(msgs) != antes+1 {
		t.Fatalf("envio: %s (%d e-mails)", r.Body, len(msgs)-antes)
	}
	m := msgs[len(msgs)-1]
	var pc map[string]any
	c.do("POST", "/v1/financeiro/pix", map[string]any{"lancamento_id": id}).JSON(&pc)
	if m.Para != "clientepix@empresa.com.br" || !strings.Contains(m.Corpo, pc["copia_e_cola"].(string)) || !strings.Contains(m.Corpo, "R$ 1.234,50") || !strings.Contains(m.Corpo, "10/12/2026") ||
		!strings.Contains(m.Assunto, "vencimento 10/12/2026") || strings.Contains(m.Corpo, "[") {
		t.Fatalf("e-mail: %+v", m)
	}

	// modelo editado e destinatário informado
	expect(t, c.do("PUT", "/v1/financeiro/modelos-email/pix", map[string]any{"assunto": "Pague [codigo]", "corpo": "Copie: [pix]"}), 200)
	expect(t, c.do("POST", "/v1/financeiro/contas-a-receber/"+id+"/enviar-pix", map[string]any{"para": "outro@nitrous.test"}), 200)
	m = h.app.Mail.(*mail.Memoria).Todas()[antes+1]
	if m.Para != "outro@nitrous.test" || !strings.HasPrefix(m.Corpo, "Copie: 000201") || !strings.HasPrefix(m.Assunto, "Pague ") {
		t.Fatalf("e-mail do modelo editado: %+v", m)
	}
	expect(t, c.do("POST", "/v1/financeiro/contas-a-receber/"+id+"/enviar-pix", map[string]any{"para": "invalido"}), 422)
	expect(t, c.do("PUT", "/v1/financeiro/modelos-email/xyz", map[string]any{"assunto": "a", "corpo": "b"}), 422)
	// cliente sem e-mail e sem destinatário
	r = c.do("POST", "/v1/financeiro/contas-a-receber", b.receber(nil))
	expect(t, r, 201)
	expect(t, c.do("POST", "/v1/financeiro/contas-a-receber/"+r.M()["id"].(string)+"/enviar-pix", map[string]any{}), 422)
}

func TestPixIsolamentoEntreEmpresas(t *testing.T) {
	h := setup(t)
	a, _ := h.empresa("Pix Empresa A")
	b2, _ := h.empresa("Pix Empresa B")
	fa, fb := montarFin(t, a), montarFin(t, b2)
	expect(t, a.do("PUT", "/v1/financeiro/contas-bancarias/"+fa.conta2, map[string]any{"nome": "Banco Teste PJ", "pix_tipo": "cnpj", "pix_chave": "42407426000104"}), 200)
	expect(t, b2.do("PUT", "/v1/financeiro/contas-bancarias/"+fb.conta2, map[string]any{"nome": "Banco Teste PJ", "pix_tipo": "cpf", "pix_chave": "52998224725"}), 200)
	r := a.do("POST", "/v1/financeiro/contas-a-receber", fa.receber(nil))
	expect(t, r, 201)
	id := r.M()["id"].(string)
	// a outra empresa não enxerga o lançamento nem a conta com chave
	expect(t, b2.do("POST", "/v1/financeiro/pix", map[string]any{"lancamento_id": id}), 404)
	expect(t, b2.do("POST", "/v1/financeiro/contas-a-receber/"+id+"/enviar-pix", map[string]any{"para": "x@nitrous.test"}), 404)
	r = b2.do("POST", "/v1/financeiro/contas-a-receber", fb.receber(nil))
	expect(t, r, 201)
	idB := r.M()["id"].(string)
	expect(t, b2.do("POST", "/v1/financeiro/pix", map[string]any{"lancamento_id": idB, "conta_id": fa.conta2}), 422)
	// e cada empresa recebe na própria chave
	var pa, pb map[string]any
	a.do("POST", "/v1/financeiro/pix", map[string]any{"lancamento_id": id}).JSON(&pa)
	b2.do("POST", "/v1/financeiro/pix", map[string]any{"lancamento_id": idB}).JSON(&pb)
	if !strings.Contains(pa["copia_e_cola"].(string), "42407426000104") || strings.Contains(pa["copia_e_cola"].(string), "52998224725") ||
		!strings.Contains(pb["copia_e_cola"].(string), "52998224725") || strings.Contains(pb["copia_e_cola"].(string), "42407426000104") {
		t.Fatalf("a chave de uma empresa apareceu na outra:\n%v\n%v", pa, pb)
	}
}

func TestMCPGerarPix(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Pix MCP")
	b := montarFin(t, c)
	expect(t, c.do("PUT", "/v1/financeiro/contas-bancarias/"+b.conta2, map[string]any{"nome": "Banco Teste PJ", "pix_tipo": "aleatoria", "pix_chave": "123e4567-e89b-12d3-a456-426655440000"}), 200)
	r := c.do("POST", "/v1/financeiro/contas-a-receber", b.receber(nil))
	expect(t, r, 201)
	id := r.M()["id"].(string)
	s := h.sessaoMCP(t, c)
	ctx := context.Background()

	res, err := s.CallTool(ctx, &mcp.CallToolParams{Name: "gerar_pix", Arguments: map[string]any{"lancamento_id": id}})
	if err != nil || res.IsError {
		t.Fatalf("gerar_pix: %v %v", err, res)
	}
	if !strings.Contains(textoMCP(res), "00020126") || !strings.Contains(textoMCP(res), "500.00") || strings.Contains(textoMCP(res), "42407426000104") {
		t.Fatalf("resposta: %s", textoMCP(res))
	}
	// a ferramenta é só leitura: não grava "pix_gerado" no histórico do lançamento
	var ev []map[string]any
	c.do("GET", "/v1/financeiro/contas-a-receber/"+id+"/eventos", nil).JSON(&ev)
	for _, e := range ev {
		if e["acao"] == "pix_gerado" {
			t.Fatalf("o MCP só leitura gravou histórico: %v", ev)
		}
	}
	for _, ruim := range []map[string]any{{"valor": "-1"}, {"lancamento_id": "xyz"}, {}} {
		if res, err := s.CallTool(ctx, &mcp.CallToolParams{Name: "gerar_pix", Arguments: ruim}); err == nil && !res.IsError {
			t.Fatalf("%v deveria falhar: %s", ruim, textoMCP(res))
		}
	}
}
