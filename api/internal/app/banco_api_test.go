package app_test

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"log/slog"
	"math/big"
	"net/http"
	"net/url"
	"nitrous/api/internal/platform/br"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/shopspring/decimal"

	bancoapi "nitrous/api/internal/bancos/api"
	"nitrous/api/internal/platform/config"
)

// F-20: integração bancária por API (Banco Inter). Os testes usam o banco simulado em memória; o cliente HTTP real (mTLS, token,
// limites) é testado em internal/bancos/api contra um servidor TLS local. Nada aqui chama a rede.

const (
	interClientID = "inter-client-id-ABCD"
	interSegredo  = "segredo-super-secreto-123"
)

func certTeste(t *testing.T) (certPEM, keyPEM string) {
	t.Helper()
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tpl := &x509.Certificate{SerialNumber: big.NewInt(7), Subject: pkix.Name{CommonName: "Integracao Nitrous Teste"}, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().AddDate(1, 0, 0)}
	der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, &k.PublicKey, k)
	if err != nil {
		t.Fatal(err)
	}
	kb, _ := x509.MarshalECPrivateKey(k)
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})), string(pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: kb}))
}

func setupInter(t *testing.T) *harness {
	t.Helper()
	bancoapi.Simulado.Reiniciar()
	return setupCfg(t, func(c *config.Config) { c.BancosAPISimulado = true; c.PublicURL = "https://api.nitrous.test" })
}

type interEnv struct {
	boletoEnv
	conta string
}

func montarInter(t *testing.T, h *harness, nome string) interEnv {
	t.Helper()
	e := montarBoletos(t, h, nome)
	expect(t, e.c.do("PUT", "/v1/financeiro/contas-bancarias/"+e.b.conta, map[string]any{"nome": "Inter PJ", "banco": "Banco Inter", "agencia": "0001", "conta": "1234567-8",
		"pix_tipo": "email", "pix_chave": "pix@nitrous.test"}), 200)
	cert, chave := certTeste(t)
	r := e.c.do("PUT", "/v1/financeiro/contas-bancarias/"+e.b.conta+"/api", map[string]any{"banco": "077", "ambiente": "sandbox", "client_id": interClientID, "client_secret": interSegredo,
		"certificado_pem": cert, "chave_pem": chave})
	expect(t, r, 200)
	expect(t, e.c.do("PUT", "/v1/financeiro/formas-pagamento/"+e.forma+"/boleto", map[string]any{"conta_bancaria_id": e.b.conta, "banco": "077", "formato": "api", "carteira": ""}), 200)
	return interEnv{boletoEnv: e, conta: e.b.conta}
}

// avisoURL registra o webhook (o banco simulado guarda o endereço) e devolve o caminho que o banco chamaria.
func (e interEnv) avisoPath(t *testing.T) string {
	t.Helper()
	expect(t, e.c.do("POST", "/v1/financeiro/contas-bancarias/"+e.conta+"/api/webhook", map[string]any{}), 200)
	u := bancoapi.Simulado.Webhook(interClientID)
	if !strings.HasPrefix(u, "https://api.nitrous.test/v1/publico/bancos/077/") {
		t.Fatalf("endereço do aviso: %q", u)
	}
	p, _ := url.Parse(u)
	return p.Path
}

