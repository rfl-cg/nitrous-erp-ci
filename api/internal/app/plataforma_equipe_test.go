package app_test

import (
	"context"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"nitrous/api/internal/platform/config"
	"nitrous/api/internal/platform/db/dbtest"
	"nitrous/api/internal/platform/mail"
)

// CD-44: equipe do console.

const (
	motivoDaEquipe  = "Ajuda no atendimento dos clientes"
	recusaDoConsole = "Recurso não encontrado" // o 404 do portão; um registro que não existe diz o nome dele
)

func setupEquipe(t *testing.T, ligada bool) (*harness, *client) {
	t.Helper()
	h := setupCfg(t, func(c *config.Config) { consoleCfg(c); c.Console.Equipe = ligada })
	if _, err := h.db.Sys.Exec(context.Background(), `TRUNCATE plataforma_auditoria, plataforma_sessoes, plataforma_metricas, plataforma_equipe`); err != nil {
		t.Fatal(err)
	}
	return h, donoComDuasEtapas(t, h)
}

// pessoaDaEmpresa cria um usuário do ERP na empresa de admin, no grupo Administração, e devolve o cliente logado e o e-mail.
func pessoaDaEmpresa(t *testing.T, h *harness, admin *client, grupo string) (*client, string) {
	t.Helper()
	c, _ := usuarioNoGrupo(t, h, admin, grupo, []string{"config.usuarios.ver", "config.chaves_api"})
	var me struct {
		Email string `json:"email"`
		User  struct {
			Email string `json:"email"`
		} `json:"user"`
		Usuario struct {
			Email string `json:"email"`
		} `json:"usuario"`
	}
	c.do("GET", "/v1/auth/me", nil).JSON(&me)
	email := me.Email + me.User.Email + me.Usuario.Email
	if email == "" {
		t.Fatalf("sem e-mail em /auth/me")
	}
	return c, email
}

// incluirNaBase põe a pessoa na equipe sem passar pela API (para os estados que a API recusa, como a conta de outra empresa).
func incluirNaBase(t *testing.T, h *harness, email, papel string) {
	t.Helper()
	if _, err := h.db.Sys.Exec(context.Background(), `INSERT INTO plataforma_equipe (id, user_id, papel, incluido_por, incluido_em)
		SELECT gen_random_uuid(), id, $2, id, now() FROM users WHERE email = $1`, email, papel); err != nil {
		t.Fatal(err)
	}
}

func trocarPapelNaBase(t *testing.T, h *harness, papel string) {
	t.Helper()
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE plataforma_equipe SET papel = $1`, papel); err != nil {
		t.Fatal(err)
	}
}

// O que cada papel alcança, escrito de novo aqui de propósito: mudar equipe_acesso.go sem mudar esta lista reprova.
var alcanceEsperado = map[string][]string{
	"suporte": {"plataforma-eu", "plataforma-empresas", "plataforma-empresa", "plataforma-notas", "plataforma-notas-criar",
		"plataforma-clientes-saude", "plataforma-clientes-contatos", "plataforma-clientes-contato-registrar", "plataforma-implantacao",
		"plataforma-ideias", "plataforma-ideia"},
	"financeiro": {"plataforma-eu", "plataforma-empresas", "plataforma-planos", "plataforma-servicos", "plataforma-cupons",
		"plataforma-cupons-resumo", "plataforma-cupom-usos", "plataforma-custos"},
	"leitura": {"plataforma-eu", "plataforma-visao-geral", "plataforma-uso", "plataforma-funil", "plataforma-vps", "plataforma-banco",
		"plataforma-filas", "plataforma-integracoes", "plataforma-status"},
}

// respostasDoConsole chama todas as rotas autenticadas do console como o cliente e devolve status e corpo por operação.
// {id} de empresa recebe uma empresa que existe: com id inventado a rota liberada responderia o mesmo 404 do portão.
func respostasDoConsole(t *testing.T, h *harness, c *client) (status map[string]int, corpo map[string]string) {
	t.Helper()
	doc := h.app.API.OpenAPI()
	status, corpo = map[string]int{}, map[string]string{}
	var empresa string
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT tenant_id::text FROM users WHERE email = $1`, emailDono).Scan(&empresa); err != nil {
		t.Fatal(err)
	}
	for _, r := range rotasComSeguranca(doc) {
		// as três do WhatsApp da plataforma são do host do ERP, fora deste portão
		if !strings.HasPrefix(r.caminho, "/plataforma") || strings.HasPrefix(r.id, "whatsapp-plataforma-") {
			continue
		}
		req := requisicaoDaRota(h, doc, r.metodo, r.caminho, r.op, c.token)
		for _, base := range []string{"/empresas/", "/clientes/"} {
			if strings.HasPrefix(r.caminho, "/plataforma"+base+"{id}") {
				antes, depois, _ := strings.Cut(req.URL.Path, base)
				_, resto, _ := strings.Cut(depois, "/")
				req.URL.Path = strings.TrimSuffix(antes+base+empresa+"/"+resto, "/")
				req.URL.RawPath = ""
			}
		}
		res, err := h.srv.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(res.Body)
		res.Body.Close()
		status[r.id], corpo[r.id] = res.StatusCode, string(b)
	}
	if len(status) < 100 {
		t.Fatalf("só %d rotas do console chamadas", len(status))
	}
	return status, corpo
}

