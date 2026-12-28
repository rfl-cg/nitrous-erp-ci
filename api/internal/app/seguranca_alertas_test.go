package app_test

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/platform/config"
	"nitrous/api/internal/platform/mail"
	"nitrous/api/internal/seguranca"
)

// S-09: alertas de segurança. O sensor de login e o de rotas rodam no servidor de verdade; a entrega (sino e e-mail) passa
// pelo despachante (entregaTudo), como em produção.

type alertasPagina struct {
	Items []struct {
		ID         string         `json:"id"`
		Tipo       string         `json:"tipo"`
		Severidade string         `json:"severidade"`
		Titulo     string         `json:"titulo"`
		Texto      string         `json:"texto"`
		IP         string         `json:"ip"`
		Detalhe    map[string]any `json:"detalhe"`
	} `json:"items"`
	Total int `json:"total"`
}

func alertasSeg(t *testing.T, c *client, query string) alertasPagina {
	t.Helper()
	var p alertasPagina
	r := c.do("GET", "/v1/seguranca/alertas"+query, nil)
	expect(t, r, 200)
	r.JSON(&p)
	return p
}

func (p alertasPagina) conta(tipo string) int {
	n := 0
	for _, a := range p.Items {
		if a.Tipo == tipo {
			n++
		}
	}
	return n
}

func loginErrado(h *harness, email string) int {
	return h.anon().do("POST", "/v1/auth/login", map[string]any{"email": email, "senha": "senha-errada-999"}).Status
}

func emailsDeSeguranca(h *harness, para string) []mail.Msg {
	var out []mail.Msg
	for _, m := range h.app.Mail.(*mail.Memoria).Todas() {
		if m.Para == para && strings.Contains(m.Assunto, "Alerta de segurança") {
			out = append(out, m)
		}
	}
	return out
}

// Cria um grupo e um usuário nele (pela API, como a tela faz) e devolve o cliente logado.
func usuarioDoGrupo(t *testing.T, h *harness, adm *client, nome string, perms []string) (*client, string, string) {
	t.Helper()
	g := adm.do("POST", "/v1/grupos-acesso", map[string]any{"nome": "Grupo " + nome, "permissoes": perms})
	expect(t, g, 201)
	lojaID := adm.do("GET", "/v1/auth/me", nil).M()["loja_atual"].(map[string]any)["id"].(string)
	email := fmt.Sprintf("seg%d@nitrous.test", seq.Add(1))
	r := adm.do("POST", "/v1/funcionarios", map[string]any{"nome": nome, "email": email, "lojas": []string{lojaID},
		"horario": map[string]any{"entrada": "00:00", "inicio_almoco": "12:00", "fim_almoco": "12:00", "saida": "23:59", "dias": []int{0, 1, 2, 3, 4, 5, 6}},
		"acesso":  map[string]any{"permitir": true, "grupo_id": g.M()["id"].(string), "senha": "senha-do-grupo-123"}})
	expect(t, r, 201)
	l := h.anon().do("POST", "/v1/auth/login", map[string]any{"email": email, "senha": "senha-do-grupo-123"})
	expect(t, l, 200)
	return &client{h: h, token: l.M()["access_token"].(string)}, email, g.M()["id"].(string)
}

