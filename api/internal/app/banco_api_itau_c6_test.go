package app_test

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"math/big"
	"net/url"
	"nitrous/api/internal/platform/br"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/shopspring/decimal"

	bancoapi "nitrous/api/internal/bancos/api"
	"nitrous/api/internal/fiscal/pfx"
)

// F-21: Itaú (341) e C6 (336) na mesma base do Inter. O cliente HTTP real de cada banco é testado em internal/bancos/api (mTLS, token,
// contrato); aqui, o service com o banco simulado: conexão, boleto, baixa idempotente, aviso, extrato e isolamento. Nada chama a rede.

type bancoCaso struct{ codigo, nome, nomeBanco string }

var bancosNovos = []bancoCaso{{"341", "Itau", "Itaú"}, {"336", "C6", "C6 Bank"}, {"001", "BB", "Banco do Brasil"}, {"756", "Sicoob", "Sicoob"}, {"237", "Bradesco", "Bradesco"}, {"748", "Sicredi", "Sicredi"}}

// montarBanco conecta a conta ao banco (Itaú pede a carteira) e configura a forma de pagamento.
func montarBanco(t *testing.T, h *harness, nome string, bk bancoCaso) interEnv {
	t.Helper()
	e := montarBoletos(t, h, nome)
	expect(t, e.c.do("PUT", "/v1/financeiro/contas-bancarias/"+e.b.conta, map[string]any{"nome": bk.nomeBanco + " PJ", "banco": bk.nomeBanco, "agencia": "0001", "conta": "12345-6",
		"pix_tipo": "email", "pix_chave": "pix@nitrous.test"}), 200)
	cert, chave := certTeste(t)
	corpo := map[string]any{"banco": bk.codigo, "ambiente": "sandbox", "client_id": interClientID, "client_secret": interSegredo, "certificado_pem": cert, "chave_pem": chave}
	if bk.codigo == "341" {
		corpo["carteira"] = "109"
	}
	if bk.codigo == "756" {
		delete(corpo, "client_secret") // o Sicoob dispensa o segredo (identidade: certificado e client_id)
		corpo["convenio"], corpo["usa_pix"], corpo["usa_extrato"] = "25546454", true, true
	}
	if bk.codigo == "237" {
		corpo["convenio"], corpo["carteira"], corpo["ativo"] = "11222333000181", "9", true // no Bradesco a conexão nasce desligada e só emite boleto com Pix
	}
	if bk.codigo == "748" {
		delete(corpo, "certificado_pem") // o Sicredi não usa certificado: chave da aplicação, código de acesso, beneficiário e posto
		delete(corpo, "chave_pem")
		corpo["convenio"], corpo["carteira"], corpo["ativo"] = "12345", "3", true // a conexão nasce desligada e só emite boleto com Pix
	}
	if bk.codigo == "001" {
		corpo["carteira"], corpo["convenio"], corpo["variacao"], corpo["app_key"] = "17", "1234567", "35", "chave-app-bb"
		corpo["usa_pix"], corpo["usa_extrato"] = true, true // no BB vêm desligados até alguém pedir (escopos Pix)
	}
	expect(t, e.c.do("PUT", "/v1/financeiro/contas-bancarias/"+e.b.conta+"/api", corpo), 200)
	expect(t, e.c.do("PUT", "/v1/financeiro/formas-pagamento/"+e.forma+"/boleto", map[string]any{"conta_bancaria_id": e.b.conta, "banco": bk.codigo, "formato": "api", "carteira": ""}), 200)
	return interEnv{boletoEnv: e, conta: e.b.conta}
}

func (e interEnv) avisoPathBanco(t *testing.T, codigo string) string {
	t.Helper()
	expect(t, e.c.do("POST", "/v1/financeiro/contas-bancarias/"+e.conta+"/api/webhook", map[string]any{}), 200)
	u := bancoapi.Simulado.Webhook(interClientID)
	if !strings.HasPrefix(u, "https://api.nitrous.test/v1/publico/bancos/"+codigo+"/") {
		t.Fatalf("endereço do aviso de %s: %q", codigo, u)
	}
	p, _ := url.Parse(u)
	return p.Path
}

