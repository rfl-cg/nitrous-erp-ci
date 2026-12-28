package api

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/shopspring/decimal"
)

// CON-02b: o cliente real do Sicoob contra um servidor TLS local que exige certificado de cliente (mTLS) e imita o contrato lido nas
// fontes públicas (ACBr). O banco de verdade nunca é chamado.

const (
	sicoobNosso  = "2345678"
	sicoobToken1 = "tok-sicoob"
)

func sicoobAutorizado(w http.ResponseWriter, r *http.Request) bool {
	if r.Header.Get("Authorization") != "Bearer "+sicoobToken1 {
		http.Error(w, `{"mensagens":[{"codigo":"401","mensagem":"token inválido"}]}`, http.StatusUnauthorized)
		return false
	}
	if r.Header.Get("client_id") != "id-sicoob" {
		http.Error(w, `{"mensagens":[{"codigo":"403","mensagem":"client_id ausente"}]}`, http.StatusForbidden)
		return false
	}
	return true
}

type sicoobCapturas struct {
	corpo, escopo, basic atomic.Value
	mu                   sync.Mutex
	meses                []string // mês/ano de cada chamada do extrato, na ordem
}

func servidorSicoob(t *testing.T, cap *sicoobCapturas, historico []map[string]any, situacao string) *servidorMTLS {
	var s *servidorMTLS
	mux := http.NewServeMux()
	mux.HandleFunc("POST /auth/realms/cooperado/protocol/openid-connect/token", func(w http.ResponseWriter, r *http.Request) {
		s.tokens.Add(1)
		_ = r.ParseForm()
		if r.Form.Get("client_id") != "id-sicoob" || r.Form.Get("grant_type") != "client_credentials" {
			http.Error(w, `{"error":"invalid_client","error_description":"credenciais inválidas"}`, http.StatusUnauthorized)
			return
		}
		_, _, temBasic := r.BasicAuth()
		cap.basic.Store(temBasic)
		cap.escopo.Store(r.Form.Get("scope"))
		_ = json.NewEncoder(w).Encode(map[string]any{"access_token": sicoobToken1, "expires_in": 300})
	})
	mux.HandleFunc("POST /cobranca-bancaria/v3/boletos", func(w http.ResponseWriter, r *http.Request) {
		if !sicoobAutorizado(w, r) {
			return
		}
		b := lerJSON(r)
		cap.corpo.Store(b)
		if b["numeroCliente"] != float64(25546454) {
			http.Error(w, `{"mensagens":[{"codigo":"4","mensagem":"numeroCliente inválido"}]}`, 400)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"resultado": map[string]any{"nossoNumero": 2345678, "numeroCliente": 25546454, "linhaDigitavel": "75691.23458 01234.567890 12345.678901 1 99990000015050",
			"codigoBarras": "75691999900000150500123456789012345678901234", "qrCode": "000201sicoob"}})
	})
	mux.HandleFunc("GET /cobranca-bancaria/v3/boletos", func(w http.ResponseWriter, r *http.Request) {
		if !sicoobAutorizado(w, r) {
			return
		}
		q := r.URL.Query()
		if q.Get("numeroCliente") != "25546454" || q.Get("codigoModalidade") != "1" {
			http.Error(w, `{"mensagens":[{"codigo":"1","mensagem":"numeroCliente obrigatório"}]}`, 400)
			return
		}
		if q.Get("nossoNumero") != sicoobNosso {
			http.Error(w, `{"mensagens":[{"codigo":"404","mensagem":"boleto não encontrado"}]}`, 404)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"resultado": map[string]any{"nossoNumero": sicoobNosso, "situacaoBoleto": situacao, "valor": 150.5, "dataVencimento": "2026-12-20",
			"seuNumero": "000000000000042", "identificacaoBoletoEmpresa": "000000000000042", "linhaDigitavel": "75691.23458 01234.567890 12345.678901 1 99990000015050",
			"codigoBarras": "75691999900000150500123456789012345678901234", "qrCode": "000201sicoob", "listaHistorico": historico}})
	})
	mux.HandleFunc("POST /cobranca-bancaria/v3/boletos/{id}/baixar", func(w http.ResponseWriter, r *http.Request) {
		if !sicoobAutorizado(w, r) {
			return
		}
		if b := lerJSON(r); b["numeroCliente"] != float64(25546454) || b["codigoModalidade"] != float64(1) || r.PathValue("id") != sicoobNosso {
			http.Error(w, `{"mensagens":[{"mensagem":"baixa recusada"}]}`, 400)
			return
		}
		cap.corpo.Store(map[string]any{"baixou": true})
		_ = json.NewEncoder(w).Encode(map[string]any{"resultado": map[string]any{"mensagem": "ok"}})
	})
	mux.HandleFunc("PUT /pix/api/v2/cob/{txid}", func(w http.ResponseWriter, r *http.Request) {
		if !sicoobAutorizado(w, r) {
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"txid": r.PathValue("txid"), "status": "ATIVA", "brcode": "000201sicoobpix", "valor": map[string]any{"original": "10.00"}})
	})
	mux.HandleFunc("GET /pix/api/v2/cob/{txid}", func(w http.ResponseWriter, r *http.Request) {
		if !sicoobAutorizado(w, r) {
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"txid": r.PathValue("txid"), "status": "CONCLUIDA", "brcode": "000201sicoobpix", "valor": map[string]any{"original": "10.00"},
			"pix": []map[string]any{{"endToEndId": "E1", "valor": "10.00", "horario": "2026-12-01T10:00:00Z"}}})
	})
	mux.HandleFunc("PUT /pix/api/v2/webhook/{chave}", func(w http.ResponseWriter, r *http.Request) {
		if !sicoobAutorizado(w, r) {
			return
		}
		w.WriteHeader(201)
	})
	mux.HandleFunc("GET /conta-corrente/v4/extrato/{mes}/{ano}", func(w http.ResponseWriter, r *http.Request) {
		if !sicoobAutorizado(w, r) {
			return
		}
		cap.mu.Lock()
		cap.meses = append(cap.meses, r.PathValue("mes")+"/"+r.PathValue("ano"))
		cap.mu.Unlock()
		if r.URL.Query().Get("numeroContaCorrente") != "123456" {
			http.Error(w, `{"mensagens":[{"mensagem":"conta inválida"}]}`, 400)
			return
		}
		tr := []map[string]any{}
		if r.PathValue("mes") == "12" && r.PathValue("ano") == "2026" {
			tr = []map[string]any{
				{"transactionId": "T1", "tipo": "CREDITO", "valor": "150.50", "data": "2026-12-05T10:00:00-03:00", "descricao": "PIX RECEBIDO", "cpfCnpj": "11144477735"},
				{"transactionId": "T2", "tipo": "DEBITO", "valor": 20, "data": "2026-12-06T10:00:00-03:00", "descricao": "TARIFA"},
				{"transactionId": "T3", "tipo": "CREDITO", "valor": 5, "data": "2026-12-30T10:00:00-03:00", "descricao": "FORA DO PERIODO"},
			}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"resultado": map[string]any{"saldoAtual": 1, "transacoes": tr}})
	})
	s = novoServidorMTLS(t, mux)
	return s
}