func TestSegurancaForcaBrutaAvisaUmaVezPorJanela(t *testing.T) {
	h := setup(t)
	a, email := h.empresa("Seg Bruta")
	for i := 1; i < seguranca.FalhasPorConta; i++ {
		if s := loginErrado(h, email); s != 401 {
			t.Fatalf("tentativa %d: %d", i, s)
		}
	}
	h.app.Sensor.Esperar()
	if p := alertasSeg(t, a, ""); p.Total != 0 {
		t.Fatalf("%d senhas erradas ainda não passam do limiar, mas já há alerta: %+v", seguranca.FalhasPorConta-1, p)
	}
	loginErrado(h, email) // a 5ª cruza o limiar
	h.app.Sensor.Esperar()
	p := alertasSeg(t, a, "")
	if p.conta(seguranca.LoginForcaBruta) != 1 || p.Total != 1 {
		t.Fatalf("esperava 1 alerta de força bruta: %+v", p)
	}
	// mais erros na mesma janela não repetem o aviso da conta; a 10ª dispara o da rede (outro fato)
	for i := seguranca.FalhasPorConta + 1; i <= seguranca.FalhasPorIP; i++ {
		loginErrado(h, email)
	}
	h.app.Sensor.Esperar()
	p = alertasSeg(t, a, "")
	if p.conta(seguranca.LoginForcaBruta) != 2 || p.Total != 2 {
		t.Fatalf("esperava 1 da conta + 1 da rede: %+v", p)
	}
	// a 11ª tentativa bate no limite de tentativas (429): um alerta de bloqueio, uma vez
	for range 3 {
		if s := loginErrado(h, email); s != 429 {
			t.Fatalf("esperava 429: %d", s)
		}
	}
	h.app.Sensor.Esperar()
	p = alertasSeg(t, a, "")
	if p.conta(seguranca.LoginBloqueado) != 1 || p.conta(seguranca.LoginForcaBruta) != 2 {
		t.Fatalf("esperava 1 bloqueio: %+v", p)
	}
	for _, it := range p.Items {
		if it.Severidade != "alta" || !strings.HasPrefix(it.IP, "127.0.") || strings.Contains(it.IP, "127.0.0.1") {
			t.Fatalf("o IP deve vir mascarado: %+v", it)
		}
	}

	// entrega: e-mail ao administrador e aviso crítico no sino, sem senha nem IP inteiro
	entregaTudo(t, h)
	ms := emailsDeSeguranca(h, email)
	if len(ms) != 3 {
		t.Fatalf("esperava 3 e-mails de alerta: %d", len(ms))
	}
	for _, m := range ms {
		if strings.Contains(m.Corpo, "senha-errada-999") || strings.Contains(m.Corpo, "senha-forte-123") || strings.Contains(m.Corpo, "127.0.0.1") || !strings.Contains(m.Corpo, "127.0.*.*") {
			t.Fatalf("e-mail com dado indevido ou sem a rede mascarada: %s", m.Corpo)
		}
	}
	n := notifs(t, a, "?categoria=sistema")
	if n.Total != 3 || n.Items[0].Aviso != "seguranca_alerta" || n.Items[0].Importancia != "critica" || n.Items[0].Link != "/configuracoes/seguranca" {
		t.Fatalf("sino: %+v", n)
	}
	// nada de segredo no banco: nem no alerta nem no evento
	for _, q := range []string{`SELECT count(*) FROM seguranca_alertas WHERE texto || detalhe::text || ip_mascarado ~* '(senha-|127\.0\.0\.1|token|bearer)'`,
		`SELECT count(*) FROM eventos WHERE tipo = 'seguranca.alerta' AND carga::text ~* '(senha-|127\.0\.0\.1|token|bearer)'`} {
		if c := contar(t, h, q); c != 0 {
			t.Fatalf("segredo ou IP inteiro persistido (%s): %d", q, c)
		}
	}
}

func TestSegurancaUsoNormalNaoAlerta(t *testing.T) {
	h := setup(t)
	a, email := h.empresa("Seg Normal")
	// alguns erros de digitação seguidos de acerto, vários logins, uma permissão negada de vez em quando
	for range 3 {
		loginErrado(h, email)
	}
	for range 4 {
		expect(t, h.anon().do("POST", "/v1/auth/login", map[string]any{"email": email, "senha": "senha-forte-123"}), 200)
	}
	vend, _, _ := usuarioDoGrupo(t, h, a, "Vendedora", []string{"vendas.vendas.ver"})
	for range 5 {
		expect(t, vend.do("GET", "/v1/seguranca/alertas", nil), 403)
	}
	h.app.Sensor.Esperar()
	entregaTudo(t, h)
	if contar(t, h, `SELECT count(*) FROM seguranca_alertas WHERE tipo IN ('login_forca_bruta','login_aparelho_novo','varredura_rotas','login_bloqueado')`) != 0 {
		t.Fatal("alerta indevido no uso normal")
	}
}

