package app_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/integracoes"
)

// INT-00: Central de integrações. Catálogo, adaptadores somente leitura do Mercado Livre e do Banco Inter, conexão por chaves
// com cofre, sugestões com aviso ao administrador do produto, isolamento e permissões.

// serasaFalso é um conector de teste (chaves) no cartão «serasa» do catálogo.
type serasaFalso struct{ testes int }

func (*serasaFalso) ID() string { return "serasa" }
func (*serasaFalso) Campos() []integracoes.Campo {
	return []integracoes.Campo{
		{Nome: "usuario", Rotulo: "Usuário", Obrigatorio: true},
		{Nome: "chave", Rotulo: "Chave da API", Secreto: true, Obrigatorio: true},
	}
}
func (*serasaFalso) Iniciar(context.Context, integracoes.IniciarEntrada) (string, error) {
	return "", integracoes.ErrSemOAuth
}
func (c *serasaFalso) Testar(_ context.Context, cred integracoes.Credenciais, _ string) (integracoes.Teste, error) {
	c.testes++
	if strings.HasPrefix(cred["chave"], "ruim") {
		return integracoes.Teste{}, errors.New("chave inválida")
	}
	return integracoes.Teste{ExtContaID: "conta-" + cred["usuario"], Apelido: "Serasa " + cred["usuario"], Escopos: []string{"consulta"}}, nil
}

func cartaoInteg(t *testing.T, c *client, id string) map[string]any {
	t.Helper()
	var cat struct {
		Items []map[string]any `json:"items"`
	}
	r := c.do("GET", "/v1/integracoes/catalogo", nil)
	expect(t, r, 200)
	r.JSON(&cat)
	for _, it := range cat.Items {
		if it["id"] == id {
			return it
		}
	}
	t.Fatalf("cartão %s não está no catálogo", id)
	return nil
}

func TestIntegracoesCatalogo(t *testing.T) {
	h := setup(t)
	a, _ := h.empresa("Integ Catalogo")
	var cat struct {
		Items        []map[string]any `json:"items"`
		Categorias   []string         `json:"categorias"`
		Conectadas   int              `json:"conectadas"`
		Disponiveis  int              `json:"disponiveis"`
		AdminProduto bool             `json:"admin_produto"`
	}
	r := a.do("GET", "/v1/integracoes/catalogo", nil)
	expect(t, r, 200)
	r.JSON(&cat)
	// 33 cartões do catálogo (32 + o WhatsApp oficial); antes: 32 cartões do catálogo (integracoes/catalogo.go); disponíveis = os 30 «disponivel» (INT-02: canais e bancos que já conectam, com o Itaú; CON-08: o Google Agenda; CRM-G14: o Outlook Agenda) mais o Serasa (requer contrato); o MDF-e é nativo do Fiscal e também está disponível (nenhum cartão segue «em breve»)
	if len(cat.Items) != 33 || len(cat.Categorias) != 6 || cat.Conectadas != 0 || cat.Disponiveis != 33 || cat.AdminProduto {
		t.Fatalf("catálogo inesperado: %d cartões, %d conectadas, %d disponíveis, admin=%v", len(cat.Items), cat.Conectadas, cat.Disponiveis, cat.AdminProduto)
	}
	esperado := map[string]string{"ml": "disponivel", "magalu": "disponivel", "amz": "disponivel", "gmail": "disponivel", "outlook": "disponivel", "google_agenda": "disponivel", "outlook_agenda": "disponivel", "inter": "disponivel", "mp": "disponivel", "me": "disponivel", "correios": "disponivel", "jadlog": "disponivel", "serasa": "requer_contrato", "mdfe": "disponivel", "stone": "disponivel", "cielo": "disponivel", "rede": "disponivel", "getnet": "disponivel", "pagseguro": "disponivel",
		"bb": "disponivel", "sicoob": "disponivel", "bradesco": "disponivel", "sicredi": "disponivel", "c6": "disponivel", "itau": "disponivel", "nuvem": "disponivel", "shopify": "disponivel", "tray": "disponivel", "shopee": "disponivel"}
	for id, est := range esperado {
		if c := cartaoInteg(t, a, id); c["estado"] != est {
			t.Fatalf("%s deveria estar %s: %v", id, est, c)
		}
	}
	// CON-05: sem o client id/secret no ambiente o Magalu e a Amazon ficam «aguardando credenciais»
	for _, id := range []string{"magalu", "amz"} {
		if c := cartaoInteg(t, a, id); c["aguardando_credenciais"] != true || c["fonte"] != "canais" {
			t.Fatalf("cartão do %s sem credenciais: %v", id, c)
		}
	}
	if c := cartaoInteg(t, a, "mp"); c["conector_pronto"] != false || c["fonte"] != "generica" {
		t.Fatalf("o Mercado Pago ainda não tem conector: %v", c)
	}
	// INT-02: os canais e os bancos que já conectam são lidos do módulo de origem, não dos conectores genéricos
	for id, fonte := range map[string]string{"nuvem": "canais", "shopify": "canais", "tray": "canais", "shopee": "canais", "c6": "bancos_api", "itau": "bancos_api"} {
		if c := cartaoInteg(t, a, id); c["conector_pronto"] != true || c["fonte"] != fonte {
			t.Fatalf("%s é lido de %s: %v", id, fonte, c)
		}
	}
	// a Cielo entra por arquivo (CON-01b): não há conexão a fazer, «conectar» leva à tela da conciliação de cartões
	if c := cartaoInteg(t, a, "cielo"); c["conector_pronto"] != true || c["fonte"] != "arquivo" {
		t.Fatalf("a Cielo é por arquivo: %v", c)
	}
	if c := cartaoInteg(t, a, "rede"); c["conector_pronto"] != true || c["fonte"] != "arquivo" {
		t.Fatalf("a Rede é por arquivo: %v", c)
	}
	if c := cartaoInteg(t, a, "getnet"); c["conector_pronto"] != true || c["fonte"] != "arquivo" {
		t.Fatalf("a Getnet é por arquivo: %v", c)
	}
	if c := cartaoInteg(t, a, "pagseguro"); c["conector_pronto"] != true || c["fonte"] != "arquivo" {
		t.Fatalf("o PagSeguro é por arquivo: %v", c)
	}
	var ini map[string]any
	ri := a.do("POST", "/v1/integracoes/provedores/cielo/conexoes/iniciar", map[string]any{})
	expect(t, ri, 200)
	ri.JSON(&ini)
	if ini["tipo"] != "existente" || ini["rota"] != "/financeiro/conciliacao/cartoes" {
		t.Fatalf("iniciar a Cielo: %v", ini)
	}
	if c := cartaoInteg(t, a, "ml"); c["conector_pronto"] != true || c["fonte"] != "canais" {
		t.Fatalf("o Mercado Livre é lido do módulo de canais: %v", c)
	}
	// detalhe com o texto da prévia
	var d map[string]any
	expect(t, a.do("GET", "/v1/integracoes/provedores/mp", nil), 200)
	a.do("GET", "/v1/integracoes/provedores/mp", nil).JSON(&d)
	if len(d["faz"].([]any)) != 3 || len(d["precisa"].([]any)) != 3 || d["pode_configurar"] != true {
		t.Fatalf("detalhe do Mercado Pago: %v", d)
	}
	expect(t, a.do("GET", "/v1/integracoes/provedores/naoexiste", nil), 404)
	// sem conector: conectar devolve 409 com a explicação, sem criar nada
	r = a.do("POST", "/v1/integracoes/provedores/mp/conexoes/iniciar", map[string]any{})
	expect(t, r, 409)
	expect(t, a.do("POST", "/v1/integracoes/provedores/mp/conexoes", map[string]any{"campos": map[string]string{}}), 409)
	if contar(t, h, `SELECT count(*) FROM integracoes_conexoes`) != 0 {
		t.Fatal("nada deveria ter sido gravado")
	}
}

