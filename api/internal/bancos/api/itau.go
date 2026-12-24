package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/br"
	pt "nitrous/api/internal/platform/texto"
)

// Cliente do Itaú (F-21): Cobrança «boleto com Pix» (bolecode) da API Cash Management, Pix Recebimentos (padrão Bacen) e OAuth2
// client_credentials com mTLS (certificado da integração, .crt e .key). Documentação oficial: https://devportal.itau.com.br (produtos
// «Cash Management / Cobrança de boletos» e «Pix Recebimentos»). A página é uma aplicação dinâmica e exige login: nesta construção ela
// não pôde ser lida. Os caminhos e campos abaixo vieram de integrações públicas de terceiros (ACBr, projetoacbr.com.br, só como
// conferência dos nomes; nenhum código foi copiado) e de memória. TUDO marcado «confirmar» precisa ser conferido no sandbox do Itaú
// antes de qualquer uso real (veja docs/modulos/banco-inter-api.md §6 e PENDENCIAS.md).
//
// Particularidades que a base não tinha:
//   - o código da cobrança é composto: id_beneficiario (agência 4 + conta 7 + dígito 1) + carteira (3) + nosso número (8), exatamente como
//     o Itaú monta os caminhos de consulta e baixa;
//   - o nosso número é nosso: os 8 últimos dígitos do seuNumero (que o Itaú chama de texto_seu_numero e aceita com 10 caracteres);
//   - boleto não tem webhook: o pagamento chega pela consulta periódica (a rotina de 10 minutos); o aviso existe só para o Pix;
//   - não há PDF nem extrato da conta por API: o «extrato» são os Pix recebidos.

const (
	itauTokenProd     = "https://sts.itau.com.br"
	itauTokenCaminho  = "/api/oauth/token"
	itauTokenSandbox  = "https://devportal.itau.com.br"
	itauTokenSbCamin  = "/api/jwt"
	itauBolecodeProd  = "https://secure.api.itau/pix_recebimentos_conciliacoes/v2"
	itauBolecodeSb    = "https://sandbox.devportal.itau.com.br/itau-ep9-gtw-pix-recebimentos-conciliacoes-v2-ext/v2"
	itauCashProd      = "https://api.itau.com.br/cash_management/v2"
	itauCashSb        = "https://sandbox.devportal.itau.com.br/itau-ep9-gtw-cash-management-ext-v2/v2"
	itauConsultaProd  = "https://secure.api.cloud.itau.com.br/boletoscash/v2"
	itauPixProd       = "https://secure.api.itau"
	itauPixPrefixo    = "/pix_recebimentos/v2"
	itauPixSandbox    = "https://devportal.itau.com.br/sandboxapi"
	itauPixPrefixoSb  = "/pix_recebimentos_ext_v2/v2"
	itauTamNossoNum   = 8
	itauTamCarteira   = 3
	itauTamBeneficiar = 12
)

func init() {
	Registrar(BancoItau, func(c Credenciais, o Opcoes) (Banco, error) { return NovoItau(c, o) })
	RegistrarInfo(Info{Codigo: BancoItau, Nome: "Itaú", SeuNumeroMax: 10, ExigeConta: true, ValidarDaConta: validarContaItau, PDF: false, ExtratoPix: true})
}

type itau struct {
	*nucleo
	sandbox   bool
	idBenef   string // agência + conta + dígito
	carteira  string // 3 dígitos
	cashURL   string
	bolecode  string
	consulta  string
	pixURL    string
	pixPrefix string
}