func TestSegurancaAparelhoNovoDeAdministrador(t *testing.T) {
	h := setup(t)
	a, email := h.empresa("Seg Aparelho")
	tenant := tenantDoEmail(t, h, email)
	var uid uuid.UUID
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT id FROM users WHERE email = $1`, email).Scan(&uid); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	svc := h.app.Seguranca
	// o cadastro já abriu a sessão; a referência vem do primeiro login pelo HTTP, com navegador
	login := func(ua string) {
		t.Helper()
		req, _ := http.NewRequest("POST", h.srv.URL+"/v1/auth/login", strings.NewReader(fmt.Sprintf(`{"email":%q,"senha":"senha-forte-123"}`, email)))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("User-Agent", ua)
		expect(t, (&client{h: h}).send(req), 200)
		h.app.Sensor.Esperar()
	}
	const chrome = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 Chrome/130.0 Safari/537.36"
	const firefox = "Mozilla/5.0 (X11; Linux x86_64; rv:130.0) Gecko/20100101 Firefox/130.0"
	login(chrome) // referência (a pessoa ainda não tinha aparelho): sem alerta
	login(chrome) // o mesmo aparelho
	if p := alertasSeg(t, a, "?tipo=login_aparelho_novo"); p.Total != 0 {
		t.Fatalf("a referência e o mesmo aparelho não alertam: %+v", p)
	}
	login(firefox) // navegador novo
	p := alertasSeg(t, a, "?tipo=login_aparelho_novo")
	if p.Total != 1 || !strings.Contains(p.Items[0].Texto, "Firefox em Linux") || p.Items[0].Severidade != "media" {
		t.Fatalf("esperava 1 alerta de aparelho novo: %+v", p)
	}
	login(firefox) // já conhecido: não repete
	if p := alertasSeg(t, a, "?tipo=login_aparelho_novo"); p.Total != 1 {
		t.Fatalf("aparelho conhecido repetiu o alerta: %+v", p)
	}
	// rede nova (outro /24) com o mesmo navegador
	if err := svc.ConferirAparelho(ctx, tenant, uid, "Admin", "203.0.113.9", "Firefox em Linux"); err != nil {
		t.Fatal(err)
	}
	if err := svc.ConferirAparelho(ctx, tenant, uid, "Admin", "203.0.113.200", "Firefox em Linux"); err != nil { // mesmo /24
		t.Fatal(err)
	}
	p = alertasSeg(t, a, "?tipo=login_aparelho_novo")
	if p.Total != 2 || !strings.Contains(p.Items[0].IP, "203.0.*.*") {
		t.Fatalf("esperava o alerta da rede nova (e nenhum no mesmo /24): %+v", p)
	}
	// quem não administra não é acompanhado
	vend, vemail, _ := usuarioDoGrupo(t, h, a, "Vendedora Ap", []string{"vendas.vendas.ver"})
	_ = vend
	h.app.Sensor.Esperar()
	if n := contar(t, h, `SELECT count(*) FROM seguranca_dispositivos d JOIN users u ON u.id = d.user_id WHERE u.email = $1`, vemail); n != 0 {
		t.Fatalf("vendedor acompanhado: %d", n)
	}
	// limite de aparelhos por pessoa
	for i := range 25 {
		if err := svc.ConferirAparelho(ctx, tenant, uid, "Admin", fmt.Sprintf("198.51.%d.1", i), "Chrome em Windows"); err != nil {
			t.Fatal(err)
		}
	}
	if n := contar(t, h, `SELECT count(*) FROM seguranca_dispositivos WHERE user_id = $1`, uid); n != 20 {
		t.Fatalf("aparelhos guardados: %d", n)
	}
}

func TestSegurancaMudancasDeAcesso(t *testing.T) {
	h := setup(t)
	a, _ := h.empresa("Seg Mudanca")
	// grupo novo e depois alteração das permissões
	g := a.do("POST", "/v1/grupos-acesso", map[string]any{"nome": "Atendimento", "permissoes": []string{"vendas.vendas.ver"}})
	expect(t, g, 201)
	gid := g.M()["id"].(string)
	expect(t, a.do("PUT", "/v1/grupos-acesso/"+gid, map[string]any{"nome": "Atendimento", "permissoes": []string{"vendas.vendas.ver", "financeiro.pagar.ver"}}), 200)
	expect(t, a.do("PUT", "/v1/grupos-acesso/"+gid, map[string]any{"nome": "Atendimento", "permissoes": []string{"vendas.vendas.ver", "financeiro.pagar.ver"}}), 200) // sem mudança
	p := alertasSeg(t, a, "?tipo=permissao_alterada")
	if p.Total != 2 || !strings.Contains(p.Items[0].Texto, "financeiro.pagar.ver") {
		t.Fatalf("esperava o grupo novo e a mudança (e nada na repetição sem diferença): %+v", p)
	}
	if p.Items[0].Detalhe["grupo"] != "Atendimento" {
		t.Fatalf("detalhe: %+v", p.Items[0].Detalhe)
	}

	// usuário novo num grupo comum: sem alerta; num grupo que administra acessos: alerta
	_, _, _ = usuarioDoGrupo(t, h, a, "Caixa", []string{"vendas.vendas.ver"})
	if p := alertasSeg(t, a, "?tipo=admin_criado"); p.Total != 0 {
		t.Fatalf("usuário comum gerou alerta de administrador: %+v", p)
	}
	_, _, _ = usuarioDoGrupo(t, h, a, "Gerente", []string{"config.grupos", "vendas.vendas.ver"})
	p = alertasSeg(t, a, "?tipo=admin_criado")
	if p.Total != 1 || !strings.Contains(p.Items[0].Titulo, "Gerente") {
		t.Fatalf("esperava o alerta do novo administrador: %+v", p)
	}

	// chave de API
	r := a.do("POST", "/v1/chaves-api", map[string]any{"nome": "Agente Seg", "escopos": []string{"mcp:read"}})
	expect(t, r, 201)
	chave := r.M()["chave"].(string)
	p = alertasSeg(t, a, "?tipo=chave_api_criada")
	if p.Total != 1 || strings.Contains(fmt.Sprint(p.Items[0]), chave) || strings.Contains(fmt.Sprint(p.Items[0]), "nk_") {
		t.Fatalf("alerta da chave (e a chave nunca aparece): %+v", p)
	}

	// IP e horário de um funcionário
	lojaID := a.do("GET", "/v1/auth/me", nil).M()["loja_atual"].(map[string]any)["id"].(string)
	in := map[string]any{"nome": "Entregador", "lojas": []string{lojaID}, "email": fmt.Sprintf("ent%d@nitrous.test", seq.Add(1)),
		"horario": map[string]any{"entrada": "08:00", "inicio_almoco": "12:00", "fim_almoco": "13:00", "saida": "18:00", "dias": []int{1, 2, 3, 4, 5}}, "acesso": map[string]any{"permitir": false}}
	f := a.do("POST", "/v1/funcionarios", in)
	expect(t, f, 201)
	fid := f.M()["id"].(string)
	in["ips"] = []string{"203.0.113.7"}
	expect(t, a.do("PUT", "/v1/funcionarios/"+fid, in), 200)
	in["horario"] = map[string]any{"entrada": "09:00", "inicio_almoco": "12:00", "fim_almoco": "13:00", "saida": "18:00", "dias": []int{1, 2, 3, 4, 5}}
	expect(t, a.do("PUT", "/v1/funcionarios/"+fid, in), 200)
	expect(t, a.do("PUT", "/v1/funcionarios/"+fid, in), 200) // repetido sem mudança: nada
	p = alertasSeg(t, a, "?tipo=restricao_acesso_alterada")
	if p.Total != 2 {
		t.Fatalf("esperava alerta de IP e de horário: %+v", p)
	}
	for _, it := range p.Items {
		if strings.Contains(fmt.Sprint(it), "203.0.113.7") {
			t.Fatalf("o IP da regra não pode ir no alerta: %+v", it)
		}
	}
}

func TestSegurancaConfigRespeitada(t *testing.T) {
	h := setup(t)
	a, emailA := h.empresa("Seg ConfigSeguranca")
	b, emailB, _ := usuarioDoGrupo(t, h, a, "Outro Admin", []string{"config.grupos", "config.seguranca"})
	var cfg struct {
		Tipos []struct {
			Chave string `json:"chave"`
			Ativo bool   `json:"ativo"`
		} `json:"tipos"`
		Destinatarios   []string         `json:"destinatarios"`
		Administradores []map[string]any `json:"administradores"`
		Sino            bool             `json:"sino"`
		Email           bool             `json:"email"`
	}
	r := a.do("GET", "/v1/config/seguranca", nil)
	expect(t, r, 200)
	r.JSON(&cfg)
	// os alertas fixos (PERM-26: emergência) não se desligam e ficam fora da tela de configuração
	visiveis := 0
	for _, tp := range seguranca.Tipos() {
		if !tp.Fixo {
			visiveis++
		}
	}
	if len(cfg.Tipos) != visiveis || !cfg.Sino || !cfg.Email || len(cfg.Destinatarios) != 0 || len(cfg.Administradores) != 2 {
		t.Fatalf("padrão: tudo ligado, para todos os administradores: %+v", cfg)
	}
	for _, x := range cfg.Tipos {
		if !x.Ativo {
			t.Fatalf("tipo desligado por padrão: %s", x.Chave)
		}
	}
	// valida: destinatário que não administra e tipo inexistente
	vend, _, _ := usuarioDoGrupo(t, h, a, "Sem Poder", []string{"vendas.vendas.ver"})
	var idVend string
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT id::text FROM users WHERE nome = 'Sem Poder'`).Scan(&idVend); err != nil {
		t.Fatal(err)
	}
	expect(t, a.do("PUT", "/v1/config/seguranca", map[string]any{"desligados": []string{}, "destinatarios": []string{idVend}, "sino": true, "email": true}), 422)
	expect(t, a.do("PUT", "/v1/config/seguranca", map[string]any{"desligados": []string{"inventado"}, "destinatarios": []string{}, "sino": true, "email": true}), 422)
	// quem não tem a permissão não vê nem muda
	expect(t, vend.do("GET", "/v1/config/seguranca", nil), 403)
	expect(t, vend.do("PUT", "/v1/config/seguranca", map[string]any{"desligados": []string{}, "destinatarios": []string{}, "sino": true, "email": true}), 403)
	expect(t, vend.do("GET", "/v1/seguranca/alertas", nil), 403)

	entregaTudo(t, h) // o preparo (grupos e usuários novos) já gerou avisos: parte do zero
	base := len(emailsDeSeguranca(h, emailA))
	baseB := len(emailsDeSeguranca(h, emailB))

	// só o administrador A recebe; o tipo «chave_api_criada» está desligado
	var idA string
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT id::text FROM users WHERE email = $1`, emailA).Scan(&idA); err != nil {
		t.Fatal(err)
	}
	expect(t, a.do("PUT", "/v1/config/seguranca", map[string]any{"desligados": []string{"chave_api_criada"}, "destinatarios": []string{idA}, "sino": true, "email": true}), 200)
	expect(t, a.do("POST", "/v1/chaves-api", map[string]any{"nome": "K1", "escopos": []string{"mcp:read"}}), 201)
	expect(t, a.do("POST", "/v1/chaves-api", map[string]any{"nome": "K2", "escopos": []string{"mcp:write"}}), 201)
	if p := alertasSeg(t, a, "?tipo=chave_api_criada"); p.Total != 0 {
		t.Fatalf("tipo desligado gerou alerta: %+v", p)
	}
	expect(t, a.do("PUT", "/v1/grupos-acesso/"+mustGrupoPorNome(t, h, "Grupo Sem Poder"), map[string]any{"nome": "Grupo Sem Poder", "permissoes": []string{"vendas.vendas.ver", "estoque.ajustes.ver"}}), 200)
	entregaTudo(t, h)
	if len(emailsDeSeguranca(h, emailA)) != base+1 || len(emailsDeSeguranca(h, emailB)) != baseB {
		t.Fatalf("só o A deveria receber: A %d→%d, B %d→%d", base, len(emailsDeSeguranca(h, emailA)), baseB, len(emailsDeSeguranca(h, emailB)))
	}
	if n := notifs(t, b, "?categoria=sistema"); n.Total != 0 && len(emailsDeSeguranca(h, emailB)) == baseB {
		// o B só tem os avisos do preparo, anteriores à escolha
		for _, it := range n.Items {
			if strings.Contains(it.Titulo, "estoque.ajustes") || strings.Contains(it.Texto, "estoque.ajustes") {
				t.Fatalf("o B recebeu o aviso destinado só ao A: %+v", it)
			}
		}
	}
	if p := alertasSeg(t, b, "?tipo=permissao_alterada"); p.Total < 1 {
		t.Fatal("a lista de alertas é da empresa: o B a vê mesmo sem receber o aviso")
	}

	// e-mail desligado, sino ligado; depois ao contrário
	expect(t, a.do("PUT", "/v1/config/seguranca", map[string]any{"desligados": []string{}, "destinatarios": []string{}, "sino": true, "email": false}), 200)
	semEmail := len(emailsDeSeguranca(h, emailA))
	nA := notifs(t, a, "?categoria=sistema").Total
	expect(t, a.do("POST", "/v1/chaves-api", map[string]any{"nome": "K3", "escopos": []string{"mcp:read"}}), 201)
	entregaTudo(t, h)
	if len(emailsDeSeguranca(h, emailA)) != semEmail {
		t.Fatal("e-mail desligado enviou mesmo assim")
	}
	if notifs(t, a, "?categoria=sistema").Total != nA+1 {
		t.Fatal("sino ligado deveria avisar")
	}
	expect(t, a.do("PUT", "/v1/config/seguranca", map[string]any{"desligados": []string{}, "destinatarios": []string{}, "sino": false, "email": true}), 200)
	nA = notifs(t, a, "?categoria=sistema").Total
	expect(t, a.do("POST", "/v1/chaves-api", map[string]any{"nome": "K4", "escopos": []string{"mcp:read"}}), 201)
	entregaTudo(t, h)
	if notifs(t, a, "?categoria=sistema").Total != nA {
		t.Fatal("sino desligado avisou mesmo assim")
	}
	if len(emailsDeSeguranca(h, emailA)) != semEmail+1 {
		t.Fatal("e-mail ligado deveria enviar")
	}
}

func mustGrupoPorNome(t *testing.T, h *harness, nome string) string {
	t.Helper()
	var id string
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT id::text FROM grupos_acesso WHERE nome = $1`, nome).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