func TestIntegracoesAdaptadoresMLEInter(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	a, email := h.empresa("Integ Adaptadores")
	loja := lojaDe(t, a)
	tenant := tenantDe(t, h, email)
	// Mercado Livre: uma conta conectada e outra pedindo reconexão (tabelas do CV, escritas direto: a Central só lê)
	h.db.Sys.Exec(ctx, `INSERT INTO mkt_contas (tenant_id, canal, apelido, loja_id, ext_conta_id, situacao, ultima_sync_em) VALUES ($1, 'ml', 'Loja Exemplo', $2, 'V1', 'conectada', now() - interval '2 minutes')`, tenant, loja)
	h.db.Sys.Exec(ctx, `INSERT INTO mkt_contas (tenant_id, canal, apelido, loja_id, ext_conta_id, situacao, erro_msg) VALUES ($1, 'ml', 'Casa & Cia', $2, 'V2', 'reconectar', 'invalid_grant')`, tenant, loja)
	// Inter: certificado que vence em 12 dias
	var conta uuid.UUID
	if err := h.db.Sys.QueryRow(ctx, `INSERT INTO contas_bancarias (id, tenant_id, nome, banco) VALUES (gen_random_uuid(), $1, 'Inter PJ', '077') RETURNING id`, tenant).Scan(&conta); err != nil {
		t.Fatal(err)
	}
	if _, err := h.db.Sys.Exec(ctx, `INSERT INTO banco_api_conexoes (id, tenant_id, conta_bancaria_id, banco, ambiente, client_id_cifrado, client_secret_cifrado, certificado_cifrado, chave_cifrada, cert_validade, teste_ok, teste_em)
		VALUES (gen_random_uuid(), $1, $2, '077', 'producao', '\x00', '\x00', '\x00', '\x00', now() + interval '12 days', true, now() - interval '8 minutes')`, tenant, conta); err != nil {
		t.Fatal(err)
	}
	antes := contar(t, h, `SELECT count(*) FROM mkt_contas`) + contar(t, h, `SELECT count(*) FROM banco_api_conexoes`)

	ml := cartaoInteg(t, a, "ml")
	if ml["estado"] != "erro" || ml["aviso"] != "Casa & Cia precisa reconectar" || ml["conexoes"].(float64) != 2 {
		t.Fatalf("o cartão do ML deveria refletir a conta que pede reconexão: %v", ml)
	}
	inter := cartaoInteg(t, a, "inter")
	if inter["estado"] != "conectada" || !strings.HasPrefix(inter["aviso"].(string), "Certificado vence em ") || inter["ultima_sync"] == nil {
		t.Fatalf("o cartão do Inter deveria estar conectado, com aviso de certificado: %v", inter)
	}
	var cat struct {
		Conectadas   int `json:"conectadas"`
		PedemAtencao int `json:"pedem_atencao"`
	}
	a.do("GET", "/v1/integracoes/catalogo", nil).JSON(&cat)
	if cat.Conectadas != 2 || cat.PedemAtencao != 2 {
		t.Fatalf("resumo: %+v", cat)
	}
	// detalhe: conexões e, para quem vê os canais, a atividade do módulo de origem
	h.db.Sys.Exec(ctx, `INSERT INTO mkt_log (tenant_id, conta_id, tipo, nivel, mensagem) SELECT $1, id, 'pedido', 'info', 'Pedido P1 recebido' FROM mkt_contas WHERE ext_conta_id = 'V1'`, tenant)
	var d struct {
		Conexoes  []map[string]any `json:"conexoes_lista"`
		Atividade []map[string]any `json:"atividade"`
		Rota      string           `json:"rota_config"`
	}
	a.do("GET", "/v1/integracoes/provedores/ml", nil).JSON(&d)
	if len(d.Conexoes) != 2 || len(d.Atividade) != 1 || d.Rota != "/canais" || d.Conexoes[0]["gerenciavel_aqui"] != false {
		t.Fatalf("detalhe do ML: %+v", d)
	}

	// quem só vê a Central (sem canais.ver) vê o estado, mas não o nome das contas nem a atividade
	so, _ := usuarioNoGrupo(t, h, a, "So Central", []string{"integracoes.ver"})
	ml = cartaoInteg(t, so, "ml")
	if ml["estado"] != "erro" || strings.Contains(ml["aviso"].(string), "Casa") {
		t.Fatalf("sem canais.ver não se vê o nome da conta: %v", ml)
	}
	var d2 struct {
		Conexoes  []map[string]any `json:"conexoes_lista"`
		Atividade []map[string]any `json:"atividade"`
	}
	so.do("GET", "/v1/integracoes/provedores/ml", nil).JSON(&d2)
	if len(d2.Conexoes) != 0 || len(d2.Atividade) != 0 {
		t.Fatalf("sem canais.ver o detalhe não traz contas nem atividade: %+v", d2)
	}

	// conectar leva à tela que já existe (e exige também a permissão do módulo)
	r := a.do("POST", "/v1/integracoes/provedores/ml/conexoes/iniciar", map[string]any{})
	expect(t, r, 200)
	if r.M()["tipo"] != "existente" || r.M()["rota"] != "/canais" {
		t.Fatalf("o ML conecta pela tela dos canais: %s", r.Body)
	}
	cfg, _ := usuarioNoGrupo(t, h, a, "So Configurar", []string{"integracoes.ver", "integracoes.configurar"})
	expect(t, cfg.do("POST", "/v1/integracoes/provedores/ml/conexoes/iniciar", map[string]any{}), 403)
	expect(t, cfg.do("POST", "/v1/integracoes/provedores/inter/conexoes/iniciar", map[string]any{}), 403)
	ok, _ := usuarioNoGrupo(t, h, a, "Configurar e Canais", []string{"integracoes.ver", "integracoes.configurar", "canais.configurar"})
	expect(t, ok.do("POST", "/v1/integracoes/provedores/ml/conexoes/iniciar", map[string]any{}), 200)

	// a Central não alterou nada nas tabelas deles
	if depois := contar(t, h, `SELECT count(*) FROM mkt_contas`) + contar(t, h, `SELECT count(*) FROM banco_api_conexoes`); depois != antes {
		t.Fatal("o adaptador é somente leitura")
	}
}

