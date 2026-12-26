package app_test

// Testes da revisão independente do CF-02: cada um reproduz um achado e garante a correção.

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func lojaGestao(t *testing.T, c *client, id string) map[string]any {
	t.Helper()
	var lojas []map[string]any
	c.do("GET", "/v1/lojas/gestao", nil).JSON(&lojas)
	for _, l := range lojas {
		if l["id"] == id {
			return l
		}
	}
	t.Fatalf("loja %s fora da gestão: %v", id, lojas)
	return nil
}

// Achado: renomear pelo MCP (sem mandar o CNPJ) apaga o CNPJ da loja.
func TestRevCF02RenomearPeloMCPApagaCNPJ(t *testing.T) {
	h := setup(t)
	a, _ := h.empresa("RevCF02 MCP")
	r := a.do("POST", "/v1/lojas", map[string]any{"nome": "Filial", "cnpj": "11222333000181"})
	expect(t, r, 201)
	filial := r.M()["id"].(string)
	sess := h.sessaoMCP(t, a, "mcp:read", "mcp:write")
	res, err := sess.CallTool(context.Background(), &mcp.CallToolParams{Name: "atualizar_loja", Arguments: map[string]any{"id": filial, "nome": "Filial Centro"}})
	if err != nil || res.IsError {
		t.Fatalf("MCP: %v %v", textoMCP(res), err)
	}
	if cnpj := lojaGestao(t, a, filial)["cnpj"]; cnpj != "11222333000181" {
		t.Errorf("renomear apagou o CNPJ: veio %q", cnpj)
	}
}