// NovoItau monta o cliente. Agência, conta (com dígito) e carteira são obrigatórios: o Itaú identifica o beneficiário por eles.
func NovoItau(c Credenciais, o Opcoes) (Banco, error) {
	ben, err := itauBeneficiario(c.Agencia, c.Conta)
	if err != nil {
		return nil, err
	}
	cart := br.Digits(c.Carteira)
	if cart == "" || len(cart) > itauTamCarteira {
		return nil, fmt.Errorf("informe a carteira de cobrança do Itaú (até 3 dígitos, por exemplo 109)")
	}
	n, err := novoNucleo(c, o, itauCashProd)
	if err != nil {
		return nil, err
	}
	t := &itau{nucleo: n, sandbox: c.Ambiente == Sandbox, idBenef: ben, carteira: padEsq(cart, itauTamCarteira),
		cashURL: itauCashProd, bolecode: itauBolecodeProd, consulta: itauConsultaProd, pixURL: itauPixProd, pixPrefix: itauPixPrefixo}
	if t.sandbox {
		t.cashURL, t.bolecode, t.consulta, t.pixURL, t.pixPrefix = itauCashSb, itauBolecodeSb, itauCashSb, itauPixSandbox, itauPixPrefixoSb
	}
	n.base = t.cashURL
	n.pedirToken = t.pedirToken
	n.cabecalhos = func(req *http.Request) {
		req.Header.Set("x-itau-apikey", c.ClientID)
		req.Header.Set("x-itau-correlationID", uuid.NewString())
	}
	return t, nil
}

func (t *itau) Codigo() string { return BancoItau }

// pedirToken: POST form (grant_type, client_id, client_secret) no STS do Itaú, com o certificado da integração (mTLS). Confirmar: no
// sandbox o endereço é outro (devportal.itau.com.br/api/jwt) e o corpo pode pedir o cabeçalho x-sandbox-token.
func (t *itau) pedirToken(ctx context.Context) (*http.Request, error) {
	base, caminho := itauTokenProd, itauTokenCaminho
	if t.sandbox {
		base, caminho = itauTokenSandbox, itauTokenSbCamin
	}
	form := url.Values{"grant_type": {"client_credentials"}, "client_id": {t.cred.ClientID}, "client_secret": {t.cred.ClientSecret}}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, t.alvo(base)+caminho, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	return req, nil
}

// itauBeneficiario monta o id_beneficiario: agência (4) + conta (7) + dígito (1). A conta vem como «1234567-8» ou «12345678».
func itauBeneficiario(agencia, conta string) (string, error) {
	ag := br.Digits(agencia)
	if i := strings.IndexAny(ag, "-"); i >= 0 {
		ag = ag[:i]
	}
	num, dv := conta, ""
	if i := strings.LastIndexAny(conta, "-/"); i >= 0 {
		num, dv = conta[:i], conta[i+1:]
	}
	num, dv = br.Digits(num), strings.TrimSpace(dv)
	if dv == "" && len(num) == 8 { // «12345678» sem hífen: o último dígito é o verificador
		num, dv = num[:7], num[7:]
	}
	if ag == "" || len(ag) > 4 || num == "" || len(num) > 7 || len(dv) != 1 {
		return "", fmt.Errorf("informe a agência (4 dígitos) e a conta com o dígito (por exemplo 12345-6) do Itaú")
	}
	return padEsq(ag, 4) + padEsq(num, 7) + dv, nil
}

func padEsq(s string, n int) string {
	if len(s) >= n {
		return s
	}
	return strings.Repeat("0", n-len(s)) + s
}

// zeros formata um inteiro com zeros à esquerda (o Itaú manda valores como texto de largura fixa: 17 posições para dinheiro em
// centavos, 12 para percentual com 5 casas).
func zeros(d decimal.Decimal, escala int32, largura int) string {
	return padEsq(d.Shift(escala).Round(0).String(), largura)
}

// nossoNumero deriva o nosso número (8 dígitos) do seuNumero: os últimos 8 dígitos. Determinístico: dá para achar o título sem o código.
func (t *itau) nossoNumero(seu string) string {
	d := br.Digits(seu)
	if len(d) > itauTamNossoNum {
		d = d[len(d)-itauTamNossoNum:]
	}
	return padEsq(d, itauTamNossoNum)
}

func (t *itau) codigoDe(nosso string) string { return t.idBenef + t.carteira + nosso }

// partirCodigo separa o código composto; confere o beneficiário e a carteira desta conexão (código de outra conta não passa).
func (t *itau) partirCodigo(codigo string) (nosso string, err error) {
	if len(codigo) != itauTamBeneficiar+itauTamCarteira+itauTamNossoNum || codigo[:itauTamBeneficiar+itauTamCarteira] != t.idBenef+t.carteira {
		return "", &ErroBanco{Status: 422, Mensagem: "código de cobrança do Itaú inválido para esta conta (outra agência, conta ou carteira)"}
	}
	return codigo[itauTamBeneficiar+itauTamCarteira:], nil
}

