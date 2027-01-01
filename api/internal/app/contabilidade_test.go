package app_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/contabilidade"
	"nitrous/api/internal/iam"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/config"
	"nitrous/api/internal/platform/db/dbtest"
	"nitrous/api/internal/platform/mail"
	"nitrous/api/internal/platform/totp"
)

// CT-01 a CT-07: portal do contador. O risco que mais pesa é o vazamento entre empresas, por isso o isolamento tem testes próprios.

const senhaContador = "senha-do-contador-123"

var reTokenConvite = regexp.MustCompile(`token=([A-Za-z0-9_-]+)`)

// convite manda o convite e devolve o token que foi no e-mail (a única cópia dele: no banco fica só o hash).
func ctConvite(t *testing.T, h *harness, c *client, nome, email string, extra map[string]any) string {
	t.Helper()
	corpo := map[string]any{"nome": nome, "email": email}
	for k, v := range extra {
		corpo[k] = v
	}
	expect(t, c.do("POST", "/v1/contabilidade/convites", corpo), 201)
	return tokenDoConvite(t, h, email)
}

func tokenDoConvite(t *testing.T, h *harness, email string) string {
	t.Helper()
	msgs := h.app.Mail.(*mail.Memoria).Todas()
	for i := len(msgs) - 1; i >= 0; i-- {
		if msgs[i].Para == email && strings.Contains(msgs[i].Assunto, "Convite") {
			if m := reTokenConvite.FindStringSubmatch(msgs[i].Corpo); m != nil {
				return m[1]
			}
		}
	}
	t.Fatalf("e-mail do convite para %s não encontrado", email)
	return ""
}

