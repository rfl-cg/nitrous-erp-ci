package app_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// ONB-01: «Configurar o Nitrous» (progresso por passo, retomada, ramos, dados que já existem, isolamento e MCP).

type onbPasso struct {
	ID        string `json:"id"`
	Estado    string `json:"estado"`
	Origem    string `json:"origem"`
	Escopo    string `json:"escopo"`
	Permitido bool   `json:"permitido"`
	Contado   bool   `json:"contado"`
}

type onbStatus struct {
	Passos     []onbPasso `json:"passos"`
	Total      int        `json:"total"`
	Feitos     int        `json:"feitos"`
	Pulados    int        `json:"pulados"`
	Percentual int        `json:"percentual"`
	OndeParou  string     `json:"onde_parou"`
	Segmentos  []string   `json:"segmentos"`
	Concluido  bool       `json:"concluido"`
	Acompanha  bool       `json:"acompanha"`
	Convite    *struct {
		Pendente bool   `json:"pendente"`
		Quem     string `json:"quem"`
		Grupo    string `json:"grupo"`
	} `json:"convite"`
}

func (s onbStatus) passo(t *testing.T, id string) onbPasso {
	t.Helper()
	for _, p := range s.Passos {
		if p.ID == id {
			return p
		}
	}
	t.Fatalf("passo %s não veio: %+v", id, s.Passos)
	return onbPasso{}
}

func onbLer(t *testing.T, c *client) onbStatus {
	t.Helper()
	r := c.do("GET", "/v1/onboarding", nil)
	expect(t, r, 200)
	var s onbStatus
	r.JSON(&s)
	return s
}

func onbMarcar(t *testing.T, c *client, passo, estado string) onbStatus {
	t.Helper()
	r := c.do("PUT", "/v1/onboarding/passos/"+passo, map[string]any{"estado": estado})
	expect(t, r, 200)
	var s onbStatus
	r.JSON(&s)
	return s
}

// Cada «Continuar» grava o passo; sair e voltar (outra sessão, outro aparelho) mostra o mesmo e aponta onde parou.
func TestOnboardingProgressoERetomada(t *testing.T) {
	h := setup(t)
	a, email := h.empresa("Onb Progresso")

	s := onbLer(t, a)
	if s.OndeParou != "ola" || s.Feitos != 0 || s.Total != 13 || s.Percentual != 0 || s.Concluido || len(s.Segmentos) != 0 {
		t.Fatalf("estado inicial: %+v", s)
	}
	if p := s.passo(t, "pronto"); p.Contado {
		t.Fatal("«Tudo pronto» não conta no progresso")
	}

	onbMarcar(t, a, "ola", "feito")
	s = onbMarcar(t, a, "cnpj", "pulado")
	if s.OndeParou != "segmento" || s.Feitos != 1 || s.Pulados != 1 {
		t.Fatalf("depois de feito+pulado: %+v", s)
	}
	// «Voltar» desfaz: pendente de novo
	s = onbMarcar(t, a, "cnpj", "pendente")
	if s.passo(t, "cnpj").Estado != "pendente" || s.OndeParou != "cnpj" {
		t.Fatalf("voltar ao pendente: %+v", s)
	}
	onbMarcar(t, a, "cnpj", "pulado")
	for _, id := range []string{"segmento", "lojas", "marca", "dados", "receber", "notas", "equipe", "conectar", "proteger", "bolso", "tour"} {
		onbMarcar(t, a, id, "feito")
	}
	// sem pendente: o primeiro pulado
	if s = onbLer(t, a); s.OndeParou != "cnpj" || s.Pulados != 1 || s.Percentual != 92 {
		t.Fatalf("só o pulado restante: %+v", s)
	}

	// outra sessão da mesma pessoa vê tudo igual
	outra := login(t, h, email, "senha-forte-123")
	if s2 := onbLer(t, outra); s2.OndeParou != "cnpj" || s2.Feitos != s.Feitos {
		t.Fatalf("retomada em outro aparelho: %+v", s2)
	}

	// validações
	expect(t, a.do("PUT", "/v1/onboarding/passos/inexistente", map[string]any{"estado": "feito"}), 422)
	expect(t, a.do("PUT", "/v1/onboarding/passos/cnpj", map[string]any{"estado": "talvez"}), 422)
	expect(t, h.anon().do("GET", "/v1/onboarding", nil), 401)
}