func (t *itau) EmitirCobranca(ctx context.Context, p CobrancaPedido) (string, error) {
	if strings.TrimSpace(p.ChavePix) == "" {
		return "", &ErroBanco{Status: 422, Mensagem: "o boleto com Pix do Itaú exige a chave Pix da conta bancária"}
	}
	nosso := t.nossoNumero(p.SeuNumero)
	seu := SeuNumeroDoBanco(BancoItau, p.SeuNumero)
	dias := p.DiasAgenda
	if dias <= 0 {
		dias = 30
	}
	emissao := p.Emissao
	if emissao.IsZero() {
		emissao = time.Now().In(brasilia)
	}
	tipo, doc := "F", "numero_cadastro_pessoa_fisica"
	if len(p.Pagador.Documento) == 14 {
		tipo, doc = "J", "numero_cadastro_nacional_pessoa_juridica"
	}
	etapa := "efetivacao"
	if t.sandbox {
		etapa = "simulacao" // confirmar: no sandbox o Itaú pede a etapa de simulação
	}
	dado := map[string]any{
		"descricao_instrumento_cobranca": "boleto_pix", "tipo_boleto": "a vista", "codigo_carteira": t.carteira, // texto de 3 posições (confirmar: o Itaú pode querer número)
		"valor_total_titulo": zeros(p.Valor, 2, 17), "codigo_especie": "01", "valor_abatimento": zeros(decimal.Zero, 2, 17),
		"data_emissao": emissao.Format("2006-01-02"), "indicador_pagamento_parcial": false, "quantidade_maximo_parcial": 0,
		"pagador": map[string]any{
			"pessoa": map[string]any{"nome_pessoa": p.Pagador.Nome, "tipo_pessoa": map[string]any{"codigo_tipo_pessoa": tipo, doc: p.Pagador.Documento}},
			"endereco": map[string]any{"nome_logradouro": p.Pagador.Endereco, "nome_bairro": p.Pagador.Bairro, "nome_cidade": p.Pagador.Cidade,
				"sigla_UF": p.Pagador.UF, "numero_CEP": br.Digits(p.Pagador.CEP)},
		},
		"dados_individuais_boleto": []any{map[string]any{"numero_nosso_numero": nosso, "data_vencimento": p.Vencimento.Format("2006-01-02"),
			"valor_titulo": zeros(p.Valor, 2, 17), "texto_uso_beneficiario": "0", "texto_seu_numero": seu,
			"data_limite_pagamento": p.Vencimento.AddDate(0, 0, dias).Format("2006-01-02")}},
	}
	if p.MultaPct.IsPositive() {
		dado["multa"] = map[string]any{"codigo_tipo_multa": "02", "percentual_multa": zeros(p.MultaPct, 5, 12), "quantidade_dias_multa": 1} // 02 = percentual (confirmar)
	}
	if p.MoraMensalPc.IsPositive() {
		dado["juros"] = map[string]any{"codigo_tipo_juros": "90", "percentual_juros": zeros(p.MoraMensalPc, 5, 12), "quantidade_dias_juros": 1} // 90 = % ao mês (confirmar)
	}
	corpo := map[string]any{"etapa_processo_boleto": etapa, "beneficiario": map[string]any{"id_beneficiario": t.idBenef}, "dado_boleto": dado,
		"dados_qrcode": map[string]any{"chave": strings.TrimSpace(p.ChavePix)}}
	if _, _, err := t.chamarEm(ctx, t.bolecode, http.MethodPost, "/boletos_pix", nil, corpo); err != nil {
		return "", err
	}
	return t.codigoDe(nosso), nil
}

