package app_test

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/platform/eventos"
	"nitrous/api/internal/platform/webpush"
)

// LX-12: comunicados da equipe e Web Push. O enviador de push dos testes é o falso (App.PushFalso): nenhum teste manda push de verdade.

type comPag struct {
	Items []struct {
		ID               string `json:"id"`
		Titulo           string `json:"titulo"`
		ExigeConfirmacao bool   `json:"exige_confirmacao"`
		Pendente         bool   `json:"pendente"`
		LidoEm           string `json:"lido_em"`
		ConfirmadoEm     string `json:"confirmado_em"`
		Destinatarios    int    `json:"destinatarios"`
		Lidos            int    `json:"lidos"`
		Confirmados      int    `json:"confirmados"`
		ArquivadoEm      string `json:"arquivado_em"`
		Anexos           []struct{ ID, Nome string }
	} `json:"items"`
	Total int `json:"total"`
}

func comLista(t *testing.T, c *client, path string) comPag {
	t.Helper()
	var p comPag
	r := c.do("GET", path, nil)
	expect(t, r, 200)
	r.JSON(&p)
	return p
}

// chaves de aparelho válidas (apêndice A do RFC 8291): ponto P-256 de 65 bytes e segredo de 16 bytes
const (
	p256dhValido = "BCVxsr7N_eNgVRqvHtD0zTZsEc6-VV-JvLexhqUzORcxaOzi6-AYWXvTBHm4bjyPjs7Vd8pZGH6SRpkNtoIAiw4"
	authValido   = "BTBZMqHH6r4Tts7J_aSIgg"
)

func publicaCom(t *testing.T, c *client, corpo map[string]any) string {
	t.Helper()
	if _, ok := corpo["exige_confirmacao"]; !ok {
		corpo["exige_confirmacao"] = false // o campo é obrigatório no contrato (bool sem omitempty)
	}
	r := c.do("POST", "/v1/comunicados", corpo)
	expect(t, r, 201)
	c.h.app.Comunicados.AguardarPush()
	return r.M()["id"].(string)
}

func idDe(t *testing.T, h *harness, c *client) string {
	t.Helper()
	var me map[string]any
	c.do("GET", "/v1/auth/me", nil).JSON(&me)
	return me["user_id"].(string)
}