func codigoTOTP(t *testing.T, chave string, deslocamento int64) string {
	t.Helper()
	c, err := totp.Codigo(chave, totp.PassoDe(time.Now())+deslocamento)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// aceitarConvite cria a conta nova (ou entra com a existente), liga a 2FA e devolve o cliente do contador (token da conta) e a chave da 2FA.
func aceitarConvite(t *testing.T, h *harness, token, senha string, conta bool) (*client, string, map[string]any) {
	t.Helper()
	corpo := map[string]any{"token": token, "senha": senha}
	if conta {
		corpo["escritorio"] = "Escritório Contábil Teste"
		corpo["cpf"] = "11144477735"
		corpo["cnpj_escritorio"] = "45723174000110"
		corpo["crc"] = "BA-000123"
	}
	r := h.anon().do("POST", "/v1/contador/convites/aceitar", corpo)
	expect(t, r, 200)
	return concluir2FA(t, h, r.M()["desafio"].(string), r.M()["estado"].(string), "")
}

func concluir2FA(t *testing.T, h *harness, desafio, estado, chave string) (*client, string, map[string]any) {
	t.Helper()
	if estado == "configurar" {
		r := h.anon().do("POST", "/v1/contador/2fa/configurar", map[string]any{"desafio": desafio})
		expect(t, r, 200)
		chave = r.M()["chave"].(string)
	}
	r := h.anon().do("POST", "/v1/contador/2fa/verificar", map[string]any{"desafio": desafio, "codigo": codigoTOTP(t, chave, 0)})
	expect(t, r, 200)
	return &client{h: h, token: r.M()["access_token"].(string)}, chave, r.M()
}

func emailContador(prefixo string) string {
	return fmt.Sprintf("%s%d@escritorio.nitrous.test", prefixo, seq.Add(1))
}

// abrirEmpresa troca o token da conta pelo da empresa.
func abrirEmpresa(t *testing.T, ct *client, tenant string) *client {
	t.Helper()
	r := ct.do("POST", "/v1/contador/empresas/"+tenant+"/sessao", map[string]any{})
	expect(t, r, 200)
	return &client{h: ct.h, token: r.M()["access_token"].(string)}
}

func ctTenant(t *testing.T, h *harness, nome string) string {
	t.Helper()
	var id string
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT id::text FROM tenants WHERE nome = $1`, nome).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

func TestContabilidadeConviteAceiteE2FA(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	c, _ := h.empresa("Contab Convite")
	email := emailContador("marina")

	// quem não tem a permissão não convida; e-mail inválido e escopo desconhecido são recusados
	semPerm := usuarioComLojas(t, h, c, "Sem contab", []string{"cadastros.clientes.ver"}, []string{carregarBase(t, c).loja})
	expect(t, semPerm.do("POST", "/v1/contabilidade/convites", map[string]any{"nome": "Xis", "email": email}), 403)
	expect(t, semPerm.do("GET", "/v1/contabilidade/vinculo", nil), 403)
	expect(t, c.do("POST", "/v1/contabilidade/convites", map[string]any{"nome": "Marina", "email": "nao-e-email"}), 422)
	expect(t, c.do("POST", "/v1/contabilidade/convites", map[string]any{"nome": "Marina", "email": email, "escopos": []string{"contab.inexistente"}}), 422)

	token := ctConvite(t, h, c, "Marina Contadora", email, map[string]any{"telefone": "71999990000", "mensagem": "Olá, Marina!"})
	// só o hash fica no banco; o token do e-mail nunca
	var hash string
	if err := h.db.Sys.QueryRow(ctx, `SELECT convite_hash FROM contab_vinculos WHERE lower(email_convidado) = lower($1)`, email).Scan(&hash); err != nil || hash == "" || hash == token || strings.Contains(hash, token) {
		t.Fatalf("hash do convite: %q %v", hash, err)
	}
	// um contador ativo por vez
	expect(t, c.do("POST", "/v1/contabilidade/convites", map[string]any{"nome": "Outro", "email": emailContador("outro")}), 409)
	var v struct {
		Vinculo map[string]any
	}
	c.do("GET", "/v1/contabilidade/vinculo", nil).JSON(&v)
	if v.Vinculo["status"] != "convidado" || v.Vinculo["email"] != email {
		t.Fatalf("vínculo: %v", v.Vinculo)
	}

	// o convite público mostra a empresa; token inventado não existe
	r := h.anon().do("POST", "/v1/contador/convites/ver", map[string]any{"token": token})
	expect(t, r, 200)
	if r.M()["empresa"] != "Contab Convite" || r.M()["conta_existe"] != false || r.M()["email"] != email {
		t.Fatalf("convite: %s", r.Body)
	}
	expect(t, h.anon().do("POST", "/v1/contador/convites/ver", map[string]any{"token": "token-que-nao-existe-123"}), 404)

	// reenviar invalida o token anterior
	expect(t, c.do("POST", "/v1/contabilidade/convites/reenviar", map[string]any{}), 200)
	novo := tokenDoConvite(t, h, email)
	if novo == token {
		t.Fatal("o reenvio deveria gerar outro token")
	}
	expect(t, h.anon().do("POST", "/v1/contador/convites/ver", map[string]any{"token": token}), 404)

	// aceitar: senha curta e dados faltando
	expect(t, h.anon().do("POST", "/v1/contador/convites/aceitar", map[string]any{"token": novo, "senha": "curta"}), 422)
	expect(t, h.anon().do("POST", "/v1/contador/convites/aceitar", map[string]any{"token": novo, "senha": senhaContador, "escritorio": "X", "cpf": "111"}), 422)
	// convite vencido
	h.db.Sys.Exec(ctx, `UPDATE contab_vinculos SET convite_expira = now() - interval '1 minute' WHERE lower(email_convidado) = lower($1)`, email)
	expect(t, h.anon().do("POST", "/v1/contador/convites/aceitar", map[string]any{"token": novo, "senha": senhaContador, "escritorio": "Escritório", "cpf": "11144477735"}), 404)
	expect(t, c.do("POST", "/v1/contabilidade/convites/reenviar", map[string]any{}), 200)
	novo = tokenDoConvite(t, h, email)

	// aceite certo: ainda não há sessão (a 2FA é obrigatória): o desafio não serve de token
	r = h.anon().do("POST", "/v1/contador/convites/aceitar", map[string]any{"token": novo, "senha": senhaContador, "escritorio": "Escritório Contábil Teste", "cpf": "11144477735", "cnpj_escritorio": "45723174000110", "crc": "BA-1"})
	expect(t, r, 200)
	if r.M()["estado"] != "configurar" || r.M()["access_token"] != nil {
		t.Fatalf("aceite: %s", r.Body)
	}
	desafio := r.M()["desafio"].(string)
	semDois := &client{h: h, token: "nct_" + desafio}
	expect(t, semDois.do("GET", "/v1/contador/carteira", nil), 401)
	// o token do convite é de uso único
	expect(t, h.anon().do("POST", "/v1/contador/convites/aceitar", map[string]any{"token": novo, "senha": senhaContador}), 404)
	// 2FA: código errado, depois certo (e os códigos de recuperação só aparecem agora)
	r = h.anon().do("POST", "/v1/contador/2fa/configurar", map[string]any{"desafio": desafio})
	expect(t, r, 200)
	chave := r.M()["chave"].(string)
	expect(t, h.anon().do("POST", "/v1/contador/2fa/verificar", map[string]any{"desafio": desafio, "codigo": "000000"}), 422)
	r = h.anon().do("POST", "/v1/contador/2fa/verificar", map[string]any{"desafio": desafio, "codigo": codigoTOTP(t, chave, 0)})
	expect(t, r, 200)
	if cods, _ := r.M()["codigos_recuperacao"].([]any); len(cods) != 8 {
		t.Fatalf("códigos de recuperação: %s", r.Body)
	}
	ct := &client{h: h, token: r.M()["access_token"].(string)}
	expect(t, ct.do("GET", "/v1/contador/carteira", nil), 200)

	// o vínculo ficou conectado e a empresa vê o escritório
	c.do("GET", "/v1/contabilidade/vinculo", nil).JSON(&v)
	if v.Vinculo["status"] != "conectado" || v.Vinculo["escritorio"] != "Escritório Contábil Teste" {
		t.Fatalf("vínculo conectado: %v", v.Vinculo)
	}

	// login seguinte: senha errada, depois certa; o mesmo código não vale duas vezes (replay)
	expect(t, h.anon().do("POST", "/v1/contador/login", map[string]any{"email": email, "senha": "senha-errada-123"}), 401)
	r = h.anon().do("POST", "/v1/contador/login", map[string]any{"email": email, "senha": senhaContador})
	expect(t, r, 200)
	if r.M()["estado"] != "verificar" {
		t.Fatalf("login: %s", r.Body)
	}
	d2 := r.M()["desafio"].(string)
	h.db.Sys.Exec(ctx, `UPDATE contador_contas SET totp_ultimo_passo = 0 WHERE lower(email) = lower($1)`, email)
	cod := codigoTOTP(t, chave, 0)
	expect(t, h.anon().do("POST", "/v1/contador/2fa/verificar", map[string]any{"desafio": d2, "codigo": cod}), 200)
	expect(t, h.anon().do("POST", "/v1/contador/2fa/verificar", map[string]any{"desafio": d2, "codigo": cod}), 422)

	// o escritório não consegue convite com e-mail de outro: aceitar com a conta existente de outro e-mail não existe (e-mail é o do convite).
	// sair encerra todas as sessões
	expect(t, ct.do("POST", "/v1/contador/sair", map[string]any{}), 204)
	// a saída soma 1 em contador_contas.sessao_versao (não depende de relógio): o token antigo já não vale na requisição seguinte
	expect(t, ct.do("GET", "/v1/contador/carteira", nil), 401)
}

func TestContabilidadeIsolamentoEntreTresEmpresas(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	a, _ := h.empresa("Contab Iso A")
	b, _ := h.empresa("Contab Iso B")
	cc, _ := h.empresa("Contab Iso C")
	email := emailContador("iso")

	_, chave, _ := aceitarConvite(t, h, ctConvite(t, h, a, "Contador Iso", email, nil), senhaContador, true)
	// a mesma conta de contador é convidada por B: aceita com a senha dela
	tokB := ctConvite(t, h, b, "Contador Iso", email, nil)
	r := h.anon().do("POST", "/v1/contador/convites/aceitar", map[string]any{"token": tokB, "senha": "senha-errada-123"})
	expect(t, r, 401)
	r = h.anon().do("POST", "/v1/contador/convites/aceitar", map[string]any{"token": tokB, "senha": senhaContador})
	expect(t, r, 200)
	if r.M()["estado"] != "verificar" {
		t.Fatalf("conta existente já tem 2FA: %s", r.Body)
	}
	h.db.Sys.Exec(ctx, `UPDATE contador_contas SET totp_ultimo_passo = 0 WHERE lower(email) = lower($1)`, email)
	ct, _, _ := concluir2FA(t, h, r.M()["desafio"].(string), "verificar", chave)

	tenA, tenB, tenC := ctTenant(t, h, "Contab Iso A"), ctTenant(t, h, "Contab Iso B"), ctTenant(t, h, "Contab Iso C")
	// a carteira traz A e B, nunca C
	var cart struct {
		Empresas []map[string]any
	}
	ct.do("GET", "/v1/contador/carteira", nil).JSON(&cart)
	vistos := map[string]bool{}
	for _, e := range cart.Empresas {
		vistos[e["tenant_id"].(string)] = true
		for k := range e {
			switch k {
			case "tenant_id", "empresa", "cnpj", "regime", "escopos", "aceito_em", "notas_saida", "notas_entrada", "xml_status", "sped_icms_status", "pendencias_abertas", "periodo_fechado", "atualizado_em":
			default:
				t.Errorf("a carteira vazou a coluna %q", k)
			}
		}
	}
	if len(vistos) != 2 || !vistos[tenA] || !vistos[tenB] || vistos[tenC] {
		t.Fatalf("carteira: %v", vistos)
	}
	// C não convidou: sessão da empresa C é negada, e tenant inventado também
	expect(t, ct.do("POST", "/v1/contador/empresas/"+tenC+"/sessao", map[string]any{}), 403)
	expect(t, ct.do("POST", "/v1/contador/empresas/00000000-0000-4000-8000-000000000000/sessao", map[string]any{}), 403)

	// o token de A só enxerga A
	ctA := abrirEmpresa(t, ct, tenA)
	ctB := abrirEmpresa(t, ct, tenB)
	var ra, rb map[string]any
	ctA.do("GET", "/v1/contador/resumo?competencia=2026-10", nil).JSON(&ra)
	ctB.do("GET", "/v1/contador/resumo?competencia=2026-10", nil).JSON(&rb)
	if ra["empresa"] != "Contab Iso A" || rb["empresa"] != "Contab Iso B" {
		t.Fatalf("resumos: %v %v", ra["empresa"], rb["empresa"])
	}
	// o token da conta (sem empresa) não abre rotas de empresa
	expect(t, ct.do("GET", "/v1/contador/resumo", nil), 403)
	// o contador nunca usa rotas da empresa, e o usuário da empresa não usa as do portal
	for _, rota := range []string{"/v1/config/fechamento", "/v1/vendas", "/v1/clientes", "/v1/auth/me", "/v1/contabilidade/vinculo", "/v1/fiscal/pacote-contador", "/v1/funcionarios"} {
		expect(t, ctA.do("GET", rota, nil), 403)
		expect(t, ct.do("GET", rota, nil), 403)
	}
	expect(t, ctA.do("POST", "/v1/vendas", map[string]any{}), 403)
	expect(t, a.do("GET", "/v1/contador/carteira", nil), 403)
	expect(t, a.do("GET", "/v1/contador/resumo", nil), 403)

	// outro escritório e a empresa C: C não vê nenhum vínculo de A ou B, e o contador de C é outro
	var vc struct{ Vinculo map[string]any }
	cc.do("GET", "/v1/contabilidade/vinculo", nil).JSON(&vc)
	if vc.Vinculo != nil {
		t.Fatalf("C viu um vínculo: %v", vc.Vinculo)
	}
	ct2, _, _ := aceitarConvite(t, h, ctConvite(t, h, cc, "Outro Contador", emailContador("outro"), nil), senhaContador, true)
	var cart2 struct{ Empresas []map[string]any }
	ct2.do("GET", "/v1/contador/carteira", nil).JSON(&cart2)
	if len(cart2.Empresas) != 1 || cart2.Empresas[0]["tenant_id"] != tenC {
		t.Fatalf("carteira do outro contador: %v", cart2.Empresas)
	}
	expect(t, ct2.do("POST", "/v1/contador/empresas/"+tenA+"/sessao", map[string]any{}), 403)

	// revogar B no meio da sessão: o token de B (ainda dentro dos 15 minutos) cai na hora, com 403
	expect(t, ctB.do("GET", "/v1/contador/resumo?competencia=2026-10", nil), 200)
	expect(t, b.do("POST", "/v1/contabilidade/vinculo/revogar", map[string]any{}), 200)
	expect(t, ctB.do("GET", "/v1/contador/resumo?competencia=2026-10", nil), 403)
	expect(t, ctB.do("GET", "/v1/contador/arquivos", nil), 403)
	expect(t, ctA.do("GET", "/v1/contador/resumo?competencia=2026-10", nil), 200) // A segue
	expect(t, ct.do("POST", "/v1/contador/empresas/"+tenB+"/sessao", map[string]any{}), 403)
	cart.Empresas = nil
	ct.do("GET", "/v1/contador/carteira", nil).JSON(&cart)
	if len(cart.Empresas) != 1 || cart.Empresas[0]["tenant_id"] != tenA {
		t.Fatalf("carteira depois de revogar B: %v", cart.Empresas)
	}
	// revogar A também: o acesso do contador à carteira some
	expect(t, a.do("POST", "/v1/contabilidade/vinculo/revogar", map[string]any{}), 200)
	expect(t, ctA.do("GET", "/v1/contador/resumo", nil), 403)
	// e a empresa B pode convidar outro: o vínculo antigo fica como histórico
	expect(t, b.do("POST", "/v1/contabilidade/convites", map[string]any{"nome": "Novo", "email": emailContador("novo")}), 201)

	// no banco: o papel da aplicação não lê contador_contas; sem empresa, não enxerga vínculo; o nitrous_sys só usa as funções
	if _, err := h.db.App.Exec(ctx, `SELECT count(*) FROM contador_contas`); err == nil {
		t.Error("nitrous_app não deveria ler contador_contas")
	}
	var n int
	if err := h.db.App.QueryRow(ctx, `SELECT count(*) FROM contab_vinculos`).Scan(&n); err != nil || n != 0 {
		t.Errorf("RLS: sem empresa não há vínculo visível (%d, %v)", n, err)
	}
	for _, tabela := range []string{"contab_vinculos", "contab_competencias", "contab_geracoes", "contab_layout_config"} {
		if _, err := h.api.Sys.Exec(ctx, `SELECT count(*) FROM `+tabela); err == nil {
			t.Errorf("nitrous_sys não deveria ler %s direto", tabela)
		}
	}
	var contadorID string
	h.db.Sys.QueryRow(ctx, `SELECT id::text FROM contador_contas WHERE lower(email) = lower($1)`, email).Scan(&contadorID)
	if err := h.api.Sys.QueryRow(ctx, `SELECT count(*) FROM contab_carteira($1, '2026-10-01')`, contadorID).Scan(&n); err != nil || n != 0 {
		t.Errorf("carteira do contador depois de revogar tudo: %d %v", n, err)
	}
}

// Toda rota autenticada que não é do portal responde 403 ao token do contador: matriz de rotas × Tipo contador.
func TestContabilidadeContadorSomenteLeitura(t *testing.T) {
	h := setup(t)
	a, _ := h.empresa("Contab Matriz")
	ct, _, _ := aceitarConvite(t, h, ctConvite(t, h, a, "Contador Matriz", emailContador("matriz"), map[string]any{"escopos": []string{"contab.notas.ver", "contab.financeiro.ver", "contab.estoque.ver", "contab.cadastros.ver", "contab.arquivos.gerar", "contab.periodo.fechar"}}), senhaContador, true)
	ctA := abrirEmpresa(t, ct, ctTenant(t, h, "Contab Matriz"))
	param := regexp.MustCompile(`\{[^}]+\}`)
	doc := h.app.API.OpenAPI()
	n := 0
	for p, item := range doc.Paths {
		for m, o := range map[string]*huma.Operation{"GET": item.Get, "POST": item.Post, "PUT": item.Put, "PATCH": item.Patch, "DELETE": item.Delete} {
			if o == nil || len(o.Security) == 0 || strings.HasPrefix(p, "/contador/") {
				continue
			}
			url := h.srv.URL + "/v1" + param.ReplaceAllStringFunc(p, func(string) string { return "00000000-0000-4000-8000-000000000001" })
			body := strings.NewReader("{}")
			req, _ := http.NewRequest(m, url, body)
			req.Header.Set("Authorization", "Bearer "+ctA.token)
			r := ctA.send(req)
			n++
			if r.Status != 403 {
				t.Errorf("%s %s (%s) respondeu %d ao contador; só /contador/* é dele", m, p, o.OperationID, r.Status)
			}
		}
	}
	if n < 100 {
		t.Fatalf("a matriz percorreu só %d rotas", n)
	}
}

// mesContribCT é a competência fixa dos testes que apuram a EFD Contribuições: de 01/2027 em diante o PIS e a Cofins não
// existem mais e o serviço recusa o arquivo (V27-01), então o mês anterior a hoje não serve.
const mesContribCT = "2026-11"

// mesCT devolve o mês anterior (AAAA-MM) e o dia 10 dele: o mês que o contador fecha, já encerrado.
func mesCT() (ym, dia10 string) {
	d := br.InicioMes(relogioDia()).AddDate(0, -1, 0) // pelo dia 1º: 31/12 menos um mês seria 31/11, que cai em 01/12
	return d.Format("2006-01"), d.Format("2006-01") + "-10"
}

func TestContabilidadeFechamentoDePeriodo(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Contab Periodo")
	x := montarVendas(t, c)
	fin := montarFin(t, c)
	forn := fornecedor(t, c, "04221987000125", "Espumil")
	ym, dia := mesCT()
	todos := []string{"contab.notas.ver", "contab.financeiro.ver", "contab.estoque.ver", "contab.cadastros.ver", "contab.arquivos.gerar", "contab.periodo.fechar"}
	ct, _, _ := aceitarConvite(t, h, ctConvite(t, h, c, "Contador Periodo", emailContador("per"), map[string]any{"escopos": todos}), senhaContador, true)
	ce := abrirEmpresa(t, ct, ctTenant(t, h, "Contab Periodo"))
	venda := map[string]any{"cliente_id": x.cliente, "data": dia, "itens": []map[string]any{{"item_id": x.arroz, "quantidade": "1"}}}
	expect(t, c.do("POST", "/v1/vendas", venda), 201) // antes de fechar, tudo livre

	// mês corrente não fecha; mês inválido é recusado
	expect(t, ce.do("POST", "/v1/contador/periodos/fechar", map[string]any{"competencia": relogioFixo(t).Format("2006-01")}), 422)
	expect(t, ce.do("POST", "/v1/contador/periodos/fechar", map[string]any{"competencia": "2026-13"}), 422)
	// sem o SPED gerado há aviso: sem confirmar, nada fecha
	r := ce.do("POST", "/v1/contador/periodos/fechar", map[string]any{"competencia": ym})
	expect(t, r, 200)
	if r.M()["fechado"] != false || len(r.M()["avisos"].([]any)) == 0 {
		t.Fatalf("sem confirmar deveria só avisar: %s", r.Body)
	}
	expect(t, c.do("POST", "/v1/vendas", venda), 201)
	r = ce.do("POST", "/v1/contador/periodos/fechar", map[string]any{"competencia": ym, "confirmar": true})
	expect(t, r, 200)
	if r.M()["fechado"] != true {
		t.Fatalf("fechar: %s", r.Body)
	}
	// o fechamento do contador é o do OE-01: vendas, compras e financeiro da empresa recusam no mês fechado
	for _, area := range []string{"vendas", "compras", "financeiro", "estoque"} {
		var est struct{ Bloqueios []map[string]any }
		c.do("GET", "/v1/config/fechamento", nil).JSON(&est)
		for _, b := range est.Bloqueios {
			if b["area"] == area && (b["bloqueado_ate"] == nil || !strings.HasPrefix(b["bloqueado_ate"].(string), ym)) {
				t.Errorf("%s não ficou fechada no mês: %v", area, b)
			}
		}
	}
	r = c.do("POST", "/v1/vendas", venda)
	expect(t, r, 409)
	if !strings.Contains(string(r.Body), "Período fechado") {
		t.Fatalf("mensagem: %s", r.Body)
	}
	expect(t, c.do("POST", "/v1/compras-produtos", map[string]any{"fornecedor_id": forn, "data_emissao": dia, "itens": []map[string]any{{"item_id": x.arroz, "quantidade": "1", "custo_unit": "5,00"}}}), 409)
	expect(t, c.do("POST", "/v1/financeiro/contas-a-pagar", fin.pagar(map[string]any{"competencia": dia})), 409)
	// o contador não consegue lançar nada, nem pela rota da empresa
	expect(t, ce.do("POST", "/v1/vendas", venda), 403)
	// reabrir: precisa de motivo; só o mês fechado mais recente; a empresa é avisada por e-mail
	expect(t, ce.do("POST", "/v1/contador/periodos/reabrir", map[string]any{"competencia": ym, "motivo": ""}), 422)
	expect(t, ce.do("POST", "/v1/contador/periodos/reabrir", map[string]any{"competencia": "2020-01", "motivo": "Teste"}), 409)
	antes := len(h.app.Mail.(*mail.Memoria).Todas())
	expect(t, ce.do("POST", "/v1/contador/periodos/reabrir", map[string]any{"competencia": ym, "motivo": "Ajuste de nota esquecida"}), 200)
	avisou := false
	for _, m := range h.app.Mail.(*mail.Memoria).Todas()[antes:] {
		avisou = avisou || (strings.Contains(m.Assunto, "reaberto") && strings.Contains(m.Corpo, "Ajuste de nota esquecida"))
	}
	if !avisou {
		t.Error("a empresa deveria receber o aviso da reabertura com o motivo")
	}
	expect(t, c.do("POST", "/v1/vendas", venda), 201)
	expect(t, ce.do("POST", "/v1/contador/periodos/reabrir", map[string]any{"competencia": ym, "motivo": "Outra vez"}), 409) // já aberto
	// a empresa também reabre, com motivo, e o contador é avisado
	expect(t, ce.do("POST", "/v1/contador/periodos/fechar", map[string]any{"competencia": ym, "confirmar": true}), 200)
	expect(t, c.do("POST", "/v1/contabilidade/periodos/reabrir", map[string]any{"competencia": ym, "motivo": ""}), 422)
	antes = len(h.app.Mail.(*mail.Memoria).Todas())
	expect(t, c.do("POST", "/v1/contabilidade/periodos/reabrir", map[string]any{"competencia": ym, "motivo": "Conferência interna"}), 200)
	avisou = false
	for _, m := range h.app.Mail.(*mail.Memoria).Todas()[antes:] {
		avisou = avisou || (strings.Contains(m.Assunto, "reaberto") && strings.Contains(m.Para, "@escritorio.nitrous.test") && strings.Contains(m.Corpo, "Conferência interna"))
	}
	if !avisou {
		t.Error("o contador deveria receber o aviso da reabertura feita pela empresa")
	}
	// auditoria: fechamento e reabertura ficam no log da empresa, com o contador como ator
	var n int
	h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM audit_log WHERE entidade = 'contab_periodo' AND acao IN ('periodo_fechado','periodo_reaberto') AND ator_tipo = 'contador'`).Scan(&n)
	if n < 3 {
		t.Errorf("auditoria do período do contador: %d", n)
	}
	// reabrir um mês do meio reabriria os seguintes: só o mais recente
	anterior := br.InicioMes(relogioFixo(t)).AddDate(0, -2, 0).Format("2006-01")
	expect(t, ce.do("POST", "/v1/contador/periodos/fechar", map[string]any{"competencia": ym, "confirmar": true}), 200)
	expect(t, ce.do("POST", "/v1/contador/periodos/reabrir", map[string]any{"competencia": anterior, "motivo": "Mês do meio"}), 409)

	// sem o escopo «fechar período» o contador não fecha nem reabre
	b, _ := h.empresa("Contab Periodo Sem")
	ct2, _, _ := aceitarConvite(t, h, ctConvite(t, h, b, "Contador Sem", emailContador("sem"), nil), senhaContador, true)
	cb := abrirEmpresa(t, ct2, ctTenant(t, h, "Contab Periodo Sem"))
	expect(t, cb.do("POST", "/v1/contador/periodos/fechar", map[string]any{"competencia": ym, "confirmar": true}), 403)
	expect(t, cb.do("POST", "/v1/contador/periodos/reabrir", map[string]any{"competencia": ym, "motivo": "Teste"}), 403)
	// a empresa liga o escopo e o efeito é imediato, no mesmo token
	expect(t, b.do("PATCH", "/v1/contabilidade/vinculo/escopos", map[string]any{"escopos": append(todos[:0:0], todos...)}), 200)
	expect(t, cb.do("POST", "/v1/contador/periodos/fechar", map[string]any{"competencia": ym, "confirmar": true}), 200)
	// e a empresa desliga: cai de novo na hora
	expect(t, b.do("PATCH", "/v1/contabilidade/vinculo/escopos", map[string]any{"escopos": []string{"contab.notas.ver"}}), 200)
	expect(t, cb.do("POST", "/v1/contador/periodos/reabrir", map[string]any{"competencia": ym, "motivo": "Teste"}), 403)
}