// Os ramos ficam na empresa, na ordem canônica e sem repetir; ramo desconhecido é recusado; vazio limpa. Ramos escolhidos
// marcam o passo «segmento» como feito (dado que passa a existir) e o auditável fica no GET.
func TestOnboardingSegmentos(t *testing.T) {
	h := setup(t)
	a, _ := h.empresa("Onb Segmentos")

	expect(t, a.do("PUT", "/v1/onboarding/segmentos", map[string]any{"segmentos": []string{"padaria"}}), 422)
	r := a.do("PUT", "/v1/onboarding/segmentos", map[string]any{"segmentos": []string{"servicos", "varejo", "atacado"}})
	expect(t, r, 200)
	var s onbStatus
	r.JSON(&s)
	if strings.Join(s.Segmentos, ",") != "varejo,atacado,servicos" {
		t.Fatalf("segmentos: %v", s.Segmentos)
	}
	if p := s.passo(t, "segmento"); p.Estado != "feito" || p.Origem != "dados" {
		t.Fatalf("passo segmento: %+v", p)
	}
	var n int
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT cardinality(segmentos) FROM tenants WHERE nome = 'Onb Segmentos'`).Scan(&n); err != nil || n != 3 {
		t.Fatalf("gravado na empresa: %d %v", n, err)
	}
	// o ramo nunca esconde nem bloqueia: a empresa segue operando
	expect(t, a.do("GET", "/v1/auth/me", nil), 200)
	r = a.do("PUT", "/v1/onboarding/segmentos", map[string]any{"segmentos": []string{}})
	expect(t, r, 200)
	r.JSON(&s)
	if len(s.Segmentos) != 0 || s.passo(t, "segmento").Estado != "pendente" {
		t.Fatalf("limpar: %+v", s)
	}
}

// «Feito» também vem dos dados (CNPJ da loja, logomarca): um passo pulado vira feito quando o dado passa a existir; a
// empresa que já fez o primeiro acesso antigo entra com os passos da empresa feitos, sem ser empurrada para a configuração.
func TestOnboardingEstadoEfetivoPorDados(t *testing.T) {
	h := setup(t)
	a, _ := h.empresa("Onb Dados")
	onbMarcar(t, a, "cnpj", "pulado")
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE lojas SET cnpj = '11222333000181' WHERE tenant_id = (SELECT id FROM tenants WHERE nome = 'Onb Dados')`); err != nil {
		t.Fatal(err)
	}
	if p := onbLer(t, a).passo(t, "cnpj"); p.Estado != "feito" || p.Origem != "dados" {
		t.Fatalf("cnpj pelos dados: %+v", p)
	}

	b, _ := h.empresa("Onb Legado")
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE tenants SET primeiro_acesso_em = now(), primeiro_acesso_acao = 'concluir' WHERE nome = 'Onb Legado'`); err != nil {
		t.Fatal(err)
	}
	s := onbLer(t, b)
	for _, id := range []string{"ola", "cnpj", "segmento", "lojas", "marca"} {
		if p := s.passo(t, id); p.Estado != "feito" || p.Origem != "legado" {
			t.Fatalf("legado %s: %+v", id, p)
		}
	}
	if s.passo(t, "notas").Estado != "pendente" || s.OndeParou != "dados" {
		t.Fatalf("o resto segue pendente: %+v", s)
	}
	// o que o legado deu como feito pode ser desfeito de propósito (a marca explícita vale)
	if p := onbMarcar(t, b, "lojas", "pendente").passo(t, "lojas"); p.Estado != "pendente" || p.Origem != "marcado" {
		t.Fatalf("marca explícita vale: %+v", p)
	}
}

// Passo da empresa é um só (quem marca por último vale); passo da pessoa é de cada uma; quem não administra a empresa
// não marca passo da empresa e não vê esses passos contados.
func TestOnboardingEmpresaEPessoa(t *testing.T) {
	h := setup(t)
	a, _ := h.empresa("Onb Pessoas")
	gid := grupoID(t, a, "Vendedor")
	lojaA := meDe(t, a)["loja_atual"].(map[string]any)["id"].(string)
	expect(t, convite(t, a, "Colega", "colega.onb@nitrous.test", gid, lojaA), 201)
	expect(t, redefinir(h, tokenDoEmail(t, h, "colega.onb@nitrous.test", 1), "senha-colega-123"), 204)
	colega := login(t, h, "colega.onb@nitrous.test", "senha-colega-123")

	expect(t, colega.do("PUT", "/v1/onboarding/passos/cnpj", map[string]any{"estado": "feito"}), 403)
	expect(t, colega.do("PUT", "/v1/onboarding/segmentos", map[string]any{"segmentos": []string{"varejo"}}), 403)
	expect(t, colega.do("POST", "/v1/onboarding/pular-tudo", nil), 403)
	cs := onbLer(t, colega)
	if p := cs.passo(t, "cnpj"); p.Permitido || p.Escopo != "empresa" {
		t.Fatalf("cnpj para o colega: %+v", p)
	}
	// ONB-03 (§3): o convidado tem também o passo da foto, por isso 4 e a foto primeiro
	if cs.Total != 4 || cs.OndeParou != "foto" {
		t.Fatalf("colega conta só os passos da pessoa: %+v", cs)
	}

	// passo da pessoa: cada um o seu
	onbMarcar(t, colega, "tour", "feito")
	if onbLer(t, a).passo(t, "tour").Estado != "pendente" {
		t.Fatal("o tour do colega apareceu para a dona")
	}
	if onbLer(t, colega).passo(t, "tour").Estado != "feito" {
		t.Fatal("o tour do colega não ficou")
	}

	// passo da empresa: um só; o colega vê o que a dona fez
	onbMarcar(t, a, "equipe", "feito")
	if onbLer(t, colega).passo(t, "equipe").Estado != "feito" {
		t.Fatal("o passo da empresa não vale para o colega")
	}
	var n int
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM onboarding_passos WHERE passo = 'equipe'`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n < 1 {
		t.Fatal("o passo da empresa não foi gravado")
	}
}