// INT-02: a conta de um canal que antes era «em breve» (Nuvemshop, Shopee…) e a conexão do Itaú e do C6 aparecem na Central, cada uma
// lida da fonte certa (o mesmo lerCanais e lerBancos dos cartões que já existiam).
func TestIntegracoesCanaisEBancosNovos(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	a, email := h.empresa("Integ Novos Cartoes")
	loja := lojaDe(t, a)
	tenant := tenantDe(t, h, email)
	h.db.Sys.Exec(ctx, `INSERT INTO mkt_contas (tenant_id, canal, apelido, loja_id, ext_conta_id, situacao, ultima_sync_em) VALUES ($1, 'nuvemshop', 'Loja Nuvem', $2, 'N1', 'conectada', now() - interval '3 minutes')`, tenant, loja)
	h.db.Sys.Exec(ctx, `INSERT INTO mkt_contas (tenant_id, canal, apelido, loja_id, ext_conta_id, situacao, erro_msg) VALUES ($1, 'shopee', 'Loja Shopee', $2, 'S1', 'reconectar', 'token expirado')`, tenant, loja)
	var conta uuid.UUID
	if err := h.db.Sys.QueryRow(ctx, `INSERT INTO contas_bancarias (id, tenant_id, nome, banco) VALUES (gen_random_uuid(), $1, 'Itaú PJ', '341') RETURNING id`, tenant).Scan(&conta); err != nil {
		t.Fatal(err)
	}
	if _, err := h.db.Sys.Exec(ctx, `INSERT INTO banco_api_conexoes (id, tenant_id, conta_bancaria_id, banco, ambiente, client_id_cifrado, client_secret_cifrado, certificado_cifrado, chave_cifrada, teste_ok, teste_em)
		VALUES (gen_random_uuid(), $1, $2, '341', 'producao', '\x00', '\x00', '\x00', '\x00', true, now() - interval '5 minutes')`, tenant, conta); err != nil {
		t.Fatal(err)
	}
	if c := cartaoInteg(t, a, "nuvem"); c["estado"] != "conectada" || c["conexoes"].(float64) != 1 || c["ultima_sync"] == nil {
		t.Fatalf("a Nuvemshop deveria estar conectada: %v", c)
	}
	if c := cartaoInteg(t, a, "shopee"); c["estado"] != "erro" || c["aviso"] != "Loja Shopee precisa reconectar" {
		t.Fatalf("a Shopee deveria pedir reconexão: %v", c)
	}
	if c := cartaoInteg(t, a, "itau"); c["estado"] != "conectada" || c["conexoes"].(float64) != 1 {
		t.Fatalf("o Itaú deveria estar conectado: %v", c)
	}
	if c := cartaoInteg(t, a, "tray"); c["estado"] != "disponivel" || c["conexoes"].(float64) != 0 {
		t.Fatalf("a Tray não tem conta: %v", c)
	}
	// «Conectar» leva à tela que já existe (canais ou conta bancária), como o ML e o Inter
	for id, rota := range map[string]string{"nuvem": "/canais", "itau": "/financeiro/auxiliares"} {
		r := a.do("POST", "/v1/integracoes/provedores/"+id+"/conexoes/iniciar", map[string]any{})
		expect(t, r, 200)
		if r.M()["tipo"] != "existente" || r.M()["rota"] != rota {
			t.Fatalf("%s conecta pela tela do módulo: %s", id, r.Body)
		}
	}
}

