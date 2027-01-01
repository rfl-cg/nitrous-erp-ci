package app_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// SES-01: aparelhos e sessões ativas.

const uaChromeAndroid = "Mozilla/5.0 (Linux; Android 14; Pixel 8) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/126.0.0.0 Mobile Safari/537.36"

// entrarComAparelho entra como o navegador de ua (o cliente de teste não manda User-Agent de navegador).
func entrarComAparelho(t *testing.T, h *harness, email, senha, ua string) sessaoWeb {
	t.Helper()
	b, _ := json.Marshal(map[string]any{"email": email, "senha": senha})
	req, _ := http.NewRequest("POST", h.srv.URL+"/v1/auth/login?modo=token", bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", ua)
	r := h.anon().send(req)
	expect(t, r, 200)
	return sessaoWeb{&client{h: h, token: r.M()["access_token"].(string)}, r.M()["refresh_token"].(string)}
}

// semSessaoDoCadastro revoga a sessão que o cadastro da empresa abriu (h.empresa devolve só o acesso curto dela): os testes de lista e de
// contagem partem das sessões que eles mesmos abrem, como «entrar no celular e no computador».
func semSessaoDoCadastro(t *testing.T, h *harness, email string) {
	t.Helper()
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE refresh_tokens SET revoked_at = now() WHERE revoked_at IS NULL AND user_id IN (SELECT id FROM users WHERE lower(email) = $1)`, strings.ToLower(email)); err != nil {
		t.Fatal(err)
	}
}

type sessaoItem struct {
	ID          string `json:"id"`
	Aparelho    string `json:"aparelho"`
	Rede        string `json:"rede"`
	UltimoUsoEm string `json:"ultimo_uso_em"`
	Atual       bool   `json:"atual"`
}

func listarSessoes(t *testing.T, c *client, path string) []sessaoItem {
	t.Helper()
	r := c.do("GET", path, nil)
	expect(t, r, 200)
	var out struct{ Itens []sessaoItem }
	r.JSON(&out)
	return out.Itens
}

func TestSessoesListaEncerraEAuditoria(t *testing.T) {
	h := setup(t)
	_, email := h.empresa("Sessoes Lista")
	semSessaoDoCadastro(t, h, email)
	a := entrarComAparelho(t, h, email, "senha-forte-123", uaChromeAndroid)
	b := entrarComAparelho(t, h, email, "senha-forte-123", "Mozilla/5.0 (Windows NT 10.0) Chrome/126.0 Safari/537.36")

	lista := listarSessoes(t, a.client, "/v1/eu/sessoes")
	if len(lista) != 2 {
		t.Fatalf("sessões: %+v", lista)
	}
	var atual, outra sessaoItem
	for _, s := range lista {
		if s.Atual {
			atual = s
		} else {
			outra = s
		}
	}
	if atual.Aparelho != "Chrome em Android" || outra.Aparelho != "Chrome em Windows" {
		t.Fatalf("rótulos: %+v", lista)
	}
	if atual.Rede == "" || strings.Count(atual.Rede, "*") < 2 {
		t.Fatalf("a rede deve vir mascarada: %q", atual.Rede)
	}
	// nada do User-Agent bruto nem do token no banco
	if n := contar(t, h, `SELECT count(*) FROM refresh_tokens WHERE aparelho LIKE '%Mozilla%' OR ip_rede ~ '^[0-9]+\.[0-9]+\.[0-9]+\.[0-9]+$'`); n != 0 {
		t.Fatalf("User-Agent ou IP inteiro guardado: %d", n)
	}

	// a renovação mantém uma sessão só por aparelho e atualiza o último uso
	expect(t, b.renovar(), 200)
	if l := listarSessoes(t, a.client, "/v1/eu/sessoes"); len(l) != 2 {
		t.Fatalf("a renovação não pode duplicar a sessão: %+v", l)
	}

	// encerrar a outra: o refresh dela morre, a atual segue
	expect(t, a.do("DELETE", "/v1/eu/sessoes/"+outra.ID, nil), 200)
	if st := statusRefresh(h, b.refresh); st != 401 {
		t.Fatalf("refresh da sessão encerrada: %d", st)
	}
	expect(t, b.do("GET", "/v1/eu/sessoes", nil), 401) // o acesso curto já emitido também cai na hora (PEN01-F01)
	if l := listarSessoes(t, a.client, "/v1/eu/sessoes"); len(l) != 1 || !l[0].Atual {
		t.Fatalf("depois de encerrar: %+v", l)
	}
	expect(t, a.do("DELETE", "/v1/eu/sessoes/"+outra.ID, nil), 404) // já encerrada
	if n := contar(t, h, `SELECT count(*) FROM audit_log a JOIN users u ON u.id = a.entidade_id WHERE lower(u.email) = $1 AND a.entidade = 'sessao' AND a.acao = 'sessao_encerrada'`, strings.ToLower(email)); n != 1 {
		t.Fatalf("auditoria sessao_encerrada: %d", n)
	}

	// encerrar a atual: o refresh dela morre e a resposta avisa que era a atual
	r := a.do("DELETE", "/v1/eu/sessoes/"+atual.ID, nil)
	expect(t, r, 200)
	if r.M()["atual"] != true {
		t.Fatalf("era a sessão atual: %s", r.Body)
	}
	if st := statusRefresh(h, a.refresh); st != 401 {
		t.Fatalf("refresh da atual: %d", st)
	}
}

func TestSessoesEncerrarOutras(t *testing.T) {
	h := setup(t)
	_, email := h.empresa("Sessoes Outras")
	semSessaoDoCadastro(t, h, email)
	a := entrar(t, h, email, "senha-forte-123")
	b := entrar(t, h, email, "senha-forte-123")
	c := entrar(t, h, email, "senha-forte-123")

	r := a.do("POST", "/v1/eu/sessoes/encerrar-outras", nil)
	expect(t, r, 200)
	if r.M()["encerradas"] != float64(2) {
		t.Fatalf("encerradas: %s", r.Body)
	}
	if statusRefresh(h, b.refresh) != 401 || statusRefresh(h, c.refresh) != 401 {
		t.Fatal("as outras sessões ainda renovam")
	}
	expect(t, b.do("GET", "/v1/eu/sessoes", nil), 401) // e o acesso curto delas cai na hora
	expect(t, c.do("GET", "/v1/eu/sessoes", nil), 401)
	if l := listarSessoes(t, a.client, "/v1/eu/sessoes"); len(l) != 1 || !l[0].Atual {
		t.Fatalf("sobrou: %+v", l)
	}
	expect(t, a.renovar(), 200)
	if n := contar(t, h, `SELECT count(*) FROM audit_log a JOIN users u ON u.id = a.entidade_id WHERE lower(u.email) = $1 AND a.acao = 'sessoes_encerradas'`, strings.ToLower(email)); n != 1 {
		t.Fatalf("auditoria sessoes_encerradas: %d", n)
	}
	// sem outras: não registra de novo
	expect(t, a.do("POST", "/v1/eu/sessoes/encerrar-outras", nil), 200)
}

func TestSessoesIsolamentoEntreUsuariosEEmpresas(t *testing.T) {
	h := setup(t)
	adm, emailA := h.empresa("Sessoes Iso A")
	sa := entrar(t, h, emailA, "senha-forte-123")
	outro := usuarioComLojas(t, h, adm, "Colega Iso", []string{"cadastros.clientes.ver"}, []string{lojaDe(t, adm)})
	admB, emailB := h.empresa("Sessoes Iso B")
	sb := entrar(t, h, emailB, "senha-forte-123")

	// cada pessoa só enxerga as próprias
	minhaA := listarSessoes(t, sa.client, "/v1/eu/sessoes")
	colega := listarSessoes(t, outro, "/v1/eu/sessoes")
	deB := listarSessoes(t, sb.client, "/v1/eu/sessoes")
	vistos := map[string]bool{}
	for _, l := range [][]sessaoItem{minhaA, colega, deB} {
		for _, s := range l {
			if vistos[s.ID] {
				t.Fatalf("sessão %s apareceu para duas pessoas", s.ID)
			}
			vistos[s.ID] = true
		}
	}
	// o colega não derruba a sessão do administrador, nem o administrador de outra empresa a da primeira
	expect(t, outro.do("DELETE", "/v1/eu/sessoes/"+minhaA[0].ID, nil), 404)
	expect(t, sb.do("DELETE", "/v1/eu/sessoes/"+minhaA[0].ID, nil), 404)
	if statusRefresh(h, sa.refresh) != 200 {
		t.Fatal("a sessão alheia foi derrubada")
	}

	// gestor de outra empresa: o usuário não existe lá (404, nunca os dados)
	var meA map[string]any
	adm.do("GET", "/v1/auth/me", nil).JSON(&meA)
	expect(t, admB.do("GET", "/v1/usuarios/"+meA["user_id"].(string)+"/sessoes", nil), 404)

	// o nitrous_sys continua só com SELECT/INSERT na tabela e UPDATE de revoked_at, rotated_at e reuse_count: as colunas novas não ganham escrita
	if n := contar(t, h, `SELECT count(*) FROM information_schema.column_privileges WHERE table_name = 'refresh_tokens' AND grantee = 'nitrous_sys' AND privilege_type = 'UPDATE' AND column_name IN ('aparelho','ip_rede','ultimo_uso_em')`); n != 0 {
		t.Fatalf("nitrous_sys atualiza as colunas novas: %d", n)
	}
}

func TestSessoesDeOutroExigePermissaoMotivoEAudita(t *testing.T) {
	h := setup(t)
	adm, _ := h.empresa("Sessoes Gestor")
	loja := lojaDe(t, adm)
	alvoEmail := ""
	alvo := usuarioComLojas(t, h, adm, "Alvo Sessoes", []string{"cadastros.clientes.ver"}, []string{loja})
	var meAlvo map[string]any
	alvo.do("GET", "/v1/auth/me", nil).JSON(&meAlvo)
	alvoID := meAlvo["user_id"].(string)
	alvoEmail, _ = meAlvo["email"].(string)
	gestorSem := usuarioComLojas(t, h, adm, "Gestor Sem Sessoes", []string{"cadastros.clientes.ver", "config.grupos"}, []string{loja})
	gestor := usuarioComLojas(t, h, adm, "Gestor Com Sessoes", []string{"cadastros.clientes.ver", "usuarios.sessoes"}, []string{loja})

	// sem a permissão: 403, mesmo com config.grupos
	expect(t, gestorSem.do("GET", "/v1/usuarios/"+alvoID+"/sessoes", nil), 403)
	expect(t, alvo.do("GET", "/v1/usuarios/"+alvoID+"/sessoes", nil), 403)

	// o grupo do alvo tem menos poder: o gestor com a permissão vê as sessões do alvo
	l := listarSessoes(t, gestor, "/v1/usuarios/"+alvoID+"/sessoes")
	if len(l) < 1 {
		t.Fatalf("sessões do alvo: %+v", l)
	}
	for _, s := range l {
		if s.Atual {
			t.Fatalf("a sessão do gestor não é a do alvo: %+v", s)
		}
	}
	enc := "/v1/usuarios/" + alvoID + "/sessoes/" + l[0].ID + "/encerrar"
	expect(t, gestorSem.do("POST", enc, map[string]any{"motivo": "aparelho perdido"}), 403)
	expect(t, gestor.do("POST", enc, map[string]any{}), 422) // sem motivo
	expect(t, gestor.do("POST", enc, map[string]any{"motivo": "ab"}), 422)
	expect(t, gestor.do("POST", enc, map[string]any{"motivo": "aparelho perdido"}), 204)
	expect(t, gestor.do("POST", enc, map[string]any{"motivo": "aparelho perdido"}), 404)
	if len(listarSessoes(t, gestor, "/v1/usuarios/"+alvoID+"/sessoes")) != 0 {
		t.Fatal("a sessão do alvo continua aberta")
	}
	if n := contar(t, h, `SELECT count(*) FROM audit_log WHERE entidade = 'sessao' AND acao = 'sessao_encerrada' AND dados->>'motivo' = 'aparelho perdido' AND dados->>'por' LIKE 'gestor %'`); n != 1 {
		t.Fatalf("auditoria com motivo: %d (alvo %s)", n, alvoEmail)
	}
	// o gestor não usa este caminho para si mesmo
	var meG map[string]any
	gestor.do("GET", "/v1/auth/me", nil).JSON(&meG)
	expect(t, gestor.do("GET", "/v1/usuarios/"+meG["user_id"].(string)+"/sessoes", nil), 409)
	// quem tem poder maior não é alcançado por quem tem menos: o administrador ("*") está fora do alcance do gestor
	var meAdm map[string]any
	adm.do("GET", "/v1/auth/me", nil).JSON(&meAdm)
	expect(t, gestor.do("GET", "/v1/usuarios/"+meAdm["user_id"].(string)+"/sessoes", nil), 403)
}

func TestSessoesMCPSoLeitura(t *testing.T) {
	h := setup(t)
	adm, _ := h.empresa("Sessoes MCP")
	sess := h.sessaoMCP(t, adm, "mcp:read")
	tools, err := sess.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	achou := false
	for _, tl := range tools.Tools {
		if tl.Name == "listar_minhas_sessoes" {
			achou = true
			if tl.Annotations == nil || !tl.Annotations.ReadOnlyHint {
				t.Fatal("listar_minhas_sessoes deve ser só leitura")
			}
		}
		if strings.Contains(tl.Name, "sessao") && tl.Name != "listar_minhas_sessoes" {
			t.Fatalf("agente não encerra sessão: %s", tl.Name)
		}
	}
	if !achou {
		t.Fatal("listar_minhas_sessoes não está nas ferramentas")
	}
	res, err := sess.CallTool(context.Background(), &mcp.CallToolParams{Name: "listar_minhas_sessoes", Arguments: map[string]any{}})
	if err != nil || res.IsError {
		t.Fatalf("MCP listar: %v %v", textoMCP(res), err)
	}
}