func TestContabilidadeAutXMLDoEscritorio(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	a, _ := h.empresa("Contab AutXML A")
	b, _ := h.empresa("Contab AutXML B")
	montarFiscal(t, a)
	montarFiscal(t, b)
	xml := func(nome string) []string {
		var l []string
		if err := h.db.Sys.QueryRow(ctx, `SELECT f.xml_autorizados FROM fiscal_lojas f JOIN tenants t ON t.id = f.tenant_id WHERE t.nome = $1`, nome).Scan(&l); err != nil {
			t.Fatal(err)
		}
		return l
	}
	_, _, _ = aceitarConvite(t, h, ctConvite(t, h, a, "Contador AutXML", emailContador("autxml"), nil), senhaContador, true)
	// o CNPJ do escritório entrou nas lojas da A, e só nelas
	if l := xml("Contab AutXML A"); len(l) != 1 || l[0] != "45723174000110" {
		t.Fatalf("autXML de A: %v", l)
	}
	if l := xml("Contab AutXML B"); len(l) != 0 {
		t.Fatalf("autXML de B não deveria mudar: %v", l)
	}
	var v struct{ Vinculo map[string]any }
	a.do("GET", "/v1/contabilidade/vinculo", nil).JSON(&v)
	if v.Vinculo["autxml_cnpj"] != "45723174000110" {
		t.Fatalf("vínculo: %v", v.Vinculo)
	}
	var n int
	h.db.Sys.QueryRow(ctx, `SELECT count(*) FROM audit_log a JOIN tenants t ON t.id = a.tenant_id WHERE t.nome = 'Contab AutXML A' AND a.acao = 'autxml_adicionado'`).Scan(&n)
	if n != 1 {
		t.Errorf("auditoria do autXML: %d", n)
	}
	// revogar tira o que o aceite pôs (e só isso)
	expect(t, a.do("PUT", "/v1/fiscal/config", configBody(map[string]any{"xml_autorizados": []string{"45723174000110", "12345678000195"}})), 200)
	expect(t, a.do("POST", "/v1/contabilidade/vinculo/revogar", map[string]any{}), 200)
	if l := xml("Contab AutXML A"); len(l) != 1 || l[0] != "12345678000195" {
		t.Fatalf("depois de revogar: %v", l)
	}
}