func TestIntegracoesConectarPorChaves(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	fake := &serasaFalso{}
	h.app.Integracoes.Registrar(fake)
	a, email := h.empresa("Integ Chaves")
	tenant := tenantDe(t, h, email)

	if c := cartaoInteg(t, a, "serasa"); c["estado"] != "requer_contrato" || c["conector_pronto"] != true {
		t.Fatalf("serasa: %v", c)
	}
	r := a.do("POST", "/v1/integracoes/provedores/serasa/conexoes/iniciar", map[string]any{})
	expect(t, r, 200)
	if r.M()["tipo"] != "chaves" || len(r.M()["campos"].([]any)) != 2 {
		t.Fatalf("a Serasa conecta por chaves: %s", r.Body)
	}
	// campo faltando, campo desconhecido e chave recusada: nada gravado
	expect(t, a.do("POST", "/v1/integracoes/provedores/serasa/conexoes", map[string]any{"campos": map[string]string{"usuario": "u1"}}), 422)
	expect(t, a.do("POST", "/v1/integracoes/provedores/serasa/conexoes", map[string]any{"campos": map[string]string{"usuario": "u1", "chave": "x", "extra": "y"}}), 422)
	rr := a.do("POST", "/v1/integracoes/provedores/serasa/conexoes", map[string]any{"campos": map[string]string{"usuario": "u1", "chave": "ruim-1234"}})
	expect(t, rr, 422)
	if !strings.Contains(string(rr.Body), "chave inválida") || strings.Contains(string(rr.Body), "ruim-1234") {
		t.Fatalf("a mensagem diz o motivo sem repetir a chave: %s", rr.Body)
	}
	if contar(t, h, `SELECT count(*) FROM integracoes_conexoes`) != 0 {
		t.Fatal("chave recusada não grava conexão")
	}

	// conecta
	segredoClaro := "chave-secreta-9876"
	rc := a.do("POST", "/v1/integracoes/provedores/serasa/conexoes", map[string]any{"ambiente": "sandbox", "campos": map[string]string{"usuario": "u1", "chave": segredoClaro}})
	expect(t, rc, 200)
	id := rc.M()["id"].(string)
	if rc.M()["estado"] != "conectada" || rc.M()["apelido"] != "Serasa u1" || rc.M()["ambiente"] != "sandbox" {
		t.Fatalf("conexão: %s", rc.Body)
	}
	if c := cartaoInteg(t, a, "serasa"); c["estado"] != "conectada" {
		t.Fatalf("depois de conectar o cartão fica conectado: %v", c)
	}
	// o segredo está cifrado, amarrado à empresa/conexão/campo, e não aparece em lugar nenhum da API
	var cif []byte
	var ult string
	if err := h.db.Sys.QueryRow(ctx, `SELECT cifrado, ultimos4 FROM integracoes_credenciais WHERE conexao_id = $1 AND campo = 'chave'`, id).Scan(&cif, &ult); err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(cif, []byte(segredoClaro)) || ult != "9876" {
		t.Fatalf("a credencial deve estar cifrada e só os 4 últimos ficam à mostra: %q", ult)
	}
	corpos := string(rc.Body) + string(a.do("GET", "/v1/integracoes/provedores/serasa", nil).Body) + string(a.do("GET", "/v1/integracoes/catalogo", nil).Body) + string(a.do("GET", "/v1/integracoes/provedores/serasa/atividade", nil).Body)
	if strings.Contains(corpos, segredoClaro) || strings.Contains(corpos, "cifrado") {
		t.Fatal("credencial na resposta da API")
	}
	for _, q := range []string{`SELECT coalesce(string_agg(dados::text, ' '), '') FROM audit_log`, `SELECT coalesce(string_agg(resumo, ' '), '') FROM integracoes_eventos`} {
		if strings.Contains(textoSQL(t, h, q), segredoClaro) {
			t.Fatal("credencial na auditoria ou na atividade")
		}
	}
	// a mesma conta não conecta duas vezes
	rdup := a.do("POST", "/v1/integracoes/provedores/serasa/conexoes", map[string]any{"campos": map[string]string{"usuario": "u1", "chave": "outra-chave-1"}})
	expect(t, rdup, 409)
	if !strings.Contains(string(rdup.Body), "Esta conta já está conectada.") {
		t.Fatalf("mensagem do conflito mudou: %s", rdup.Body)
	}

	// testar
	rt := a.do("POST", "/v1/integracoes/conexoes/"+id+"/testar", nil)
	expect(t, rt, 200)
	if rt.M()["estado"] != "conectada" || fake.testes < 2 {
		t.Fatalf("teste: %s (%d chamadas)", rt.Body, fake.testes)
	}
	// troca por chave ruim é recusada antes de gravar (a anterior continua valendo)
	expect(t, a.do("PUT", "/v1/integracoes/conexoes/"+id+"/credenciais", map[string]any{"campos": map[string]string{"usuario": "u1", "chave": "ruim-0000"}}), 422)
	expect(t, a.do("PUT", "/v1/integracoes/conexoes/"+id+"/credenciais", map[string]any{"campos": map[string]string{"usuario": "u1", "chave": "nova-chave-5555"}}), 200)
	if err := h.db.Sys.QueryRow(ctx, `SELECT ultimos4, versao::text FROM integracoes_credenciais WHERE conexao_id = $1 AND campo = 'chave'`, id).Scan(&ult, new(string)); err != nil || ult != "5555" {
		t.Fatalf("a troca deveria guardar a nova chave: %v %q", err, ult)
	}
	// copiar o cifrado para outra conexão não abre (contexto autenticado)
	var outra uuid.UUID
	if err := h.db.Sys.QueryRow(ctx, `INSERT INTO integracoes_conexoes (tenant_id, provedor, ext_conta_id) VALUES ($1, 'serasa', 'copia') RETURNING id`, tenant).Scan(&outra); err != nil {
		t.Fatal(err)
	}
	h.db.Sys.Exec(ctx, `INSERT INTO integracoes_credenciais (tenant_id, conexao_id, campo, cifrado) SELECT tenant_id, $2, campo, cifrado FROM integracoes_credenciais WHERE conexao_id = $1`, id, outra)
	rt = a.do("POST", "/v1/integracoes/conexoes/"+outra.String()+"/testar", nil)
	if rt.Status != 409 {
		t.Fatalf("credencial copiada de outra conexão não pode abrir: %d %s", rt.Status, rt.Body)
	}

	// atividade
	var at struct {
		Items []map[string]any `json:"items"`
		Total int              `json:"total"`
	}
	a.do("GET", "/v1/integracoes/provedores/serasa/atividade?per_page=2", nil).JSON(&at)
	if at.Total < 3 || len(at.Items) != 2 {
		t.Fatalf("atividade paginada: %+v", at)
	}

	// desconectar: apaga as credenciais, mantém o histórico e libera a conta
	expect(t, a.do("POST", "/v1/integracoes/conexoes/"+id+"/desconectar", nil), 204)
	expect(t, a.do("POST", "/v1/integracoes/conexoes/"+id+"/desconectar", nil), 204) // idempotente
	if contar(t, h, `SELECT count(*) FROM integracoes_credenciais WHERE conexao_id = $1`, id) != 0 {
		t.Fatal("desconectar apaga as credenciais")
	}
	expect(t, a.do("POST", "/v1/integracoes/conexoes/"+id+"/testar", nil), 409)
	if contar(t, h, `SELECT count(*) FROM audit_log WHERE entidade = 'integracao_conexao' AND entidade_id = $1`, id) != 3 {
		t.Fatal("conectar, trocar credencial e desconectar vão para a auditoria")
	}
	expect(t, a.do("POST", "/v1/integracoes/provedores/serasa/conexoes", map[string]any{"campos": map[string]string{"usuario": "u1", "chave": "terceira-chave-1"}}), 200)
}