// Achado: inativar a loja atual da própria sessão é recusado; a sessão de outro usuário (ou antiga) que
// continua na loja inativa não grava nela: 409 claro até trocar de loja.
func TestRevCF02SessaoNaLojaInativa(t *testing.T) {
	h := setup(t)
	a, email := h.empresa("RevCF02 Sessao")
	atual := a.do("GET", "/v1/auth/me", nil).M()["loja_atual"].(map[string]any)["id"].(string)
	b := montarFin(t, a)
	r := a.do("POST", "/v1/lojas", map[string]any{"nome": "Outra"})
	expect(t, r, 201)
	outra := r.M()["id"].(string)

	// a própria loja da sessão: 409
	r = a.do("PUT", "/v1/lojas/"+atual, map[string]any{"nome": "Matriz", "ativo": false})
	expect(t, r, 409)
	if !strings.Contains(string(r.Body), "Troque de loja") {
		t.Errorf("mensagem sem orientação: %s", r.Body)
	}

	// outra sessão do mesmo usuário, já na outra loja, inativa a loja da primeira sessão
	l := h.anon().do("POST", "/v1/auth/login?modo=token", map[string]any{"email": email, "senha": "senha-forte-123"})
	expect(t, l, 200)
	t2 := h.anon().do("POST", "/v1/auth/refresh?modo=token", map[string]any{"refresh_token": l.M()["refresh_token"], "loja_id": outra})
	expect(t, t2, 200)
	c := &client{h: h, token: t2.M()["access_token"].(string)}
	expect(t, c.do("PUT", "/v1/lojas/"+atual, map[string]any{"nome": "Matriz", "ativo": false}), 200)

	// a sessão antiga não grava na loja inativa, mas ainda lê o /me e troca de loja
	r = a.do("POST", "/v1/financeiro/contas-a-pagar", b.pagar(nil))
	expect(t, r, 409)
	if !strings.Contains(string(r.Body), "troque de loja") {
		t.Errorf("mensagem sem orientação: %s", r.Body)
	}
	expect(t, a.do("GET", "/v1/auth/me", nil), 200)
	var n int
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM lancamentos WHERE loja_id=$1`, atual).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Errorf("%d lançamento(s) gravados na loja inativa", n)
	}
	// quem está na outra loja não é barrado pela guarda (o lançamento só falha por regra de conta, não por 409)
	if r := c.do("POST", "/v1/financeiro/contas-a-pagar", b.pagar(nil)); r.Status == 409 {
		t.Errorf("sessão na loja ativa barrada: %s", r.Body)
	}
}

// Achado: S-04 ainda deixa conceder ao usuário só uma loja inativa; ele fica sem conseguir entrar.
func TestRevCF02UsuarioSoComLojaInativa(t *testing.T) {
	h := setup(t)
	a, _ := h.empresa("RevCF02 S04")
	r := a.do("POST", "/v1/lojas", map[string]any{"nome": "Filial"})
	expect(t, r, 201)
	filial := r.M()["id"].(string)
	expect(t, a.do("PUT", "/v1/lojas/"+filial, map[string]any{"nome": "Filial", "ativo": false}), 200)
	g := a.do("POST", "/v1/grupos-acesso", map[string]any{"nome": "Rev S04", "permissoes": []string{"vendas.vendas.ver"}})
	expect(t, g, 201)
	email := fmt.Sprintf("revs04%d@nitrous.test", seq.Add(1))
	r = a.do("POST", "/v1/funcionarios", map[string]any{"nome": "Usuário Rev", "email": email, "lojas": []string{filial},
		"horario": map[string]any{"entrada": "00:00", "inicio_almoco": "12:00", "fim_almoco": "12:00", "saida": "23:59", "dias": []int{0, 1, 2, 3, 4, 5, 6}},
		"acesso":  map[string]any{"permitir": true, "grupo_id": g.M()["id"].(string), "senha": "senha-do-grupo-123"}})
	if r.Status == 201 {
		l := h.anon().do("POST", "/v1/auth/login", map[string]any{"email": email, "senha": "senha-do-grupo-123"})
		t.Errorf("cadastro aceitou usuário só com loja inativa (201); login dele: %d %s", l.Status, l.Body)
	}
}

// Achado: renomear pelo HTTP sem mandar o CNPJ também mantém o CNPJ; CNPJ vazio explícito apaga.
func TestRevCF02RenomearPeloHTTPMantemCNPJ(t *testing.T) {
	h := setup(t)
	a, _ := h.empresa("RevCF02 HTTP")
	r := a.do("POST", "/v1/lojas", map[string]any{"nome": "Filial", "cnpj": "11222333000181"})
	expect(t, r, 201)
	filial := r.M()["id"].(string)
	expect(t, a.do("PUT", "/v1/lojas/"+filial, map[string]any{"nome": "Filial Centro"}), 200)
	if l := lojaGestao(t, a, filial); l["cnpj"] != "11222333000181" || l["nome"] != "Filial Centro" {
		t.Errorf("renomear mudou o CNPJ: %v", l)
	}
	expect(t, a.do("PUT", "/v1/lojas/"+filial, map[string]any{"nome": "Filial Centro", "cnpj": ""}), 200)
	if cnpj, _ := lojaGestao(t, a, filial)["cnpj"].(string); cnpj != "" {
		t.Errorf("CNPJ vazio explícito deveria apagar: %q", cnpj)
	}
}

// Concorrência: duas inativações ao mesmo tempo não podem zerar as lojas ativas.
func TestRevCF02InativacoesConcorrentes(t *testing.T) {
	h := setup(t)
	for i := 0; i < 5; i++ {
		a, _ := h.empresa(fmt.Sprintf("RevCF02 Conc %d", i))
		atual := a.do("GET", "/v1/auth/me", nil).M()["loja_atual"].(map[string]any)["id"].(string)
		r := a.do("POST", "/v1/lojas", map[string]any{"nome": "Outra"})
		expect(t, r, 201)
		outra := r.M()["id"].(string)
		var wg sync.WaitGroup
		st := make([]int, 2)
		for j, id := range []string{atual, outra} {
			wg.Add(1)
			go func() {
				defer wg.Done()
				st[j] = a.do("PUT", "/v1/lojas/"+id, map[string]any{"nome": "Loja", "ativo": false}).Status
			}()
		}
		wg.Wait()
		var n int
		if err := h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM lojas WHERE ativo AND id = ANY($1::uuid[])`, []string{atual, outra}).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n != 1 {
			t.Fatalf("rodada %d: %d lojas ativas (status %v)", i, n, st)
		}
	}
}