func (e interEnv) baixas(h *harness, lanc string) int {
	var n int
	_ = h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM lancamento_baixas WHERE lancamento_id = $1 AND estornada_em IS NULL`, lanc).Scan(&n)
	return n
}

func TestBancosItauC6ConectamEmitemEBaixamUmaVezSoSobConcorrencia(t *testing.T) {
	for _, bk := range bancosNovos {
		t.Run(bk.codigo, func(t *testing.T) {
			h := setupInter(t)
			e := montarBanco(t, h, bk.nome+" Boleto", bk)
			r := e.c.do("GET", "/v1/financeiro/contas-bancarias/"+e.conta+"/api", nil)
			expect(t, r, 200)
			m := r.M()
			if m["banco"] != bk.codigo || m["client_id_final"] != "ABCD" || m["client_secret_definido"] != (bk.codigo != "756") || len(m["bancos_suportados"].([]any)) != 7 {
				t.Fatalf("conexão: %v", m)
			}
			if bk.codigo == "341" && (m["carteira"] != "109" || m["agencia_conta"] != "0001 / 12345-6") {
				t.Fatalf("dados do Itaú: %v", m)
			}
			if strings.Contains(string(r.Body), interSegredo) {
				t.Fatal("o segredo voltou na resposta")
			}
			lancID, bol := e.emitir(t)
			if bol["canal"] != "api" || bol["situacao"] != "enviado" || bol["nosso_numero"] == "" || bol["linha_digitavel"] == "" || bol["pix_copia_e_cola"] == "" {
				t.Fatalf("boleto emitido: %v", bol)
			}
			id := bol["id"].(string)
			// o seuNumero do banco tem 10 caracteres (os últimos do da empresa, que tem 15)
			var seu string
			_ = h.db.Sys.QueryRow(context.Background(), `SELECT api_seu_numero FROM boletos WHERE id = $1`, id).Scan(&seu)
			cobs := bancoapi.Simulado.Codigos()
			c := cobrancaSimulada(t, bk.codigo, cobs[0])
			info, _ := bancoapi.InfoDe(bk.codigo)
			if len(seu) != 15 || c.SeuNumero != seu[15-min(info.SeuNumeroMax, 15):] {
				t.Fatalf("seuNumero da empresa %q, do banco %q", seu, c.SeuNumero)
			}
			bancoapi.Simulado.Pagar(cobs[0], decimal.RequireFromString("500.00"), time.Now())
			// vários caminhos consultam ao mesmo tempo (aviso de Pix perdido, consulta manual, rotina): a baixa acontece uma vez só
			var wg sync.WaitGroup
			for i := 0; i < 6; i++ {
				wg.Add(1)
				go func(i int) {
					defer wg.Done()
					if i%2 == 0 {
						e.c.do("POST", "/v1/financeiro/boletos/"+id+"/consultar-banco", nil)
					} else {
						_ = h.app.Financeiro.RodarBancosAPI(context.Background())
					}
				}(i)
			}
			wg.Wait()
			if b := e.boleto(t, id); b["situacao"] != "pago" || b["valor_pago"] != "500.00" {
				t.Fatalf("boleto depois do pagamento: %v", b)
			}
			if n := e.baixas(h, lancID); n != 1 {
				t.Fatalf("baixas: %d", n)
			}
		})
	}
}

func carteiraDe(codigo string) string {
	if codigo == "756" {
		return "1" // modalidade do Sicoob
	}
	if codigo == "237" {
		return "9" // produto do Bradesco
	}
	if codigo == "748" {
		return "3" // posto do Sicredi
	}
	return "109"
}

func convenioDe(codigo string) string {
	if codigo == "237" {
		return "11222333000181" // CNPJ do beneficiário do Bradesco
	}
	if codigo == "748" {
		return "12345" // código do beneficiário do Sicredi
	}
	return "1234567"
}

// semPixAvulso: o Bradesco e o Sicredi só emitem o boleto com Pix; o Pix cobrança avulso, o aviso de Pix e o extrato por API não existem nele.
func semPixAvulso(bk bancoCaso) bool { return bk.codigo == "237" || bk.codigo == "748" }

// cobrancaSimulada lê o retrato da cobrança no banco simulado (o mesmo que o service enxerga).
func cobrancaSimulada(t *testing.T, codigo, cobranca string) bancoapi.Cobranca {
	t.Helper()
	cert, chave := certTeste(t)
	b, err := bancoapi.NovoSimuladoDe(codigo, bancoapi.Credenciais{CertPEM: []byte(cert), ChavePEM: []byte(chave), Agencia: "0001", Conta: "12345-6", Carteira: carteiraDe(codigo), Convenio: convenioDe(codigo), Variacao: "35", AppKey: "x"})
	if err != nil {
		t.Fatal(err)
	}
	c, err := b.ConsultarCobranca(context.Background(), cobranca)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestBancosItauC6AvisoPixUsaOCodigoDoBancoNoEndereco(t *testing.T) {
	for _, bk := range bancosNovos {
		if semPixAvulso(bk) {
			continue
		}
		t.Run(bk.codigo, func(t *testing.T) {
			h := setupInter(t)
			e := montarBanco(t, h, bk.nome+" Pix", bk)
			path := e.avisoPathBanco(t, bk.codigo)
			ids := e.receber(t, nil)
			r := e.c.do("POST", "/v1/financeiro/pix-api", map[string]any{"lancamento_id": ids[0]})
			expect(t, r, 201)
			txid := r.M()["txid"].(string)
			corpo := map[string]any{"pix": []map[string]any{{"txid": txid, "valor": "500.00", "endToEndId": "E1"}}}
			// o código do banco no endereço tem de ser o da conexão: o de outro banco, e o segredo errado, valem «não existe»
			outro := "341"
			if bk.codigo == "341" {
				outro = "336"
			}
			expect(t, e.aviso(t, strings.Replace(path, "/"+bk.codigo+"/", "/"+outro+"/", 1), corpo), 404)
			expect(t, e.aviso(t, strings.Replace(path, "/"+bk.codigo+"/", "/077/", 1), corpo), 404)
			expect(t, e.aviso(t, path+"x", corpo), 404)
			// aviso forjado (o banco ainda diz «ativa»): nada baixa
			expect(t, e.aviso(t, path, corpo), 204)
			if n := e.baixas(h, ids[0]); n != 0 {
				t.Fatal("aviso forjado baixou")
			}
			bancoapi.Simulado.PagarPix(txid, decimal.RequireFromString("500.00"), time.Now())
			var wg sync.WaitGroup
			for i := 0; i < 5; i++ { // o banco repete o aviso e vários chegam juntos
				wg.Add(1)
				go func() { defer wg.Done(); e.aviso(t, path+"/pix", corpo) }()
			}
			wg.Wait()
			if n := e.baixas(h, ids[0]); n != 1 {
				t.Fatalf("baixas do Pix: %d", n)
			}
		})
	}
}

func TestBancosItauC6CancelaExtratoEConfiguracao(t *testing.T) {
	for _, bk := range bancosNovos {
		t.Run(bk.codigo, func(t *testing.T) {
			h := setupInter(t)
			e := montarBanco(t, h, bk.nome+" Outros", bk)
			if !semPixAvulso(bk) {
				// extrato (Pix recebidos nos dois bancos): mesma conciliação do OFX, sem duplicar
				brt := br.Local()
				a := time.Now().In(brt)
				hoje := time.Date(a.Year(), a.Month(), a.Day(), 0, 0, 0, 0, time.UTC)
				bancoapi.Simulado.Extratos(bancoapi.Lancamento{ID: "E1", Data: hoje, Valor: decimal.RequireFromString("20.00"), Tipo: "PIX", Descricao: "Pix recebido"})
				r := e.c.do("POST", "/v1/financeiro/contas-bancarias/"+e.conta+"/api/extrato", map[string]any{})
				expect(t, r, 200)
				if r.M()["novas"] != float64(1) {
					t.Fatalf("extrato: %s", r.Body)
				}
				r = e.c.do("POST", "/v1/financeiro/contas-bancarias/"+e.conta+"/api/extrato", map[string]any{"dias": 5})
				if r.M()["novas"] != float64(0) {
					t.Fatalf("duplicou: %s", r.Body)
				}
			}
			// cancelar o boleto no banco
			_, bol := e.emitir(t)
			id := bol["id"].(string)
			// com boleto da API em aberto, a agência e a conta da conta bancária não mudam (o código do Itaú as leva dentro)
			expect(t, e.c.do("PUT", "/v1/financeiro/contas-bancarias/"+e.conta, map[string]any{"nome": bk.nomeBanco + " PJ", "banco": bk.nomeBanco, "agencia": "0002", "conta": "12345-6",
				"pix_tipo": "email", "pix_chave": "pix@nitrous.test"}), 409)
			expect(t, e.c.do("POST", "/v1/financeiro/boletos/"+id+"/cancelar", map[string]any{}), 200)
			if b := e.boleto(t, id); b["situacao"] != "cancelado" {
				t.Fatalf("cancelado: %v", b["situacao"])
			}
			if s := bancoapi.Simulado.Situacao(bancoapi.Simulado.Codigos()[0]); s != bancoapi.CobCancelada {
				t.Fatalf("no banco: %s", s)
			}
			// o catálogo oferece o layout «api» do banco
			cat := e.c.do("GET", "/v1/financeiro/boletos/bancos", nil)
			expect(t, cat, 200)
			var achou bool
			var itens []map[string]any
			cat.JSON(&itens)
			for _, b := range itens {
				if b["codigo"] == bk.codigo {
					for _, f := range b["formatos"].([]any) {
						achou = achou || f == "api"
					}
				}
			}
			if !achou {
				t.Fatalf("catálogo sem o layout api do %s: %s", bk.codigo, cat.Body)
			}
			// a forma configurada com outro banco que não o da conexão aparece como pendência
			expect(t, e.c.do("PUT", "/v1/financeiro/formas-pagamento/"+e.forma+"/boleto", map[string]any{"conta_bancaria_id": e.conta, "banco": "077", "formato": "api", "carteira": ""}), 200)
			cfg := e.c.do("GET", "/v1/financeiro/formas-pagamento/"+e.forma+"/boleto", nil)
			if p := cfg.M()["pendencias"].([]any); len(p) != 1 || !strings.Contains(p[0].(string), "outro banco") {
				t.Fatalf("pendências: %v", cfg.M()["pendencias"])
			}
		})
	}
}

func TestBancoItauExigeCarteiraEContaMasC6Nao(t *testing.T) {
	h := setupInter(t)
	e := montarBoletos(t, h, "Itau Dados")
	cert, chave := certTeste(t)
	base := "/v1/financeiro/contas-bancarias/" + e.b.conta + "/api"
	corpo := map[string]any{"banco": "341", "ambiente": "sandbox", "client_id": "id", "client_secret": "seg", "certificado_pem": cert, "chave_pem": chave}
	// a conta sem agência e conta do Itaú, ou sem carteira, não conecta
	expect(t, e.c.do("PUT", "/v1/financeiro/contas-bancarias/"+e.b.conta, map[string]any{"nome": "Itaú", "banco": "Itaú", "agencia": "0001", "conta": "12345-6"}), 200)
	r := e.c.do("PUT", base, corpo)
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "carteira") {
		t.Fatalf("sem carteira: %s", r.Body)
	}
	corpo["carteira"] = "109"
	expect(t, e.c.do("PUT", "/v1/financeiro/contas-bancarias/"+e.b.conta, map[string]any{"nome": "Itaú", "banco": "Itaú", "agencia": "", "conta": "12345"}), 200)
	expect(t, e.c.do("PUT", base, corpo), 422)
	expect(t, e.c.do("PUT", "/v1/financeiro/contas-bancarias/"+e.b.conta, map[string]any{"nome": "Itaú", "banco": "Itaú", "agencia": "0001", "conta": "12345-6"}), 200)
	expect(t, e.c.do("PUT", base, corpo), 200)
	// trocar só a carteira mantém credenciais e certificado
	expect(t, e.c.do("PUT", base, map[string]any{"banco": "341", "ambiente": "sandbox", "carteira": "112"}), 200)
	if g := e.c.do("GET", base, nil); g.M()["carteira"] != "112" || g.M()["client_id_final"] != "d" && g.M()["client_id_final"] != "id" {
		t.Fatalf("depois de trocar a carteira: %s", g.Body)
	}
	// trocar de banco numa conexão existente é recusado: desconecte antes
	expect(t, e.c.do("PUT", base, map[string]any{"banco": "336", "ambiente": "sandbox"}), 409)
	// o C6 não pede carteira nem agência
	e2 := montarBoletos(t, h, "C6 Dados")
	expect(t, e2.c.do("PUT", "/v1/financeiro/contas-bancarias/"+e2.b.conta+"/api", map[string]any{"banco": "336", "ambiente": "sandbox", "client_id": "id", "client_secret": "seg", "certificado_pem": cert, "chave_pem": chave}), 200)
	// banco desconhecido
	expect(t, e2.c.do("PUT", "/v1/financeiro/contas-bancarias/"+e2.b.conta+"/api", map[string]any{"banco": "999", "ambiente": "sandbox"}), 422)
}

func TestBancoItauEmissaoSemRespostaAdotaPeloSeuNumeroCortado(t *testing.T) {
	// só o Itaú tem busca por referência; o C6 não tem e é conferido por uma pessoa (teste da conferência humana)
	for _, bk := range bancosNovos[:1] {
		t.Run(bk.codigo, func(t *testing.T) {
			h := setupInter(t)
			e := montarBanco(t, h, bk.nome+" Timeout", bk)
			ids := e.receber(t, nil)
			bancoapi.Simulado.TimeoutAposEmitir = true
			rg := e.c.do("POST", "/v1/financeiro/boletos", map[string]any{"lancamento_ids": ids})
			expect(t, rg, 201)
			if got := e.situacoesDoLancamento(t, h, ids[0]); got != "pendente_confirmacao" {
				t.Fatalf("situação: %s", got)
			}
			bancoapi.Simulado.TimeoutAposEmitir = false
			// o banco guarda 10 caracteres do seuNumero: a busca e a adoção precisam comparar o mesmo pedaço
			rg = e.c.do("POST", "/v1/financeiro/boletos", map[string]any{"lancamento_ids": ids})
			expect(t, rg, 201)
			if n := bancoapi.Simulado.Chamadas["emitir"]; n != 1 || len(bancoapi.Simulado.Codigos()) != 1 {
				t.Fatalf("duplicou: %d emissões", n)
			}
			if got := e.situacoesDoLancamento(t, h, ids[0]); got != "enviado" {
				t.Fatalf("adoção: %s", got)
			}
			// aviso tardio de um título que o Nitrous deu como não registrado: o seuNumero cortado casa com o da empresa
			var id string
			_ = h.db.Sys.QueryRow(context.Background(), `SELECT id::text FROM boletos WHERE lancamento_id = $1`, ids[0]).Scan(&id)
			if _, err := h.db.Sys.Exec(context.Background(), `UPDATE boletos SET api_codigo = NULL, situacao = 'rejeitado' WHERE id = $1`, id); err != nil {
				t.Fatal(err)
			}
			path := e.avisoPathBanco(t, bk.codigo)
			codigo := bancoapi.Simulado.Codigos()[0]
			expect(t, e.aviso(t, path, []map[string]any{{"codigoSolicitacao": codigo, "situacao": "A_RECEBER"}}), 204)
			var cod string
			_ = h.db.Sys.QueryRow(context.Background(), `SELECT coalesce(api_codigo, '') FROM boletos WHERE id = $1`, id).Scan(&cod)
			if cod != codigo {
				t.Fatalf("o aviso tardio não adotou o título: %q", cod)
			}
		})
	}
}

func TestBancosItauC6ConexaoOutroTenantNaoAcessa(t *testing.T) {
	h := setupInter(t)
	a := montarBanco(t, h, "Novos Iso A", bancosNovos[0])
	b, _ := h.empresa("Novos Iso B")
	expect(t, b.do("GET", "/v1/financeiro/contas-bancarias/"+a.conta+"/api", nil), 404)
	expect(t, b.do("PUT", "/v1/financeiro/contas-bancarias/"+a.conta+"/api", map[string]any{"banco": "341", "ambiente": "sandbox", "carteira": "109"}), 404)
	// a carteira nova não abriu outra via: a coluna fica sob a mesma policy de isolamento
	var n int
	if err := h.db.App.QueryRow(context.Background(), `SELECT count(*) FROM banco_api_conexoes WHERE carteira <> ''`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatalf("RLS: %d conexões visíveis sem empresa", n)
	}
}

func pfxTeste(t *testing.T, senha string) string {
	t.Helper()
	k, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	tpl := &x509.Certificate{SerialNumber: big.NewInt(9), Subject: pkix.Name{CommonName: "Integracao PFX Teste"}, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().AddDate(1, 0, 0)}
	der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, &k.PublicKey, k)
	if err != nil {
		t.Fatal(err)
	}
	c, _ := x509.ParseCertificate(der)
	b, err := pfx.FixtureBER(k, []*x509.Certificate{c}, senha)
	if err != nil {
		t.Fatal(err)
	}
	return base64.StdEncoding.EncodeToString(b)
}

func TestBancosAceitamCertificadoPFXSemGuardarASenha(t *testing.T) {
	h := setupInter(t)
	e := montarBoletos(t, h, "PFX Banco")
	base := "/v1/financeiro/contas-bancarias/" + e.b.conta + "/api"
	arq := pfxTeste(t, "senha-do-pfx")
	corpo := func(senha string) map[string]any {
		return map[string]any{"banco": "336", "ambiente": "sandbox", "client_id": "id-pfx-ABCD", "client_secret": "seg", "certificado_pfx": arq, "senha_pfx": senha}
	}
	r := e.c.do("PUT", base, corpo("errada"))
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "senha") {
		t.Fatalf("senha errada: %s", r.Body)
	}
	r = e.c.do("PUT", base, corpo("senha-do-pfx"))
	expect(t, r, 200)
	if r.M()["certificado_assunto"] != "Integracao PFX Teste" || r.M()["certificado_impressao"] == "" {
		t.Fatalf("conexão: %s", r.Body)
	}
	if strings.Contains(string(r.Body), "senha-do-pfx") || strings.Contains(string(r.Body), arq[:40]) {
		t.Fatal("a senha ou o arquivo voltou na resposta")
	}
	expect(t, e.c.do("POST", base+"/testar", nil), 200)
	if g := e.c.do("GET", base, nil); g.M()["teste_ok"] != true {
		t.Fatalf("teste com o certificado do PFX: %s", g.Body)
	}
	// arquivo que não é PFX
	bad := corpo("x")
	bad["certificado_pfx"] = base64.StdEncoding.EncodeToString([]byte("isto não é um pfx"))
	expect(t, e.c.do("PUT", base, bad), 422)
}

func TestBancoC6EmissaoSemRespostaFicaParaConferenciaHumana(t *testing.T) {
	h := setupInter(t)
	e := montarBanco(t, h, "C6 Conferir", bancosNovos[1])
	ids := e.receber(t, nil)
	bancoapi.Simulado.TimeoutAposEmitir = true
	expect(t, e.c.do("POST", "/v1/financeiro/boletos", map[string]any{"lancamento_ids": ids}), 201)
	bancoapi.Simulado.TimeoutAposEmitir = false
	var id string
	_ = h.db.Sys.QueryRow(context.Background(), `SELECT id::text FROM boletos WHERE lancamento_id = $1`, ids[0]).Scan(&id)
	aConferir := func() bool {
		r := e.c.do("GET", "/v1/financeiro/boletos/"+id, nil)
		expect(t, r, 200)
		return r.M()["a_conferir"] == true
	}
	if aConferir() {
		t.Fatal("recém-emitido não pede conferência ainda")
	}
	// o C6 não tem busca: passada a janela, nada libera sozinho (poderia duplicar o boleto)
	e.envelhecer(t, h, ids[0], 30*time.Minute)
	if err := h.app.Financeiro.RodarBancosAPI(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := e.situacoesDoLancamento(t, h, ids[0]); got != "pendente_confirmacao" || !aConferir() {
		t.Fatalf("depois da janela: %s", got)
	}
	expect(t, e.c.do("POST", "/v1/financeiro/boletos", map[string]any{"lancamento_ids": ids}), 201) // continua bloqueado
	if len(bancoapi.Simulado.Codigos()) != 1 || bancoapi.Simulado.Chamadas["emitir"] != 1 {
		t.Fatal("emitiu de novo")
	}
	conf := "/v1/financeiro/boletos/" + id + "/conferir-emissao"
	expect(t, e.c.do("POST", conf, map[string]any{"registrado": true}), 422)                               // sem código
	expect(t, e.c.do("POST", conf, map[string]any{"registrado": true, "codigo": "00000000-no-bank"}), 422) // o banco não conhece
	r := e.c.do("POST", conf, map[string]any{"registrado": true, "codigo": bancoapi.Simulado.Codigos()[0]})
	expect(t, r, 200)
	if got := e.situacoesDoLancamento(t, h, ids[0]); got != "enviado" {
		t.Fatalf("depois de vincular: %s", got)
	}
	expect(t, e.c.do("POST", conf, map[string]any{"registrado": false}), 409) // já resolvido

	// outro lançamento: «não foi registrado» libera
	ids2 := e.receber(t, nil)
	bancoapi.Simulado.TimeoutAposEmitir = true
	expect(t, e.c.do("POST", "/v1/financeiro/boletos", map[string]any{"lancamento_ids": ids2}), 201)
	bancoapi.Simulado.TimeoutAposEmitir = false
	var id2 string
	_ = h.db.Sys.QueryRow(context.Background(), `SELECT id::text FROM boletos WHERE lancamento_id = $1`, ids2[0]).Scan(&id2)
	expect(t, e.c.do("POST", "/v1/financeiro/boletos/"+id2+"/conferir-emissao", map[string]any{"registrado": false}), 409) // cedo demais
	e.envelhecer(t, h, ids2[0], 30*time.Minute)
	expect(t, e.c.do("POST", "/v1/financeiro/boletos/"+id2+"/conferir-emissao", map[string]any{"registrado": false}), 200)
	if got := e.situacoesDoLancamento(t, h, ids2[0]); got != "rejeitado" {
		t.Fatalf("depois de conferir: %s", got)
	}
}

func TestBancoItauEmissaoSemRespostaNaoPedeConferenciaHumana(t *testing.T) {
	h := setupInter(t)
	e := montarBanco(t, h, "Itau Sem Conferir", bancosNovos[0])
	ids := e.receber(t, nil)
	bancoapi.Simulado.TimeoutAposEmitir = true
	expect(t, e.c.do("POST", "/v1/financeiro/boletos", map[string]any{"lancamento_ids": ids}), 201)
	bancoapi.Simulado.TimeoutAposEmitir = false
	var id string
	_ = h.db.Sys.QueryRow(context.Background(), `SELECT id::text FROM boletos WHERE lancamento_id = $1`, ids[0]).Scan(&id)
	e.envelhecer(t, h, ids[0], 30*time.Minute)
	if r := e.c.do("GET", "/v1/financeiro/boletos/"+id, nil); r.M()["a_conferir"] == true {
		t.Fatal("o Itaú se confere sozinho pelo seuNumero")
	}
	expect(t, e.c.do("POST", "/v1/financeiro/boletos/"+id+"/conferir-emissao", map[string]any{"registrado": false}), 409)
}

// seuNumeroVazio força o boleto novo a nascer sem a referência da empresa (como os antigos do Inter, anteriores a ela).
func seuNumeroVazio(t *testing.T, h *harness) {
	t.Helper()
	ctx := context.Background()
	for _, q := range []string{
		`DROP TRIGGER IF EXISTS t_seu_vazio ON boletos`,
		`CREATE OR REPLACE FUNCTION t_seu_vazio() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN NEW.api_seu_numero := ''; RETURN NEW; END $$`,
		`CREATE TRIGGER t_seu_vazio BEFORE INSERT ON boletos FOR EACH ROW EXECUTE FUNCTION t_seu_vazio()`,
	} {
		if _, err := h.db.Sys.Exec(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() {
		_, _ = h.db.Sys.Exec(ctx, `DROP TRIGGER IF EXISTS t_seu_vazio ON boletos`)
		_, _ = h.db.Sys.Exec(ctx, `DROP FUNCTION IF EXISTS t_seu_vazio()`)
	})
}

func TestBancoInterSemReferenciaDaEmpresaAindaEmiteMasItauEC6Nao(t *testing.T) {
	h := setupInter(t)
	seuNumeroVazio(t, h)
	e := montarInter(t, h, "Inter Antigo")
	ids := e.receber(t, nil)
	r := e.gerar(t, ids...)
	if l := r["erros"].([]any); len(l) != 0 {
		t.Fatalf("o Inter deveria derivar a referência do id: %v", l)
	}
	if got := e.situacoesDoLancamento(t, h, ids[0]); got != "enviado" {
		t.Fatalf("Inter: %s", got)
	}
	for _, bk := range bancosNovos {
		eb := montarBanco(t, h, bk.nome+" Sem Seu", bk)
		ids := eb.receber(t, nil)
		r := eb.gerar(t, ids...)
		if l := r["erros"].([]any); len(l) != 1 {
			t.Fatalf("%s sem referência não pode emitir: %v", bk.codigo, r)
		}
		if got := eb.situacoesDoLancamento(t, h, ids[0]); got == "enviado" {
			t.Fatalf("%s emitiu sem referência", bk.codigo)
		}
	}
}

func TestBancoItauAvisoTardioComSeuNumeroCurtoNaoAdotaBoletoAlheio(t *testing.T) {
	h := setupInter(t)
	e := montarBanco(t, h, "Itau Curto", bancosNovos[0])
	ids := e.receber(t, nil)
	expect(t, e.c.do("POST", "/v1/financeiro/boletos", map[string]any{"lancamento_ids": ids}), 201)
	var id string
	_ = h.db.Sys.QueryRow(context.Background(), `SELECT id::text FROM boletos WHERE lancamento_id = $1`, ids[0]).Scan(&id)
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE boletos SET api_codigo = NULL, situacao = 'rejeitado', api_seu_numero = '000000000000001' WHERE id = $1`, id); err != nil {
		t.Fatal(err)
	}
	// o banco devolve uma referência curta que é só o sufixo da nossa: não é prova de que o título é este
	codigo := bancoapi.Simulado.Emitida("1", decimal.NewFromInt(10), time.Now().AddDate(0, 0, 5))
	path := e.avisoPathBanco(t, "341")
	expect(t, e.aviso(t, path, []map[string]any{{"codigoSolicitacao": codigo, "situacao": "A_RECEBER"}}), 204)
	var cod string
	_ = h.db.Sys.QueryRow(context.Background(), `SELECT coalesce(api_codigo, '') FROM boletos WHERE id = $1`, id).Scan(&cod)
	if cod != "" {
		t.Fatalf("adotou pelo sufixo curto: %q", cod)
	}
}