func TestSegurancaVarreduraDeRotasAgregaPorIP(t *testing.T) {
	h := setup(t)
	a, email := h.empresa("Seg Varredura")
	// o IP errou a senha de uma conta da empresa: é assim que o sensor acha a quem avisar quando só há 401 sem sessão
	loginErrado(h, email)
	anonimo := &client{h: h, token: "token-que-nao-existe"}
	for range seguranca.NegadosPorHora - 1 {
		expect(t, anonimo.do("GET", "/v1/seguranca/alertas", nil), 401)
	}
	h.app.Sensor.Esperar()
	if p := alertasSeg(t, a, "?tipo=varredura_rotas"); p.Total != 0 {
		t.Fatalf("abaixo do limiar: %+v", p)
	}
	for range 30 {
		expect(t, anonimo.do("GET", "/v1/seguranca/alertas", nil), 401)
	}
	h.app.Sensor.Esperar()
	p := alertasSeg(t, a, "?tipo=varredura_rotas")
	if p.Total != 1 || !strings.Contains(p.Items[0].IP, "127.0.") {
		t.Fatalf("esperava 1 alerta de varredura na hora: %+v", p)
	}
}

// 403 de permissão (usuário de verdade sem a permissão) não é varredura: só conta o 401 de quem não se autenticou.
func TestSegurancaVarreduraNaoContaPermissaoNegada(t *testing.T) {
	h := setup(t)
	a, email := h.empresa("Seg Varredura 403")
	loginErrado(h, email)
	vend, _, _ := usuarioDoGrupo(t, h, a, "Curiosa", []string{"vendas.vendas.ver"})
	for range seguranca.NegadosPorHora + 30 {
		expect(t, vend.do("GET", "/v1/seguranca/alertas", nil), 403)
	}
	h.app.Sensor.Esperar()
	if p := alertasSeg(t, a, "?tipo=varredura_rotas"); p.Total != 0 {
		t.Fatalf("403 de permissão não pode gerar alerta de varredura: %+v", p)
	}
}