func TestComunicadosPublicoLeituraEConfirmacao(t *testing.T) {
	h := setup(t)
	x := novoCenarioLojas(t, h, "Com Publico")
	gerente := usuarioComLojas(t, h, x.admin, "Gerente Com", append([]string{"comunicados.publicar"}, gruposAmplos...), []string{x.lojaA})

	// o formulário oferece os destinos: o administrador vê tudo; quem só acessa a loja A, só a A (e não publica para todos)
	var op struct {
		Todos   bool                  `json:"todos"`
		Lojas   []struct{ ID string } `json:"lojas"`
		Grupos  []struct{ ID string } `json:"grupos"`
		Pessoas []struct{ ID string } `json:"pessoas"`
	}
	r := x.admin.do("GET", "/v1/comunicados/opcoes", nil)
	expect(t, r, 200)
	r.JSON(&op)
	if !op.Todos || len(op.Lojas) != 2 || len(op.Grupos) < 2 || len(op.Pessoas) < 4 {
		t.Fatalf("opções do administrador: %+v", op)
	}
	r = gerente.do("GET", "/v1/comunicados/opcoes", nil)
	expect(t, r, 200)
	op.Lojas, op.Grupos, op.Pessoas = nil, nil, nil
	r.JSON(&op)
	if op.Todos || len(op.Lojas) != 1 || len(op.Grupos) != 0 || len(op.Pessoas) != 0 {
		t.Fatalf("opções de quem só acessa a loja A: %+v", op)
	}
	expect(t, x.soA.do("GET", "/v1/comunicados/opcoes", nil), 403)

	// quem não tem a permissão não publica nem vê a gestão
	expect(t, x.soA.do("POST", "/v1/comunicados", map[string]any{"titulo": "x", "texto": "y", "exige_confirmacao": false, "publico": "todos"}), 403)
	expect(t, x.soA.do("GET", "/v1/comunicados/gestao", nil), 403)

	// validação
	expect(t, x.admin.do("POST", "/v1/comunicados", map[string]any{"titulo": "x", "texto": "y", "exige_confirmacao": false, "publico": "lojas", "alvo_ids": []string{}}), 422)
	expect(t, x.admin.do("POST", "/v1/comunicados", map[string]any{"titulo": "x", "texto": "y", "exige_confirmacao": false, "publico": "lojas", "alvo_ids": []string{uuid.NewString()}}), 422) // loja que não é da empresa

	// público «lojas»: quem acessa a loja B (administrador «*» e «ambas»), não quem só tem a A
	idLojaB := publicaCom(t, x.admin, map[string]any{"titulo": "Inventário na filial B", "texto": "Sábado, 8h.", "publico": "lojas", "alvo_ids": []string{x.lojaB}, "exige_confirmacao": true})
	if p := comLista(t, x.soA, "/v1/comunicados"); p.Total != 0 {
		t.Fatalf("quem só acessa a loja A não recebe o da loja B: %+v", p)
	}
	for nome, c := range map[string]*client{"admin": x.admin, "ambas": x.ambas} {
		p := comLista(t, c, "/v1/comunicados")
		if p.Total != 1 || !p.Items[0].Pendente || !p.Items[0].ExigeConfirmacao {
			t.Fatalf("%s deveria ter 1 comunicado pendente: %+v", nome, p)
		}
	}
	// o aviso entra no sino de quem recebe, na categoria própria, e o selo conta
	n := notifs(t, x.ambas, "?categoria=comunicados")
	if n.Total != 1 || n.Items[0].Aviso != "comunicado" || n.Items[0].Link != "/comunicados" || selo(t, x.ambas) != 1 {
		t.Fatalf("aviso do comunicado no sino: %+v", n)
	}
	// o aviso do comunicado é crítico para as preferências: o sino não se desliga
	var prefs struct {
		Avisos []struct {
			Chave   string `json:"chave"`
			Critico bool   `json:"critico"`
		} `json:"avisos"`
	}
	r = x.soA.do("GET", "/v1/notificacoes/preferencias", nil)
	expect(t, r, 200)
	r.JSON(&prefs)
	achou := false
	for _, a := range prefs.Avisos {
		if a.Chave == "comunicado" && a.Critico {
			achou = true
		}
	}
	if !achou {
		t.Fatalf("o comunicado deveria aparecer nas preferências como crítico: %+v", prefs)
	}

	// confirmar: só nos que exigem; vale também como lido e apaga o selo
	expect(t, x.ambas.do("POST", "/v1/comunicados/"+idLojaB+"/confirmar", nil), 204)
	expect(t, x.ambas.do("POST", "/v1/comunicados/"+idLojaB+"/confirmar", nil), 204) // idempotente
	if p := comLista(t, x.ambas, "/v1/comunicados?pendentes=sim"); p.Total != 0 {
		t.Fatalf("confirmado não fica em destaque: %+v", p)
	}
	if selo(t, x.ambas) != 0 {
		t.Fatal("confirmar deveria apagar o selo do sino")
	}
	expect(t, x.soA.do("POST", "/v1/comunicados/"+idLojaB+"/confirmar", nil), 404) // não é do público

	// o gestor vê quem leu e confirmou, e quando
	g := comLista(t, x.admin, "/v1/comunicados/gestao")
	if g.Total != 1 || g.Items[0].Destinatarios != 2 || g.Items[0].Lidos != 1 || g.Items[0].Confirmados != 1 {
		t.Fatalf("números da gestão: %+v", g)
	}
	var leit []struct {
		Nome         string `json:"nome"`
		LidoEm       string `json:"lido_em"`
		ConfirmadoEm string `json:"confirmado_em"`
	}
	r = x.admin.do("GET", "/v1/comunicados/"+idLojaB+"/leituras", nil)
	expect(t, r, 200)
	r.JSON(&leit)
	if len(leit) != 2 || leit[0].ConfirmadoEm == "" || leit[0].LidoEm == "" || leit[1].ConfirmadoEm != "" {
		t.Fatalf("leituras (quem confirmou primeiro): %+v", leit)
	}
	expect(t, x.soA.do("GET", "/v1/comunicados/"+idLojaB+"/leituras", nil), 403)

	// comunicado que não exige confirmação: confirmar é recusado; ler tira do destaque
	idTodos := publicaCom(t, x.admin, map[string]any{"titulo": "Feriado", "texto": "Fechado na segunda.", "publico": "todos"})
	expect(t, x.soA.do("POST", "/v1/comunicados/"+idTodos+"/confirmar", nil), 422)
	if p := comLista(t, x.soA, "/v1/comunicados?pendentes=sim"); p.Total != 1 {
		t.Fatalf("o de todos chega a quem só tem a loja A: %+v", p)
	}
	expect(t, x.soA.do("POST", "/v1/comunicados/"+idTodos+"/lida", nil), 204)
	if p := comLista(t, x.soA, "/v1/comunicados?pendentes=sim"); p.Total != 0 {
		t.Fatalf("lido sai do destaque: %+v", p)
	}
	if p := comLista(t, x.soA, "/v1/comunicados"); p.Total != 1 || p.Items[0].Pendente {
		t.Fatalf("lido continua na lista, sem destaque: %+v", p)
	}

	// grupos e pessoas
	var perfil map[string]any
	gerente.do("GET", "/v1/auth/me", nil).JSON(&perfil)
	idGerente := idDe(t, h, gerente)
	idPessoa := publicaCom(t, x.admin, map[string]any{"titulo": "Só para o gerente", "texto": "Reunião.", "publico": "pessoas", "alvo_ids": []string{idGerente}})
	if p := comLista(t, gerente, "/v1/comunicados?pendentes=sim"); p.Total != 2 { // o das lojas não inclui quem só acessa a A; o «todos» e este
		// gerente: «todos» + «pessoas»
		t.Fatalf("o gerente deveria ter 2 pendentes: %+v", p)
	}
	if p := comLista(t, x.ambas, "/v1/comunicados?pendentes=sim"); p.Total != 1 { // só o «todos»
		t.Fatalf("quem não é do público de «pessoas» não o recebe: %+v", p)
	}
	var grupoAmbas string
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT grupo_id::text FROM users WHERE id = $1`, idDe(t, h, x.ambas)).Scan(&grupoAmbas); err != nil {
		t.Fatal(err)
	}
	publicaCom(t, x.admin, map[string]any{"titulo": "Para o grupo", "texto": "Oi.", "publico": "grupos", "alvo_ids": []string{grupoAmbas}})
	if p := comLista(t, x.ambas, "/v1/comunicados?pendentes=sim"); p.Total != 2 {
		t.Fatalf("o grupo recebe: %+v", p)
	}
	if p := comLista(t, x.soA, "/v1/comunicados?pendentes=sim"); p.Total != 0 {
		t.Fatalf("outro grupo não recebe: %+v", p)
	}
	_ = idPessoa

	// quem só acessa algumas lojas publica só para elas
	expect(t, gerente.do("POST", "/v1/comunicados", map[string]any{"titulo": "x", "texto": "y", "exige_confirmacao": false, "publico": "todos"}), 403)
	expect(t, gerente.do("POST", "/v1/comunicados", map[string]any{"titulo": "x", "texto": "y", "exige_confirmacao": false, "publico": "lojas", "alvo_ids": []string{x.lojaB}}), 403)
	publicaCom(t, gerente, map[string]any{"titulo": "Da loja A", "texto": "Oi.", "publico": "lojas", "alvo_ids": []string{x.lojaA}})

	// arquivar tira do sino, do destaque e da lista de quem recebe; a gestão guarda
	expect(t, x.soA.do("POST", "/v1/comunicados/"+idTodos+"/arquivar", nil), 403)
	expect(t, x.admin.do("POST", "/v1/comunicados/"+idTodos+"/arquivar", nil), 204)
	for _, c := range []*client{x.soA, x.ambas} {
		for _, it := range comLista(t, c, "/v1/comunicados").Items {
			if it.ID == idTodos {
				t.Fatal("o arquivado não aparece para quem recebeu")
			}
		}
	}
	if p := comLista(t, x.admin, "/v1/comunicados/gestao?arquivados=sim"); p.Total != 1 || p.Items[0].ID != idTodos || p.Items[0].ArquivadoEm == "" {
		t.Fatalf("arquivados da gestão: %+v", p)
	}
	expect(t, x.admin.do("POST", "/v1/comunicados/"+idTodos+"/desarquivar", nil), 204)
	if p := comLista(t, x.admin, "/v1/comunicados/gestao?arquivados=sim"); p.Total != 0 {
		t.Fatalf("desarquivado volta: %+v", p)
	}
}

func TestComunicadosAnexo(t *testing.T) {
	h := setup(t)
	x := novoCenarioLojas(t, h, "Com Anexo")
	id := publicaCom(t, x.admin, map[string]any{"titulo": "Escala", "texto": "Veja o anexo.", "publico": "lojas", "alvo_ids": []string{x.lojaB}})
	r := x.admin.upload("/v1/anexos?entidade=comunicado&entidade_id="+id, "escala.txt", []byte("segunda: Ana"))
	expect(t, r, 201)
	aid := r.M()["id"].(string)
	expect(t, x.ambas.upload("/v1/anexos?entidade=comunicado&entidade_id="+id, "x.txt", []byte("x")), 403) // quem recebe não anexa
	// quem recebe baixa; quem não é do público não vê nem baixa
	if r := x.ambas.do("GET", "/v1/anexos/"+aid, nil); r.Status != 200 || string(r.Body) != "segunda: Ana" {
		t.Fatalf("o destinatário deveria baixar o anexo: %d %s", r.Status, r.Body)
	}
	expect(t, x.soA.do("GET", "/v1/anexos/"+aid, nil), 404)
	expect(t, x.soA.do("GET", "/v1/anexos?entidade=comunicado&entidade_id="+id, nil), 404)
	// o anexo aparece nas duas visões
	if p := comLista(t, x.ambas, "/v1/comunicados"); len(p.Items[0].Anexos) != 1 || p.Items[0].Anexos[0].Nome != "escala.txt" {
		t.Fatalf("anexo na visão de quem recebe: %+v", p)
	}
	if p := comLista(t, x.admin, "/v1/comunicados/gestao"); len(p.Items[0].Anexos) != 1 {
		t.Fatalf("anexo na gestão: %+v", p)
	}
}

type pushApar struct {
	ID         string   `json:"id"`
	Endpoint   string   `json:"endpoint"`
	Categorias []string `json:"categorias"`
}

func assinaPush(t *testing.T, c *client, endpoint string, cats []string) pushApar {
	t.Helper()
	if cats == nil {
		cats = []string{} // «categorias» é obrigatória e não aceita null: lista vazia = aparelho sem consentimento
	}
	r := c.do("PUT", "/v1/notificacoes/push/aparelho", map[string]any{"endpoint": endpoint, "p256dh": p256dhValido, "auth": authValido, "rotulo": "Chrome no Android", "categorias": cats})
	expect(t, r, 200)
	var a pushApar
	r.JSON(&a)
	return a
}

func TestPushConsentimentoPorAparelhoECategoria(t *testing.T) {
	h := setup(t)
	f := h.app.PushFalso
	if f == nil {
		t.Fatal("o app de teste deveria ter o enviador de push falso")
	}
	x := novoCenarioLojas(t, h, "Push Consent")
	ctx := context.Background()

	var est struct {
		Ativo        bool                     `json:"ativo"`
		ChavePublica string                   `json:"chave_publica"`
		Categorias   []struct{ Chave string } `json:"categorias"`
		Aparelhos    []pushApar               `json:"aparelhos"`
	}
	r := x.soA.do("GET", "/v1/notificacoes/push", nil)
	expect(t, r, 200)
	r.JSON(&est)
	if !est.Ativo || est.ChavePublica == "" || len(est.Aparelhos) != 0 {
		t.Fatalf("estado do push: %+v", est)
	}
	temCat := func(c string) bool {
		for _, k := range est.Categorias {
			if k.Chave == c {
				return true
			}
		}
		return false
	}
	if !temCat("comunicados") || !temCat("fiscal") {
		t.Fatalf("categorias oferecidas: %+v", est.Categorias)
	}

	// validações
	expect(t, x.soA.do("PUT", "/v1/notificacoes/push/aparelho", map[string]any{"endpoint": "http://inseguro.test/x", "p256dh": p256dhValido, "auth": authValido, "categorias": []string{}}), 422)
	expect(t, x.soA.do("PUT", "/v1/notificacoes/push/aparelho", map[string]any{"endpoint": "https://push.nitrous.test/a", "p256dh": p256dhValido, "auth": authValido, "categorias": []string{"inexistente"}}), 422)

	// chaves do aparelho e endereço de push são conferidos (nada de ponto fora da curva, porta alheia, usuário na URL ou IP interno)
	for nome, corpo := range map[string]map[string]any{
		"chave curta": {"endpoint": "https://push.nitrous.test/a", "p256dh": "BPxxxxxxxxxxxxxxxx", "auth": authValido},
		"auth curta":  {"endpoint": "https://push.nitrous.test/a", "p256dh": p256dhValido, "auth": "abc12345"},
		"porta":       {"endpoint": "https://push.nitrous.test:8443/a", "p256dh": p256dhValido, "auth": authValido},
		"com usuário": {"endpoint": "https://u:s@push.nitrous.test/a", "p256dh": p256dhValido, "auth": authValido},
	} {
		corpo["categorias"] = []string{}
		if r := x.soA.do("PUT", "/v1/notificacoes/push/aparelho", corpo); r.Status != 422 {
			t.Errorf("%s: esperava 422, veio %d %s", nome, r.Status, r.Body)
		}
	}

	// três aparelhos: comunicados, só fiscal e nenhum consentimento ainda
	sem := assinaPush(t, x.soA, "https://push.nitrous.test/sem-consentimento", nil)
	soFiscal := assinaPush(t, x.soA, "https://push.nitrous.test/so-fiscal", []string{"fiscal"})
	comCom := assinaPush(t, x.soA, "https://push.nitrous.test/comunicados", []string{"comunicados", "fiscal"})
	_, _ = sem, soFiscal
	outra := assinaPush(t, x.ambas, "https://push.nitrous.test/ambas", []string{"comunicados"})

	id := publicaCom(t, x.admin, map[string]any{"titulo": "Reunião às 9h", "texto": "Todos na sala.", "publico": "todos"})
	env := f.Enviados()
	pontas := map[string]bool{}
	for _, e := range env {
		pontas[e.Assinatura.Endpoint] = true
	}
	if len(env) != 2 || !pontas[comCom.Endpoint] || !pontas[outra.Endpoint] {
		t.Fatalf("o push do comunicado vai só a quem aceitou «comunicados» (sem consentimento e só-fiscal ficam de fora): %d %v", len(env), pontas)
	}
	var carga map[string]string
	if err := json.Unmarshal(env[0].Carga, &carga); err != nil || carga["titulo"] != "Reunião às 9h" || carga["link"] != "/comunicados" || carga["categoria"] != "comunicados" || !strings.Contains(carga["tag"], id) {
		t.Fatalf("carga do push: %s", env[0].Carga)
	}

	// um aviso fiscal chega aos aparelhos que aceitaram «fiscal» (e só a quem o sino entrega)
	f.Limpar()
	var tid uuid.UUID
	if err := h.db.Sys.QueryRow(ctx, `SELECT tenant_id FROM lojas WHERE id = $1`, x.lojaA).Scan(&tid); err != nil {
		t.Fatal(err)
	}
	limpaEventos(t, h)
	publicaNaLoja(t, h, tid, eventos.NotaRejeitada, uuid.New(), &x.lojaA, map[string]any{"tipo": "nfe", "numero": 9})
	entregaTudo(t, h)
	pontas = map[string]bool{}
	for _, e := range f.Enviados() {
		pontas[e.Assinatura.Endpoint] = true
	}
	if !pontas[soFiscal.Endpoint] || !pontas[comCom.Endpoint] || pontas[sem.Endpoint] || pontas[outra.Endpoint] {
		t.Fatalf("push fiscal: %v", pontas)
	}

	// mudar a escolha vale na hora; sair da conta (cancelar por endereço) para o push
	assinaPush(t, x.soA, comCom.Endpoint, []string{"fiscal"})
	f.Limpar()
	publicaCom(t, x.admin, map[string]any{"titulo": "Outro", "texto": "x", "publico": "todos"})
	for _, e := range f.Enviados() {
		if e.Assinatura.Endpoint == comCom.Endpoint {
			t.Fatal("o aparelho que tirou «comunicados» não recebe mais")
		}
	}
	expect(t, x.ambas.do("DELETE", "/v1/notificacoes/push/aparelho?endpoint="+outra.Endpoint, nil), 204)
	expect(t, x.ambas.do("DELETE", "/v1/notificacoes/push/aparelho?endpoint="+outra.Endpoint, nil), 204) // idempotente
	f.Limpar()
	publicaCom(t, x.admin, map[string]any{"titulo": "Terceiro", "texto": "x", "publico": "todos"})
	for _, e := range f.Enviados() {
		if e.Assinatura.Endpoint == outra.Endpoint {
			t.Fatal("aparelho removido não recebe")
		}
	}
	// os pushes de comunicado e de aviso crítico saem com urgência normal
	for _, e := range f.Enviados() {
		if e.Urgencia != "normal" {
			t.Fatalf("urgência do push crítico: %q", e.Urgencia)
		}
	}
	// o mesmo aparelho (endereço) passa para a pessoa que entra nele depois: uma linha só, e a anterior perde o aparelho
	re := assinaPush(t, x.ambas, comCom.Endpoint, []string{"comunicados"})
	if re.ID != comCom.ID {
		t.Fatalf("o aparelho é o mesmo registro: %s x %s", re.ID, comCom.ID)
	}
	if n := contar(t, h, `SELECT count(*) FROM push_assinaturas WHERE endpoint = $1`, comCom.Endpoint); n != 1 {
		t.Fatalf("o endereço deveria ter uma linha só: %d", n)
	}
	var dono string
	if err := h.db.Sys.QueryRow(ctx, `SELECT user_id::text FROM push_assinaturas WHERE endpoint = $1`, comCom.Endpoint).Scan(&dono); err != nil || dono != idDe(t, h, x.ambas) {
		t.Fatalf("o aparelho passa a ser de quem assinou por último: %s %v", dono, err)
	}
	f.Limpar()
	publicaCom(t, x.admin, map[string]any{"titulo": "Depois da troca", "texto": "x", "publico": "pessoas", "alvo_ids": []string{idDe(t, h, x.soA)}})
	if len(f.Enviados()) != 0 {
		t.Fatal("quem perdeu o aparelho não recebe mais nele")
	}
	// ninguém apaga o aparelho de outra pessoa
	expect(t, x.ambas.do("DELETE", "/v1/notificacoes/push/aparelho?id="+soFiscal.ID, nil), 204)
	if n := contar(t, h, `SELECT count(*) FROM push_assinaturas WHERE id = $1`, soFiscal.ID); n != 1 {
		t.Fatal("outra pessoa apagou o aparelho")
	}

	// o serviço de push diz «expirada»: a assinatura é apagada
	f.Expiradas[soFiscal.Endpoint] = true
	publicaNaLoja(t, h, tid, eventos.NotaRejeitada, uuid.New(), &x.lojaA, map[string]any{"tipo": "nfe", "numero": 10})
	entregaTudo(t, h)
	if n := contar(t, h, `SELECT count(*) FROM push_assinaturas WHERE id = $1`, soFiscal.ID); n != 0 {
		t.Fatal("assinatura expirada deveria ser apagada")
	}
	// limite de aparelhos por pessoa
	// (a pessoa já tem os aparelhos dos passos anteriores: completa até 10 e o seguinte é recusado)
	for i := range 10 - contar(t, h, `SELECT count(*) FROM push_assinaturas WHERE user_id = $1`, idDe(t, h, x.ambas)) {
		r := x.ambas.do("PUT", "/v1/notificacoes/push/aparelho", map[string]any{"endpoint": fmt.Sprintf("https://push.nitrous.test/lim-%d", i), "p256dh": p256dhValido, "auth": authValido, "categorias": []string{}})
		if r.Status != 200 {
			t.Fatalf("aparelho %d: %d %s", i, r.Status, r.Body)
		}
	}
	expect(t, x.ambas.do("PUT", "/v1/notificacoes/push/aparelho", map[string]any{"endpoint": "https://push.nitrous.test/lim-11", "p256dh": p256dhValido, "auth": authValido, "categorias": []string{}}), 422)
}

func TestPushDesligadoSemChaves(t *testing.T) {
	h := setup(t)
	h.app.Notificacoes.ComPush(nil)
	c, _ := h.empresa("Push Off")
	var est struct {
		Ativo bool `json:"ativo"`
	}
	r := c.do("GET", "/v1/notificacoes/push", nil)
	expect(t, r, 200)
	r.JSON(&est)
	if est.Ativo {
		t.Fatal("sem enviador o push fica desligado")
	}
	expect(t, c.do("PUT", "/v1/notificacoes/push/aparelho", map[string]any{"endpoint": "https://push.nitrous.test/x", "p256dh": p256dhValido, "auth": authValido, "categorias": []string{}}), 422)
	publicaCom(t, c, map[string]any{"titulo": "ok", "texto": "o comunicado funciona sem push", "publico": "todos"})
}

func TestComunicadosMCP(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	x := novoCenarioLojas(t, h, "Com MCP")
	ag, _ := novoAgente(t, h, x.admin, "Agente")
	s := ag.s
	// publicar sai para a equipe (sino e push): o agente só pede, nada chega antes do «sim» de quem tem a permissão
	pedido := pendenteDe(t, ag.chama("publicar_comunicado", map[string]any{"titulo": "Pelo agente", "texto": "Texto.", "publico": "todos", "exige_confirmacao": true}))
	if p := comLista(t, x.soA, "/v1/comunicados?pendentes=sim"); p.Total != 0 {
		t.Fatalf("o comunicado do agente chegou antes da aprovação: %+v", p)
	}
	aprovarPedidoMCP(t, x.admin, pedido)
	if p := comLista(t, x.soA, "/v1/comunicados?pendentes=sim"); p.Total != 1 || p.Items[0].Titulo != "Pelo agente" || !p.Items[0].ExigeConfirmacao {
		t.Fatalf("o comunicado do agente deveria chegar à equipe: %+v", p)
	}
	res, err := s.CallTool(ctx, &mcp.CallToolParams{Name: "listar_comunicados", Arguments: map[string]any{"gestao": true}})
	if err != nil || res.IsError || !strings.Contains(res.Content[0].(*mcp.TextContent).Text, "Pelo agente") {
		t.Fatalf("listar_comunicados (gestão): %v %+v", err, res)
	}
	// chave só de leitura nem enxerga a ferramenta que grava; a de leitura da pessoa sem permissão de gestão é recusada
	sl := h.sessaoMCPNome(t, x.soA, "Leitura", "mcp:read")
	if res, err := sl.CallTool(ctx, &mcp.CallToolParams{Name: "listar_comunicados", Arguments: map[string]any{"gestao": true}}); err == nil && !res.IsError {
		t.Fatalf("quem não gere comunicados não lista a gestão: %+v", res)
	}
	res, err = sl.CallTool(ctx, &mcp.CallToolParams{Name: "listar_comunicados", Arguments: map[string]any{"pendentes": true}})
	if err != nil || res.IsError || !strings.Contains(res.Content[0].(*mcp.TextContent).Text, "Pelo agente") {
		t.Fatalf("listar_comunicados (recebidos): %v %+v", err, res)
	}
	tools, _ := sl.ListTools(ctx, nil)
	for _, tl := range tools.Tools {
		if strings.Contains(tl.Name, "comunicado") && tl.Name != "listar_comunicados" && tl.Name != "publicar_comunicado" {
			t.Fatalf("o MCP não confirma leitura: %s", tl.Name)
		}
	}
}

func TestIsolamentoComunicadosEPush(t *testing.T) {
	h := setup(t)
	a, emailA := h.empresa("Com Iso A")
	b, emailB := h.empresa("Com Iso B")
	tA, tB := tenantDe(t, h, emailA), tenantDe(t, h, emailB)
	id := publicaCom(t, a, map[string]any{"titulo": "Só da A", "texto": "x", "publico": "todos"})
	assinaPush(t, a, "https://push.nitrous.test/iso-a", []string{"comunicados"})

	for _, tabela := range []string{"comunicados", "comunicado_destinatarios", "push_assinaturas"} {
		txEmpresa(t, h, tB, false, func(ctx context.Context, tx pgx.Tx) error {
			var n int
			if err := tx.QueryRow(ctx, `SELECT count(*) FROM `+tabela).Scan(&n); err != nil {
				return err
			}
			if n != 0 {
				return fmt.Errorf("a empresa B enxerga %d linha(s) de %s da empresa A", n, tabela)
			}
			return nil
		})
		// e a B não grava com o tenant da A (a recusa prova o WITH CHECK da policy)
		txEmpresa(t, h, tB, false, func(ctx context.Context, tx pgx.Tx) error {
			var err error
			switch tabela {
			case "comunicados":
				_, err = tx.Exec(ctx, `INSERT INTO comunicados (id, tenant_id, titulo, texto, publico, criado_por) SELECT gen_random_uuid(), $1, 'x', 'y', 'todos', id FROM users LIMIT 1`, tA)
			case "comunicado_destinatarios":
				_, err = tx.Exec(ctx, `INSERT INTO comunicado_destinatarios (tenant_id, comunicado_id, user_id) VALUES ($1, gen_random_uuid(), gen_random_uuid())`, tA)
			default:
				_, err = tx.Exec(ctx, `INSERT INTO push_assinaturas (id, tenant_id, user_id, endpoint, p256dh, auth) SELECT gen_random_uuid(), $1, id, 'https://x.test/iso', 'k', 'a' FROM users LIMIT 1`, tA)
			}
			if err == nil {
				return fmt.Errorf("a empresa B gravou em %s com o tenant da A", tabela)
			}
			return nil
		})
	}
	if p := comLista(t, b, "/v1/comunicados"); p.Total != 0 {
		t.Fatalf("API: a empresa B recebe comunicado da A: %+v", p)
	}
	if p := comLista(t, b, "/v1/comunicados/gestao"); p.Total != 0 {
		t.Fatalf("API: a gestão da B mostra comunicado da A: %+v", p)
	}
	expect(t, b.do("GET", "/v1/comunicados/"+id+"/leituras", nil), 404)
	expect(t, b.do("POST", "/v1/comunicados/"+id+"/arquivar", nil), 404)
	expect(t, b.do("POST", "/v1/comunicados/"+id+"/lida", nil), 404)
	var est struct {
		Aparelhos []pushApar `json:"aparelhos"`
	}
	r := b.do("GET", "/v1/notificacoes/push", nil)
	expect(t, r, 200)
	r.JSON(&est)
	if len(est.Aparelhos) != 0 {
		t.Fatalf("a empresa B vê aparelhos da A: %+v", est)
	}
	var _ = webpush.ErrExpirada
}

func TestPushLimiteDeAlteracoes(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Push Limite")
	corpo := map[string]any{"endpoint": "https://push.nitrous.test/limite", "p256dh": p256dhValido, "auth": authValido, "categorias": []string{}}
	for i := range 30 {
		if r := c.do("PUT", "/v1/notificacoes/push/aparelho", corpo); r.Status != 200 {
			t.Fatalf("alteração %d: %d %s", i, r.Status, r.Body)
		}
	}
	r := c.do("PUT", "/v1/notificacoes/push/aparelho", corpo)
	expect(t, r, 429)
	if r.Header.Get("Retry-After") == "" {
		t.Fatal("o 429 deveria trazer Retry-After")
	}
}

// Quem só acessa algumas lojas gere só os comunicados que criou ou cujo público são lojas dele; quem acessa todas, a empresa toda.
func TestComunicadosGestorComLojasRestritas(t *testing.T) {
	h := setup(t)
	x := novoCenarioLojas(t, h, "Com Gestor Lojas")
	perm := append([]string{"comunicados.publicar", "comunicados.ver_todos"}, gruposAmplos...)
	gerA := usuarioComLojas(t, h, x.admin, "Gerente A", perm, []string{x.lojaA})
	gerTodas := usuarioComLojas(t, h, x.admin, "Gerente Duas", perm, []string{x.lojaA, x.lojaB})

	idB := publicaCom(t, x.admin, map[string]any{"titulo": "Só filial B", "texto": "x", "publico": "lojas", "alvo_ids": []string{x.lojaB}})
	idTodos := publicaCom(t, x.admin, map[string]any{"titulo": "Empresa toda", "texto": "x", "publico": "todos"})
	idA := publicaCom(t, x.admin, map[string]any{"titulo": "Só filial A", "texto": "x", "publico": "lojas", "alvo_ids": []string{x.lojaA}})
	idProprio := publicaCom(t, gerA, map[string]any{"titulo": "Do gerente A", "texto": "x", "publico": "lojas", "alvo_ids": []string{x.lojaA}})
	titulos := func(c *client) map[string]bool {
		out := map[string]bool{}
		for _, it := range comLista(t, c, "/v1/comunicados/gestao").Items {
			out[it.Titulo] = true
		}
		return out
	}
	vistos := titulos(gerA)
	if len(vistos) != 2 || !vistos["Só filial A"] || !vistos["Do gerente A"] {
		t.Fatalf("o gerente restrito vê só os da loja dele e os próprios: %v", vistos)
	}
	if total := comLista(t, gerA, "/v1/comunicados/gestao").Total; total != 2 {
		t.Fatalf("total da gestão restrita: %d", total)
	}
	if v := titulos(gerTodas); len(v) != 3 || v["Empresa toda"] { // as duas lojas, mas sem «*»: o comunicado da empresa toda não é dele
		t.Fatalf("o gerente das duas lojas vê o que é das duas lojas: %v", v)
	}
	if v := titulos(x.admin); len(v) != 4 {
		t.Fatalf("quem acessa todas as lojas («*») vê a empresa toda: %v", v)
	}
	// fora do alcance: leituras e arquivar dão 404 (não revelam que existe)
	for _, id := range []string{idB, idTodos} {
		expect(t, gerA.do("GET", "/v1/comunicados/"+id+"/leituras", nil), 404)
		expect(t, gerA.do("POST", "/v1/comunicados/"+id+"/arquivar", nil), 404)
		expect(t, gerA.do("POST", "/v1/comunicados/"+id+"/desarquivar", nil), 404)
	}
	expect(t, gerA.do("GET", "/v1/comunicados/"+idA+"/leituras", nil), 200)
	expect(t, gerA.do("POST", "/v1/comunicados/"+idProprio+"/arquivar", nil), 204)
	expect(t, gerTodas.do("GET", "/v1/comunicados/"+idB+"/leituras", nil), 200)
	// anexos: o gerente restrito não anexa nem baixa o de um comunicado fora do alcance dele
	r := x.admin.upload("/v1/anexos?entidade=comunicado&entidade_id="+idB, "b.txt", []byte("filial b"))
	expect(t, r, 201)
	aid := r.M()["id"].(string)
	expect(t, gerA.upload("/v1/anexos?entidade=comunicado&entidade_id="+idB, "x.txt", []byte("x")), 404)
	expect(t, gerA.do("GET", "/v1/anexos/"+aid, nil), 404)
	expect(t, gerTodas.do("GET", "/v1/anexos/"+aid, nil), 200)
	// mas anexa ao que alcança
	expect(t, gerA.upload("/v1/anexos?entidade=comunicado&entidade_id="+idA, "a.txt", []byte("filial a")), 201)
}