// ONB-03 (§3): o convite marca o fluxo curto; o que já existe (foto, aparelho, segundo fator) vale como feito; «pulado» encerra o
// fluxo e marca o que faltava; quem não foi convidado não tem a marca.
func TestOnboardingConvidado(t *testing.T) {
	h := setup(t)
	a, _ := h.empresa("Onb Convite")
	gid := grupoID(t, a, "Vendedor")
	lojaA := meDe(t, a)["loja_atual"].(map[string]any)["id"].(string)
	expect(t, convite(t, a, "Beatriz", "beatriz.onb@nitrous.test", gid, lojaA), 201)
	expect(t, redefinir(h, tokenDoEmail(t, h, "beatriz.onb@nitrous.test", 1), "senha-beatriz-123"), 204)
	b := login(t, h, "beatriz.onb@nitrous.test", "senha-beatriz-123")

	if meDe(t, b)["convite_pendente"] != true {
		t.Fatal("o convidado devia entrar no fluxo curto")
	}
	if meDe(t, a)["convite_pendente"] == true || onbLer(t, a).Convite != nil {
		t.Fatal("a dona não foi convidada")
	}
	s := onbLer(t, b)
	if s.Convite == nil || !s.Convite.Pendente || s.Convite.Grupo != "Vendedor" || s.Convite.Quem != meDe(t, a)["nome"] {
		t.Fatalf("convite: %+v", s.Convite)
	}
	expect(t, a.do("PUT", "/v1/onboarding/passos/convidado", map[string]any{"estado": "feito"}), 404)
	expect(t, b.do("PUT", "/v1/onboarding/passos/convidado", map[string]any{"estado": "talvez"}), 422)

	// a própria foto, sem permissão de cadastro; o passo passa a feito pelo dado
	expect(t, b.upload("/v1/meu-perfil/foto", "eu.txt", []byte("texto")), 422)
	if r := b.upload("/v1/meu-perfil/foto", "eu.png", fotoPNG(t, 200, 200)); r.Status >= 300 {
		t.Fatalf("minha foto: %d %s", r.Status, r.Body)
	}
	if p := onbLer(t, b).passo(t, "foto"); p.Estado != "feito" || p.Origem != "dados" {
		t.Fatalf("foto pelos dados: %+v", p)
	}
	// o aparelho com avisos marca «no seu bolso»
	if _, err := h.db.Sys.Exec(context.Background(), `INSERT INTO push_assinaturas (id, tenant_id, user_id, endpoint, p256dh, auth)
		SELECT gen_random_uuid(), tenant_id, id, 'https://push.nitrous.test/aparelho', 'chave', 'segredo' FROM users WHERE email = 'beatriz.onb@nitrous.test'`); err != nil {
		t.Fatal(err)
	}
	if p := onbLer(t, b).passo(t, "bolso"); p.Estado != "feito" || p.Origem != "dados" {
		t.Fatalf("bolso pelos dados: %+v", p)
	}
	if onbLer(t, a).passo(t, "bolso").Estado != "pendente" {
		t.Fatal("o aparelho da Beatriz marcou o passo da dona")
	}

	r := b.do("PUT", "/v1/onboarding/passos/convidado", map[string]any{"estado": "pulado"})
	expect(t, r, 200)
	r.JSON(&s)
	if s.Convite == nil || s.Convite.Pendente || s.passo(t, "proteger").Estado != "pulado" || s.passo(t, "tour").Estado != "pulado" || s.passo(t, "bolso").Estado != "feito" {
		t.Fatalf("pular o fluxo: %+v", s)
	}
	if s.passo(t, "cnpj").Estado != "pendente" {
		t.Fatal("pular o fluxo curto mexeu num passo da empresa")
	}
	if meDe(t, b)["convite_pendente"] == true {
		t.Fatal("depois de pular, o fluxo não abre mais")
	}
}