func tenantDoEmail(t *testing.T, h *harness, email string) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT tenant_id FROM users WHERE email = $1`, email).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

// Quem troca de IP a cada tentativa gera uma chave de rede nova por vez: o teto por empresa segura o sino e vira um resumo.
func TestSegurancaTetoDeAlertasDeRede(t *testing.T) {
	h := setup(t)
	a, email := h.empresa("Seg Teto Rede")
	tenant := tenantDoEmail(t, h, email)
	var wg sync.WaitGroup
	for i := range 20 { // em paralelo: a conferência do teto é atômica
		wg.Add(1)
		go func() {
			defer wg.Done()
			tipo := seguranca.LoginForcaBruta
			if i%2 == 1 {
				tipo = seguranca.VarreduraDeRotas
			}
			h.app.Seguranca.Alertar(context.Background(), tenant, seguranca.Alerta{Limitar: true, Tipo: tipo, Chave: fmt.Sprintf("rede:atacante%d", i),
				Texto: "teste", IP: fmt.Sprintf("198.51.%d.9", i)})
		}()
	}
	wg.Wait()
	if n := contar(t, h, `SELECT count(*) FROM seguranca_alertas WHERE chave LIKE 'rede:%'`); n != seguranca.AlertasRedePorHora {
		t.Fatalf("esperava %d alertas de rede, vieram %d", seguranca.AlertasRedePorHora, n)
	}
	resumos := contar(t, h, `SELECT count(*) FROM seguranca_alertas WHERE chave = 'suprimidos'`)
	if resumos < 1 || resumos > 2 { // um por tipo (a janela de cada tipo é uma)
		t.Fatalf("esperava 1 resumo por tipo, vieram %d", resumos)
	}
	if n := contar(t, h, `SELECT coalesce(sum((detalhe->>'suprimidos')::int), 0) FROM seguranca_alertas WHERE chave = 'suprimidos'`); n != 20-seguranca.AlertasRedePorHora {
		t.Fatalf("o resumo deveria contar %d suprimidos, contou %d", 20-seguranca.AlertasRedePorHora, n)
	}
	p := alertasSeg(t, a, "")
	if p.Total != seguranca.AlertasRedePorHora+int(resumos) {
		t.Fatalf("lista: %+v", p)
	}
	// só os alertas que passaram (e o primeiro resumo de cada tipo) vão ao sino
	entregaTudo(t, h)
	if n := notifs(t, a, "?categoria=sistema").Total; n != seguranca.AlertasRedePorHora+int(resumos) {
		t.Fatalf("sino: %d", n)
	}
	// alertas de outras chaves (conta, mudança de acesso) não entram na conta do teto
	h.app.Seguranca.Alertar(context.Background(), tenant, seguranca.Alerta{Tipo: seguranca.LoginForcaBruta, Chave: "conta:x", Texto: "teste"})
	if alertasSeg(t, a, "?tipo=login_forca_bruta").Total < 2 {
		t.Fatal("o alerta da conta não pode ser suprimido pelo teto da rede")
	}
}

// O teto de e-mails por empresa e por hora: o sino continua avisando tudo.
func TestSegurancaTetoDeEmailsPorHora(t *testing.T) {
	h := setup(t)
	a, email := h.empresa("Seg Teto Email")
	tenant := tenantDoEmail(t, h, email)
	entregaTudo(t, h)
	base := len(emailsDeSeguranca(h, email))
	baseSino := notifs(t, a, "?categoria=sistema").Total
	total := seguranca.EmailsPorHora + 5
	for i := range total {
		h.app.Seguranca.Alertar(context.Background(), tenant, seguranca.Alerta{Tipo: seguranca.PermissaoAlterada, Chave: fmt.Sprintf("grupo:%d", i), Texto: "teste"})
	}
	entregaTudo(t, h)
	if n := len(emailsDeSeguranca(h, email)) - base; n != seguranca.EmailsPorHora {
		t.Fatalf("esperava %d e-mails, saíram %d", seguranca.EmailsPorHora, n)
	}
	if n := notifs(t, a, "?categoria=sistema").Total - baseSino; n != total {
		t.Fatalf("o sino deve avisar os %d: %d", total, n)
	}
}

// O bloqueio da verificação em duas etapas (código errado) também avisa quem administra.
func TestSegurancaBloqueioDeDuasEtapasAvisa(t *testing.T) {
	h := setupCfg(t, func(c *config.Config) { c.LimiteLoginEmail = 100000 })
	admin, _ := h.empresa("Seg 2FA Bloqueio")
	b := usuarioComLojas(t, h, admin, "Bloqueio2fa", gruposAmplos, []string{lojaDe(t, admin)})
	var email string
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT u.email FROM users u JOIN grupos_acesso g ON g.id = u.grupo_id WHERE g.nome = 'Bloqueio2fa'`).Scan(&email); err != nil {
		t.Fatal(err)
	}
	ligarDuasEtapas(t, h, b)
	h.app.IAM.LimitarDoisFatores(100000)
	for i := 0; i < 4; i++ {
		_, d := loginPendente(t, h, email, "senha-do-grupo-123")
		if st := h.anon().do("POST", "/v1/auth/2fa/verificar?modo=token", map[string]any{"desafio": d, "codigo": "000000"}).Status; st != 422 {
			t.Fatalf("erro %d: %d", i+1, st)
		}
	}
	h.app.Sensor.Esperar()
	if p := alertasSeg(t, admin, "?tipo=login_bloqueado"); p.Total != 0 {
		t.Fatalf("ainda não bloqueou: %+v", p)
	}
	_, d := loginPendente(t, h, email, "senha-do-grupo-123")
	if st := h.anon().do("POST", "/v1/auth/2fa/verificar?modo=token", map[string]any{"desafio": d, "codigo": "000000"}).Status; st != 429 {
		t.Fatalf("esperava o bloqueio: %d", st)
	}
	h.app.Sensor.Esperar()
	p := alertasSeg(t, admin, "?tipo=login_bloqueado")
	if p.Total != 1 || !strings.Contains(p.Items[0].Titulo, "Bloqueio2fa") {
		t.Fatalf("esperava 1 alerta de entrada bloqueada: %+v", p)
	}
}