func credSicoob(s *servidorMTLS) Credenciais {
	return Credenciais{ClientID: "id-sicoob", CertPEM: s.cert, ChavePEM: s.chave, Ambiente: Producao, Convenio: "25546454", Carteira: "1", Agencia: "3001", Conta: "12345-6",
		Cobranca: true, Pix: true, Extrato: true}
}

func opSicoob(s *servidorMTLS) Opcoes {
	return Opcoes{BaseURL: s.srv.URL, PermitirLocal: true, ConfiarEm: s.pool}
}

var histLiquidado = []map[string]any{{"tipoHistorico": 1, "dataHistorico": "2026-12-01", "descricaoHistorico": "Entrada"},
	{"tipoHistorico": 6, "dataHistorico": "2026-12-19", "descricaoHistorico": "Liquidação no valor de R$ 150,50"}}

func TestSicoobEmiteConsultaLiquidaBaixaPixEExtrato(t *testing.T) {
	var cap sicoobCapturas
	s := servidorSicoob(t, &cap, histLiquidado, "Liquidado")
	b, err := NovoSicoob(credSicoob(s), opSicoob(s))
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := b.Testar(ctx); err != nil {
		t.Fatal(err)
	}
	if e, _ := cap.escopo.Load().(string); !strings.Contains(e, "boletos_inclusao") || !strings.Contains(e, "cob.write") || !strings.Contains(e, "cco_consulta") {
		t.Fatalf("escopos: %q", e)
	}
	if v, _ := cap.basic.Load().(bool); v {
		t.Fatal("sem client_secret não há Basic")
	}
	cod, err := b.EmitirCobranca(ctx, CobrancaPedido{SeuNumero: "000000000000042", Valor: decimal.RequireFromString("150.50"), Vencimento: time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC),
		Emissao:  time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC),
		Pagador:  Pagador{Nome: "Fulano de Tal", Documento: "111.444.777-35", Endereco: "Rua das Flores, 123", Bairro: "Centro", Cidade: "Recife", UF: "pe", CEP: "50000-000"},
		MultaPct: decimal.NewFromInt(2), MoraMensalPc: decimal.NewFromInt(1), Mensagens: []string{"Não receber após 30 dias"}})
	if err != nil || cod != sicoobNosso {
		t.Fatalf("emitir: %q %v", cod, err)
	}
	m := cap.corpo.Load().(map[string]any)
	pg := m["pagador"].(map[string]any)
	if m["codigoModalidade"] != float64(1) || m["numeroContaCorrente"] != float64(123456) || m["dataVencimento"] != "2026-12-20" || m["dataLimitePagamento"] != "2027-01-19" ||
		m["dataEmissao"] != "2026-12-01" || m["valor"] != 150.5 || m["codigoCadastrarPIX"] != float64(1) || m["seuNumero"] != "000000000000042" || m["gerarPdf"] != false ||
		pg["numeroCpfCnpj"] != "11144477735" || pg["uf"] != "PE" || pg["cep"] != "50000000" || m["tipoMulta"] != float64(2) || m["valorMulta"] != float64(2) ||
		m["tipoJurosMora"] != float64(2) || m["valorJurosMora"] != float64(1) || m["mensagensInstrucao"].([]any)[0] != "Não receber após 30 dias" {
		t.Fatalf("corpo: %v", m)
	}
	c, err := b.ConsultarCobranca(ctx, cod)
	if err != nil || c.Situacao != CobRecebida || !c.ValorRecebido.Equal(decimal.RequireFromString("150.5")) || c.SeuNumero != "000000000000042" || c.PixCopiaECola != "000201sicoob" ||
		c.RecebidoEm.Format("2006-01-02") != "2026-12-19" || c.Vencimento.Format("2006-01-02") != "2026-12-20" || c.LinhaDigitavel == "" || c.CodigoBarras == "" {
		t.Fatalf("consulta: %+v %v", c, err)
	}
	if id, err := b.BuscarCobranca(ctx, "000000000000042", time.Time{}, time.Time{}); err != nil || id != "" {
		t.Fatalf("o Sicoob não busca por referência: %q %v", id, err)
	}
	if _, err := b.ConsultarCobranca(ctx, "9999"); !ErroEhNaoEncontrado(err) {
		t.Fatalf("404: %v", err)
	}
	if err := b.CancelarCobranca(ctx, cod, "x"); err != nil || cap.corpo.Load().(map[string]any)["baixou"] != true {
		t.Fatalf("baixar: %v", err)
	}
	p, err := b.CriarPix(ctx, PixPedido{TxID: "abcdefghijklmnopqrstuvwxyz0123", Valor: decimal.NewFromInt(10), Chave: "c"})
	if err != nil || p.CopiaECola != "000201sicoobpix" {
		t.Fatalf("pix (o copia e cola vem em brcode): %+v %v", p, err)
	}
	if p, err := b.ConsultarPix(ctx, "abcdefghijklmnopqrstuvwxyz0123"); err != nil || p.Status != "concluida" || !p.ValorPago.Equal(decimal.NewFromInt(10)) {
		t.Fatalf("consulta pix: %+v %v", p, err)
	}
	if err := b.RegistrarWebhook(ctx, "https://x.test/aviso", "chave"); err != nil {
		t.Fatal(err)
	}
	if err := b.RegistrarWebhook(ctx, "https://x.test/aviso", ""); err == nil {
		t.Fatal("sem chave Pix não registra")
	}
	if _, err := b.PDFCobranca(ctx, cod); err == nil {
		t.Fatal("o Sicoob não tem PDF por esta integração")
	}
	// o extrato é o da conta, mês a mês: crédito positivo, débito negativo, só o período pedido
	ext, err := b.Extrato(ctx, time.Date(2026, 11, 28, 0, 0, 0, 0, time.UTC), time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC))
	if err != nil || len(ext.Lancamentos) != 2 || ext.Lancamentos[0].ID != "T1" || !ext.Lancamentos[0].Valor.Equal(decimal.RequireFromString("150.50")) || ext.Lancamentos[0].Tipo != "PIX" ||
		ext.Lancamentos[0].Documento != "11144477735" || !ext.Lancamentos[1].Valor.Equal(decimal.NewFromInt(-20)) {
		t.Fatalf("extrato: %+v %v", ext, err)
	}
	if s.tokens.Load() != 1 {
		t.Fatalf("o token deve ficar em cache: %d pedidos", s.tokens.Load())
	}
}