// Escopos: o que a empresa não liberou o contador não lê; ligar e desligar vale na hora.
func TestContabilidadeEscoposDoVinculo(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Contab Escopos")
	ct, _, _ := aceitarConvite(t, h, ctConvite(t, h, c, "Contador Escopos", emailContador("esc"), map[string]any{"escopos": []string{"contab.cadastros.ver"}}), senhaContador, true)
	ce := abrirEmpresa(t, ct, ctTenant(t, h, "Contab Escopos"))
	ym, _ := mesCT()
	r := ce.do("GET", "/v1/contador/resumo?competencia="+ym, nil)
	expect(t, r, 200)
	if lojas, _ := r.M()["lojas"].([]any); len(lojas) != 1 {
		t.Fatalf("o resumo deveria listar a loja da empresa: %s", r.Body)
	}
	expect(t, ce.do("GET", "/v1/contador/pacotes", nil), 403)
	expect(t, ce.do("POST", "/v1/contador/pacotes", map[string]any{"mes": ym}), 403)
	expect(t, ce.do("POST", "/v1/contador/exportacoes", map[string]any{"competencia": ym}), 403)
	expect(t, ce.do("POST", "/v1/contador/sped/checar", map[string]any{"competencia": ym, "loja_id": "00000000-0000-4000-8000-000000000001"}), 403)
	expect(t, c.do("PATCH", "/v1/contabilidade/vinculo/escopos", map[string]any{"escopos": []string{"contab.cadastros.ver", "contab.notas.ver"}}), 200)
	expect(t, ce.do("GET", "/v1/contador/pacotes", nil), 200)
	expect(t, c.do("PATCH", "/v1/contabilidade/vinculo/escopos", map[string]any{"escopos": []string{"contab.invalido"}}), 422)
	// o contador não altera os próprios escopos nem convida: rotas da empresa dão 403
	expect(t, ce.do("PATCH", "/v1/contabilidade/vinculo/escopos", map[string]any{"escopos": []string{"contab.arquivos.gerar"}}), 403)
	expect(t, ct.do("POST", "/v1/contabilidade/convites", map[string]any{"nome": "Eu", "email": emailContador("eu")}), 403)
}