func TestBancoItauTrocarAgenciaOuContaRevalidaAConexao(t *testing.T) {
	h := setupInter(t)
	e := montarBanco(t, h, "Itau Edita", bancosNovos[0])
	url := "/v1/financeiro/contas-bancarias/" + e.conta
	r := e.c.do("PUT", url, map[string]any{"nome": "Itaú PJ", "banco": "Itaú", "agencia": "", "conta": "12345-6"})
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "Itaú") {
		t.Fatalf("mensagem: %s", r.Body)
	}
	expect(t, e.c.do("PUT", url, map[string]any{"nome": "Itaú PJ", "banco": "Itaú", "agencia": "0002", "conta": "98765-4"}), 200)
	// o C6 não pede agência nem conta
	e2 := montarBanco(t, h, "C6 Edita", bancosNovos[1])
	expect(t, e2.c.do("PUT", "/v1/financeiro/contas-bancarias/"+e2.conta, map[string]any{"nome": "C6 PJ", "banco": "C6 Bank", "agencia": "", "conta": ""}), 200)
}

// CON-02: o Banco do Brasil pede convênio, carteira, variação e a chave de aplicação; a chave fica cifrada e nunca volta.
func TestBancoBBExigeConvenioVariacaoEChaveECifraAChave(t *testing.T) {
	h := setupInter(t)
	e := montarBoletos(t, h, "BB Dados")
	cert, chave := certTeste(t)
	base := "/v1/financeiro/contas-bancarias/" + e.b.conta + "/api"
	corpo := map[string]any{"banco": "001", "ambiente": "sandbox", "client_id": "ABCD", "client_secret": "seg", "certificado_pem": cert, "chave_pem": chave, "carteira": "17"}
	for _, falta := range []string{"convenio", "variacao", "app_key"} {
		c := map[string]any{"convenio": "1234567", "variacao": "35", "app_key": "chave-secreta-bb"}
		delete(c, falta)
		for k, v := range corpo {
			c[k] = v
		}
		expect(t, e.c.do("PUT", base, c), 422)
	}
	corpo["convenio"], corpo["variacao"], corpo["app_key"] = "123", "35", "chave-secreta-bb"
	expect(t, e.c.do("PUT", base, corpo), 422) // convênio com menos de 7 dígitos
	corpo["convenio"], corpo["variacao"] = "1234567", "3a"
	expect(t, e.c.do("PUT", base, corpo), 422) // variação só com dígitos
	corpo["variacao"] = "35"
	r := e.c.do("PUT", base, corpo)
	expect(t, r, 200)
	if strings.Contains(string(r.Body), "chave-secreta-bb") {
		t.Fatal("a chave de aplicação voltou na resposta")
	}
	m := r.M()
	if m["convenio"] != "1234567" || m["variacao"] != "35" || m["carteira"] != "17" || m["app_key_definida"] != true {
		t.Fatalf("conexão: %v", m)
	}
	var cif []byte
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT app_key_cifrada FROM banco_api_conexoes WHERE conta_bancaria_id = $1`, e.b.conta).Scan(&cif); err != nil || len(cif) == 0 || strings.Contains(string(cif), "chave-secreta-bb") {
		t.Fatalf("chave cifrada: %v len=%d", err, len(cif))
	}
	// trocar só a variação mantém convênio e chave; o teste de conexão passa pelo banco simulado com as credenciais decifradas
	expect(t, e.c.do("PUT", base, map[string]any{"banco": "001", "ambiente": "sandbox", "variacao": "19"}), 200)
	g := e.c.do("GET", base, nil).M()
	if g["usa_pix"] != false || g["usa_extrato"] != false || g["usa_cobranca"] != true { // padrão do BB: só a cobrança
		t.Fatalf("padrões do BB: %v", g)
	}
	if g["variacao"] != "19" || g["convenio"] != "1234567" || g["app_key_definida"] != true {
		t.Fatalf("depois de trocar a variação: %v", g)
	}
	expect(t, e.c.do("POST", base+"/testar", nil), 200)
	// outra empresa não enxerga a conexão nem a chave
	b, _ := h.empresa("BB Outra")
	expect(t, b.do("GET", base, nil), 404)
	expect(t, b.do("PUT", base, map[string]any{"banco": "001", "ambiente": "sandbox", "convenio": "7654321"}), 404)
}

// A chave de aplicação só é guardada para o Banco do Brasil; nos outros bancos o campo é ignorado.
func TestBancoAppKeyNaoEGuardadaForaDoBB(t *testing.T) {
	h := setupInter(t)
	e := montarBoletos(t, h, "C6 Sem Chave")
	cert, chave := certTeste(t)
	expect(t, e.c.do("PUT", "/v1/financeiro/contas-bancarias/"+e.b.conta+"/api", map[string]any{"banco": "336", "ambiente": "sandbox", "client_id": "id", "client_secret": "seg",
		"certificado_pem": cert, "chave_pem": chave, "app_key": "nao-guardar", "convenio": "1234567", "variacao": "35"}), 200)
	var n int
	var conv string
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT (app_key_cifrada IS NOT NULL)::int, convenio FROM banco_api_conexoes WHERE conta_bancaria_id = $1`, e.b.conta).Scan(&n, &conv); err != nil || n != 0 || conv != "" {
		t.Fatalf("app_key/convênio guardados fora do BB: %v %d %q", err, n, conv)
	}
}

