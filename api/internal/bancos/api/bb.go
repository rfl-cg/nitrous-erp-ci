package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"nitrous/api/internal/platform/br"
	pt "nitrous/api/internal/platform/texto"
	"strconv"
	"strings"
	"time"

	"github.com/shopspring/decimal"
)

// Cliente do Banco do Brasil (CON-02): API Cobrança v2 (boleto registrado, com Pix no mesmo título), API Pix (padrão Bacen) e OAuth2
// client_credentials. Documentação oficial: https://apoio.developers.bb.com.br (referência «Cobrança» e «Pix»; portal
// https://developers.bb.com.br). O portal é uma aplicação dinâmica que bloqueia leitura automática (HTTP 403): os caminhos e campos
// vieram da lista de operações da especificação pública (https://jentic.com/apis/bb.com.br/main: POST /boletos, GET /boletos/{id},
// POST /boletos/{id}/baixar, gerar/cancelar/consultar Pix) e de integrações públicas de terceiros (ACBr, projetoacbr.com.br, só como
// conferência dos nomes; nenhum código foi copiado). TUDO marcado «confirmar» precisa ser conferido no sandbox do BB antes de qualquer uso
// real (veja docs/modulos/banco-inter-api.md §6 e PENDENCIAS.md).
//
// Particularidades:
//   - toda chamada leva a chave de aplicação do desenvolvedor (gw-dev-app-key, na query) e o token OAuth2 (Basic client_id:secret);
//   - o título é identificado pelo «nosso número» de 20 dígitos: «000» + convênio (7) + sequência (10). O Nitrous o monta com os 10
//     últimos dígitos do seuNumero, então o código é conhecido antes da emissão e a busca de uma emissão sem resposta é uma consulta;
//   - convênio, carteira e variação da carteira vêm da conexão (a tela de contas bancárias);
//   - o Pix usa o servidor da API Pix do BB com mTLS em produção; sem aviso de boleto, o pagamento chega pela consulta periódica;
//   - não há PDF nem extrato da conta por API: o «extrato» são os Pix recebidos.

const (
	bbOAuthProd    = "https://oauth.bb.com.br"
	bbOAuthSandbox = "https://oauth.sandbox.bb.com.br"
	bbOAuthCaminho = "/oauth/token"
	bbCobProd      = "https://api.bb.com.br"
	bbCobSandbox   = "https://api.sandbox.bb.com.br"
	bbCobPrefixo   = "/cobrancas/v2"
	bbPixProd      = "https://api.pix.bb.com.br"
	bbPixSandbox   = "https://api.hm.bb.com.br"
	bbPixPrefixo   = "/pix/v2"

	bbEscopoCobranca = "cobrancas.boletos-info cobrancas.boletos-requisicao"
	bbEscopoPix      = "cob.read cob.write pix.read pix.write" // webhook.* só depois de confirmado no sandbox
)

func init() {
	Registrar(BancoBB, func(c Credenciais, o Opcoes) (Banco, error) { return NovoBB(c, o) })
	RegistrarInfo(Info{Codigo: BancoBB, Nome: "Banco do Brasil", SeuNumeroMax: 10, GravaConvenio: true, ComVariacao: true, SoCobrancaInicial: true, Validar: validarBB, PDF: false, ExtratoPix: true})
}

type bb struct {
	*nucleo
	sandbox bool
}

// NovoBB monta o cliente. Convênio, variação, carteira e a chave de aplicação são obrigatórios.
func NovoBB(c Credenciais, o Opcoes) (Banco, error) {
	if err := validarBB(c); err != nil {
		return nil, err
	}
	n, err := novoNucleo(c, o, bbCobProd)
	if err != nil {
		return nil, err
	}
	b := &bb{nucleo: n, sandbox: c.Ambiente == Sandbox}
	if o.PixURL != "" {
		n.destinos = map[string]string{bbPixProd: o.PixURL, bbPixSandbox: o.PixURL}
	}
	n.traduzirToken = traduzirEscopoRecusado("BB", b.escopos)
	if b.sandbox {
		n.base = bbCobSandbox
	}
	n.pedirToken = b.pedirToken
	n.cabecalhos = func(req *http.Request) {
		q := req.URL.Query()
		q.Set("gw-dev-app-key", c.AppKey)
		req.URL.RawQuery = q.Encode()
	}
	return b, nil
}

