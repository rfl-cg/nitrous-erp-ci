package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/br"
	pt "nitrous/api/internal/platform/texto"
)

// Cliente do C6 Bank (F-21): Boleto («bank_slips», com Pix QR), Pix (padrão Bacen) e OAuth2 client_credentials com o certificado da
// integração. Documentação oficial: https://developers.c6bank.com.br/apis/bankslip (boleto) e https://developers.c6bank.com.br/pix-api
// (Pix). O portal bloqueia leitura automática (HTTP 403): os caminhos e campos vieram de integrações públicas de terceiros (ACBr,
// projetoacbr.com.br, só como conferência dos nomes; nenhum código foi copiado) e de memória. TUDO marcado «confirmar» precisa ser
// conferido no sandbox do C6 antes de qualquer uso real (veja docs/modulos/banco-inter-api.md §6 e PENDENCIAS.md).
//
// Particularidades: external_reference_id aceita só 10 caracteres alfanuméricos (o Nitrous manda os 10 últimos dígitos do seuNumero); o
// boleto só sai pela API junto com o QR Pix (o C6 cobra a emissão conforme o plano); sem webhook de boleto, a consulta periódica baixa;
// sem PDF nem extrato da conta por API (o «extrato» são os Pix recebidos).

const (
	c6Prod    = "https://baas-api.c6bank.info"
	c6Sandbox = "https://baas-api-sandbox.c6bank.info"
	c6Slips   = "/v1/bank_slips"
	c6Auth    = "/v1/auth"
	c6Pix     = "/v2/pix"
)

func init() {
	Registrar(BancoC6, func(c Credenciais, o Opcoes) (Banco, error) { return NovoC6(c, o) })
	RegistrarInfo(Info{Codigo: BancoC6, Nome: "C6 Bank", SeuNumeroMax: 10, PDF: false, ExtratoPix: true, SemBusca: true})
}

type c6 struct{ *nucleo }

// NovoC6 monta o cliente (certificado e chave carregados aqui).
func NovoC6(c Credenciais, o Opcoes) (Banco, error) {
	base := c6Prod
	if c.Ambiente == Sandbox {
		base = c6Sandbox
	}
	n, err := novoNucleo(c, o, base)
	if err != nil {
		return nil, err
	}
	b := &c6{n}
	n.pedirToken = b.pedirToken
	n.cabecalhos = func(req *http.Request) { req.Header.Set("partner-software-name", "Nitrous ERP") }
	return b, nil
}

func (b *c6) Codigo() string { return BancoC6 }

// pedirToken: POST /v1/auth com o client_id e o client_secret só no formulário (a documentação de boleto o mostra assim; a de Pix usa
// Basic: confirmar no sandbox qual vale e trocar se for o caso).
func (b *c6) pedirToken(ctx context.Context) (*http.Request, error) {
	form := url.Values{"grant_type": {"client_credentials"}, "client_id": {b.cred.ClientID}, "client_secret": {b.cred.ClientSecret}}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, b.alvo(b.base)+c6Auth, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	return req, nil
}

func (b *c6) EmitirCobranca(ctx context.Context, p CobrancaPedido) (string, error) {
	seu := SeuNumeroDoBanco(BancoC6, p.SeuNumero)
	pagador := map[string]any{"name": pt.LimitarAparando(p.Pagador.Nome, 33), "tax_id": p.Pagador.Documento,
		"address": map[string]any{"street": pt.LimitarAparando(p.Pagador.Endereco, 40), "number": numeroDoEndereco(p.Pagador.Endereco), "complement": "",
			"city": pt.LimitarAparando(p.Pagador.Cidade, 40), "state": strings.ToUpper(p.Pagador.UF), "zip_code": br.Digits(p.Pagador.CEP)}}
	corpo := map[string]any{"external_reference_id": seu, "amount": dinheiro(p.Valor), "due_date": p.Vencimento.Format("2006-01-02"), "payer": pagador}
	var instr []string
	for _, m := range p.Mensagens {
		if m = strings.TrimSpace(m); m != "" && len(instr) < 4 {
			instr = append(instr, pt.LimitarAparando(m, 80))
		}
	}
	if len(instr) > 0 {
		corpo["instructions"] = instr
	}
	if p.MultaPct.IsPositive() {
		corpo["fine"] = map[string]any{"type": "P", "value": dinheiro(p.MultaPct), "dead_line": 1}
	}
	if p.MoraMensalPc.IsPositive() { // tipo «P»: percentual ao mês; a API divide por 30 para o valor diário (confirmar)
		corpo["interest"] = map[string]any{"type": "P", "value": dinheiro(p.MoraMensalPc), "dead_line": 1}
	}
	r, _, err := b.chamar(ctx, http.MethodPost, c6Slips+"/", nil, corpo)
	if err != nil {
		return "", err
	}
	var out struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(r, &out); err != nil || out.ID == "" {
		return "", &ErroBanco{Status: 200, Mensagem: "resposta de emissão inválida"}
	}
	return out.ID, nil
}

// c6Boleto é a resposta de emissão e de consulta (GET /v1/bank_slips/{id}).
type c6Boleto struct {
	ID       string      `json:"id"`
	Ref      string      `json:"external_reference_id"`
	Status   string      `json:"status"`
	Nosso    string      `json:"our_number"`
	Barras   string      `json:"bar_code"`
	Linha    string      `json:"digitable_line"`
	Venc     string      `json:"due_date"`
	Valor    json.Number `json:"amount"`
	Pagament []struct {
		Data  string      `json:"date"`
		Valor json.Number `json:"amount"`
	} `json:"payments"`
	Pix struct {
		TxID string `json:"txid"`
		EMV  string `json:"emv"`
	} `json:"pix"` // confirmar o nome e a forma do QR Pix na resposta
}