func (e interEnv) aviso(t *testing.T, path string, corpo any) resp {
	t.Helper()
	b, _ := json.Marshal(corpo)
	req, _ := http.NewRequest(http.MethodPost, e.h.srv.URL+path, bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	return e.c.send(req) // sem Authorization: o endereço é a credencial
}

func (e interEnv) boleto(t *testing.T, id string) map[string]any {
	t.Helper()
	r := e.c.do("GET", "/v1/financeiro/boletos/"+id, nil)
	expect(t, r, 200)
	return r.M()
}

func (e interEnv) lanc(t *testing.T, id string) map[string]any {
	t.Helper()
	r := e.c.do("GET", "/v1/financeiro/contas-a-receber/"+id, nil)
	expect(t, r, 200)
	return r.M()
}

func (e interEnv) emitir(t *testing.T) (lancID string, boleto map[string]any) {
	t.Helper()
	ids := e.receber(t, nil)
	r := e.gerar(t, ids...)
	if l := r["erros"].([]any); len(l) != 0 {
		t.Fatalf("erros ao emitir: %v", l)
	}
	return ids[0], r["gerados"].([]any)[0].(map[string]any)
}

func TestBancoAPIConexaoNuncaDevolveSegredo(t *testing.T) {
	var logs bytes.Buffer
	antes := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug})))
	defer slog.SetDefault(antes)
	h := setupInter(t)
	e := montarInter(t, h, "Inter Conexao")
	cert, _ := certTeste(t)

	r := e.c.do("GET", "/v1/financeiro/contas-bancarias/"+e.conta+"/api", nil)
	expect(t, r, 200)
	m := r.M()
	if m["conectada"] != true || m["client_id_final"] != "ABCD" || m["client_secret_definido"] != true || m["certificado_impressao"] == "" || m["certificado_validade"] == nil {
		t.Fatalf("conexão: %v", m)
	}
	if m["webhook"] != "nao_registrado" {
		t.Fatalf("webhook: %v", m["webhook"])
	}
	for _, proibido := range []string{interSegredo, interClientID, "BEGIN", "PRIVATE KEY"} {
		if strings.Contains(string(r.Body), proibido) {
			t.Fatalf("a resposta vazou %q", proibido)
		}
	}
	// o que fica no banco é cifrado e preso à empresa e à conta
	var bruto []byte
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT client_secret_cifrado FROM banco_api_conexoes`).Scan(&bruto); err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(bruto, []byte(interSegredo)) {
		t.Fatal("segredo em texto puro no banco")
	}
	// erro de validação não ecoa o que foi enviado
	r = e.c.do("PUT", "/v1/financeiro/contas-bancarias/"+e.conta+"/api", map[string]any{"banco": "077", "ambiente": "sandbox", "certificado_pem": cert, "chave_pem": "lixo", "client_secret": interSegredo})
	if r.Status != 422 && r.Status != 400 {
		t.Fatalf("par inválido deveria falhar: %d %s", r.Status, r.Body)
	}
	if strings.Contains(string(r.Body), interSegredo) || strings.Contains(string(r.Body), "lixo") {
		t.Fatalf("erro ecoou segredo: %s", r.Body)
	}
	// atualizar sem reenviar os segredos mantém tudo
	expect(t, e.c.do("PUT", "/v1/financeiro/contas-bancarias/"+e.conta+"/api", map[string]any{"banco": "077", "ambiente": "producao", "usa_extrato": false}), 200)
	r = e.c.do("POST", "/v1/financeiro/contas-bancarias/"+e.conta+"/api/testar", nil)
	expect(t, r, 200)
	if r.M()["teste_ok"] != true || r.M()["ambiente"] != "producao" || r.M()["usa_extrato"] != false {
		t.Fatalf("teste: %v", r.M())
	}
	// um texto cifrado copiado para outra conta não abre (dado autenticado)
	c2 := e.c.do("POST", "/v1/financeiro/contas-bancarias", map[string]any{"nome": "Outra conta"})
	expect(t, c2, 201)
	certB, chaveB := certTeste(t)
	expect(t, e.c.do("PUT", "/v1/financeiro/contas-bancarias/"+c2.M()["id"].(string)+"/api", map[string]any{"banco": "077", "ambiente": "sandbox", "client_id": "outro", "client_secret": "outro-segredo", "certificado_pem": certB, "chave_pem": chaveB}), 200)
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE banco_api_conexoes SET client_secret_cifrado = (SELECT client_secret_cifrado FROM banco_api_conexoes WHERE conta_bancaria_id = $1) WHERE conta_bancaria_id = $2`, e.conta, c2.M()["id"]); err != nil {
		t.Fatal(err)
	}
	r = e.c.do("POST", "/v1/financeiro/contas-bancarias/"+c2.M()["id"].(string)+"/api/testar", nil)
	if r.Status != 409 {
		t.Fatalf("credencial copiada para outra conta deveria falhar: %d %s", r.Status, r.Body)
	}
	for _, proibido := range []string{interSegredo, "BEGIN EC PRIVATE", "BEGIN CERTIFICATE", "outro-segredo"} {
		if strings.Contains(logs.String(), proibido) {
			t.Fatalf("o log vazou %q", proibido)
		}
	}
	// desconectar apaga as credenciais
	expect(t, e.c.do("DELETE", "/v1/financeiro/contas-bancarias/"+e.conta+"/api", nil), 204)
	var n int
	h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM banco_api_conexoes WHERE conta_bancaria_id = $1`, e.conta).Scan(&n)
	if n != 0 {
		t.Fatal("conexão não foi apagada")
	}
}

func TestBancoAPIPermissoes(t *testing.T) {
	h := setupInter(t)
	e := montarInter(t, h, "Inter Perm")
	ver, _ := usuarioNoGrupo(t, h, e.c, "So ver api", []string{"financeiro.bancos.api.ver", "financeiro.auxiliares.ver"})
	nada, _ := usuarioNoGrupo(t, h, e.c, "Sem api", []string{"financeiro.auxiliares.ver", "financeiro.boletos.ver"})
	base := "/v1/financeiro/contas-bancarias/" + e.conta + "/api"
	expect(t, ver.do("GET", base, nil), 200)
	expect(t, nada.do("GET", base, nil), 403)
	for _, c := range []*client{ver, nada} {
		expect(t, c.do("POST", base+"/testar", nil), 403)
		expect(t, c.do("POST", base+"/webhook", map[string]any{}), 403)
		expect(t, c.do("PUT", base, map[string]any{"banco": "077", "ambiente": "sandbox"}), 403)
		expect(t, c.do("DELETE", base, nil), 403)
		expect(t, c.do("POST", base+"/extrato", map[string]any{}), 403)
	}
	// MCP: as ferramentas que gravam passam pela aprovação e pelas permissões do service
	r := nada.do("POST", "/v1/chaves-api", map[string]any{"nome": "Agente", "escopos": []string{"mcp:read"}})
	if r.Status == 201 {
		s, err := mcpSession(t, h, r.M()["chave"].(string))
		if err == nil {
			defer s.Close()
			res, _ := s.CallTool(context.Background(), &mcp.CallToolParams{Name: "importar_extrato_inter", Arguments: map[string]any{"conta_id": e.conta}})
			if res != nil && !res.IsError {
				t.Fatal("importar_extrato_inter funcionou sem permissão")
			}
		}
	}
}

func TestBancoAPIBoletoEmitePagaPorAvisoIdempotente(t *testing.T) {
	h := setupInter(t)
	e := montarInter(t, h, "Inter Boleto")
	path := e.avisoPath(t)

	lancID, bol := e.emitir(t)
	if bol["canal"] != "api" || bol["situacao"] != "enviado" || bol["nosso_numero"] == "" || bol["linha_digitavel"] == "" || bol["pix_copia_e_cola"] == "" {
		t.Fatalf("boleto emitido: %v", bol)
	}
	// não vai para a remessa
	if l := e.boletos(t, "situacao=pendente_remessa"); len(l) != 0 {
		t.Fatalf("boleto da API entrou na lista de remessa: %v", l)
	}
	expect(t, e.c.do("POST", "/v1/financeiro/boletos/remessas", map[string]any{"forma_pagamento_id": e.forma, "boleto_ids": []string{bol["id"].(string)}}), 409)
	id := bol["id"].(string)
	// PDF direto do banco
	r := e.c.do("GET", "/v1/financeiro/boletos/"+id+"/pdf-banco", nil)
	expect(t, r, 200)
	if !bytes.HasPrefix(r.Body, []byte("%PDF")) {
		t.Fatalf("pdf: %q", r.Body)
	}
	// um segundo boleto no mesmo lançamento é recusado
	r = e.c.do("POST", "/v1/financeiro/boletos", map[string]any{"lancamento_ids": []string{lancID}})
	expect(t, r, 201)
	if len(r.M()["erros"].([]any)) != 1 {
		t.Fatalf("segundo boleto: %v", r.M())
	}

	codigos := bancoapi.Simulado.Codigos()
	if len(codigos) != 1 {
		t.Fatalf("o banco recebeu %d emissões", len(codigos))
	}
	bancoapi.Simulado.Pagar(codigos[0], decimal.RequireFromString("500.00"), time.Now())
	corpo := []map[string]any{{"codigoSolicitacao": codigos[0], "situacao": "RECEBIDO", "valorTotalRecebimento": 500}}
	// endereço errado: igual a «não existe», sem dizer o motivo
	expect(t, e.aviso(t, path+"x", corpo), 404)
	expect(t, e.aviso(t, strings.Replace(path, "/077/", "/001/", 1), corpo), 404)
	expect(t, e.aviso(t, path, corpo), 204)
	if b := e.boleto(t, id); b["situacao"] != "pago" || b["valor_pago"] != "500.00" {
		t.Fatalf("boleto depois do aviso: %v", b)
	}
	l := e.lanc(t, lancID)
	if l["quitado"] != true && l["status"] != "quitado" {
		t.Logf("lançamento: %v", l)
	}
	baixas := func() int {
		var n int
		h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM lancamento_baixas WHERE lancamento_id = $1 AND estornada_em IS NULL`, lancID).Scan(&n)
		return n
	}
	if baixas() != 1 {
		t.Fatalf("baixas: %d", baixas())
	}
	// o mesmo aviso de novo (o banco repete) e a consulta manual não baixam outra vez
	expect(t, e.aviso(t, path, corpo), 204)
	expect(t, e.c.do("POST", "/v1/financeiro/boletos/"+id+"/consultar-banco", nil), 200)
	if baixas() != 1 {
		t.Fatalf("baixa duplicada: %d", baixas())
	}
	var saldo string
	h.db.Sys.QueryRow(context.Background(), `SELECT (valor + juros - desconto - valor_pago)::text FROM lancamentos WHERE id = $1`, lancID).Scan(&saldo)
	if saldo != "0.00" {
		t.Fatalf("saldo depois da baixa: %s", saldo)
	}
	// o pagamento aparece como retorno processado (mesma tela do CNAB)
	rr := e.c.do("GET", "/v1/financeiro/boletos/retornos", nil)
	expect(t, rr, 200)
	itens := rr.M()["items"].([]any)
	if len(itens) != 1 || itens[0].(map[string]any)["status"] != "processado" {
		t.Fatalf("retornos: %s", rr.Body)
	}
}