// itauBoleto é o retrato de um boleto na consulta (view=specific). Os campos seguem a resposta lida em integrações públicas; confirmar.
type itauBoleto struct {
	ID    string `json:"id_boleto"`
	Dados struct {
		Qr struct {
			EMV  string `json:"emv"`
			TxID string `json:"txid"`
		} `json:"dados_qrcode"`
		QrPix struct {
			EMV string `json:"emv"`
		} `json:"qrcode_pix"`
		Individuais []struct {
			Situacao string      `json:"situacao_geral_boleto"`
			Nosso    string      `json:"numero_nosso_numero"`
			Venc     string      `json:"data_vencimento"`
			Seu      string      `json:"texto_seu_numero"`
			Barras   string      `json:"codigo_barras"`
			Linha    string      `json:"numero_linha_digitavel"`
			Valor    json.Number `json:"valor_titulo"`
		} `json:"dados_individuais_boleto"`
		Pagamentos []struct {
			Em    string      `json:"data_inclusao_pagamento"`
			Valor json.Number `json:"valor_pago_total_cobranca"`
		} `json:"pagamentos_cobranca"`
	} `json:"dado_boleto"`
}

func (t *itau) lerBoletos(b []byte) []itauBoleto {
	var a struct {
		Data json.RawMessage `json:"data"`
		itauBoleto
	}
	if json.Unmarshal(b, &a) != nil {
		return nil
	}
	var lista []itauBoleto
	if len(a.Data) > 0 && a.Data[0] == '[' {
		_ = json.Unmarshal(a.Data, &lista) //json:ok resposta do Itaú: lista torta vale «nenhum boleto» (o objeto torto cai no mesmo caminho)
	} else if len(a.Data) > 0 && a.Data[0] == '{' {
		var um itauBoleto
		if json.Unmarshal(a.Data, &um) == nil {
			lista = []itauBoleto{um}
		}
	} else if len(a.Dados.Individuais) > 0 {
		lista = []itauBoleto{a.itauBoleto}
	}
	return lista
}

// situacaoItau traduz situacao_geral_boleto (texto livre do banco; confirmar a lista no sandbox).
func situacaoItau(s string) string {
	s = strings.ToLower(s)
	switch {
	case textoPago(s, "pag", "liquid"):
		return CobRecebida
	case strings.Contains(s, "baix"), strings.Contains(s, "cancel"):
		return CobCancelada
	case strings.Contains(s, "protest"):
		return CobProtesto
	case textoVencido(s), strings.Contains(s, "atras"):
		return CobAtrasada
	case strings.Contains(s, "process"), s == "":
		return CobEmitindo
	}
	return CobAReceber // «em aberto», «a vencer»
}

func (t *itau) ConsultarCobranca(ctx context.Context, codigo string) (Cobranca, error) {
	nosso, err := t.partirCodigo(codigo)
	if err != nil {
		return Cobranca{}, err
	}
	q := url.Values{"id_beneficiario": {t.idBenef}, "codigo_carteira": {t.carteira}, "nosso_numero": {nosso}, "view": {"specific"}}
	b, _, err := t.chamarEm(ctx, t.consulta, http.MethodGet, "/boletos", q, nil)
	if err != nil {
		return Cobranca{}, err
	}
	lista := t.lerBoletos(b)
	for _, bol := range lista {
		for _, ind := range bol.Dados.Individuais {
			if ind.Nosso != "" && padEsq(br.Digits(ind.Nosso), itauTamNossoNum) != nosso {
				continue
			}
			out := Cobranca{Codigo: codigo, SeuNumero: ind.Seu, SituacaoBanco: ind.Situacao, Situacao: situacaoItau(ind.Situacao), NossoNumero: nosso,
				CodigoBarras: ind.Barras, LinhaDigitavel: ind.Linha, TxID: bol.Dados.Qr.TxID, PixCopiaECola: pt.Primeiro(bol.Dados.Qr.EMV, bol.Dados.QrPix.EMV),
				ValorNominal: dec(ind.Valor), Vencimento: data10(ind.Venc), OrigemRecebimento: "BOLETO"}
			for _, p := range bol.Dados.Pagamentos {
				out.ValorRecebido = out.ValorRecebido.Add(dec(p.Valor))
				if tm, e := time.Parse(time.RFC3339, p.Em); e == nil {
					out.RecebidoEm = tm.In(brasilia)
				} else if d := data10(p.Em); !d.IsZero() {
					out.RecebidoEm = d
				}
			}
			if out.ValorRecebido.IsPositive() && out.Situacao != CobCancelada {
				out.Situacao = CobRecebida // pagamento registrado pelo banco vale mais que o texto da situação
			}
			if out.Situacao == CobRecebida && out.RecebidoEm.IsZero() {
				out.RecebidoEm = time.Now().In(brasilia)
			}
			return out, nil
		}
	}
	return Cobranca{}, &ErroBanco{Status: 404, Mensagem: "boleto não encontrado no Itaú"}
}