func TestSicoobLiquidadoSemValorNoHistoricoNaoBaixaEAbertoNaoPaga(t *testing.T) {
	var cap sicoobCapturas
	s := servidorSicoob(t, &cap, []map[string]any{{"tipoHistorico": 6, "dataHistorico": "2026-12-19", "descricaoHistorico": "Liquidação"}}, "Liquidado")
	b, _ := NovoSicoob(credSicoob(s), opSicoob(s))
	c, err := b.ConsultarCobranca(context.Background(), sicoobNosso)
	if err != nil || c.Situacao != CobMarcada || !c.ValorRecebido.IsZero() { // sem o valor pago, nunca baixa pelo nominal
		t.Fatalf("sem valor: %+v %v", c, err)
	}
	s2 := servidorSicoob(t, &cap, nil, "Em Aberto")
	b, _ = NovoSicoob(credSicoob(s2), opSicoob(s2))
	c, err = b.ConsultarCobranca(context.Background(), sicoobNosso)
	if err != nil || c.Situacao != CobAtrasada || !c.ValorRecebido.IsZero() { // vencimento de 2026-12-20 já passou em relação ao relógio do teste
		if c.Situacao != CobAReceber {
			t.Fatalf("aberto: %+v %v", c, err)
		}
	}
}

func TestSicoobErrosVirammErroDeDominioESemSegredoNoTexto(t *testing.T) {
	var cap sicoobCapturas
	s := servidorSicoob(t, &cap, nil, "Em Aberto")
	ctx := context.Background()
	cred := credSicoob(s)
	cred.ClientSecret = "segredo-super-secreto"
	b, _ := NovoSicoob(cred, opSicoob(s))
	// recusa clara (400) traz a mensagem do banco, no formato «mensagens»
	cred2 := cred
	cred2.Convenio = "11111"
	ruim, _ := NovoSicoob(cred2, opSicoob(s))
	_, err := ruim.EmitirCobranca(ctx, CobrancaPedido{SeuNumero: "1", Valor: decimal.NewFromInt(1)})
	if err == nil || !strings.Contains(err.Error(), "numeroCliente inválido") {
		t.Fatalf("recusa: %v", err)
	}
	// credencial errada no token
	cred3 := cred
	cred3.ClientID = "outro"
	ruim, _ = NovoSicoob(cred3, opSicoob(s))
	err = ruim.Testar(ctx)
	if !errors.Is(err, ErrNaoAutorizado) {
		t.Fatalf("credencial errada: %v", err)
	}
	for _, e := range []error{err, func() error { _, e := b.ConsultarCobranca(ctx, "x"); return e }()} {
		if e != nil && (strings.Contains(e.Error(), "segredo-super-secreto") || strings.Contains(e.Error(), "BEGIN")) {
			t.Fatalf("credencial no erro: %v", e)
		}
	}
	// com segredo informado, o token leva Basic
	if err := b.Testar(ctx); err != nil {
		t.Fatal(err)
	}
	if v, _ := cap.basic.Load().(bool); !v {
		t.Fatal("o client_secret informado deve ir em Basic")
	}
}