func TestBancoAPIAvisoForjadoNaoBaixa(t *testing.T) {
	h := setupInter(t)
	e := montarInter(t, h, "Inter Forjado")
	path := e.avisoPath(t)
	lancID, bol := e.emitir(t)
	codigo := bancoapi.Simulado.Codigos()[0]
	// o aviso diz «recebido», mas o banco, ao ser consultado, diz que não
	expect(t, e.aviso(t, path, []map[string]any{{"codigoSolicitacao": codigo, "situacao": "RECEBIDO", "valorTotalRecebimento": 500}}), 204)
	if b := e.boleto(t, bol["id"].(string)); b["situacao"] != "enviado" {
		t.Fatalf("aviso forjado mudou o boleto: %v", b["situacao"])
	}
	var n int
	h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM lancamento_baixas WHERE lancamento_id = $1`, lancID).Scan(&n)
	if n != 0 {
		t.Fatal("aviso forjado baixou")
	}
	var res string
	h.db.Sys.QueryRow(context.Background(), `SELECT resultado FROM banco_api_eventos WHERE tipo = 'boleto'`).Scan(&res)
	if res != "nao_confirmado" {
		t.Fatalf("evento: %q", res)
	}
	// código que o Nitrous não emitiu
	expect(t, e.aviso(t, path, []map[string]any{{"codigoSolicitacao": "00000000-0000-0000-0000-000000000000", "situacao": "RECEBIDO"}}), 204)
	// corpo inválido
	expect(t, e.aviso(t, path, "isto não é um aviso"), 422)
	// o evento aparece na tela da conexão
	r := e.c.do("GET", "/v1/financeiro/contas-bancarias/"+e.conta+"/api/eventos", nil)
	expect(t, r, 200)
	if !strings.Contains(string(r.Body), "nao_confirmado") {
		t.Fatalf("eventos: %s", r.Body)
	}
}

func TestBancoAPIPagamentoComValorDiferenteVaiParaConferencia(t *testing.T) {
	h := setupInter(t)
	e := montarInter(t, h, "Inter Conferencia")
	path := e.avisoPath(t)
	lancID, bol := e.emitir(t)
	codigo := bancoapi.Simulado.Codigos()[0]
	bancoapi.Simulado.Pagar(codigo, decimal.RequireFromString("300.00"), time.Now())
	expect(t, e.aviso(t, path, []map[string]any{{"codigoSolicitacao": codigo, "situacao": "RECEBIDO"}}), 204)
	var n int
	h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM lancamento_baixas WHERE lancamento_id = $1`, lancID).Scan(&n)
	if n != 0 {
		t.Fatal("valor diferente baixou sozinho")
	}
	if b := e.boleto(t, bol["id"].(string)); b["situacao"] != "enviado" {
		t.Fatalf("boleto: %v", b["situacao"])
	}
	rr := e.c.do("GET", "/v1/financeiro/boletos/retornos", nil)
	expect(t, rr, 200)
	itens := rr.M()["items"].([]any)
	if len(itens) != 1 || itens[0].(map[string]any)["status"] != "conferencia" {
		t.Fatalf("retornos: %s", rr.Body)
	}
	// a conferência de sempre: o usuário baixa a linha (baixa parcial de 300)
	det := e.c.do("GET", "/v1/financeiro/boletos/retornos/"+itens[0].(map[string]any)["id"].(string), nil)
	expect(t, det, 200)
	item := det.M()["itens"].([]any)[0].(map[string]any)
	if item["acao"] != "baixar" || item["valor_pago"] != "300.00" {
		t.Fatalf("item: %v", item)
	}
	ap := e.c.do("POST", "/v1/financeiro/boletos/retornos/"+itens[0].(map[string]any)["id"].(string)+"/aplicar", map[string]any{"itens": []map[string]any{{"id": item["id"], "baixar": true}}})
	expect(t, ap, 200)
	h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM lancamento_baixas WHERE lancamento_id = $1 AND estornada_em IS NULL`, lancID).Scan(&n)
	if n != 1 {
		t.Fatalf("baixas depois da conferência: %d", n)
	}
}

func TestBancoAPIBoletoCancelaNoBancoEFalhaDoBancoNaoCria(t *testing.T) {
	h := setupInter(t)
	e := montarInter(t, h, "Inter Cancela")
	_, bol := e.emitir(t)
	id := bol["id"].(string)
	codigo := bancoapi.Simulado.Codigos()[0]
	r := e.c.do("POST", "/v1/financeiro/boletos/"+id+"/cancelar", nil)
	expect(t, r, 200)
	if r.M()["situacao"] != "cancelado" || bancoapi.Simulado.Situacao(codigo) != bancoapi.CobCancelada {
		t.Fatalf("cancelamento: %v / banco %q", r.M()["situacao"], bancoapi.Simulado.Situacao(codigo))
	}
	expect(t, e.c.do("POST", "/v1/financeiro/boletos/"+id+"/protestar", nil), 409)
	// recusa clara do banco (4xx): nada foi criado lá, o boleto fica «rejeitado» e o lançamento pode tentar de novo na hora
	bancoapi.Simulado.Falha = &bancoapi.ErroBanco{Status: 400, Mensagem: "dados inválidos"}
	ids := e.receber(t, nil)
	rg := e.c.do("POST", "/v1/financeiro/boletos", map[string]any{"lancamento_ids": ids})
	expect(t, rg, 201)
	if len(rg.M()["erros"].([]any)) != 1 || len(rg.M()["gerados"].([]any)) != 0 {
		t.Fatalf("emissão recusada pelo banco: %v", rg.M())
	}
	if e.situacoesDoLancamento(t, h, ids[0]) != "rejeitado" {
		t.Fatalf("recusa clara deveria rejeitar: %s", e.situacoesDoLancamento(t, h, ids[0]))
	}
	bancoapi.Simulado.Falha = nil
	rg = e.c.do("POST", "/v1/financeiro/boletos", map[string]any{"lancamento_ids": ids})
	expect(t, rg, 201)
	if len(rg.M()["gerados"].([]any)) != 1 {
		t.Fatalf("nova tentativa: %v", rg.M())
	}
}

// ROB-139 (revisão): quem não tem a loja do boleto recebe 403 antes de o banco ser chamado (o que o banco cancela não volta).
func TestBancoAPICancelarDeOutraLojaNaoChegaAoBanco(t *testing.T) {
	h := setupInter(t)
	e := montarInter(t, h, "Inter Outra Loja")
	_, bol := e.emitir(t)
	id := bol["id"].(string)
	codigo := bancoapi.Simulado.Codigos()[0]
	antes := bancoapi.Simulado.Situacao(codigo)
	r := e.c.do("POST", "/v1/lojas", map[string]any{"nome": "Filial B"})
	expect(t, r, 201)
	outra := usuarioComLojas(t, h, e.c, "So filial", gruposAmplos, []string{r.M()["id"].(string)})
	ehProblema403(t, outra.do("POST", "/v1/financeiro/boletos/"+id+"/cancelar", nil), "cancelar")
	if bancoapi.Simulado.Situacao(codigo) != antes || e.boleto(t, id)["situacao"] == "cancelado" {
		t.Fatalf("a recusa chegou ao banco: banco %q, aqui %v", bancoapi.Simulado.Situacao(codigo), e.boleto(t, id)["situacao"])
	}
}

func TestBancoAPIRotinaConsultaBoletoSemAviso(t *testing.T) {
	h := setupInter(t)
	e := montarInter(t, h, "Inter Rotina")
	lancID, bol := e.emitir(t)
	bancoapi.Simulado.Pagar(bancoapi.Simulado.Codigos()[0], decimal.RequireFromString("500.00"), time.Now())
	// o aviso não chegou: a rotina de fundo acha o pagamento
	if err := h.app.Financeiro.RodarBancosAPI(context.Background()); err != nil {
		t.Fatal(err)
	}
	if b := e.boleto(t, bol["id"].(string)); b["situacao"] != "pago" {
		t.Fatalf("a rotina não baixou: %v", b["situacao"])
	}
	var n int
	h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM lancamento_baixas WHERE lancamento_id = $1 AND estornada_em IS NULL`, lancID).Scan(&n)
	if n != 1 {
		t.Fatalf("baixas: %d", n)
	}
	if err := h.app.Financeiro.RodarBancosAPI(context.Background()); err != nil {
		t.Fatal(err)
	}
	h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM lancamento_baixas WHERE lancamento_id = $1 AND estornada_em IS NULL`, lancID).Scan(&n)
	if n != 1 {
		t.Fatalf("a rotina baixou de novo: %d", n)
	}
}

func TestBancoAPIPixDinamicoBaixaPorAviso(t *testing.T) {
	h := setupInter(t)
	e := montarInter(t, h, "Inter Pix")
	path := e.avisoPath(t)
	ids := e.receber(t, nil)
	r := e.c.do("POST", "/v1/financeiro/pix-api", map[string]any{"lancamento_id": ids[0]})
	expect(t, r, 201)
	pix := r.M()
	if pix["copia_e_cola"] == "" || pix["situacao"] != "ativa" || pix["valor"] != "500.00" {
		t.Fatalf("pix: %v", pix)
	}
	// pedir de novo devolve a mesma cobrança
	r2 := e.c.do("POST", "/v1/financeiro/pix-api", map[string]any{"lancamento_id": ids[0]})
	expect(t, r2, 201)
	if r2.M()["id"] != pix["id"] {
		t.Fatal("criou outra cobrança Pix para o mesmo saldo")
	}
	txid := pix["txid"].(string)
	// aviso forjado: o banco ainda diz «ativa»
	expect(t, e.aviso(t, path, map[string]any{"pix": []map[string]any{{"txid": txid, "valor": "500.00", "endToEndId": "E1"}}}), 204)
	var n int
	h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM lancamento_baixas WHERE lancamento_id = $1`, ids[0]).Scan(&n)
	if n != 0 {
		t.Fatal("aviso Pix forjado baixou")
	}
	bancoapi.Simulado.PagarPix(txid, decimal.RequireFromString("500.00"), time.Now())
	expect(t, e.aviso(t, path, map[string]any{"pix": []map[string]any{{"txid": txid, "valor": "500.00", "endToEndId": "E1"}}}), 204)
	expect(t, e.aviso(t, path, map[string]any{"pix": []map[string]any{{"txid": txid, "valor": "500.00", "endToEndId": "E1"}}}), 204)
	h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM lancamento_baixas WHERE lancamento_id = $1 AND estornada_em IS NULL`, ids[0]).Scan(&n)
	if n != 1 {
		t.Fatalf("baixas do Pix: %d", n)
	}
	lst := e.c.do("GET", "/v1/financeiro/lancamentos/"+ids[0]+"/pix-api", nil)
	expect(t, lst, 200)
	var itens []map[string]any
	lst.JSON(&itens)
	if len(itens) != 1 || itens[0]["situacao"] != "paga" {
		t.Fatalf("lista de Pix: %s", lst.Body)
	}
	// quitado: não gera outro Pix
	expect(t, e.c.do("POST", "/v1/financeiro/pix-api", map[string]any{"lancamento_id": ids[0]}), 409)
}

func TestBancoAPIPixValorDiferenteNaoBaixa(t *testing.T) {
	h := setupInter(t)
	e := montarInter(t, h, "Inter Pix Dif")
	ids := e.receber(t, nil)
	r := e.c.do("POST", "/v1/financeiro/pix-api", map[string]any{"lancamento_id": ids[0]})
	expect(t, r, 201)
	txid := r.M()["txid"].(string)
	bancoapi.Simulado.PagarPix(txid, decimal.RequireFromString("100.00"), time.Now())
	expect(t, e.c.do("POST", "/v1/financeiro/pix-api/"+r.M()["id"].(string)+"/consultar", nil), 200)
	var n int
	h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM lancamento_baixas WHERE lancamento_id = $1`, ids[0]).Scan(&n)
	if n != 0 {
		t.Fatal("Pix de valor diferente baixou sozinho")
	}
}