// BuscarCobranca: o código é calculável a partir do seuNumero, então basta consultar; 404 = o banco não a conhece.
func (t *itau) BuscarCobranca(ctx context.Context, seuNumero string, _, _ time.Time) (string, error) {
	codigo := t.codigoDe(t.nossoNumero(seuNumero))
	if _, err := t.ConsultarCobranca(ctx, codigo); err != nil {
		if ErroEhNaoEncontrado(err) {
			return "", nil
		}
		return "", err
	}
	return codigo, nil
}

// CancelarCobranca dá baixa no título: PATCH {cash}/boletos/{id_beneficiario}{carteira}{nosso}/baixa.
func (t *itau) CancelarCobranca(ctx context.Context, codigo, _ string) error {
	if _, err := t.partirCodigo(codigo); err != nil {
		return err
	}
	_, _, err := t.chamarEm(ctx, t.cashURL, http.MethodPatch, "/boletos/"+url.PathEscape(codigo)+"/baixa", nil, map[string]any{})
	return err
}

func (t *itau) PDFCobranca(context.Context, string) ([]byte, error) {
	return nil, &ErroBanco{Status: 422, Mensagem: "o Itaú não oferece o PDF do boleto pela API; use a linha digitável ou o Pix copia e cola"}
}

func (t *itau) CriarPix(ctx context.Context, p PixPedido) (Pix, error) {
	return t.pixCriar(ctx, t.pixURL, t.pixPrefix, p)
}

func (t *itau) ConsultarPix(ctx context.Context, txid string) (Pix, error) {
	return t.pixConsultar(ctx, t.pixURL, t.pixPrefix, txid)
}

// Extrato: o Itaú não oferece o extrato da conta por esta API; entram os Pix recebidos (e devolvidos) no período.
func (t *itau) Extrato(ctx context.Context, de, ate time.Time) (Extrato, error) {
	return t.pixRecebidos(ctx, t.pixURL, t.pixPrefix, de, ate)
}

// RegistrarWebhook registra o aviso só do Pix (o boleto é conferido pela consulta periódica).
func (t *itau) RegistrarWebhook(ctx context.Context, webhookURL, chavePix string) error {
	if !t.cred.Pix {
		return nil
	}
	if chavePix == "" {
		return &ErroBanco{Status: 422, Mensagem: "cadastre a chave Pix na conta bancária para registrar o aviso de Pix"}
	}
	return t.pixWebhook(ctx, t.pixURL, t.pixPrefix, chavePix, webhookURL)
}

func (t *itau) ConsultarWebhook(ctx context.Context) (string, error) { return "", nil }

var brasilia = br.Local()

// ValidarConta confere os dados da conta que o banco exige para montar a cobrança (Itaú: agência, conta com dígito e carteira; Sicoob:
// cooperativa, conta e modalidade).
// Devolve nil para os bancos que não pedem nada.
func ValidarConta(codigo, agencia, conta, carteira string) error {
	i, ok := InfoDe(codigo)
	if !ok || !i.ExigeConta {
		return nil
	}
	if i.ValidarDaConta != nil {
		return i.ValidarDaConta(agencia, conta, carteira)
	}
	return nil
}

// validarContaItau confere agência, conta com dígito e carteira do Itaú.
func validarContaItau(agencia, conta, carteira string) error {
	if _, err := itauBeneficiario(agencia, conta); err != nil {
		return err
	}
	if c := br.Digits(carteira); c == "" || len(c) > itauTamCarteira {
		return fmt.Errorf("informe a carteira de cobrança do Itaú (até 3 dígitos, por exemplo 109)")
	}
	return nil
}