func TestSicoobExigeClienteModalidadeCooperativaEConta(t *testing.T) {
	s := servidorSicoob(t, new(sicoobCapturas), nil, "Em Aberto")
	for nome, mut := range map[string]func(*Credenciais){
		"cliente vazio": func(c *Credenciais) { c.Convenio = "" }, "cliente letras": func(c *Credenciais) { c.Convenio = "12a" }, "cliente longo": func(c *Credenciais) { c.Convenio = "1234567890" },
		"modalidade": func(c *Credenciais) { c.Carteira = "" }, "modalidade zero": func(c *Credenciais) { c.Carteira = "0" }, "cooperativa": func(c *Credenciais) { c.Agencia = "30" },
		"conta": func(c *Credenciais) { c.Conta = "" }, "conta longa": func(c *Credenciais) { c.Conta = "1234567890123" },
	} {
		c := credSicoob(s)
		mut(&c)
		if _, err := NovoSicoob(c, opSicoob(s)); err == nil {
			t.Fatalf("%s: deveria recusar", nome)
		}
		if _, err := NovoSimuladoDe(BancoSicoob, c); err == nil {
			t.Fatalf("simulado %s: deveria recusar", nome)
		}
		if err := ValidarCredenciais(BancoSicoob, c); err == nil {
			t.Fatalf("ValidarCredenciais %s: deveria recusar", nome)
		}
	}
	if err := ValidarConta(BancoSicoob, "3001", "12345-6", "1"); err != nil {
		t.Fatal(err)
	}
	if err := ValidarConta(BancoSicoob, "30", "12345-6", "1"); err == nil {
		t.Fatal("cooperativa curta")
	}
	if i, ok := InfoDe(BancoSicoob); !ok || !i.GravaConvenio || i.CarteiraPadrao != "1" || !i.ExigeConta || !i.SemSegredo || !i.SemBusca || i.ComVariacao || i.PDF || i.SeuNumeroMax != 15 {
		t.Fatalf("info: %+v", i)
	}
}