// semearSPED cria, direto no banco, uma venda autorizada (ICMS 18% e PIS/COFINS), uma nota cancelada e uma compra com XML no mês.
func semearSPED(t *testing.T, h *harness, tenant, loja, ym string, ncm string) {
	t.Helper()
	ctx := context.Background()
	n := int(seq.Add(1)) * 100
	chaveSaida, chaveCancel, chaveEntrada := chaveDe(n+1), chaveDe(n+2), chaveDe(n+3)
	nota := func(id, chave string, numero int, status string) {
		_, err := h.db.Sys.Exec(ctx, `INSERT INTO notas_fiscais (id, tenant_id, loja_id, modelo, serie, numero, status, ambiente, simulado, emissao, chave, protocolo, xml, total, total_produtos, total_bc_icms, total_icms, total_pis, total_cofins,
			destinatario, token) VALUES ($1, $2, $3, 55, 1, $4, $5, 1, false, $6::timestamptz, $7, '135', '<nfeProc/>', 200, 200, 200, 36, 3.30, 15.20,
			'{"documento":"99999999000191","nome":"Cliente SPED Ltda","ie":"111222333","codigo_municipio":"3550308","logradouro":"Rua A","numero":"10","bairro":"Centro"}', $8)`,
			id, tenant, loja, numero, status, ym+"-12 12:00-03", chave, "tok"+id)
		if err != nil {
			t.Fatal(err)
		}
	}
	idSaida := fmt.Sprintf("00000000-0000-4000-8000-%012d", n+1)
	nota(idSaida, chaveSaida, n+1, "autorizada")
	nota(fmt.Sprintf("00000000-0000-4000-8000-%012d", n+2), chaveCancel, n+2, "cancelada")
	trib := `{"icms":{"situacao":"00","origem":0,"base":"200.00","aliquota":"18.0000","valor":"36.00","base_st":"0.00","aliquota_st":"0","valor_st":"0.00"},"pis":{"situacao":"01","base":"200.00","aliquota":"1.6500","valor":"3.30"},"cofins":{"situacao":"01","base":"200.00","aliquota":"7.6000","valor":"15.20"}}`
	if _, err := h.db.Sys.Exec(ctx, `INSERT INTO nota_itens (tenant_id, nota_id, ordem, codigo, descricao, ncm, cfop, unidade, quantidade, valor_unit, subtotal, tributos)
		VALUES ($1, $2, 1, 'ARROZ1', 'Arroz 5 kg', $3, '5102', 'UN', 10, 20, 200, $4::jsonb)`, tenant, idSaida, ncm, trib); err != nil {
		t.Fatal(err)
	}
	xml := `<nfeProc><NFe><infNFe><ide><mod>55</mod><serie>1</serie><nNF>77</nNF></ide><emit><CNPJ>44555666000100</CNPJ><xNome>Fornecedor SPED</xNome><IE>5555</IE><enderEmit><xLgr>Rua F</xLgr><nro>1</nro><xBairro>Centro</xBairro><cMun>2927408</cMun></enderEmit></emit>
<det nItem="1"><prod><cProd>FORN9</cProd><cEAN>SEM GTIN</cEAN><xProd>Feijao do fornecedor</xProd><NCM>07133319</NCM><CFOP>5102</CFOP><uCom>UN</uCom><qCom>5.0000</qCom><vProd>100.00</vProd></prod>
<imposto><ICMS><ICMS00><orig>0</orig><CST>00</CST><vBC>100.00</vBC><pICMS>18.00</pICMS><vICMS>18.00</vICMS></ICMS00></ICMS><PIS><PISAliq><CST>50</CST><vBC>100.00</vBC><pPIS>1.65</pPIS><vPIS>1.65</vPIS></PISAliq></PIS><COFINS><COFINSAliq><CST>50</CST><vBC>100.00</vBC><pCOFINS>7.60</pCOFINS><vCOFINS>7.60</vCOFINS></COFINSAliq></COFINS></imposto></det>
<total><ICMSTot><vBC>100.00</vBC><vICMS>18.00</vICMS><vProd>100.00</vProd><vNF>100.00</vNF><vPIS>1.65</vPIS><vCOFINS>7.60</vCOFINS></ICMSTot></total><transp><modFrete>9</modFrete></transp></infNFe></NFe></nfeProc>`
	if _, err := h.db.Sys.Exec(ctx, `INSERT INTO notas_compras (id, tenant_id, loja_id, tipo, chave, numero, serie, emissao, fornecedor_nome, fornecedor_documento, valor_total, xml)
		VALUES (gen_random_uuid(), $1, $2, 'nfe', $3, '77', '1', $4::date, 'Fornecedor SPED', '44555666000100', 100, $5)`, tenant, loja, chaveEntrada, ym+"-05", xml); err != nil {
		t.Fatal(err)
	}
}