func TestBancoAPIExtratoEntraNaConciliacaoSemDuplicar(t *testing.T) {
	h := setupInter(t)
	e := montarInter(t, h, "Inter Extrato")
	// «hoje» é o dia de Brasília (o serviço pede o extrato até esse dia), não o dia UTC: depois das 21h o UTC já virou.
	brt := br.Local()
	agoraBRT := time.Now().In(brt)
	hoje := time.Date(agoraBRT.Year(), agoraBRT.Month(), agoraBRT.Day(), 0, 0, 0, 0, time.UTC)
	bancoapi.Simulado.Extratos(
		bancoapi.Lancamento{ID: "tx-1", Data: hoje, Valor: decimal.RequireFromString("500.00"), Tipo: "PIX", Descricao: "Pix recebido Mercado Exemplo"},
		bancoapi.Lancamento{ID: "tx-2", Data: hoje, Valor: decimal.RequireFromString("-35.90"), Tipo: "TARIFA", Descricao: "Tarifa de manutenção"},
	)
	r := e.c.do("POST", "/v1/financeiro/contas-bancarias/"+e.conta+"/api/extrato", map[string]any{})
	expect(t, r, 200)
	if r.M()["novas"] != float64(2) {
		t.Fatalf("importação: %s", r.Body)
	}
	r = e.c.do("POST", "/v1/financeiro/contas-bancarias/"+e.conta+"/api/extrato", map[string]any{"dias": 5})
	expect(t, r, 200)
	if r.M()["novas"] != float64(0) || r.M()["ja_importadas"] != float64(2) {
		t.Fatalf("segunda importação duplicou: %s", r.Body)
	}
	lst := e.c.do("GET", "/v1/financeiro/extratos", nil)
	expect(t, lst, 200)
	if !strings.Contains(string(lst.Body), `"formato":"api"`) {
		t.Fatalf("extratos: %s", lst.Body)
	}
	var linhas int
	h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM extrato_linhas`).Scan(&linhas)
	if linhas != 2 {
		t.Fatalf("linhas: %d", linhas)
	}
	// a rotina diária não repete (a última busca foi agora)
	if err := h.app.Financeiro.RodarBancosAPI(context.Background()); err != nil {
		t.Fatal(err)
	}
	h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM extrato_linhas`).Scan(&linhas)
	if linhas != 2 {
		t.Fatalf("a rotina duplicou: %d", linhas)
	}
	// o banco recusa: a tela recebe a mensagem e a conexão guarda o erro
	bancoapi.Simulado.Falha = &bancoapi.ErroBanco{Status: 429}
	expect(t, e.c.do("POST", "/v1/financeiro/contas-bancarias/"+e.conta+"/api/extrato", map[string]any{}), 409)
	bancoapi.Simulado.Falha = nil
	g := e.c.do("GET", "/v1/financeiro/contas-bancarias/"+e.conta+"/api", nil)
	if g.M()["extrato_erro"] == "" {
		t.Fatal("o erro do extrato não ficou na conexão")
	}
}