// SEG-10: com a loja atual inativada por outro usuário, trocar a própria senha e autorizar um aplicativo MCP
// não levam mais 409 (usam outra loja ativa); as demais gravações seguem barradas.
func TestLojaInativaMinhaSenhaEConsentimento(t *testing.T) {
	h := setup(t)
	a, email := h.empresa("Seg10 Loja Inativa")
	atual := lojaDe(t, a)
	r := a.do("POST", "/v1/lojas", map[string]any{"nome": "Outra"})
	expect(t, r, 201)
	outra := r.M()["id"].(string)
	l := h.anon().do("POST", "/v1/auth/login?modo=token", map[string]any{"email": email, "senha": "senha-forte-123"})
	expect(t, l, 200)
	t2 := h.anon().do("POST", "/v1/auth/refresh?modo=token", map[string]any{"refresh_token": l.M()["refresh_token"], "loja_id": outra})
	expect(t, t2, 200)
	c := &client{h: h, token: t2.M()["access_token"].(string)}
	expect(t, c.do("PUT", "/v1/lojas/"+atual, map[string]any{"nome": "Matriz", "ativo": false}), 200)

	// a guarda segue valendo para as outras gravações
	expect(t, a.do("POST", "/v1/lojas", map[string]any{"nome": "Terceira"}), 409)

	// consentimento mandando a loja inativada: cai numa loja ativa permitida
	p := oauthPedido(t, a)
	expect(t, a.do("POST", "/v1/oauth/consentimento", map[string]any{"pedido": p, "loja_id": atual, "permitir": true}), 200)
	var lojaConcessao string
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT loja_id::text FROM oauth_concessoes ORDER BY id DESC LIMIT 1`).Scan(&lojaConcessao); err != nil {
		t.Fatal(err)
	}
	if lojaConcessao != outra {
		t.Errorf("concessão na loja %s; esperava a ativa %s", lojaConcessao, outra)
	}

	// trocar a senha (a gravação não é na loja)
	expect(t, a.do("POST", "/v1/auth/minha-senha", map[string]any{"senha_atual": "senha-forte-123", "senha_nova": "senha-nova-456"}), 204)
}

// SEG-10 (revisão): o desvio do consentimento só vale para loja inativa do próprio usuário; loja ativa que ele não tem
// e loja de outra empresa seguem recusadas.
func TestConsentimentoLojaNegativas(t *testing.T) {
	h := setup(t)
	a, _ := h.empresa("Seg10 Neg A")
	b, _ := h.empresa("Seg10 Neg B")
	lojaB := lojaDe(t, b)
	r := a.do("POST", "/v1/lojas", map[string]any{"nome": "Sem acesso"})
	expect(t, r, 201)
	semAcesso := r.M()["id"].(string)
	if _, err := h.db.Sys.Exec(context.Background(), `DELETE FROM user_lojas WHERE loja_id=$1`, semAcesso); err != nil {
		t.Fatal(err)
	}
	for nome, loja := range map[string]string{"ativa sem acesso": semAcesso, "de outra empresa": lojaB} {
		r := a.do("POST", "/v1/oauth/consentimento", map[string]any{"pedido": oauthPedido(t, a), "loja_id": loja, "permitir": true})
		if r.Status != 403 && r.Status != 401 {
			t.Errorf("loja %s: esperava 403/401, veio %d %s", nome, r.Status, r.Body)
		}
	}
	// loja do próprio usuário inativa, mas ele não tem outra ativa: recusa
	atual := lojaDe(t, a)
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE lojas SET ativo=false WHERE tenant_id=(SELECT tenant_id FROM lojas WHERE id=$1) AND id<>$2`, atual, semAcesso); err != nil {
		t.Fatal(err)
	}
	r = a.do("POST", "/v1/oauth/consentimento", map[string]any{"pedido": oauthPedido(t, a), "loja_id": atual, "permitir": true})
	if r.Status != 403 {
		t.Errorf("sem loja ativa permitida: esperava 403, veio %d %s", r.Status, r.Body)
	}
}