func TestIntegracoesPermissoes(t *testing.T) {
	h := setup(t)
	h.app.Integracoes.Registrar(&serasaFalso{})
	a, _ := h.empresa("Integ Permissoes")
	sem, _ := usuarioNoGrupo(t, h, a, "Sem Integracoes", []string{"cadastros.clientes.ver"})
	ver, _ := usuarioNoGrupo(t, h, a, "Ver Integracoes", []string{"integracoes.ver"})
	cfg, _ := usuarioNoGrupo(t, h, a, "Configurar Integracoes", []string{"integracoes.ver", "integracoes.configurar"})
	conexao := a.do("POST", "/v1/integracoes/provedores/serasa/conexoes", map[string]any{"campos": map[string]string{"usuario": "p1", "chave": "chave-1234"}})
	expect(t, conexao, 200)
	id := conexao.M()["id"].(string)
	corpo := map[string]any{"campos": map[string]string{"usuario": "p2", "chave": "chave-5678"}}

	for nome, r := range map[string]resp{
		"catalogo":  sem.do("GET", "/v1/integracoes/catalogo", nil),
		"detalhe":   sem.do("GET", "/v1/integracoes/provedores/serasa", nil),
		"atividade": sem.do("GET", "/v1/integracoes/provedores/serasa/atividade", nil),
		"iniciar":   ver.do("POST", "/v1/integracoes/provedores/serasa/conexoes/iniciar", map[string]any{}),
		"conectar":  ver.do("POST", "/v1/integracoes/provedores/serasa/conexoes", corpo),
		"trocar":    ver.do("PUT", "/v1/integracoes/conexoes/"+id+"/credenciais", corpo),
		"testar":    ver.do("POST", "/v1/integracoes/conexoes/"+id+"/testar", nil),
		"desconect": ver.do("POST", "/v1/integracoes/conexoes/"+id+"/desconectar", nil),
		"conf-sem":  sem.do("POST", "/v1/integracoes/conexoes/"+id+"/testar", nil),
	} {
		if r.Status != 403 {
			t.Fatalf("%s: esperava 403, veio %d %s", nome, r.Status, r.Body)
		}
	}
	expect(t, ver.do("GET", "/v1/integracoes/catalogo", nil), 200)
	expect(t, ver.do("GET", "/v1/integracoes/provedores/serasa", nil), 200)
	expect(t, cfg.do("POST", "/v1/integracoes/conexoes/"+id+"/testar", nil), 200)
	// sem login
	expect(t, h.anon().do("GET", "/v1/integracoes/catalogo", nil), 401)
	expect(t, h.anon().do("POST", "/v1/integracoes/sugestoes", map[string]any{"nome": "X Y"}), 401)
	expect(t, h.anon().do("GET", "/v1/integracoes/sugestoes", nil), 401)
}