func TestSicoobCertificadoInvalidoOuRecusadoPeloBancoAvisaComClareza(t *testing.T) {
	s := servidorSicoob(t, new(sicoobCapturas), nil, "Em Aberto")
	// par certificado/chave que não casa: falha antes de qualquer chamada
	c := credSicoob(s)
	c.ChavePEM = []byte("-----BEGIN PRIVATE KEY-----\nlixo\n-----END PRIVATE KEY-----")
	if _, err := NovoSicoob(c, opSicoob(s)); err == nil || !strings.Contains(err.Error(), "não formam um par válido") {
		t.Fatalf("par inválido: %v", err)
	}
	// o banco rejeita o certificado de cliente (outra autoridade): vira «recusou o certificado», não «banco indisponível»
	outro := novoServidorMTLS(t, http.NewServeMux()) // gera um par de outra CA
	c = credSicoob(s)
	c.CertPEM, c.ChavePEM = outro.cert, outro.chave
	b, err := NovoSicoob(c, opSicoob(s))
	if err != nil {
		t.Fatal(err)
	}
	err = b.Testar(context.Background())
	if !errors.Is(err, ErrNaoAutorizado) || errors.Is(err, ErrIndisponivel) || !strings.Contains(err.Error(), "certificado") {
		t.Fatalf("certificado recusado: %v", err)
	}
}

func TestSicoobSandboxUsaTokenFixoSemPedirToken(t *testing.T) {
	var cap sicoobCapturas
	s := servidorSicoob(t, &cap, nil, "Em Aberto")
	// o sandbox do portal entrega o token: nenhum pedido ao servidor de autenticação
	cred := credSicoob(s)
	cred.Ambiente = Sandbox
	b, err := NovoSicoob(cred, opSicoob(s))
	if err != nil {
		t.Fatal(err)
	}
	if err := b.Testar(context.Background()); err != nil {
		t.Fatal(err)
	}
	if s.tokens.Load() != 0 {
		t.Fatal("o sandbox não pede token")
	}
	// o token público do sandbox vai no cabeçalho (o servidor de teste espera outro, então recusa e prova que o token fixo foi usado)
	if _, err := b.ConsultarCobranca(context.Background(), sicoobNosso); !errors.Is(err, ErrNaoAutorizado) {
		t.Fatalf("token do sandbox: %v", err)
	}
	cred.ClientSecret = sicoobToken1 // «segredo» = token de acesso do portal
	b, _ = NovoSicoob(cred, opSicoob(s))
	if _, err := b.ConsultarCobranca(context.Background(), sicoobNosso); err != nil {
		t.Fatalf("token informado: %v", err)
	}
}