// situacaoC6 traduz o status (confirmar a lista no sandbox).
func situacaoC6(s string) string {
	s = strings.ToUpper(s)
	switch {
	case textoPago(s, "paid", "pago", "liquid"):
		return CobRecebida
	case strings.Contains(s, "CANCEL"):
		return CobCancelada
	case strings.Contains(s, "EXPIR"):
		return CobExpirada
	case strings.Contains(s, "OVERDUE"), textoVencido(s), strings.Contains(s, "ATRAS"):
		return CobAtrasada
	case strings.Contains(s, "REJECT"), strings.Contains(s, "FAIL"):
		return CobFalha
	case strings.Contains(s, "PROCESS"), strings.Contains(s, "PENDING"), s == "":
		return CobEmitindo
	}
	return CobAReceber // OPEN, EMABERTO...
}

func (b *c6) ConsultarCobranca(ctx context.Context, codigo string) (Cobranca, error) {
	r, _, err := b.chamar(ctx, http.MethodGet, c6Slips+"/"+url.PathEscape(codigo), nil, nil)
	if err != nil {
		return Cobranca{}, err
	}
	var x c6Boleto
	if err := json.Unmarshal(r, &x); err != nil {
		return Cobranca{}, &ErroBanco{Status: 200, Mensagem: "resposta da consulta inválida"}
	}
	out := Cobranca{Codigo: codigo, SeuNumero: x.Ref, SituacaoBanco: x.Status, Situacao: situacaoC6(x.Status), NossoNumero: x.Nosso, CodigoBarras: br.Digits(x.Barras),
		LinhaDigitavel: br.Digits(x.Linha), TxID: x.Pix.TxID, PixCopiaECola: x.Pix.EMV, ValorNominal: dec(x.Valor), Vencimento: data10(x.Venc), OrigemRecebimento: "BOLETO"}
	for _, p := range x.Pagament {
		out.ValorRecebido = out.ValorRecebido.Add(dec(p.Valor))
		if d := data10(p.Data); !d.IsZero() {
			out.RecebidoEm = d
		}
	}
	if out.ValorRecebido.IsPositive() && out.Situacao != CobCancelada {
		out.Situacao = CobRecebida
	}
	if out.Situacao == CobRecebida && out.RecebidoEm.IsZero() {
		out.RecebidoEm = time.Now().In(brasilia)
	}
	return out, nil
}

// BuscarCobranca: o C6 não documenta a busca por external_reference_id (confirmar); sem ela a emissão sem resposta fica «pendente» até a
// janela de 15 minutos, quando o Nitrous a dá como não registrada.
func (b *c6) BuscarCobranca(context.Context, string, time.Time, time.Time) (string, error) {
	return "", nil
}

// CancelarCobranca: PUT /v1/bank_slips/{id}/cancel (sem corpo).
func (b *c6) CancelarCobranca(ctx context.Context, codigo, _ string) error {
	_, _, err := b.chamar(ctx, http.MethodPut, c6Slips+"/"+url.PathEscape(codigo)+"/cancel", nil, nil)
	return err
}

func (b *c6) PDFCobranca(context.Context, string) ([]byte, error) {
	return nil, &ErroBanco{Status: 422, Mensagem: "o C6 não oferece o PDF do boleto pela API; use a linha digitável ou o Pix copia e cola"}
}

func (b *c6) CriarPix(ctx context.Context, p PixPedido) (Pix, error) {
	return b.pixCriar(ctx, b.base, c6Pix, p)
}

func (b *c6) ConsultarPix(ctx context.Context, txid string) (Pix, error) {
	return b.pixConsultar(ctx, b.base, c6Pix, txid)
}

// Extrato: o C6 não oferece o extrato da conta por esta API (confirmar); entram os Pix recebidos (e devolvidos) no período.
func (b *c6) Extrato(ctx context.Context, de, ate time.Time) (Extrato, error) {
	return b.pixRecebidos(ctx, b.base, c6Pix, de, ate)
}

// RegistrarWebhook registra o aviso só do Pix; o boleto é conferido pela consulta periódica (confirmar se o C6 tem aviso de boleto).
func (b *c6) RegistrarWebhook(ctx context.Context, webhookURL, chavePix string) error {
	if !b.cred.Pix {
		return nil
	}
	if chavePix == "" {
		return &ErroBanco{Status: 422, Mensagem: "cadastre a chave Pix na conta bancária para registrar o aviso de Pix"}
	}
	return b.pixWebhook(ctx, b.base, c6Pix, chavePix, webhookURL)
}

func (b *c6) ConsultarWebhook(context.Context) (string, error) { return "", nil }

// dinheiro vira número JSON exato com 2 casas (sem o erro de ponto flutuante nem aspas).
func dinheiro(d decimal.Decimal) json.Number { return json.Number(d.Round(2).StringFixed(2)) }

// numeroDoEndereco pega o número do fim do endereço («Rua das Flores, 123» → 123); 0 se não houver.
func numeroDoEndereco(e string) int {
	e = strings.TrimSpace(e)
	i := len(e)
	for i > 0 && e[i-1] >= '0' && e[i-1] <= '9' {
		i--
	}
	n, _ := strconv.Atoi(e[i:])
	return n
}