// §5: o cartão «Continue configurando» é decidido aqui. Quem já usava o sistema sem passar pela configuração nova não o ganha
// porque a administração marcou um passo da empresa.
func TestOnboardingQuemAcompanha(t *testing.T) {
	h := setup(t)
	a, _ := h.empresa("Onb Acompanha")
	gid := grupoID(t, a, "Vendedor")
	lojaA := meDe(t, a)["loja_atual"].(map[string]any)["id"].(string)
	expect(t, a.do("POST", "/v1/funcionarios", map[string]any{"nome": "Antigo", "email": "antigo.onb@nitrous.test", "lojas": []string{lojaA},
		"acesso": map[string]any{"permitir": true, "grupo_id": gid, "senha": "senha-antigo-123"}}), 201)
	antigo := login(t, h, "antigo.onb@nitrous.test", "senha-antigo-123")

	if onbLer(t, a).Acompanha || onbLer(t, antigo).Acompanha {
		t.Fatal("ninguém passou pela configuração ainda")
	}
	onbMarcar(t, a, "cnpj", "feito")
	onbMarcar(t, a, "tour", "feito") // passo da pessoa da administração: não vale para os outros
	if !onbLer(t, a).Acompanha {
		t.Fatal("quem administra e já marcou um passo acompanha")
	}
	if s := onbLer(t, antigo); s.Acompanha || s.Convite != nil {
		t.Fatalf("o funcionário antigo passou a ver o cartão pela marca da administração: %+v", s)
	}
	onbMarcar(t, antigo, "tour", "pulado")
	if !onbLer(t, antigo).Acompanha {
		t.Fatal("com marca própria, a pessoa acompanha")
	}

	expect(t, convite(t, a, "Nova", "nova.onb@nitrous.test", gid, lojaA), 201)
	expect(t, redefinir(h, tokenDoEmail(t, h, "nova.onb@nitrous.test", 1), "senha-nova-1234"), 204)
	if !onbLer(t, login(t, h, "nova.onb@nitrous.test", "senha-nova-1234")).Acompanha {
		t.Fatal("quem entrou por convite acompanha")
	}
}