// CON-02b: o Sicoob pede número do cliente, modalidade, cooperativa e conta; o client_secret é opcional e vazio não vira «definido».
func TestBancoSicoobConexaoValidaClienteModalidadeCooperativaEConta(t *testing.T) {
	h := setupInter(t)
	e := montarBoletos(t, h, "Sicoob Dados")
	expect(t, e.c.do("PUT", "/v1/financeiro/contas-bancarias/"+e.b.conta, map[string]any{"nome": "Sicoob PJ", "banco": "Sicoob", "agencia": "3001", "conta": "12345-6",
		"pix_tipo": "email", "pix_chave": "pix@nitrous.test"}), 200)
	cert, chave := certTeste(t)
	base := "/v1/financeiro/contas-bancarias/" + e.b.conta + "/api"
	corpo := map[string]any{"banco": "756", "ambiente": "sandbox", "client_id": "ABCD-SICOOB", "certificado_pem": cert, "chave_pem": chave}
	expect(t, e.c.do("PUT", base, corpo), 422) // sem número do cliente
	for _, ruim := range []string{"12a", "1234567890", "000"} {
		corpo["convenio"] = ruim
		expect(t, e.c.do("PUT", base, corpo), 422)
	}
	corpo["convenio"], corpo["carteira"] = "25546454", "123"
	expect(t, e.c.do("PUT", base, corpo), 422) // modalidade de 3 dígitos
	delete(corpo, "carteira")
	r := e.c.do("PUT", base, corpo)
	expect(t, r, 200)
	m := r.M()
	if m["convenio"] != "25546454" || m["carteira"] != "1" || m["client_secret_definido"] != false || m["agencia_conta"] != "3001 / 12345-6" || m["variacao"] != "" || m["app_key_definida"] != false {
		t.Fatalf("conexão: %v", m)
	}
	if m["usa_cobranca"] != true || m["usa_pix"] != false || m["usa_extrato"] != false {
		t.Fatalf("padrões do Sicoob: %v", m)
	}
	expect(t, e.c.do("POST", base+"/testar", nil), 200)
	// trocar só o número do cliente mantém o resto; informar o segredo depois o deixa «definido» e cifrado
	expect(t, e.c.do("PUT", base, map[string]any{"banco": "756", "ambiente": "sandbox", "convenio": "99887766", "client_secret": "segredo-do-sicoob"}), 200)
	g := e.c.do("GET", base, nil)
	if string(g.Body) != "" && strings.Contains(string(g.Body), "segredo-do-sicoob") {
		t.Fatal("o segredo voltou na resposta")
	}
	if gm := g.M(); gm["convenio"] != "99887766" || gm["client_secret_definido"] != true || gm["carteira"] != "1" {
		t.Fatalf("depois de trocar: %v", gm)
	}
	// trocar o ambiente sem informar o segredo de novo o apaga (no Sicoob ele é o token do sandbox)
	expect(t, e.c.do("PUT", base, map[string]any{"banco": "756", "ambiente": "producao"}), 200)
	if gm := e.c.do("GET", base, nil).M(); gm["client_secret_definido"] != false || gm["ambiente"] != "producao" {
		t.Fatalf("depois de trocar de ambiente: %v", gm)
	}
	// a cooperativa e a conta da conta bancária passam pela mesma conferência da conexão
	expect(t, e.c.do("PUT", "/v1/financeiro/contas-bancarias/"+e.b.conta, map[string]any{"nome": "Sicoob PJ", "banco": "Sicoob", "agencia": "30", "conta": "12345-6",
		"pix_tipo": "email", "pix_chave": "pix@nitrous.test"}), 422)
	// o convênio de 9 dígitos cabe na coluna; outra empresa não enxerga nada
	b, _ := h.empresa("Sicoob Outra")
	expect(t, b.do("GET", base, nil), 404)
	expect(t, b.do("PUT", base, map[string]any{"banco": "756", "ambiente": "sandbox", "convenio": "123456789"}), 404)
}