func TestSicoobEscopoNaoHabilitadoTemMensagemClara(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /auth/realms/cooperado/protocol/openid-connect/token", func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, `{"error":"invalid_scope","error_description":"scope inválido"}`, http.StatusBadRequest)
	})
	s := novoServidorMTLS(t, mux)
	cred := credSicoob(s)
	cred.Pix, cred.Extrato = false, false
	b, _ := NovoSicoob(cred, opSicoob(s))
	err := b.Testar(context.Background())
	var eb *ErroBanco
	if !errors.As(err, &eb) || !strings.Contains(eb.Mensagem, "Sicoob não tem o escopo") || !strings.Contains(eb.Mensagem, "boletos_inclusao") || strings.Contains(eb.Mensagem, "cob.write") {
		t.Fatalf("escopo: %v", err)
	}
}

func TestSicoobSituacoesEValorDoHistorico(t *testing.T) {
	for txt, esperado := range map[string]string{"Em Aberto": CobAReceber, "Liquidado": CobRecebida, "Baixado": CobCancelada, "Vencido": CobAtrasada, "Protestado": CobProtesto, "": CobEmitindo} {
		if got := situacaoSicoob(txt); got != esperado {
			t.Fatalf("%q: %s != %s", txt, got, esperado)
		}
	}
	for txt, esperado := range map[string]string{"Liquidação R$ 1.234,56": "1234.56", "pago R$ 150,50, em dinheiro": "150.5", "R$ 10,00": "10", "R$0,99 pago": "0.99"} {
		if got, ok := valorDoHistorico(txt); !ok || !got.Equal(decimal.RequireFromString(esperado)) {
			t.Fatalf("%q: %s %v != %s", txt, got, ok, esperado)
		}
	}
	for _, txt := range []string{"R$ 1.500 pago", "valor R$150.5 pago", "sem valor", "R$ 1500,5", "R$ 12345,00", "R$ 0,00", "US$ 10,00 R$"} {
		if got, ok := valorDoHistorico(txt); ok {
			t.Fatalf("%q não é valor em reais no formato brasileiro, leu %s", txt, got)
		}
	}
}

// alertaRecebido imita o `alert` não exportado da crypto/tls: um uint8 dentro de `*net.OpError{Op: "remote error"}`.
type alertaRecebido uint8

func (a alertaRecebido) Error() string { return tls.AlertError(a).Error() }

// ROB-55: certificadoRecusado passou do texto do erro para o tipo. Para cada alerta TLS possível (0 a 255), o resultado tem de ser o mesmo
// que a lista de textos antiga dava para o texto «remote error: tls: …» daquele alerta; a única diferença é o 43 (unsupported certificate),
// que a lista antiga esquecia e o certificado de cliente não suportado também é recusa do certificado.
func TestCertificadoRecusadoPeloTipoIgualAoTextoAntigo(t *testing.T) {
	antigo := func(err error) bool {
		m := strings.ToLower(err.Error())
		for _, x := range []string{"bad certificate", "certificate required", "unknown certificate", "expired certificate", "revoked certificate", "certificate unknown", "unknown certificate authority"} {
			if strings.Contains(m, x) {
				return true
			}
		}
		return false
	}
	for n := 0; n < 256; n++ {
		err := fmt.Errorf("enviar: %w", &url.Error{Op: "Post", URL: "https://banco", Err: &net.OpError{Op: "remote error", Err: alertaRecebido(n)}})
		quer := antigo(err) || n == 43
		if got := certificadoRecusado(err); got != quer {
			t.Errorf("alerta %d (%v): %v, esperava %v (texto antigo: %v)", n, tls.AlertError(n), got, quer, antigo(err))
		}
	}
}