// Quem administra os grupos (destinatário do alerta) abre a tela do link, mesmo sem a permissão própria.
func TestSegurancaAdministradorDeGruposAbreATela(t *testing.T) {
	h := setup(t)
	a, _ := h.empresa("Seg Tela Admin")
	g, _, _ := usuarioDoGrupo(t, h, a, "So Grupos", []string{"config.grupos"})
	expect(t, g.do("GET", "/v1/seguranca/alertas", nil), 200)
	expect(t, g.do("GET", "/v1/config/seguranca", nil), 200)
}

func TestSegurancaMCPNaoLeNemConfigura(t *testing.T) {
	h := setup(t)
	a, _ := h.empresa("Seg MCP")
	expect(t, a.do("POST", "/v1/grupos-acesso", map[string]any{"nome": "G MCP", "permissoes": []string{"vendas.vendas.ver"}}), 201)
	s := h.sessaoMCP(t, a)
	// SEG-17: a chave só de leitura não leva config.seguranca; os alertas ficam na tela (e em sessão da pessoa).
	res, err := s.CallTool(context.Background(), &mcp.CallToolParams{Name: "listar_alertas_seguranca", Arguments: map[string]any{"tipo": "permissao_alterada"}})
	if err == nil && (res == nil || !res.IsError) {
		t.Fatalf("chave mcp:read não deveria ler os alertas de segurança: %v", res)
	}
	if res != nil && len(res.Content) > 0 {
		if txt := textoMCP(res); strings.Contains(txt, "G MCP") || strings.Contains(txt, "nk_") {
			t.Fatalf("a recusa não pode vazar alerta nem chave: %s", txt)
		}
	}
	tools, _ := s.ListTools(context.Background(), nil)
	for _, tl := range tools.Tools {
		if strings.Contains(tl.Name, "seguranca") && tl.Name != "listar_alertas_seguranca" {
			t.Fatalf("agente não configura os alertas: %s", tl.Name)
		}
	}
}