func TestBancoAPIConexaoOutroTenantEIsolamento(t *testing.T) {
	h := setupInter(t)
	a := montarInter(t, h, "Inter Iso A")
	b, _ := h.empresa("Inter Iso B")
	// a empresa B não vê a conexão, os boletos nem o aviso da A
	expect(t, b.do("GET", "/v1/financeiro/contas-bancarias/"+a.conta+"/api", nil), 404)
	path := a.avisoPath(t)
	_, bol := a.emitir(t)
	codigo := bancoapi.Simulado.Codigos()[0]
	bancoapi.Simulado.Pagar(codigo, decimal.RequireFromString("500.00"), time.Now())
	// o endereço da A com o tenant da B no caminho não acha nada
	partes := strings.Split(path, "/")
	var tenantB string
	h.db.Sys.QueryRow(context.Background(), `SELECT id::text FROM tenants WHERE nome = 'Inter Iso B'`).Scan(&tenantB)
	partes[5] = tenantB
	expect(t, a.aviso(t, strings.Join(partes, "/"), []map[string]any{{"codigoSolicitacao": codigo}}), 404)
	if x := a.boleto(t, bol["id"].(string)); x["situacao"] != "enviado" {
		t.Fatalf("aviso cruzado mudou o boleto: %v", x["situacao"])
	}
	ctx := context.Background()
	for _, tabela := range []string{"banco_api_conexoes", "banco_api_pix", "banco_api_eventos"} {
		var n int
		if err := h.db.App.QueryRow(ctx, `SELECT count(*) FROM `+tabela).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n != 0 {
			t.Fatalf("RLS falhou em %s: %d linhas sem tenant", tabela, n)
		}
	}
	// FK composta: a conexão da A não aponta para conta de outra empresa
	var tenantA, contaB string
	h.db.Sys.QueryRow(ctx, `SELECT id::text FROM tenants WHERE nome = 'Inter Iso A'`).Scan(&tenantA)
	h.db.Sys.QueryRow(ctx, `SELECT id::text FROM contas_bancarias WHERE tenant_id = $1 LIMIT 1`, tenantB).Scan(&contaB)
	_, err := h.db.Sys.Exec(ctx, `INSERT INTO banco_api_conexoes (id, tenant_id, conta_bancaria_id, banco, ambiente, client_id_cifrado, client_secret_cifrado, certificado_cifrado, chave_cifrada)
		VALUES (gen_random_uuid(), $1, $2, '077', 'sandbox', '\x00', '\x00', '\x00', '\x00')`, tenantA, contaB)
	if err == nil || !strings.Contains(err.Error(), "tenant_fk") {
		t.Fatalf("FK composta deveria barrar: %v", err)
	}
}