func TestCertificadoRecusadoNaoConfundeComOutrosErros(t *testing.T) {
	for nome, err := range map[string]error{
		"queda de rede":                  errors.New("dial tcp: connection refused"),
		"recusa de conexão tipada":       &net.OpError{Op: "dial", Net: "tcp", Err: syscall.ECONNREFUSED},
		"só o texto do alerta, sem tipo": errors.New("remote error: tls: bad certificate"),
		"certificado do banco inválido":  &url.Error{Err: &tls.CertificateVerificationError{Err: errors.New("x509: certificate signed by unknown authority")}},
		"alerta que nós enviamos":        &url.Error{Err: tls.AlertError(42)},
		"outro alerta recebido":          &net.OpError{Op: "remote error", Err: alertaRecebido(40)}, // handshake_failure
		"nil":                            nil,
	} {
		if certificadoRecusado(err) {
			t.Errorf("%s não é recusa do certificado de cliente", nome)
		}
	}
}

// Servidor TLS de verdade que exige certificado de cliente: o nucleo traduz o alerta para «não autorizado», não para «indisponível».
func TestNucleoCertificadoRecusadoPeloBancoDeVerdade(t *testing.T) {
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {}))
	srv.TLS = &tls.Config{ClientAuth: tls.RequireAnyClientCert}
	srv.StartTLS()
	defer srv.Close()
	n := &nucleo{http: &http.Client{Timeout: 5 * time.Second, Transport: &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}}}}
	req, _ := http.NewRequest(http.MethodGet, srv.URL, nil)
	_, _, _, err := n.enviar(req)
	if !errors.Is(err, ErrNaoAutorizado) {
		t.Fatalf("esperava ErrNaoAutorizado, veio %v", err)
	}
}

// FIX-01: o Extrato recebe datas civis (meia-noite UTC, como financeiro.hoje() entrega depois de converter para Brasília) e abre os meses
// pelo dia civil. Em 30/11 às 22h30 de Brasília (01/12 01:30 UTC) o «hoje» é 30/11: não pode pedir dezembro nem pular novembro.
func TestSicoobExtratoAbreOsMesesPeloDiaCivil(t *testing.T) {
	brasilia, err := time.LoadLocation("America/Sao_Paulo")
	if err != nil {
		t.Fatal(err)
	}
	dia := func(i time.Time) time.Time { // o que financeiro.hoje() faz
		n := i.In(brasilia)
		return time.Date(n.Year(), n.Month(), n.Day(), 0, 0, 0, 0, time.UTC)
	}
	casos := []struct {
		nome    string
		de, ate time.Time
		meses   []string
	}{
		{"30/11 22h30 em Brasília (já 01/12 em UTC)", dia(time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)), dia(time.Date(2026, 12, 1, 1, 30, 0, 0, time.UTC)), []string{"11/2026"}},
		{"virada do ano 31/12 23h59 em Brasília", dia(time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)), dia(time.Date(2027, 1, 1, 2, 59, 0, 0, time.UTC)), []string{"12/2026"}},
		{"01/01 00h01 em Brasília", dia(time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)), dia(time.Date(2027, 1, 1, 3, 1, 0, 0, time.UTC)), []string{"12/2026", "1/2027"}},
		{"intervalo com mês de 31 dias dentro", time.Date(2026, 1, 31, 0, 0, 0, 0, time.UTC), time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC), []string{"1/2026", "2/2026", "3/2026"}},
		{"fevereiro bissexto", time.Date(2028, 2, 29, 0, 0, 0, 0, time.UTC), time.Date(2028, 3, 1, 0, 0, 0, 0, time.UTC), []string{"2/2028", "3/2028"}},
	}
	for _, c := range casos {
		var cap sicoobCapturas
		s := servidorSicoob(t, &cap, nil, "Em Aberto")
		b, err := NovoSicoob(credSicoob(s), opSicoob(s))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := b.Extrato(context.Background(), c.de, c.ate); err != nil {
			t.Fatalf("%s: %v", c.nome, err)
		}
		if got := strings.Join(cap.meses, ","); got != strings.Join(c.meses, ",") {
			t.Errorf("%s: meses pedidos %s, esperado %s", c.nome, got, strings.Join(c.meses, ","))
		}
	}
}