func validarBB(c Credenciais) error {
	switch {
	case !br.DigitosExatos(c.Convenio, 7):
		return fmt.Errorf("informe o convênio de cobrança do Banco do Brasil (7 dígitos)")
	case !br.SoDigitos(c.Carteira) || len(c.Carteira) > 3:
		return fmt.Errorf("informe a carteira de cobrança do Banco do Brasil (até 3 dígitos, por exemplo 17)")
	case !br.SoDigitos(c.Variacao) || len(c.Variacao) > 3:
		return fmt.Errorf("informe a variação da carteira do Banco do Brasil (até 3 dígitos, por exemplo 35)")
	case strings.TrimSpace(c.AppKey) == "":
		return fmt.Errorf("informe a chave de aplicação do desenvolvedor do Banco do Brasil (gw-dev-app-key)")
	}
	return nil
}

// ValidarCredenciais confere o que o banco exige da conexão além do par certificado e chave (Itaú: agência, conta e carteira; Banco do
// Brasil: convênio, carteira, variação e chave de aplicação; Sicoob: número do cliente, modalidade, cooperativa e conta). Nada a conferir para os demais.
func ValidarCredenciais(codigo string, c Credenciais) error {
	if i, ok := InfoDe(codigo); ok && i.Validar != nil {
		return i.Validar(c)
	}
	return ValidarConta(codigo, c.Agencia, c.Conta, c.Carteira)
}

func (b *bb) Codigo() string { return BancoBB }

func (b *bb) escopos() string {
	var e []string
	if b.cred.Cobranca {
		e = append(e, bbEscopoCobranca)
	}
	if b.cred.Pix || b.cred.Extrato {
		e = append(e, bbEscopoPix)
	}
	if len(e) == 0 {
		e = []string{bbEscopoCobranca, bbEscopoPix}
	}
	return strings.Join(e, " ")
}

// pedirToken: POST form (grant_type e scope) com Basic client_id:client_secret.
func (b *bb) pedirToken(ctx context.Context) (*http.Request, error) {
	base := bbOAuthProd
	if b.sandbox {
		base = bbOAuthSandbox
	}
	form := url.Values{"grant_type": {"client_credentials"}, "scope": {b.escopos()}}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, b.alvo(base)+bbOAuthCaminho, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	req.SetBasicAuth(b.cred.ClientID, b.cred.ClientSecret)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	return req, nil
}

func (b *bb) pixBase() string {
	if b.sandbox {
		return bbPixSandbox
	}
	return bbPixProd
}

// bbNossoNumero monta o identificador de 20 dígitos do título: «000» + convênio + os 10 últimos dígitos do seuNumero.
func (b *bb) bbNossoNumero(seuNumero string) string {
	seu := br.Digits(SeuNumeroDoBanco(BancoBB, seuNumero))
	return "000" + b.cred.Convenio + padEsq(seu, 10)
}

func dataBB(t time.Time) string { return t.Format("02.01.2006") }

func lerDataBB(s string) time.Time {
	s = strings.TrimSpace(s)
	if t, err := time.Parse("02.01.2006", s); err == nil {
		return t
	}
	return data10(s)
}