// Toda rota × três papéis × chave desligada e ligada: fora da lista do papel, a pessoa vê o mesmo que um estranho.
func TestPlataformaEquipeRotasPorPapel(t *testing.T) {
	for _, ligada := range []bool{false, true} {
		t.Run(map[bool]string{false: "desligada", true: "ligada"}[ligada], func(t *testing.T) {
			h, dono := setupEquipe(t, ligada)
			pessoa, email := pessoaDaEmpresa(t, h, dono, "Equipe Console")
			ligarDuasEtapas(t, h, pessoa)
			estranho, _ := h.empresa("Estranha Console")
			ref, _ := respostasDoConsole(t, h, estranho)
			for id, st := range ref {
				if st >= 200 && st < 300 {
					t.Fatalf("estranho com %d em %s", st, id)
				}
			}
			incluirNaBase(t, h, email, "suporte")
			for _, papel := range []string{"suporte", "financeiro", "leitura"} {
				trocarPapelNaBase(t, h, papel)
				status, corpo := respostasDoConsole(t, h, pessoa)
				for id, st := range status {
					if ligada && slices.Contains(alcanceEsperado[papel], id) {
						if strings.Contains(corpo[id], recusaDoConsole) || st == 401 || st == 403 || st >= 500 {
							t.Errorf("%s: %s deveria alcançar, deu %d %s", papel, id, st, corpo[id])
						}
						continue
					}
					if st != ref[id] {
						t.Errorf("%s: %s deu %d à pessoa e %d a um estranho: %s", papel, id, st, ref[id], corpo[id])
					}
				}
			}
		})
	}
}