// Certificado inválido ou vencido: o aviso é claro, na conexão e depois dela (a validade vence com a conexão já salva).
func TestBancoSicoobCertificadoInvalidoOuVencidoAvisaComClareza(t *testing.T) {
	for _, bk := range bancosNovos[3:5] { // Sicoob e Bradesco (o Sicredi não usa certificado)
		t.Run(bk.codigo, func(t *testing.T) { certificadoInvalidoOuVencido(t, bk) })
	}
}

func certificadoInvalidoOuVencido(t *testing.T, bk bancoCaso) {
	h := setupInter(t)
	e := montarBanco(t, h, bk.nome+" Cert", bk)
	base := "/v1/financeiro/contas-bancarias/" + e.conta + "/api"
	cert, _ := certTeste(t)
	r := e.c.do("PUT", base, map[string]any{"banco": bk.codigo, "ambiente": "sandbox", "certificado_pem": cert, "chave_pem": "-----BEGIN PRIVATE KEY-----\nlixo\n-----END PRIVATE KEY-----"})
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "não formam um par válido") || strings.Contains(string(r.Body), "lixo") {
		t.Fatalf("aviso do par inválido: %s", r.Body)
	}
	// a validade guardada passa: emitir recusa com a mensagem do certificado, sem chamar o banco
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE banco_api_conexoes SET cert_validade = now() - interval '1 day' WHERE conta_bancaria_id = $1`, e.conta); err != nil {
		t.Fatal(err)
	}
	ids := e.receber(t, nil)
	rr := e.gerar(t, ids...)
	if l := rr["erros"].([]any); len(l) != 1 || !strings.Contains(l[0].(map[string]any)["mensagem"].(string), "certificado da integração venceu") {
		t.Fatalf("certificado vencido: %v", rr)
	}
	if bancoapi.Simulado.Chamadas["emitir"] != 0 {
		t.Fatal("chamou o banco com o certificado vencido")
	}
	g := e.c.do("GET", base, nil).M()
	if g["certificado_vencido"] != true {
		t.Fatalf("a tela precisa marcar o certificado vencido: %v", g)
	}
}

// CON-02c: o Bradesco pede o CNPJ do beneficiário, o produto, a agência e a conta; só emite boleto com Pix; nasce desligado.
func TestBancoBradescoConexaoNasceDesligadaEValidaBeneficiarioProdutoAgenciaEConta(t *testing.T) {
	h := setupInter(t)
	e := montarBoletos(t, h, "Bradesco Dados")
	conta := "/v1/financeiro/contas-bancarias/" + e.b.conta
	expect(t, e.c.do("PUT", conta, map[string]any{"nome": "Bradesco PJ", "banco": "Bradesco", "agencia": "1234", "conta": "123456-7", "pix_tipo": "email", "pix_chave": "pix@nitrous.test"}), 200)
	cert, chave := certTeste(t)
	base := conta + "/api"
	corpo := map[string]any{"banco": "237", "ambiente": "sandbox", "client_id": "ABCD-BRAD", "client_secret": "segredo-bradesco", "certificado_pem": cert, "chave_pem": chave}
	expect(t, e.c.do("PUT", base, corpo), 422)                                // sem CNPJ do beneficiário
	for _, ruim := range []string{"12345678000100", "1122233300018", "abc"} { // dígito errado, curto, letras
		corpo["convenio"], corpo["carteira"] = ruim, "9"
		expect(t, e.c.do("PUT", base, corpo), 422)
	}
	corpo["convenio"] = "11222333000181"
	delete(corpo, "carteira")
	expect(t, e.c.do("PUT", base, corpo), 422) // sem produto
	corpo["carteira"] = "9"
	corpo["usa_pix"] = true
	expect(t, e.c.do("PUT", base, corpo), 422) // sem Pix avulso nem extrato
	delete(corpo, "usa_pix")
	r := e.c.do("PUT", base, corpo)
	expect(t, r, 200)
	if strings.Contains(string(r.Body), "segredo-bradesco") {
		t.Fatal("o segredo voltou na resposta")
	}
	m := r.M()
	if m["convenio"] != "11222333000181" || m["carteira"] != "9" || m["ativo"] != false || m["usa_cobranca"] != true || m["usa_pix"] != false || m["usa_extrato"] != false ||
		m["agencia_conta"] != "1234 / 123456-7" || m["client_secret_definido"] != true {
		t.Fatalf("conexão: %v", m)
	}
	// a conta com mais de 7 dígitos antes do hífen passa pela mesma conferência da conexão
	expect(t, e.c.do("PUT", conta, map[string]any{"nome": "Bradesco PJ", "banco": "Bradesco", "agencia": "1234", "conta": "12345678-7", "pix_tipo": "email", "pix_chave": "pix@nitrous.test"}), 422)
	// ligar depois de conferir o contrato
	expect(t, e.c.do("PUT", base, map[string]any{"banco": "237", "ambiente": "sandbox", "ativo": true}), 200)
	if gm := e.c.do("GET", base, nil).M(); gm["ativo"] != true {
		t.Fatalf("ligada: %v", gm)
	}
	// outra empresa não enxerga nada
	b, _ := h.empresa("Bradesco Outra")
	expect(t, b.do("GET", base, nil), 404)
	expect(t, b.do("PUT", base, map[string]any{"banco": "237", "ambiente": "sandbox", "convenio": "11222333000181", "carteira": "9"}), 404)
}

// Aviso de pagamento só vale com a origem verificada (endereço secreto da conexão); o Bradesco e o Sicredi ainda por cima só baixam depois de o Nitrous
// consultar o título no banco.
func TestBancoBradescoESicrediAvisoSoComOrigemVerificadaEPixPagoBaixaUmaVezSo(t *testing.T) {
	for _, bk := range []bancoCaso{bancosNovos[4], bancosNovos[5]} {
		t.Run(bk.codigo, func(t *testing.T) { avisoSoComOrigemVerificada(t, bk) })
	}
}

func avisoSoComOrigemVerificada(t *testing.T, bk bancoCaso) {
	h := setupInter(t)
	e := montarBanco(t, h, bk.nome+" Aviso", bk)
	lancID, bol := e.emitir(t)
	id := bol["id"].(string)
	path := e.avisoPathBanco(t, bk.codigo)
	codigo := bancoapi.Simulado.Codigos()[0]
	aviso := []map[string]any{{"codigoSolicitacao": codigo, "situacao": "RECEBIDO"}}
	for _, ruim := range []string{strings.Replace(path, "/"+bk.codigo+"/", "/341/", 1), strings.Replace(path, "/"+bk.codigo+"/", "/077/", 1), path + "x", "/v1/publico/bancos/" + bk.codigo + "/segredo-errado"} {
		expect(t, e.aviso(t, ruim, aviso), 404)
	}
	// aviso forjado com a origem certa mas o banco ainda diz «a receber»: nada baixa
	expect(t, e.aviso(t, path, aviso), 204)
	if e.baixas(h, lancID) != 0 {
		t.Fatal("aviso forjado baixou")
	}
	// Pix pago no QR do boleto: o banco passa o título para liquidado; vários caminhos conferem juntos e a baixa acontece uma vez só
	bancoapi.Simulado.Pagar(codigo, decimal.RequireFromString("500.00"), time.Now())
	var wg sync.WaitGroup
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			switch i % 3 {
			case 0:
				e.aviso(t, path, aviso)
			case 1:
				e.c.do("POST", "/v1/financeiro/boletos/"+id+"/consultar-banco", nil)
			default:
				_ = h.app.Financeiro.RodarBancosAPI(context.Background())
			}
		}(i)
	}
	wg.Wait()
	if b := e.boleto(t, id); b["situacao"] != "pago" || b["valor_pago"] != "500.00" {
		t.Fatalf("boleto depois do pagamento: %v", b)
	}
	if n := e.baixas(h, lancID); n != 1 {
		t.Fatalf("baixas: %d", n)
	}
}

// CON-02d: o Sicredi não usa certificado (chave da aplicação, código de acesso, código do beneficiário, cooperativa e posto); nasce desligado.
func TestBancoSicrediConexaoSemCertificadoNasceDesligadaEValidaBeneficiarioPostoECooperativa(t *testing.T) {
	h := setupInter(t)
	e := montarBoletos(t, h, "Sicredi Dados")
	conta := "/v1/financeiro/contas-bancarias/" + e.b.conta
	expect(t, e.c.do("PUT", conta, map[string]any{"nome": "Sicredi PJ", "banco": "Sicredi", "agencia": "6789", "conta": "12345-6", "pix_tipo": "email", "pix_chave": "pix@nitrous.test"}), 200)
	base := conta + "/api"
	corpo := map[string]any{"banco": "748", "ambiente": "sandbox", "client_id": "chave-sicredi-1234", "client_secret": "acesso-sicredi"}
	expect(t, e.c.do("PUT", base, corpo), 422)                        // sem beneficiário
	for _, ruim := range []string{"1234", "123456", "abc", "00000"} { // curto, longo, letras, zeros
		corpo["convenio"], corpo["carteira"] = ruim, "3"
		expect(t, e.c.do("PUT", base, corpo), 422)
	}
	corpo["convenio"] = "12345"
	delete(corpo, "carteira")
	expect(t, e.c.do("PUT", base, corpo), 422) // sem posto
	corpo["carteira"] = "3"
	corpo["usa_pix"] = true
	expect(t, e.c.do("PUT", base, corpo), 422) // sem Pix avulso nem extrato
	delete(corpo, "usa_pix")
	delete(corpo, "client_secret")
	expect(t, e.c.do("PUT", base, corpo), 422) // sem código de acesso na primeira conexão
	corpo["client_secret"] = "acesso-sicredi"
	// certificado enviado por engano é descartado, não vira validade nem aviso de vencimento
	cert, chave := certTeste(t)
	corpo["certificado_pem"], corpo["chave_pem"] = cert, chave
	r := e.c.do("PUT", base, corpo)
	expect(t, r, 200)
	if strings.Contains(string(r.Body), "acesso-sicredi") {
		t.Fatal("o código de acesso voltou na resposta")
	}
	m := r.M()
	if m["convenio"] != "12345" || m["carteira"] != "3" || m["ativo"] != false || m["usa_cobranca"] != true || m["usa_pix"] != false || m["usa_extrato"] != false ||
		m["agencia_conta"] != "6789 / 12345-6" || m["client_secret_definido"] != true || m["certificado_assunto"] != "" || m["certificado_validade"] != nil || m["certificado_vencido"] != false {
		t.Fatalf("conexão: %v", m)
	}
	// a cooperativa (agência de 4 dígitos) passa pela mesma conferência da conexão
	expect(t, e.c.do("PUT", conta, map[string]any{"nome": "Sicredi PJ", "banco": "Sicredi", "agencia": "67", "conta": "12345-6", "pix_tipo": "email", "pix_chave": "pix@nitrous.test"}), 422)
	// ligada depois de conferir o contrato, testa a conexão; credencial recusada pelo banco avisa com clareza
	expect(t, e.c.do("PUT", base, map[string]any{"banco": "748", "ambiente": "sandbox", "ativo": true}), 200)
	expect(t, e.c.do("POST", base+"/testar", nil), 200)
	bancoapi.Simulado.Recusar = true
	t.Cleanup(func() { bancoapi.Simulado.Recusar = false })
	if g := e.c.do("POST", base+"/testar", nil).M(); g["teste_ok"] != false || !strings.Contains(g["teste_erro"].(string), "recusou as credenciais") || strings.Contains(g["teste_erro"].(string), "acesso-sicredi") {
		t.Fatalf("credencial recusada: %v", g)
	}
	// outra empresa não enxerga nada
	b, _ := h.empresa("Sicredi Outra")
	expect(t, b.do("GET", base, nil), 404)
	expect(t, b.do("PUT", base, map[string]any{"banco": "748", "ambiente": "sandbox", "convenio": "12345", "carteira": "3"}), 404)
}

// Vincular o mesmo código do banco a dois boletos dá conflito com a mesma mensagem (índice boletos_api_codigo_uq), não 500.
func TestBancoC6ConferirEmissaoComCodigoJaVinculadoDaConflito(t *testing.T) {
	h := setupInter(t)
	e := montarBanco(t, h, "C6 Codigo Repetido", bancosNovos[1])
	ctx := context.Background()
	pendente := func() (lanc, id string) {
		ids := e.receber(t, nil)
		bancoapi.Simulado.TimeoutAposEmitir = true
		expect(t, e.c.do("POST", "/v1/financeiro/boletos", map[string]any{"lancamento_ids": ids}), 201)
		bancoapi.Simulado.TimeoutAposEmitir = false
		e.envelhecer(t, h, ids[0], 30*time.Minute)
		_ = h.db.Sys.QueryRow(ctx, `SELECT id::text FROM boletos WHERE lancamento_id = $1`, ids[0]).Scan(&id)
		if id == "" {
			t.Fatalf("a emissão sem resposta não deixou boleto pendente para o lançamento %s", ids[0])
		}
		return ids[0], id
	}
	_, id1 := pendente()
	lanc2, id2 := pendente()
	codigos := bancoapi.Simulado.Codigos()
	if len(codigos) == 0 {
		t.Fatal("o banco simulado não registrou nenhum código")
	}
	codigo := codigos[0]
	expect(t, e.c.do("POST", "/v1/financeiro/boletos/"+id1+"/conferir-emissao", map[string]any{"registrado": true, "codigo": codigo}), 200)
	// o segundo boleto passa a ter a mesma referência do primeiro (já vinculado): a conferência no banco aceitaria o mesmo código
	var seu string
	_ = h.db.Sys.QueryRow(ctx, `SELECT api_seu_numero FROM boletos WHERE id = $1`, id1).Scan(&seu)
	if _, err := h.db.Sys.Exec(ctx, `UPDATE boletos SET api_seu_numero = 'liberado-' || id::text WHERE id = $1`, id1); err != nil {
		t.Fatal(err)
	}
	if _, err := h.db.Sys.Exec(ctx, `UPDATE boletos SET api_seu_numero = $2 WHERE id = $1`, id2, seu); err != nil {
		t.Fatal(err)
	}
	r := e.c.do("POST", "/v1/financeiro/boletos/"+id2+"/conferir-emissao", map[string]any{"registrado": true, "codigo": codigo})
	expect(t, r, 409)
	if !strings.Contains(string(r.Body), "Esse código já está vinculado a outro boleto.") {
		t.Fatalf("mensagem do conflito mudou: %s", r.Body)
	}
	if got := e.situacoesDoLancamento(t, h, lanc2); got != "pendente_confirmacao" {
		t.Fatalf("o segundo boleto deve continuar à espera: %s", got)
	}
}