func TestIntegracoesSugestoesEAvisoDoAdministradorDoProduto(t *testing.T) {
	h := setup(t)
	prod, prodEmail := h.empresa("Integ Produto")  // a empresa de quem administra o produto
	cliente, _ := h.empresa("Integ Cliente Final") // outra empresa, que sugere
	h.app.Integracoes.DefinirAdminsProduto([]string{" " + strings.ToUpper(prodEmail) + " "})

	// validação
	expect(t, cliente.do("POST", "/v1/integracoes/sugestoes", map[string]any{"nome": "x"}), 422)
	expect(t, cliente.do("POST", "/v1/integracoes/sugestoes", map[string]any{"nome": "Asaas", "email_retorno": "sem arroba"}), 422)
	r := cliente.do("POST", "/v1/integracoes/sugestoes", map[string]any{"nome": "Asaas", "para_que": "Cobrar mensalidades", "importancia": "alta", "email_retorno": "financeiro@nitrous.test"})
	expect(t, r, 201)
	// «Avisar-me» não vai ao sino
	expect(t, cliente.do("POST", "/v1/integracoes/sugestoes", map[string]any{"nome": "Nuvemshop", "tipo": "interesse"}), 201)

	// a sugestão fica na empresa que enviou (RLS) e quem administra o produto a lê entre empresas
	var lista []map[string]any
	rl := prod.do("GET", "/v1/integracoes/sugestoes", nil)
	expect(t, rl, 200)
	rl.JSON(&lista)
	if len(lista) != 2 || lista[1]["nome"] != "Asaas" || lista[1]["empresa"] != "Integ Cliente Final" || lista[1]["importancia"] != "alta" || lista[1]["email_retorno"] != "financeiro@nitrous.test" {
		t.Fatalf("lista do administrador do produto: %s", rl.Body)
	}
	// ... só ela: nem o administrador da empresa que sugeriu, nem outro com «*» lê as sugestões
	expect(t, cliente.do("GET", "/v1/integracoes/sugestoes", nil), 403)
	var cat struct {
		AdminProduto bool `json:"admin_produto"`
	}
	prod.do("GET", "/v1/integracoes/catalogo", nil).JSON(&cat)
	if !cat.AdminProduto {
		t.Fatal("o catálogo deveria dizer que é administrador do produto")
	}
	cliente.do("GET", "/v1/integracoes/catalogo", nil).JSON(&cat)
	if cat.AdminProduto {
		t.Fatal("administrador de empresa não é administrador do produto")
	}
	// lista vazia: ninguém é administrador do produto
	h.app.Integracoes.DefinirAdminsProduto(nil)
	expect(t, prod.do("GET", "/v1/integracoes/sugestoes", nil), 403)
	h.app.Integracoes.DefinirAdminsProduto([]string{prodEmail})

	// aviso no sino: só do administrador do produto, só da sugestão (não do «avisar-me»), com o link da Central
	var av struct {
		Items []map[string]any `json:"items"`
	}
	prod.do("GET", "/v1/notificacoes", nil).JSON(&av)
	if len(av.Items) != 1 || av.Items[0]["aviso"] != "integracao_sugerida" || !strings.Contains(av.Items[0]["titulo"].(string), "Asaas") || av.Items[0]["link"] != "/configuracoes/integracoes" {
		t.Fatalf("aviso do administrador do produto: %+v", av.Items)
	}
	var outro struct {
		Items []map[string]any `json:"items"`
	}
	cliente.do("GET", "/v1/notificacoes", nil).JSON(&outro)
	for _, n := range outro.Items {
		if n["aviso"] == "integracao_sugerida" {
			t.Fatal("quem sugeriu não recebe o aviso")
		}
	}
	// a preferência de avisos não oferece esse tipo
	var prefs struct {
		Avisos []map[string]any `json:"avisos"`
	}
	prod.do("GET", "/v1/notificacoes/preferencias", nil).JSON(&prefs)
	for _, p := range prefs.Avisos {
		if p["chave"] == "integracao_sugerida" {
			t.Fatal("o aviso do administrador do produto não aparece nas preferências")
		}
	}

	// limite diário por pessoa
	for i := 0; i < 10; i++ {
		cliente.do("POST", "/v1/integracoes/sugestoes", map[string]any{"nome": "Muitas sugestões"})
	}
	expect(t, cliente.do("POST", "/v1/integracoes/sugestoes", map[string]any{"nome": "Mais uma"}), 429)
}