// «Pular tudo» marca o que faltava como pulado e dispensa o primeiro acesso antigo; «Terminar depois» não perde nada;
// concluir marca «Tudo pronto».
func TestOnboardingPularTudoEConcluir(t *testing.T) {
	h := setup(t)
	a, _ := h.empresa("Onb Pular")
	if !meDe(t, a)["primeiro_acesso"].(bool) {
		t.Fatal("a empresa nova devia ter o primeiro acesso pendente")
	}
	onbMarcar(t, a, "ola", "feito")
	r := a.do("POST", "/v1/onboarding/pular-tudo", nil)
	expect(t, r, 200)
	var s onbStatus
	r.JSON(&s)
	if s.Feitos != 1 || s.Pulados != 12 || s.OndeParou != "cnpj" {
		t.Fatalf("pular tudo: %+v", s)
	}
	if meDe(t, a)["primeiro_acesso"].(bool) {
		t.Fatal("pular tudo devia dispensar o primeiro acesso antigo")
	}

	b, _ := h.empresa("Onb Concluir")
	expect(t, b.do("POST", "/v1/onboarding/concluir", map[string]any{"acao": "talvez"}), 422)
	r = b.do("POST", "/v1/onboarding/concluir", map[string]any{"acao": "dispensar"})
	expect(t, r, 200)
	r.JSON(&s)
	if s.Concluido || s.Pulados != 0 {
		t.Fatalf("terminar depois não conclui nem pula: %+v", s)
	}
	if meDe(t, b)["primeiro_acesso"].(bool) {
		t.Fatal("terminar depois devia dispensar o primeiro acesso antigo")
	}
	r = b.do("POST", "/v1/onboarding/concluir", map[string]any{"acao": "concluir"})
	expect(t, r, 200)
	r.JSON(&s)
	if !s.Concluido {
		t.Fatalf("concluir: %+v", s)
	}
}

// A ferramenta MCP chama o mesmo service e é só de leitura.
func TestOnboardingMCP(t *testing.T) {
	h := setup(t)
	a, _ := h.empresa("Onb MCP")
	onbMarcar(t, a, "ola", "feito")
	s := h.sessaoMCP(t, a)
	ctx := context.Background()
	tools, err := s.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	achou := false
	for _, tl := range tools.Tools {
		if tl.Name == "onboarding_status" {
			achou = true
			if tl.Annotations == nil || !tl.Annotations.ReadOnlyHint {
				t.Error("onboarding_status devia ser somente leitura")
			}
		}
	}
	if !achou {
		t.Fatal("falta a ferramenta onboarding_status")
	}
	res, err := s.CallTool(ctx, &mcp.CallToolParams{Name: "onboarding_status", Arguments: map[string]any{}})
	if err != nil || res.IsError {
		t.Fatalf("onboarding_status: %v %s", err, textoMCP(res))
	}
	if txt := textoMCP(res); !strings.Contains(txt, `"id":"ola"`) || !strings.Contains(txt, `"estado":"feito"`) {
		t.Fatalf("saída: %s", txt)
	}
	// chave de API não marca passo: a configuração é de uma pessoa
	rr := a.do("POST", "/v1/chaves-api", map[string]any{"nome": "Agente onb 2", "escopos": []string{"api:write"}})
	if rr.Status == 201 {
		k := &client{h: h, token: rr.M()["chave"].(string)}
		if k.do("PUT", "/v1/onboarding/passos/cnpj", map[string]any{"estado": "feito"}).Status == 200 {
			t.Fatal("chave de API marcou passo")
		}
	}
}

func TestIsolamentoOnboardingPassos(t *testing.T) {
	h := setup(t)
	a, emailA := h.empresa("Onb Iso A")
	b, emailB := h.empresa("Onb Iso B")
	onbMarcar(t, a, "cnpj", "feito")
	onbMarcar(t, a, "tour", "feito")
	if onbLer(t, b).passo(t, "cnpj").Estado != "pendente" {
		t.Fatal("a empresa B vê o progresso da A")
	}
	tA, tB := tenantDe(t, h, emailA), tenantDe(t, h, emailB)
	txEmpresa(t, h, tB, false, func(ctx context.Context, tx pgx.Tx) error {
		var n int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM onboarding_passos`).Scan(&n); err != nil {
			return err
		}
		if n != 0 {
			return fmt.Errorf("RLS: a empresa B enxerga %d linha(s) da A", n)
		}
		return nil
	})
	var userA string
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT id::text FROM users WHERE tenant_id=$1 LIMIT 1`, tA).Scan(&userA); err != nil {
		t.Fatal(err)
	}
	txEmpresa(t, h, tB, false, func(ctx context.Context, tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO onboarding_passos (tenant_id, user_id, passo, estado) VALUES ($1, $2, 'cnpj', 'feito')`, tA, userA); err == nil {
			return fmt.Errorf("a empresa B gravou com o tenant da A")
		}
		return nil
	})
}