func TestBancoAPISemChaveDeCriptografiaRecusa(t *testing.T) {
	h := setupInter(t)
	h.app.Financeiro.ComBancosAPI(financeiroConfigSemCofre())
	e := montarBoletos(t, h, "Inter Sem Cofre")
	cert, chave := certTeste(t)
	r := e.c.do("PUT", "/v1/financeiro/contas-bancarias/"+e.b.conta+"/api", map[string]any{"banco": "077", "ambiente": "sandbox", "client_id": "x", "client_secret": "y", "certificado_pem": cert, "chave_pem": chave})
	expect(t, r, 409)
}

// situacoesDoLancamento lista as situações dos boletos do lançamento (ordem de criação), separadas por vírgula.
func (e interEnv) situacoesDoLancamento(t *testing.T, h *harness, lanc string) string {
	t.Helper()
	rows, err := h.db.Sys.Query(context.Background(), `SELECT situacao FROM boletos WHERE lancamento_id = $1 ORDER BY created_at`, lanc)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var s string
		rows.Scan(&s)
		out = append(out, s)
	}
	return strings.Join(out, ",")
}

// envelhecer volta o relógio do boleto (created_at) para a conferência enxergá-lo como antigo.
func (e interEnv) envelhecer(t *testing.T, h *harness, lanc string, d time.Duration) {
	t.Helper()
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE boletos SET created_at = created_at - make_interval(secs => $2) WHERE lancamento_id = $1`, lanc, d.Seconds()); err != nil {
		t.Fatal(err)
	}
}

func TestBancoAPIEmissaoSemRespostaNaoDuplicaEReconcilia(t *testing.T) {
	h := setupInter(t)
	e := montarInter(t, h, "Inter Timeout")
	ids := e.receber(t, nil)
	// o banco registra o título, mas a resposta se perde (tempo esgotado)
	bancoapi.Simulado.TimeoutAposEmitir = true
	rg := e.c.do("POST", "/v1/financeiro/boletos", map[string]any{"lancamento_ids": ids})
	expect(t, rg, 201)
	if len(rg.M()["erros"].([]any)) != 1 || len(rg.M()["gerados"].([]any)) != 0 {
		t.Fatalf("emissão sem resposta: %v", rg.M())
	}
	if got := e.situacoesDoLancamento(t, h, ids[0]); got != "pendente_confirmacao" {
		t.Fatalf("situação depois do tempo esgotado: %s", got)
	}
	bancoapi.Simulado.TimeoutAposEmitir = false
	// nova tentativa: o Nitrous confere pelo seuNumero, adota o título que o banco já tem e NÃO emite outro
	rg = e.c.do("POST", "/v1/financeiro/boletos", map[string]any{"lancamento_ids": ids})
	expect(t, rg, 201)
	if len(rg.M()["gerados"].([]any)) != 0 {
		t.Fatalf("emitiu de novo: %v", rg.M())
	}
	if n := bancoapi.Simulado.Chamadas["emitir"]; n != 1 || len(bancoapi.Simulado.Codigos()) != 1 {
		t.Fatalf("duplicou o título: %d chamadas, %d cobranças", n, len(bancoapi.Simulado.Codigos()))
	}
	if got := e.situacoesDoLancamento(t, h, ids[0]); got != "enviado" {
		t.Fatalf("o boleto adotado deveria estar enviado: %s", got)
	}
	var cod, seu string
	h.db.Sys.QueryRow(context.Background(), `SELECT api_codigo, api_seu_numero FROM boletos WHERE lancamento_id = $1`, ids[0]).Scan(&cod, &seu)
	if cod != bancoapi.Simulado.Codigos()[0] || len(seu) != 15 || strings.Trim(seu, "0123456789") != "" {
		t.Fatalf("código %q seuNumero %q", cod, seu)
	}
}

func TestBancoAPIEmissaoIndefinidaAguardaAteAJanela(t *testing.T) {
	h := setupInter(t)
	e := montarInter(t, h, "Inter Janela")
	ids := e.receber(t, nil)
	bancoapi.Simulado.Falha = &bancoapi.ErroBanco{Status: 503}
	expect(t, e.c.do("POST", "/v1/financeiro/boletos", map[string]any{"lancamento_ids": ids}), 201)
	bancoapi.Simulado.Falha = nil
	if got := e.situacoesDoLancamento(t, h, ids[0]); got != "pendente_confirmacao" {
		t.Fatalf("5xx deveria deixar pendente: %s", got)
	}
	emitidas := bancoapi.Simulado.Chamadas["emitir"]
	// ainda dentro da janela e o banco não conhece o título: não emite outro
	rg := e.c.do("POST", "/v1/financeiro/boletos", map[string]any{"lancamento_ids": ids})
	expect(t, rg, 201)
	erros := rg.M()["erros"].([]any)
	if len(erros) != 1 || !strings.Contains(erros[0].(map[string]any)["mensagem"].(string), "não confirmou") || bancoapi.Simulado.Chamadas["emitir"] != emitidas {
		t.Fatalf("dentro da janela: %v (emissões %d→%d)", rg.M(), emitidas, bancoapi.Simulado.Chamadas["emitir"])
	}
	// cancelar também espera a conferência
	var bid string
	h.db.Sys.QueryRow(context.Background(), `SELECT id FROM boletos WHERE lancamento_id = $1`, ids[0]).Scan(&bid)
	expect(t, e.c.do("POST", "/v1/financeiro/boletos/"+bid+"/cancelar", nil), 409)
	// passada a janela sem o banco conhecer o título: libera e emite normalmente
	e.envelhecer(t, h, ids[0], time.Hour)
	rg = e.c.do("POST", "/v1/financeiro/boletos", map[string]any{"lancamento_ids": ids})
	expect(t, rg, 201)
	if len(rg.M()["gerados"].([]any)) != 1 {
		t.Fatalf("depois da janela: %v", rg.M())
	}
	if got := e.situacoesDoLancamento(t, h, ids[0]); got != "rejeitado,enviado" {
		t.Fatalf("situações: %s", got)
	}
}

func TestBancoAPIRotinaReconciliaSobraDeQuedaAntesDaChamada(t *testing.T) {
	h := setupInter(t)
	e := montarInter(t, h, "Inter Sobra")
	rodar := func() {
		t.Helper()
		if err := h.app.Financeiro.RodarBancosAPI(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	// 1) o servidor caiu depois da reserva e antes da chamada: «nao_enviado» sem código e o banco não conhece o título
	a := e.receber(t, nil)
	bancoapi.Simulado.Falha = &bancoapi.ErroBanco{Status: 503}
	expect(t, e.c.do("POST", "/v1/financeiro/boletos", map[string]any{"lancamento_ids": a}), 201)
	bancoapi.Simulado.Falha = nil
	h.db.Sys.Exec(context.Background(), `UPDATE boletos SET situacao = 'nao_enviado' WHERE lancamento_id = $1`, a[0])
	rodar() // recente: não decide ainda
	if got := e.situacoesDoLancamento(t, h, a[0]); got != "nao_enviado" {
		t.Fatalf("recente: %s", got)
	}
	e.envelhecer(t, h, a[0], time.Hour)
	rodar()
	if got := e.situacoesDoLancamento(t, h, a[0]); got != "rejeitado" {
		t.Fatalf("a sobra sem título no banco deveria ser rejeitada: %s", got)
	}
	// 2) caiu depois de o banco registrar: a rotina adota o código e o boleto segue a vida normal (inclusive o pagamento)
	b := e.receber(t, nil)
	bancoapi.Simulado.TimeoutAposEmitir = true
	expect(t, e.c.do("POST", "/v1/financeiro/boletos", map[string]any{"lancamento_ids": b}), 201)
	bancoapi.Simulado.TimeoutAposEmitir = false
	h.db.Sys.Exec(context.Background(), `UPDATE boletos SET situacao = 'nao_enviado' WHERE lancamento_id = $1`, b[0])
	e.envelhecer(t, h, b[0], time.Minute)
	rodar()
	if got := e.situacoesDoLancamento(t, h, b[0]); got != "enviado" {
		t.Fatalf("a rotina deveria adotar o título do banco: %s", got)
	}
	if n := len(bancoapi.Simulado.Codigos()); n != 1 {
		t.Fatalf("cobranças no banco: %d", n)
	}
}

// Um título que o banco indexou tarde (a conferência já o deu como não registrado) e foi pago: o aviso traz o código, o banco diz o
// seuNumero e o boleto «rejeitado» é adotado e baixado. Pagamento nenhum pode se perder.
func TestBancoAPIAvisoAdotaBoletoRejeitadoPorEngano(t *testing.T) {
	h := setupInter(t)
	e := montarInter(t, h, "Inter Tardio")
	path := e.avisoPath(t)
	ids := e.receber(t, nil)
	bancoapi.Simulado.Falha = &bancoapi.ErroBanco{Status: 503}
	expect(t, e.c.do("POST", "/v1/financeiro/boletos", map[string]any{"lancamento_ids": ids}), 201)
	bancoapi.Simulado.Falha = nil
	e.envelhecer(t, h, ids[0], time.Hour)
	if err := h.app.Financeiro.RodarBancosAPI(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := e.situacoesDoLancamento(t, h, ids[0]); got != "rejeitado" {
		t.Fatalf("esperava rejeitado: %s", got)
	}
	var seu string
	h.db.Sys.QueryRow(context.Background(), `SELECT api_seu_numero FROM boletos WHERE lancamento_id = $1`, ids[0]).Scan(&seu)
	cod := bancoapi.Simulado.Emitida(seu, decimal.RequireFromString("500.00"), time.Now().AddDate(0, 0, 10))
	bancoapi.Simulado.Pagar(cod, decimal.RequireFromString("500.00"), time.Now())
	expect(t, e.aviso(t, path, []map[string]any{{"codigoSolicitacao": cod, "situacao": "RECEBIDO"}}), 204)
	if got := e.situacoesDoLancamento(t, h, ids[0]); got != "pago" {
		t.Fatalf("o boleto adotado deveria estar pago: %s", got)
	}
}

func TestBancoAPIPixPagoNoFimDoDiaUsaDataDeBrasilia(t *testing.T) {
	h := setupInter(t)
	e := montarInter(t, h, "Inter Pix BRT")
	ids := e.receber(t, nil)
	r := e.c.do("POST", "/v1/financeiro/pix-api", map[string]any{"lancamento_id": ids[0]})
	expect(t, r, 201)
	brt := br.Local()
	agora := time.Now().In(brt)
	ontem := time.Date(agora.Year(), agora.Month(), agora.Day()-1, 22, 0, 0, 0, brt) // 22:00 BRT = 01:00 UTC do dia seguinte
	bancoapi.Simulado.PagarPix(r.M()["txid"].(string), decimal.RequireFromString("500.00"), ontem.UTC())
	expect(t, e.c.do("POST", "/v1/financeiro/pix-api/"+r.M()["id"].(string)+"/consultar", nil), 200)
	var pago, baixa string
	h.db.Sys.QueryRow(context.Background(), `SELECT pago_em::text FROM banco_api_pix WHERE lancamento_id = $1`, ids[0]).Scan(&pago)
	h.db.Sys.QueryRow(context.Background(), `SELECT data::text FROM lancamento_baixas WHERE lancamento_id = $1 AND estornada_em IS NULL`, ids[0]).Scan(&baixa)
	esperado := ontem.Format("2006-01-02")
	if pago != esperado || baixa != esperado {
		t.Fatalf("o Pix das 22:00 BRT de %s foi datado pago_em=%s baixa=%s", esperado, pago, baixa)
	}
}

func TestBancoAPIPixDevolvidoVaiParaConferenciaESaiDaRotina(t *testing.T) {
	h := setupInter(t)
	e := montarInter(t, h, "Inter Pix Devolvido")
	ids := e.receber(t, nil)
	r := e.c.do("POST", "/v1/financeiro/pix-api", map[string]any{"lancamento_id": ids[0]})
	expect(t, r, 201)
	txid := r.M()["txid"].(string)
	bancoapi.Simulado.PagarPix(txid, decimal.RequireFromString("500.00"), time.Now())
	bancoapi.Simulado.DevolverPix(txid, decimal.RequireFromString("500.00"))
	expect(t, e.c.do("POST", "/v1/financeiro/pix-api/"+r.M()["id"].(string)+"/consultar", nil), 200)
	var n int
	h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM lancamento_baixas WHERE lancamento_id = $1`, ids[0]).Scan(&n)
	if n != 0 {
		t.Fatal("Pix totalmente devolvido baixou o lançamento")
	}
	// em conferência: a rotina de fundo não consulta mais (e não expira) essa cobrança
	antes := bancoapi.Simulado.Chamadas["consultar_pix"]
	if err := h.app.Financeiro.RodarBancosAPI(context.Background()); err != nil {
		t.Fatal(err)
	}
	if bancoapi.Simulado.Chamadas["consultar_pix"] != antes {
		t.Fatal("a rotina continuou consultando um Pix que já está em conferência")
	}
}