func TestIsolamentoIntegracoes(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	h.app.Integracoes.Registrar(&serasaFalso{})
	a, emailA := h.empresa("Integ Isolamento A")
	b, emailB := h.empresa("Integ Isolamento B")
	tenantA, tenantB := tenantDe(t, h, emailA), tenantDe(t, h, emailB)
	rc := a.do("POST", "/v1/integracoes/provedores/serasa/conexoes", map[string]any{"campos": map[string]string{"usuario": "iso", "chave": "chave-iso-1"}})
	expect(t, rc, 200)
	idA := rc.M()["id"].(string)
	expect(t, a.do("POST", "/v1/integracoes/sugestoes", map[string]any{"nome": "Sugestão da A"}), 201)

	// B não vê, não testa, não troca, não desconecta a conexão da A
	if c := cartaoInteg(t, b, "serasa"); c["estado"] != "requer_contrato" || c["conexoes"].(float64) != 0 {
		t.Fatalf("B viu a conexão da A: %v", c)
	}
	var at struct {
		Total int `json:"total"`
	}
	b.do("GET", "/v1/integracoes/provedores/serasa/atividade", nil).JSON(&at)
	if at.Total != 0 {
		t.Fatal("B viu a atividade da A")
	}
	expect(t, b.do("POST", "/v1/integracoes/conexoes/"+idA+"/testar", nil), 404)
	expect(t, b.do("PUT", "/v1/integracoes/conexoes/"+idA+"/credenciais", map[string]any{"campos": map[string]string{"usuario": "x", "chave": "chave-x-1"}}), 404)
	expect(t, b.do("POST", "/v1/integracoes/conexoes/"+idA+"/desconectar", nil), 404)

	// no banco: o papel da aplicação, dentro da B, não enxerga linha da A em nenhuma tabela da Central
	tabelas := []string{"integracoes_conexoes", "integracoes_credenciais", "integracoes_eventos", "integracoes_sugestoes"}
	for _, tabela := range tabelas {
		txEmpresa(t, h, tenantB, false, func(ctx context.Context, tx pgx.Tx) error {
			var outras int
			if err := tx.QueryRow(ctx, `SELECT count(*) FROM `+tabela+` WHERE tenant_id <> app_tenant()`).Scan(&outras); err != nil {
				return err
			}
			if outras != 0 {
				t.Fatalf("a empresa B enxerga %d linha(s) de %s da A", outras, tabela)
			}
			return nil
		})
	}
	// e não grava em nome da A
	txEmpresa(t, h, tenantB, false, func(ctx context.Context, tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO integracoes_sugestoes (tenant_id, nome) VALUES ($1, 'x')`, tenantA); err == nil {
			t.Fatal("B gravou sugestão em nome da A")
		}
		return nil
	})
	// FK composta: nada da B aponta para a conexão da A
	for nome, q := range map[string]string{
		"credencial da B numa conexão da A": `INSERT INTO integracoes_credenciais (tenant_id, conexao_id, campo, cifrado) VALUES ($1, $2, 'xx', '\x00')`,
		"evento da B numa conexão da A":     `INSERT INTO integracoes_eventos (tenant_id, conexao_id, provedor, tipo, resumo) VALUES ($1, $2, 'serasa', 'x', 'x')`,
	} {
		if _, err := h.db.Sys.Exec(ctx, q, tenantB, idA); err == nil || !strings.Contains(err.Error(), "tenant_fk") {
			t.Fatalf("FK composta deveria barrar %s: %v", nome, err)
		}
	}
	// papel sys: não lê as tabelas; só executa as duas funções (e o papel da aplicação não as executa)
	for _, tabela := range tabelas {
		var n int
		consulta := `SELECT count(*) FROM ` + tabela
		if tabela == "integracoes_eventos" {
			// o expurgo por prazo (RET, migration 1535) dá ao sys só as colunas id e em dos eventos antigos: o conteúdo continua fechado
			consulta = `SELECT count(resumo) FROM ` + tabela
		}
		if tabela == "integracoes_conexoes" {
			// o webhook do WhatsApp oficial (migration 1750) acha a empresa pelo número: o sys lê só 5 colunas, e nenhuma de segredo ou configuração
			consulta = `SELECT count(config) FROM ` + tabela
		}
		if err := h.api.Sys.QueryRow(ctx, consulta).Scan(&n); err == nil || !strings.Contains(err.Error(), "permission denied") {
			t.Fatalf("o papel sys não pode ler %s: %v", tabela, err)
		}
	}
	var n int
	if err := h.api.Sys.QueryRow(ctx, `SELECT count(*) FROM app_integracoes_sugestoes_admin(10)`).Scan(&n); err != nil || n < 1 {
		t.Fatalf("a função do administrador do produto deveria listar entre empresas: %v %d", err, n)
	}
	if err := h.db.App.QueryRow(ctx, `SELECT count(*) FROM app_integracoes_sugestoes_admin(10)`).Scan(&n); err == nil {
		t.Fatal("o papel da aplicação não pode executar a função do administrador do produto")
	}
	if err := h.db.App.QueryRow(ctx, `SELECT app_integracoes_avisar_admin(ARRAY['a@b.c'], gen_random_uuid(), 'x', 'x')`).Scan(&n); err == nil {
		t.Fatal("o papel da aplicação não pode executar a função de aviso")
	}
}

func TestIntegracoesMCPLeitura(t *testing.T) {
	h := setup(t)
	h.app.Integracoes.Registrar(&serasaFalso{})
	a, _ := h.empresa("Integ MCP")
	expect(t, a.do("POST", "/v1/integracoes/provedores/serasa/conexoes", map[string]any{"campos": map[string]string{"usuario": "mcp", "chave": "segredo-mcp-1234"}}), 200)
	s := h.sessaoMCP(t, a)
	res, err := s.CallTool(context.Background(), &mcp.CallToolParams{Name: "listar_integracoes", Arguments: map[string]any{}})
	if err != nil || res.IsError {
		t.Fatalf("listar_integracoes: %v %+v", err, res)
	}
	b, _ := json.Marshal(res)
	if !strings.Contains(string(b), "Mercado Pago") || !strings.Contains(string(b), `conectada`) || strings.Contains(string(b), "segredo-mcp-1234") {
		t.Fatalf("listar_integracoes: %s", b)
	}
	res, err = s.CallTool(context.Background(), &mcp.CallToolParams{Name: "status_integracao", Arguments: map[string]any{"provedor": "serasa"}})
	if err != nil || res.IsError {
		t.Fatalf("status_integracao: %v %+v", err, res)
	}
	b, _ = json.Marshal(res)
	if !strings.Contains(string(b), "Serasa mcp") || strings.Contains(string(b), "segredo-mcp-1234") {
		t.Fatalf("status_integracao: %s", b)
	}
	// o MCP não conecta nem desconecta
	for _, nome := range []string{"conectar_integracao", "desconectar_integracao"} {
		if res, err := s.CallTool(context.Background(), &mcp.CallToolParams{Name: nome, Arguments: map[string]any{}}); err == nil && !res.IsError {
			t.Fatalf("%s não deveria existir", nome)
		}
	}
}