func TestPlataformaEquipeCadastroEAcesso(t *testing.T) {
	h, dono := setupEquipe(t, true)
	memoria := h.app.Mail.(*mail.Memoria)
	pessoa, email := pessoaDaEmpresa(t, h, dono, "Ajudante Console")
	outro, emailOutro := h.empresa("Outra Empresa Console")

	entrada := func(email, papel string) map[string]any {
		return map[string]any{"email": email, "papel": papel, "motivo": motivoDaEquipe}
	}
	// conta de outra empresa e conta que não existe respondem igual; o dono não entra como equipe; motivo é obrigatório
	deOutra := dono.do("POST", "/v1/plataforma/equipe", entrada(emailOutro, "suporte"))
	expect(t, deOutra, 422)
	semConta := dono.do("POST", "/v1/plataforma/equipe", entrada("ninguem@nitrous.test", "suporte"))
	expect(t, semConta, 422)
	if !strings.Contains(string(deOutra.Body), "na sua empresa") || !strings.Contains(string(semConta.Body), "na sua empresa") {
		t.Fatalf("mensagens: %s / %s", deOutra.Body, semConta.Body)
	}
	expect(t, dono.do("POST", "/v1/plataforma/equipe", entrada(emailDono, "suporte")), 422)
	expect(t, dono.do("POST", "/v1/plataforma/equipe", map[string]any{"email": email, "papel": "suporte", "motivo": "curto"}), 422)

	enviados := len(memoria.Todas())
	r := dono.do("POST", "/v1/plataforma/equipe", entrada("  "+strings.ToUpper(email)+" ", "suporte"))
	expect(t, r, 201)
	var equipe struct {
		Liberada bool `json:"liberada"`
		Pessoas  []struct {
			ID, Email, Papel string
			ContaValida      bool `json:"conta_valida"`
			DuasEtapas       bool `json:"duas_etapas"`
		} `json:"pessoas"`
	}
	r.JSON(&equipe)
	if !equipe.Liberada || len(equipe.Pessoas) != 1 || equipe.Pessoas[0].Email != email || !equipe.Pessoas[0].ContaValida || equipe.Pessoas[0].DuasEtapas {
		t.Fatalf("equipe: %s", r.Body)
	}
	id := equipe.Pessoas[0].ID
	expect(t, dono.do("POST", "/v1/plataforma/equipe", entrada(email, "leitura")), 422) // já está
	for _, m := range memoria.Todas()[enviados:] {
		if m.Para == email {
			t.Fatalf("incluir não envia mensagem à pessoa: %s", m.Assunto)
		}
	}

	// sem a verificação em duas etapas: 403 na rota do papel; ligada, entra
	r = pessoa.do("GET", "/v1/plataforma/eu", nil)
	expect(t, r, 403)
	if !strings.Contains(string(r.Body), "duas-etapas-necessaria") {
		t.Fatalf("sem duas etapas: %s", r.Body)
	}
	ligarDuasEtapas(t, h, pessoa)
	enviados = len(memoria.Todas())
	r = pessoa.do("GET", "/v1/plataforma/eu", nil)
	expect(t, r, 200)
	var eu struct {
		Papel string
		Telas []string
	}
	r.JSON(&eu)
	if eu.Papel != "suporte" || !slices.Equal(eu.Telas, []string{"ideias", "empresas", "ficha", "saude", "implantacao"}) {
		t.Fatalf("eu: %s", r.Body)
	}
	dbtest.Esperar(t, func() bool {
		para := map[string]bool{}
		for _, m := range memoria.Todas()[enviados:] {
			if strings.Contains(m.Assunto, "console") || strings.Contains(m.Assunto, "Console") {
				para[m.Para] = true
			}
		}
		return para[email] && para[emailDono]
	}, 2*time.Second, func() string { return "o aviso de entrada vai para a pessoa e para o dono" })

	// o dono continua como sempre
	r = dono.do("GET", "/v1/plataforma/eu", nil)
	expect(t, r, 200)
	if r.M()["papel"] != "dono" || r.M()["telas"] != nil {
		t.Fatalf("eu do dono: %s", r.Body)
	}

	// a ação da pessoa fica na auditoria com a conta dela
	var empresa string
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT tenant_id FROM users WHERE email = $1`, emailOutro).Scan(&empresa); err != nil {
		t.Fatal(err)
	}
	expect(t, pessoa.do("POST", "/v1/plataforma/empresas/"+empresa+"/notas", map[string]any{"texto": "Ligou hoje", "motivo": motivoDaEquipe}), 201)
	expect(t, outro.do("POST", "/v1/plataforma/empresas/"+empresa+"/notas", map[string]any{"texto": "Ligou hoje", "motivo": motivoDaEquipe}), 404)
	var n int
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM plataforma_auditoria WHERE ator_email = $1 AND acao IN ('console.entrada', 'nota.criar', 'empresa.nota')`, email).Scan(&n); err != nil || n < 2 {
		t.Fatalf("auditoria da pessoa: %d %v", n, err)
	}

	// chave de API nunca entra, mesmo criada por quem é da equipe
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE plataforma_equipe SET papel = 'leitura'`); err != nil {
		t.Fatal(err)
	}
	r = pessoa.do("POST", "/v1/chaves-api", map[string]any{"nome": "Chave da equipe", "escopos": []string{"mcp:read"}})
	expect(t, r, 201)
	chave, _ := r.M()["chave"].(string)
	if chave == "" {
		t.Fatalf("resposta sem a chave: %s", r.Body)
	}
	if st := (&client{h: h, token: chave}).do("GET", "/v1/plataforma/eu", nil).Status; st != 401 && st != 404 {
		t.Fatalf("chave de API no console: %d", st)
	}

	// o papel novo vale na requisição seguinte
	expect(t, dono.do("PUT", "/v1/plataforma/equipe/"+id, map[string]any{"papel": "financeiro", "motivo": motivoDaEquipe}), 200)
	expect(t, pessoa.do("GET", "/v1/plataforma/clientes/saude", nil), 404)
	expect(t, pessoa.do("GET", "/v1/plataforma/planos", nil), 200)
	// só o dono mexe na equipe
	expect(t, pessoa.do("GET", "/v1/plataforma/equipe", nil), 404)
	expect(t, pessoa.do("PUT", "/v1/plataforma/equipe/"+id, map[string]any{"papel": "suporte", "motivo": motivoDaEquipe}), 404)
	expect(t, pessoa.do("POST", "/v1/plataforma/equipe/"+id+"/remover", map[string]any{"motivo": motivoDaEquipe}), 404)

	// removida: recusada na requisição seguinte
	expect(t, dono.do("POST", "/v1/plataforma/equipe/"+id+"/remover", map[string]any{"motivo": motivoDaEquipe}), 200)
	expect(t, pessoa.do("GET", "/v1/plataforma/eu", nil), 404)
	expect(t, dono.do("POST", "/v1/plataforma/equipe/"+id+"/remover", map[string]any{"motivo": motivoDaEquipe}), 404)

	// conta de outra empresa gravada direto no banco continua de fora
	ligarDuasEtapas(t, h, outro)
	incluirNaBase(t, h, emailOutro, "suporte")
	expect(t, outro.do("GET", "/v1/plataforma/eu", nil), http.StatusNotFound)
}