func TestContabilidadeSPEDICMSIPI(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Contab SPED")
	x := montarFiscal(t, c)
	expect(t, c.do("PUT", "/v1/fiscal/config", configBody(map[string]any{"crt": 3})), 200) // Lucro Real/Presumido: CST, não CSOSN
	tenant := ctTenant(t, h, "Contab SPED")
	ym, _ := mesCT()
	semearSPED(t, h, tenant, x.b.loja, ym, "10063021")
	ct, _, _ := aceitarConvite(t, h, ctConvite(t, h, c, "Contador SPED", emailContador("sped"), nil), senhaContador, true)
	ce := abrirEmpresa(t, ct, tenant)

	// a checagem não guarda arquivo
	corpo := map[string]any{"competencia": ym, "loja_id": x.b.loja, "cod_receita": "0806", "vencimento": ym[:4] + "-12-09"}
	r := ce.do("POST", "/v1/contador/sped/checar", corpo)
	expect(t, r, 200)
	if r.M()["gerado"] != false {
		t.Fatalf("checar não gera: %s", r.Body)
	}
	if res := r.M()["resumo"].(map[string]any); res["icms_debitos"] != "36.00" || res["icms_creditos"] != "18.00" || res["icms_recolher"] != "18.00" {
		t.Fatalf("apuração: %v", res)
	}
	var lista []map[string]any
	ce.do("GET", "/v1/contador/arquivos?competencia="+ym, nil).JSON(&lista)
	if len(lista) != 0 {
		t.Fatalf("checar não grava geração: %v", lista)
	}

	// gerar: arquivo completo, ISO-8859-1, CRLF, totais do bloco 9 certos
	r = ce.do("POST", "/v1/contador/sped/icms-ipi", corpo)
	expect(t, r, 200)
	g := r.M()
	if g["gerado"] != true || g["versao_leiaute"] != "020" && g["versao_leiaute"] != "021" || g["sha256"] == "" {
		t.Fatalf("geração: %s", r.Body)
	}
	arq := ce.do("GET", "/v1/contador/arquivos/"+g["id"].(string)+"/arquivo", nil)
	expect(t, arq, 200)
	if !strings.Contains(arq.Header.Get("Content-Type"), "iso-8859-1") {
		t.Errorf("tipo do arquivo: %s", arq.Header.Get("Content-Type"))
	}
	txt := string(arq.Body)
	if !strings.HasPrefix(txt, "|0000|") || strings.Count(txt, "\r\n") != strings.Count(txt, "\n") {
		t.Fatalf("formato: %.80q", txt)
	}
	linhas := strings.Split(strings.TrimSuffix(txt, "\r\n"), "\r\n")
	cont := map[string]int{}
	for _, l := range linhas {
		cont[strings.Split(l, "|")[1]]++
	}
	ultima := strings.Split(linhas[len(linhas)-1], "|")
	if ultima[1] != "9999" || ultima[2] != fmt.Sprint(len(linhas)) {
		t.Errorf("9999: %v para %d linhas", ultima, len(linhas))
	}
	for _, l := range linhas {
		f := strings.Split(l, "|")
		if f[1] == "9900" && f[3] != fmt.Sprint(cont[f[2]]) {
			t.Errorf("9900 de %s diz %s, existem %d", f[2], f[3], cont[f[2]])
		}
	}
	// 2 C100 (venda + cancelada) + 1 de entrada; C170 só na entrada; C190 por CST/CFOP
	if cont["C100"] != 3 || cont["C170"] != 1 || cont["C190"] != 2 || cont["E110"] != 1 || cont["E116"] != 1 || cont["0000"] != 1 {
		t.Errorf("registros: %v", cont)
	}
	if !strings.Contains(txt, "|E116|000|18,00|") || !strings.Contains(txt, "|0806|") {
		t.Errorf("E116 ausente ou sem o código da receita: %s", txt[strings.Index(txt, "|E110|"):])
	}
	// validado no PVA: só um registro
	expect(t, ce.do("PATCH", "/v1/contador/arquivos/"+g["id"].(string)+"/validacao", map[string]any{"validado": true, "recibo": "123"}), 200)
	// a carteira reflete o SPED gerado
	var cart struct{ Empresas []map[string]any }
	ct.do("GET", "/v1/contador/carteira?competencia="+ym, nil).JSON(&cart)
	if len(cart.Empresas) != 1 || cart.Empresas[0]["sped_icms_status"] != "gerado" || cart.Empresas[0]["notas_saida"].(float64) != 2 || cart.Empresas[0]["notas_entrada"].(float64) != 1 {
		t.Fatalf("carteira: %v", cart.Empresas)
	}
	// sem COD_REC e vencimento o ICMS a recolher bloqueia o arquivo
	r = ce.do("POST", "/v1/contador/sped/icms-ipi", map[string]any{"competencia": ym, "loja_id": x.b.loja})
	expect(t, r, 200)
	if r.M()["gerado"] != false || r.M()["bloqueantes"].(float64) < 1 {
		t.Fatalf("E116 sem código deveria bloquear: %s", r.Body)
	}
	expect(t, ce.do("GET", "/v1/contador/arquivos/"+r.M()["id"].(string)+"/arquivo", nil), 409)

	// item sem NCM bloqueia, com a mensagem de onde corrigir
	semearSPED2 := func() {
		h.db.Sys.Exec(context.Background(), `UPDATE nota_itens SET ncm = '' WHERE tenant_id = $1`, tenant)
	}
	semearSPED2()
	r = ce.do("POST", "/v1/contador/sped/checar", corpo)
	expect(t, r, 200)
	if !strings.Contains(string(r.Body), "item_ncm") || !strings.Contains(string(r.Body), "Arroz 5 kg") && !strings.Contains(string(r.Body), "ARROZ1") {
		t.Fatalf("pendência de NCM: %s", r.Body)
	}
	// o isolamento do arquivo: outro contador/empresa não baixa a geração
	b, _ := h.empresa("Contab SPED B")
	ctB, _, _ := aceitarConvite(t, h, ctConvite(t, h, b, "Contador B", emailContador("spedb"), nil), senhaContador, true)
	cb := abrirEmpresa(t, ctB, ctTenant(t, h, "Contab SPED B"))
	expect(t, cb.do("GET", "/v1/contador/arquivos/"+g["id"].(string)+"/arquivo", nil), 404)
	expect(t, cb.do("POST", "/v1/contador/sped/checar", map[string]any{"competencia": ym, "loja_id": x.b.loja}), 422) // a loja de outra empresa nem existe para ele (RLS)
}