// Isolamento: cada empresa só enxerga os próprios alertas, a configuração e os aparelhos; o expurgo (nitrous_sys) apaga só o que passou de 90 dias.
func TestIsolamentoSegurancaAlertas(t *testing.T) {
	h := setup(t)
	a, emailA := h.empresa("Seg Iso A")
	b, emailB := h.empresa("Seg Iso B")
	tA, tB := tenantDoEmail(t, h, emailA), tenantDoEmail(t, h, emailB)
	expect(t, a.do("POST", "/v1/grupos-acesso", map[string]any{"nome": "Iso", "permissoes": []string{"vendas.vendas.ver"}}), 201)
	expect(t, a.do("PUT", "/v1/config/seguranca", map[string]any{"desligados": []string{"chave_api_criada"}, "destinatarios": []string{}, "sino": true, "email": true}), 200)
	var userA uuid.UUID
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT id FROM users WHERE tenant_id = $1 LIMIT 1`, tA).Scan(&userA); err != nil {
		t.Fatal(err)
	}
	if err := h.app.Seguranca.ConferirAparelho(context.Background(), tA, userA, "Admin", "203.0.113.1", "Chrome em Windows"); err != nil {
		t.Fatal(err)
	}
	for _, tabela := range []string{"seguranca_alertas", "seguranca_config", "seguranca_dispositivos"} {
		if contar(t, h, `SELECT count(*) FROM `+tabela+` WHERE tenant_id = $1`, tA) == 0 {
			t.Fatalf("a empresa A deveria ter linhas em %s", tabela)
		}
		txEmpresa(t, h, tB, false, func(ctx context.Context, tx pgx.Tx) error {
			var n int
			if err := tx.QueryRow(ctx, `SELECT count(*) FROM `+tabela).Scan(&n); err != nil {
				return err
			}
			if n != 0 {
				return fmt.Errorf("a empresa B enxerga %d linha(s) de %s da A", n, tabela)
			}
			return nil
		})
		txEmpresa(t, h, tB, false, func(ctx context.Context, tx pgx.Tx) error {
			var err error
			switch tabela {
			case "seguranca_alertas":
				_, err = tx.Exec(ctx, `INSERT INTO seguranca_alertas (id, tenant_id, tipo, severidade, titulo, chave, janela) VALUES (gen_random_uuid(), $1, 'x', 'baixa', 'x', 'x', 1)`, tA)
			case "seguranca_config":
				_, err = tx.Exec(ctx, `INSERT INTO seguranca_config (tenant_id) VALUES ($1)`, tA)
			default:
				_, err = tx.Exec(ctx, `INSERT INTO seguranca_dispositivos (id, tenant_id, user_id, impressao) VALUES (gen_random_uuid(), $1, $2, 'x')`, tA, userA)
			}
			if err == nil {
				return fmt.Errorf("a empresa B gravou em %s com o tenant da A", tabela)
			}
			return nil
		})
	}
	if p := alertasSeg(t, b, ""); p.Total != 0 {
		t.Fatalf("API: a empresa B vê alertas da A: %+v", p)
	}
	var cfgB struct {
		Desligados []string `json:"destinatarios"`
		Tipos      []struct {
			Chave string `json:"chave"`
			Ativo bool   `json:"ativo"`
		} `json:"tipos"`
	}
	r := b.do("GET", "/v1/config/seguranca", nil)
	expect(t, r, 200)
	r.JSON(&cfgB)
	for _, x := range cfgB.Tipos {
		if !x.Ativo {
			t.Fatalf("a configuração da A vazou para a B: %s desligado", x.Chave)
		}
	}

	// expurgo: o de 91 dias sai, o recente fica; aparelhos também
	ctx := context.Background()
	if _, err := h.db.Sys.Exec(ctx, `INSERT INTO seguranca_alertas (id, tenant_id, tipo, severidade, titulo, chave, janela, ocorrido_em) VALUES (gen_random_uuid(), $1, 'login_forca_bruta', 'alta', 'antigo', 'a', 1, now() - interval '91 days')`, tA); err != nil {
		t.Fatal(err)
	}
	if _, err := h.db.Sys.Exec(ctx, `INSERT INTO seguranca_dispositivos (id, tenant_id, user_id, impressao, ultimo_em) VALUES (gen_random_uuid(), $1, $2, 'velho', now() - interval '91 days')`, tA, userA); err != nil {
		t.Fatal(err)
	}
	antes := contar(t, h, `SELECT count(*) FROM seguranca_alertas WHERE titulo <> 'antigo'`)
	if err := h.app.Seguranca.Consumidor().Expurgar(ctx); err != nil {
		t.Fatal(err)
	}
	if contar(t, h, `SELECT count(*) FROM seguranca_alertas WHERE titulo = 'antigo'`) != 0 || contar(t, h, `SELECT count(*) FROM seguranca_dispositivos WHERE impressao = 'velho'`) != 0 {
		t.Fatal("o expurgo não apagou o que passou de 90 dias")
	}
	if contar(t, h, `SELECT count(*) FROM seguranca_alertas WHERE titulo <> 'antigo'`) != antes || contar(t, h, `SELECT count(*) FROM seguranca_dispositivos`) == 0 {
		t.Fatal("o expurgo apagou o que é recente")
	}
}

func TestAlertaDetalheInvalidoPreservaLinha(t *testing.T) {
	h := setup(t)
	c, email := h.empresa("Alerta JSON")
	for range seguranca.FalhasPorConta {
		loginErrado(h, email)
	}
	h.app.Sensor.Esperar()
	p := alertasSeg(t, c, "")
	if len(p.Items) != 1 {
		t.Fatalf("alertas: %+v", p)
	}
	id := p.Items[0].ID
	if _, err := h.db.Sys.Exec(t.Context(), `UPDATE seguranca_alertas SET detalhe='[]' WHERE id=$1`, id); err != nil {
		t.Fatal(err)
	}
	p = alertasSeg(t, c, "")
	if len(p.Items) != 1 || p.Items[0].ID != id || len(p.Items[0].Detalhe) != 0 {
		t.Fatalf("alerta ilegível: %+v", p)
	}
}