func TestBancoAPIConsultaEEmissaoExigemPermissaoDeBaixarECriar(t *testing.T) {
	h := setupInter(t)
	e := montarInter(t, h, "Inter Perm Baixa")
	_, bol := e.emitir(t)
	ver, _ := usuarioNoGrupo(t, h, e.c, "So ver boleto", []string{"financeiro.boletos.ver", "financeiro.receber.ver"})
	baixa, _ := usuarioNoGrupo(t, h, e.c, "Baixa boleto", []string{"financeiro.boletos.ver", "financeiro.receber.ver", "financeiro.baixar"})
	criar, _ := usuarioNoGrupo(t, h, e.c, "Cria pix", []string{"financeiro.receber.ver", "financeiro.receber.criar"})
	id := bol["id"].(string)
	// quem só vê não consulta (a consulta pode baixar)
	expect(t, ver.do("POST", "/v1/financeiro/boletos/"+id+"/consultar-banco", nil), 403)
	expect(t, baixa.do("POST", "/v1/financeiro/boletos/"+id+"/consultar-banco", nil), 200)
	// Pix: só ver não emite nem consulta
	ids := e.receber(t, nil)
	expect(t, ver.do("POST", "/v1/financeiro/pix-api", map[string]any{"lancamento_id": ids[0]}), 403)
	r := criar.do("POST", "/v1/financeiro/pix-api", map[string]any{"lancamento_id": ids[0]})
	expect(t, r, 201)
	pid := r.M()["id"].(string)
	expect(t, ver.do("POST", "/v1/financeiro/pix-api/"+pid+"/consultar", nil), 403)
	expect(t, criar.do("POST", "/v1/financeiro/pix-api/"+pid+"/consultar", nil), 403) // criar não é baixar
	expect(t, baixa.do("POST", "/v1/financeiro/pix-api/"+pid+"/consultar", nil), 200)
}