// X-58/SPED: FECEP da Bahia no E110 (débito especial), E111 BA050005 e E116 006; Simples dispensado da EFD.
func TestContabilidadeSPEDFECEPeSimples(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Contab SPED FECEP")
	x := montarFiscal(t, c)
	expect(t, c.do("PUT", "/v1/fiscal/config", configBody(map[string]any{"crt": 3})), 200)
	tenant := ctTenant(t, h, "Contab SPED FECEP")
	ym, _ := mesCT()
	semearSPED(t, h, tenant, x.b.loja, ym, "10063021")
	ctx := context.Background()
	if _, err := h.db.Sys.Exec(ctx, `UPDATE fiscal_lojas SET uf = 'BA' WHERE loja_id = $1`, x.b.loja); err != nil {
		t.Fatal(err)
	}
	// 2% de 200,00 de base: vFCP 4,00 no item da venda autorizada
	if _, err := h.db.Sys.Exec(ctx, `UPDATE nota_itens SET tributos = jsonb_set(tributos, '{icms,valor_fcp}', '"4.00"') WHERE tenant_id = $1`, tenant); err != nil {
		t.Fatal(err)
	}
	ct, _, _ := aceitarConvite(t, h, ctConvite(t, h, c, "Contador FECEP", emailContador("fecep"), nil), senhaContador, true)
	ce := abrirEmpresa(t, ct, tenant)
	corpo := map[string]any{"competencia": ym, "loja_id": x.b.loja, "cod_receita": "0806", "vencimento": ym[:4] + "-12-09"}

	// sem vencimento do FECEP e do ICMS, o FECEP bloqueia
	r := ce.do("POST", "/v1/contador/sped/checar", map[string]any{"competencia": ym, "loja_id": x.b.loja})
	expect(t, r, 200)
	if !strings.Contains(string(r.Body), "e116_fecep") {
		t.Fatalf("FECEP sem vencimento deveria bloquear: %s", r.Body)
	}

	corpo["vencimento_fecep"] = ym[:4] + "-12-09"
	r = ce.do("POST", "/v1/contador/sped/icms-ipi", corpo)
	expect(t, r, 200)
	g := r.M()
	if g["gerado"] != true || g["resumo"].(map[string]any)["fecep"] != "4.00" || g["resumo"].(map[string]any)["icms_recolher"] != "18.00" {
		t.Fatalf("geração com FECEP: %s", r.Body)
	}
	arq := ce.do("GET", "/v1/contador/arquivos/"+g["id"].(string)+"/arquivo", nil)
	expect(t, arq, 200)
	txt := string(arq.Body)
	for _, want := range []string{"|E111|BA050005|", "|E116|006|4,00|", "|2036|"} {
		if !strings.Contains(txt, want) {
			t.Errorf("falta %q no arquivo:\n%s", want, txt[strings.Index(txt, "|E110|"):])
		}
	}

	// Simples (CRT 1) está dispensado: nem checar nem gerar; «EFD obrigatória» religa
	expect(t, c.do("PUT", "/v1/fiscal/config", configBody(map[string]any{"crt": 1})), 200)
	expect(t, ce.do("POST", "/v1/contador/sped/checar", corpo), 409)
	expect(t, ce.do("POST", "/v1/contador/sped/icms-ipi", corpo), 409)
	expect(t, c.do("PUT", "/v1/fiscal/config", configBody(map[string]any{"crt": 1, "efd_obrigatoria": true})), 200)
	expect(t, ce.do("POST", "/v1/contador/sped/checar", corpo), 200)
}