func (b *bb) EmitirCobranca(ctx context.Context, p CobrancaPedido) (string, error) {
	doc := br.Digits(p.Pagador.Documento)
	tipo := 1
	if len(doc) == 14 {
		tipo = 2
	}
	docN, _ := strconv.ParseInt(doc, 10, 64)
	cepN, _ := strconv.ParseInt(br.Digits(p.Pagador.CEP), 10, 64)
	conv, _ := strconv.ParseInt(b.cred.Convenio, 10, 64)
	cart, _ := strconv.Atoi(b.cred.Carteira)
	vari, _ := strconv.Atoi(b.cred.Variacao)
	emissao := p.Emissao
	if emissao.IsZero() {
		emissao = time.Now().In(brasilia)
	}
	corpo := map[string]any{
		"numeroConvenio": conv, "numeroCarteira": cart, "numeroVariacaoCarteira": vari, "codigoModalidade": 1,
		"dataEmissao": dataBB(emissao), "dataVencimento": dataBB(p.Vencimento), "valorOriginal": dinheiro(p.Valor),
		"codigoAceite": "N", "codigoTipoTitulo": 2, "indicadorPermissaoRecebimentoParcial": "N",
		"numeroTituloBeneficiario": SeuNumeroDoBanco(BancoBB, p.SeuNumero), "numeroTituloCliente": b.bbNossoNumero(p.SeuNumero),
		"pagador": map[string]any{"tipoInscricao": tipo, "numeroInscricao": docN, "nome": pt.LimitarAparando(p.Pagador.Nome, 60), "endereco": pt.LimitarAparando(p.Pagador.Endereco, 60),
			"cep": cepN, "cidade": pt.LimitarAparando(p.Pagador.Cidade, 30), "bairro": pt.LimitarAparando(p.Pagador.Bairro, 30), "uf": strings.ToUpper(pt.LimitarAparando(p.Pagador.UF, 2))},
	}
	if b.cred.Pix {
		corpo["indicadorPix"] = "S" // boleto híbrido: o mesmo título traz o QR Pix (confirmar: exige Pix habilitado no convênio)
	}
	if p.MultaPct.IsPositive() { // tipo 2 = percentual
		corpo["multa"] = map[string]any{"tipo": 2, "data": dataBB(p.Vencimento.AddDate(0, 0, 1)), "porcentagem": dinheiro(p.MultaPct)}
	}
	if p.MoraMensalPc.IsPositive() { // tipo 2 = percentual ao mês
		corpo["jurosMora"] = map[string]any{"tipo": 2, "porcentagem": dinheiro(p.MoraMensalPc)}
	}
	var msgs []string
	for _, m := range p.Mensagens {
		if m = strings.TrimSpace(m); m != "" {
			msgs = append(msgs, m)
		}
	}
	if len(msgs) > 0 {
		corpo["mensagemBloquetoOcorrencia"] = pt.LimitarAparando(strings.Join(msgs, " "), 165)
	}
	r, _, err := b.chamarEm(ctx, b.base, http.MethodPost, bbCobPrefixo+"/boletos", nil, corpo)
	if err != nil {
		return "", err
	}
	var out struct {
		Numero string `json:"numero"`
	}
	if err := json.Unmarshal(r, &out); err != nil || out.Numero == "" {
		return "", &ErroBanco{Status: 200, Mensagem: "resposta de emissão inválida"}
	}
	return out.Numero, nil
}

// situacaoBB traduz codigoEstadoTituloCobranca (confirmar a lista no sandbox).
func situacaoBB(cod int) string {
	switch cod {
	case 6, 11, 12: // liquidado (também protestado/pgcrtrio)
		return CobRecebida
	case 7, 10: // baixado
		return CobCancelada
	case 5, 9, 13: // protestado
		return CobProtesto
	case 0:
		return CobEmitindo
	}
	return CobAReceber // 1 normal, 2/3/4/8 em cartório
}