func TestBancoAPIAvisoRotaPixSemLimiteEComSegredoNoEndereco(t *testing.T) {
	h := setupInter(t)
	e := montarInter(t, h, "Inter Rota Pix")
	path := e.avisoPath(t)
	ids := e.receber(t, nil)
	r := e.c.do("POST", "/v1/financeiro/pix-api", map[string]any{"lancamento_id": ids[0]})
	expect(t, r, 201)
	txid := r.M()["txid"].(string)
	bancoapi.Simulado.PagarPix(txid, decimal.RequireFromString("500.00"), time.Now())
	// o Bacen acrescenta /pix ao endereço cadastrado
	expect(t, e.aviso(t, path+"/pix", map[string]any{"pix": []map[string]any{{"txid": txid, "valor": "500.00", "endToEndId": "E1"}}}), 204)
	var n int
	h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM lancamento_baixas WHERE lancamento_id = $1 AND estornada_em IS NULL`, ids[0]).Scan(&n)
	if n != 1 {
		t.Fatalf("o aviso em /pix não baixou: %d", n)
	}
	// o limite por IP de 30/min das rotas públicas não vale para os avisos do banco
	for i := 0; i < 45; i++ {
		if r := e.aviso(t, path+"/pix", map[string]any{"pix": []map[string]any{}}); r.Status == 429 {
			t.Fatalf("aviso do banco limitado por IP na requisição %d", i+1)
		}
	}
	// segredo forjado ou de outra rotação: «não encontrado», sem consultar nada
	partes := strings.Split(path, "/")
	token := partes[len(partes)-1]
	base := strings.TrimSuffix(path, token)
	for _, t2 := range []string{"1.AAAA", "2." + strings.SplitN(token, ".", 2)[1], "x", strings.SplitN(token, ".", 2)[1]} {
		expect(t, e.aviso(t, base+t2, []any{}), 404)
	}
}