func TestContabilidadePacoteEExportacao(t *testing.T) {
	h := setup(t)
	cen := semearPacote(t, h, "Contab Pacote")
	ct, _, _ := aceitarConvite(t, h, ctConvite(t, h, cen.x.admin, "Contador Pacote", emailContador("pac"), nil), senhaContador, true)
	ce := abrirEmpresa(t, ct, cen.tenant)
	r := ce.do("GET", "/v1/contador/pacotes/contagem?mes="+mesPacote, nil)
	expect(t, r, 200)
	r = ce.do("POST", "/v1/contador/pacotes", map[string]any{"mes": mesPacote})
	expect(t, r, 200)
	// o ZIP sai em segundo plano
	dbtest.Esperar(t, func() bool {
		return ce.do("GET", "/v1/contador/pacotes/"+r.M()["id"].(string), nil).M()["status"] == "pronto"
	}, 20*time.Second,
		func() string { return "o pacote do contador não ficou pronto" }, 200*time.Millisecond)
	zip := ce.do("GET", "/v1/contador/pacotes/"+r.M()["id"].(string)+"/arquivo", nil)
	expect(t, zip, 200)
	if arqs := abrirZIP(t, zip.Body); len(arqs) == 0 {
		t.Fatal("o ZIP veio vazio")
	}
	// o download foi para a auditoria da empresa, com o contador como ator
	var n int
	h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM audit_log WHERE tenant_id = $1 AND acao = 'pacote_baixado' AND ator_tipo = 'contador'`, cen.tenant).Scan(&n)
	if n != 1 {
		t.Errorf("auditoria do download: %d", n)
	}
	// o pacote de outra empresa não abre
	b, _ := h.empresa("Contab Pacote B")
	ctB, _, _ := aceitarConvite(t, h, ctConvite(t, h, b, "Contador PB", emailContador("pacb"), nil), senhaContador, true)
	cb := abrirEmpresa(t, ctB, ctTenant(t, h, "Contab Pacote B"))
	expect(t, cb.do("GET", "/v1/contador/pacotes/"+r.M()["id"].(string)+"/arquivo", nil), 404)

	// exportação genérica: CSV com cabeçalho e as notas do mês
	e := ce.do("POST", "/v1/contador/exportacoes", map[string]any{"competencia": mesPacote})
	expect(t, e, 200)
	csv := ce.do("GET", "/v1/contador/arquivos/"+e.M()["id"].(string)+"/arquivo", nil)
	expect(t, csv, 200)
	if !strings.Contains(string(csv.Body), "data;conta_debito;conta_credito;valor;historico;documento;origem") || !strings.Contains(string(csv.Body), "Receita de vendas") {
		t.Fatalf("CSV: %s", csv.Body)
	}
}

// MCP: o token do contador (uma empresa por token) só enxerga as ferramentas contador_*; uma chave de API não usa nenhuma delas.
func TestContabilidadeMCP(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	a, _ := h.empresa("Contab MCP A")
	b, _ := h.empresa("Contab MCP B")
	ct, _, _ := aceitarConvite(t, h, ctConvite(t, h, a, "Contador MCP", emailContador("mcp"), nil), senhaContador, true)
	ym, _ := mesCT()
	ceA := abrirEmpresa(t, ct, ctTenant(t, h, "Contab MCP A"))

	s, err := mcpSession(t, h, ceA.token)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	res, _ := s.CallTool(ctx, &mcp.CallToolParams{Name: "contador_listar_carteira", Arguments: map[string]any{"competencia": ym}})
	if res.IsError || !strings.Contains(textoMCP(res), "Contab MCP A") || strings.Contains(textoMCP(res), "Contab MCP B") {
		t.Fatalf("carteira: %s", textoMCP(res))
	}
	res, _ = s.CallTool(ctx, &mcp.CallToolParams{Name: "contador_resumo_competencia", Arguments: map[string]any{"competencia": ym}})
	if res.IsError || !strings.Contains(textoMCP(res), `"empresa":"Contab MCP A"`) {
		t.Fatalf("resumo: %s", textoMCP(res))
	}
	res, _ = s.CallTool(ctx, &mcp.CallToolParams{Name: "contador_gerar_exportacao", Arguments: map[string]any{"competencia": ym}})
	if res.IsError || !strings.Contains(textoMCP(res), "exportacao_contabil_") {
		t.Fatalf("exportação: %s", textoMCP(res))
	}
	// o contador não usa as ferramentas da empresa
	for _, nome := range []string{"buscar_clientes", "obter_config_gerais", "gerar_pacote_contador"} {
		res, err := s.CallTool(ctx, &mcp.CallToolParams{Name: nome, Arguments: map[string]any{}})
		if err == nil && !res.IsError {
			t.Errorf("o contador não deveria usar %s", nome)
		}
	}
	// revogar corta o MCP na hora
	expect(t, a.do("POST", "/v1/contabilidade/vinculo/revogar", map[string]any{}), 200)
	res, err = s.CallTool(ctx, &mcp.CallToolParams{Name: "contador_resumo_competencia", Arguments: map[string]any{"competencia": ym}})
	if err == nil && !res.IsError {
		t.Fatalf("depois de revogar o resumo deveria falhar: %s", textoMCP(res))
	}
	// chave de API de uma empresa não usa as ferramentas do contador
	s2 := h.sessaoMCP(t, b, "mcp:read", "mcp:write")
	res, err = s2.CallTool(ctx, &mcp.CallToolParams{Name: "contador_listar_carteira", Arguments: map[string]any{}})
	if err == nil && !res.IsError {
		t.Fatalf("a chave de API não deveria usar contador_listar_carteira: %s", textoMCP(res))
	}
}

// SEG-26: o login do contador usa o mesmo hash falso do login da empresa (iam.HashFalso). 20 logins ao mesmo tempo com e-mails
// de contador que não existem (um e-mail por tentativa, para o limitador de falhas não entrar) devolvem o mesmo 401 de sempre,
// e o 401 do e-mail inexistente é igual ao da senha errada de uma conta que existe. O tempo só é conferido com tolerância larga
// (as duas respostas passam pelo Argon2id; nada de tempo absoluto). Rode com -race.
func TestContabilidadeLoginInexistenteMesmoErroSemCorrida(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Contab Hash Falso")
	email := emailContador("hashfalso")
	token := ctConvite(t, h, c, "Contadora Hash", email, nil)
	aceitarConvite(t, h, token, senhaContador, true)

	tenta := func(em, senha string) (resp, time.Duration) {
		ini := time.Now()
		r := h.anon().do("POST", "/v1/contador/login", map[string]any{"email": em, "senha": senha})
		return r, time.Since(ini)
	}
	rErrada, dErrada := tenta(email, "senha-errada-123")
	expect(t, rErrada, 401)

	const n = 20
	var wg sync.WaitGroup
	respostas := make([]resp, n)
	durs := make([]time.Duration, n)
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			respostas[i], durs[i] = tenta(emailContador("inexistente"), "senha-qualquer-123")
		}()
	}
	wg.Wait()
	var soma time.Duration
	for i, r := range respostas {
		expect(t, r, 401)
		if string(r.Body) != string(rErrada.Body) {
			t.Fatalf("login %d com e-mail inexistente: %s; com senha errada: %s", i, r.Body, rErrada.Body)
		}
		soma += durs[i]
	}
	if media := soma / n; media < dErrada/20 || media > dErrada*20 {
		t.Fatalf("tempo do e-mail inexistente (média %v) muito longe do da senha errada (%v): um deles não passou pelo hash", media, dErrada)
	}
}

// SEG-27: o login do contador com e-mail inexistente chega mesmo ao Argon2id (compara a senha com o hash falso). Com a única vaga
// do Argon2id presa, o login espera por ela e devolve o erro do contexto (context.DeadlineExceeded), e não o 401: um «se não existe,
// devolve 401» antes do ConfereSenha passaria no teste de mesmo erro e tempo largo do SEG-26 e reabriria o vazamento de quais e-mails
// têm conta. O mesmo vale para e-mail existente com senha errada. Solta a vaga e os dois voltam o 401 de sempre.
func TestContabilidadeLoginChegaAoArgon2(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Contab Argon2")
	email := emailContador("argon2")
	token := ctConvite(t, h, c, "Contadora Argon2", email, nil)
	aceitarConvite(t, h, token, senhaContador, true)

	iam.HashFalso() // calcula antes de segurar a vaga
	anterior := iam.LimiteArgon2()
	iam.LimitarArgon2(1)
	t.Cleanup(func() { iam.LimitarArgon2(anterior) })
	svc := h.app.Contabilidade
	for _, caso := range []struct{ nome, email string }{
		{"e-mail inexistente", emailContador("argon2-inexistente")},
		{"e-mail existente, senha errada", email},
	} {
		t.Run(caso.nome, func(t *testing.T) {
			in := contabilidade.ContadorLoginInput{Email: caso.email, Senha: "senha-errada-123"}
			libera, err := iam.VagaArgon2(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			defer libera() // se o teste abortar com a vaga presa
			ctx, cancela := context.WithTimeout(context.Background(), 200*time.Millisecond)
			defer cancela()
			if _, err := svc.Login(ctx, in); !errors.Is(err, context.DeadlineExceeded) {
				t.Fatalf("com a vaga do Argon2id presa o login devia esperar por ela e devolver o erro do contexto; veio: %v", err)
			}
			libera()
			_, err = svc.Login(context.Background(), in)
			var ae *apperr.Error
			if !errors.As(err, &ae) || ae.Kind != apperr.KindUnauthorized {
				t.Fatalf("com a vaga solta o login devia voltar o 401 de sempre; veio: %v", err)
			}
		})
	}
}

// SEG-28: o portal do contador trava por e-mail + IP, como o login da empresa. Quem erra a senha de um e-mail conhecido (o do
// convite) bloqueia só o IP dele; o contador, de outro IP, entra normalmente e o acerto zera. Só a senha errada conta para o teto do
// e-mail inteiro (10 × 4), que ainda trava a conta quando as falhas vêm de IPs diferentes. O aceite do convite usa o mesmo limite.
func TestContabilidadeLoginTravaPorEmailEIP(t *testing.T) {
	h := setupCfg(t, func(c *config.Config) { c.TrustedProxies = "127.0.0.0/8" })
	c, _ := h.empresa("Contab Trava Par")
	email := emailContador("travapar")
	token := ctConvite(t, h, c, "Contadora Trava", email, nil)
	aceitarConvite(t, h, token, senhaContador, true)
	tenta := func(ip, senha string) resp {
		return requisicaoJSON(t, h, "POST", "/v1/contador/login", fmt.Sprintf(`{"email":%q,"senha":%q}`, email, senha), map[string]string{"X-Forwarded-For": ip})
	}

	// o atacante gasta o limite do IP dele e fica barrado, com Retry-After
	for i := 0; i < 10; i++ {
		expect(t, tenta("198.51.100.10", "errada-123"), 401)
	}
	r := tenta("198.51.100.10", "errada-123")
	expect(t, r, 429)
	if r.Header.Get("Retry-After") == "" {
		t.Fatal("o 429 do portal do contador deve trazer Retry-After")
	}
	// o contador, de outro IP, entra (a senha certa passa para a 2FA) e o acerto zera
	expect(t, tenta("203.0.113.5", senhaContador), 200)

	// falhas de IPs diferentes (nenhum chega a 10) somam no teto do e-mail inteiro (40), e aí nem a senha certa entra
	for i := 0; i < 40; i++ {
		expect(t, tenta(fmt.Sprintf("192.0.2.%d", 1+i/5), "errada-123"), 401)
	}
	expect(t, tenta("203.0.113.77", senhaContador), 429)
}