func (b *bb) ConsultarCobranca(ctx context.Context, codigo string) (Cobranca, error) {
	q := url.Values{"numeroConvenio": {b.cred.Convenio}}
	r, _, err := b.chamarEm(ctx, b.base, http.MethodGet, bbCobPrefixo+"/boletos/"+url.PathEscape(codigo), q, nil)
	if err != nil {
		return Cobranca{}, err
	}
	var x struct {
		Estado    json.Number `json:"codigoEstadoTituloCobranca"`
		Venc      string      `json:"dataVencimentoTituloCobranca"`
		Valor     json.Number `json:"valorOriginalTituloCobranca"`
		Pago      json.Number `json:"valorPagoSacadoTituloCobranca"`
		PagoAlt   json.Number `json:"valorPagoSacado"`
		DataPag   string      `json:"dataRecebimentoTitulo"`
		DataCred  string      `json:"dataCreditoLiquidacao"`
		Linha     string      `json:"codigoLinhaDigitavel"`
		Barras    string      `json:"textoCodigoBarrasTituloCobranca"`
		SeuNumero string      `json:"numeroTituloBeneficiario"`
		QR        struct {
			TxID string `json:"txId"`
			EMV  string `json:"emv"`
		} `json:"qrCode"`
	}
	if err := json.Unmarshal(r, &x); err != nil {
		return Cobranca{}, &ErroBanco{Status: 200, Mensagem: "resposta da consulta inválida"}
	}
	est, _ := strconv.Atoi(x.Estado.String())
	out := Cobranca{Codigo: codigo, SeuNumero: x.SeuNumero, NossoNumero: codigo, SituacaoBanco: x.Estado.String(), Situacao: situacaoBB(est), CodigoBarras: br.Digits(x.Barras),
		LinhaDigitavel: br.Digits(x.Linha), TxID: x.QR.TxID, PixCopiaECola: x.QR.EMV, ValorNominal: dec(x.Valor), Vencimento: lerDataBB(x.Venc), OrigemRecebimento: "BOLETO"}
	out.ValorRecebido = dec(x.Pago)
	if !out.ValorRecebido.IsPositive() {
		out.ValorRecebido = dec(x.PagoAlt)
	}
	out.RecebidoEm = lerDataBB(pt.Primeiro(x.DataPag, x.DataCred))
	if out.Situacao == CobRecebida && out.RecebidoEm.IsZero() {
		out.RecebidoEm = time.Now().In(brasilia)
	}
	if out.Situacao == CobAReceber && !out.Vencimento.IsZero() && out.Vencimento.Before(time.Now().In(brasilia).Truncate(24*time.Hour)) {
		out.Situacao = CobAtrasada
	}
	if out.Situacao != CobRecebida {
		out.ValorRecebido = decimal.Zero
	}
	return out, nil
}

// BuscarCobranca: o código do título é conhecido antes da emissão (convênio + seuNumero), então basta consultá-lo; 404 = não registrado.
func (b *bb) BuscarCobranca(ctx context.Context, seuNumero string, _, _ time.Time) (string, error) {
	cod := b.bbNossoNumero(seuNumero)
	if _, err := b.ConsultarCobranca(ctx, cod); err != nil {
		if tituloInexistente(err) {
			return "", nil
		}
		return "", err
	}
	return cod, nil
}

// CancelarCobranca: POST /boletos/{id}/baixar com o convênio (baixa por solicitação do beneficiário).
func (b *bb) CancelarCobranca(ctx context.Context, codigo, _ string) error {
	conv, _ := strconv.ParseInt(b.cred.Convenio, 10, 64)
	_, _, err := b.chamarEm(ctx, b.base, http.MethodPost, bbCobPrefixo+"/boletos/"+url.PathEscape(codigo)+"/baixar", nil, map[string]any{"numeroConvenio": conv})
	return err
}

func (b *bb) PDFCobranca(context.Context, string) ([]byte, error) {
	return nil, &ErroBanco{Status: 422, Mensagem: "o Banco do Brasil não oferece o PDF do boleto pela API; use a linha digitável ou o Pix copia e cola"}
}

func (b *bb) CriarPix(ctx context.Context, p PixPedido) (Pix, error) {
	return b.pixCriar(ctx, b.pixBase(), bbPixPrefixo, p)
}

func (b *bb) ConsultarPix(ctx context.Context, txid string) (Pix, error) {
	return b.pixConsultar(ctx, b.pixBase(), bbPixPrefixo, txid)
}

// Extrato: sem extrato da conta por esta API; entram os Pix recebidos (e devolvidos) no período.
func (b *bb) Extrato(ctx context.Context, de, ate time.Time) (Extrato, error) {
	return b.pixRecebidos(ctx, b.pixBase(), bbPixPrefixo, de, ate)
}

// RegistrarWebhook registra o aviso só do Pix; o boleto é conferido pela consulta periódica (confirmar se o BB tem aviso de boleto).
func (b *bb) RegistrarWebhook(ctx context.Context, webhookURL, chavePix string) error {
	if !b.cred.Pix {
		return nil
	}
	if chavePix == "" {
		return &ErroBanco{Status: 422, Mensagem: "cadastre a chave Pix na conta bancária para registrar o aviso de Pix"}
	}
	return b.pixWebhook(ctx, b.pixBase(), bbPixPrefixo, chavePix, webhookURL)
}

func (b *bb) ConsultarWebhook(context.Context) (string, error) { return "", nil }
