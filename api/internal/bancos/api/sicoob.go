package api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/br"
	pt "nitrous/api/internal/platform/texto"
)

// Cliente do Sicoob (CON-02b): API Cobrança Bancária v3 (boleto registrado com Pix, «boleto de pagamento híbrido»), API Pix (padrão Bacen)
// e API Conta-Corrente v4 (extrato), todas no gateway do portal https://developers.sicoob.com.br com OAuth2 client_credentials sobre mTLS
// (o certificado da integração identifica a aplicação; o client_id vai no corpo do token e no cabeçalho client_id de toda chamada).
//
// Fontes (o portal é uma aplicação dinâmica que não se deixa ler por robô; os caminhos e campos vieram de integrações públicas de código
// aberto, só para conferir nomes; nenhum código foi copiado): ACBr (github.com/frones/ACBr: ACBrBoletoW_Sicoob_V3.pas,
// ACBrBoletoRet_Sicoob_V3.pas, ACBrPIXPSPSicoob.pas, ACBrExtratoAPISicoob.pas) e as discussões do fórum do ACBr sobre a migração para a
// V3. Tudo marcado «confirmar» precisa ser conferido no sandbox do Sicoob antes de qualquer uso real (docs/modulos/integracoes.md e
// PENDENCIAS.md).
//
// Particularidades:
//   - token: POST em auth.sicoob.com.br (realm cooperado) com grant_type, client_id e scope; client_secret é opcional (vai em Basic só
//     quando informado; confirmar). No sandbox o portal entrega um token de acesso fixo, então nenhum token é pedido;
//   - numeroCliente (contrato de cobrança no Sisbr, campo «convênio» da conexão) e modalidade (campo «carteira»; 1 = simples com registro)
//     identificam o beneficiário; a conta corrente vem da conta bancária (cooperativa = agência);
//   - o nosso número é gerado pelo banco e volta na emissão; a consulta é por ele. Não há busca pela referência (seuNumero), então uma
//     emissão sem resposta pede conferência de uma pessoa (Info.SemBusca);
//   - o Pix híbrido (codigoCadastrarPIX) depende de o contrato da cooperativa tê-lo habilitado: sem isso o boleto sai sem QR;
//   - a baixa automática vem da consulta periódica do boleto (situacaoBoleto «Liquidado») e do aviso de Pix; o extrato é o da conta.

const (
	sicoobAPIProd       = "https://api.sicoob.com.br"
	sicoobAPISandbox    = "https://sandbox.sicoob.com.br/sicoob/sandbox"
	sicoobAuth          = "https://auth.sicoob.com.br"
	sicoobTokenCaminho  = "/auth/realms/cooperado/protocol/openid-connect/token"
	sicoobCobranca      = "/cobranca-bancaria/v3"
	sicoobPix           = "/pix/api/v2"
	sicoobExtrato       = "/conta-corrente/v4/extrato"
	sicoobTokenSandbox  = "1301865f-c6bc-38f3-9f49-666dbcfc59c3"                // token público de acesso do sandbox (portal do desenvolvedor; confirmar)
	sicoobEscopoCobr    = "boletos_inclusao boletos_consulta boletos_alteracao" // boletos_consulta e boletos_alteracao: confirmar
	sicoobEscopoPix     = "cob.read cob.write pix.read pix.write webhook.read webhook.write"
	sicoobEscopoExtrato = "cco_consulta"
	sicoobEspecieDM     = "DM" // duplicata mercantil (confirmar a lista no sandbox)
)

func init() {
	Registrar(BancoSicoob, func(c Credenciais, o Opcoes) (Banco, error) { return NovoSicoob(c, o) })
	RegistrarInfo(Info{Codigo: BancoSicoob, Nome: "Sicoob", SeuNumeroMax: 15, ExigeConta: true, GravaConvenio: true, CarteiraPadrao: "1", SoCobrancaInicial: true, Validar: validarSicoob, ValidarDaConta: validarContaSicoob, SemSegredo: true, SemBusca: true})
}

type sicoob struct {
	*nucleo
	sandbox bool
}

// NovoSicoob monta o cliente. Número do cliente, modalidade, cooperativa e conta são obrigatórios.
func NovoSicoob(c Credenciais, o Opcoes) (Banco, error) {
	if err := validarSicoob(c); err != nil {
		return nil, err
	}
	n, err := novoNucleo(c, o, sicoobAPIProd)
	if err != nil {
		return nil, err
	}
	b := &sicoob{nucleo: n, sandbox: c.Ambiente == Sandbox}
	if b.sandbox {
		n.base = sicoobAPISandbox
		n.tokenFixo = pt.Primeiro(c.ClientSecret, sicoobTokenSandbox) // no sandbox o «segredo» pode ser o token do portal
	}
	n.pedirToken = b.pedirToken
	n.traduzirToken = traduzirEscopoRecusado("Sicoob", b.escopos)
	n.cabecalhos = func(req *http.Request) { req.Header.Set("client_id", c.ClientID) }
	return b, nil
}

// validarSicoob confere o que o Sicoob exige da conexão além do par certificado e chave.
func validarSicoob(c Credenciais) error {
	if !codigoNumerico(c.Convenio, 9) {
		return fmt.Errorf("informe o número do cliente de cobrança do Sicoob (até 9 dígitos, do contrato de cobrança)")
	}
	return validarContaSicoob(c.Agencia, c.Conta, c.Carteira)
}

// validarContaSicoob confere a cooperativa (agência, 4 dígitos), a conta (com o dígito) e a modalidade da cobrança (1 ou 2 dígitos).
func validarContaSicoob(agencia, conta, modalidade string) error {
	if a := br.Digits(agencia); len(a) != 4 {
		return fmt.Errorf("informe a cooperativa do Sicoob (4 dígitos) no campo Agência da conta bancária")
	}
	if n := br.Digits(conta); n == "" || len(n) > 12 {
		return fmt.Errorf("informe a conta corrente do Sicoob, com o dígito, na conta bancária")
	}
	if !codigoNumerico(modalidade, 2) {
		return fmt.Errorf("informe a modalidade da cobrança do Sicoob (1 ou 2 dígitos, por exemplo 1 para simples com registro)")
	}
	return nil
}

func (b *sicoob) Codigo() string { return BancoSicoob }

func (b *sicoob) escopos() string {
	var e []string
	if b.cred.Cobranca {
		e = append(e, sicoobEscopoCobr)
	}
	if b.cred.Pix {
		e = append(e, sicoobEscopoPix)
	}
	if b.cred.Extrato {
		e = append(e, sicoobEscopoExtrato)
	}
	if len(e) == 0 {
		e = []string{sicoobEscopoCobr, sicoobEscopoPix, sicoobEscopoExtrato}
	}
	return strings.Join(e, " ")
}

// pedirToken: POST form com grant_type, client_id e scope (mTLS). O client_secret, quando existe, vai em Basic (confirmar).
func (b *sicoob) pedirToken(ctx context.Context) (*http.Request, error) {
	form := url.Values{"grant_type": {"client_credentials"}, "client_id": {b.cred.ClientID}, "scope": {b.escopos()}}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, b.alvo(sicoobAuth)+sicoobTokenCaminho, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	if b.cred.ClientSecret != "" {
		req.SetBasicAuth(b.cred.ClientID, b.cred.ClientSecret)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	return req, nil
}

func (b *sicoob) numeroCliente() int64 { n, _ := strconv.ParseInt(b.cred.Convenio, 10, 64); return n }
func (b *sicoob) modalidade() int      { n, _ := strconv.Atoi(b.cred.Carteira); return n }

func dataSicoob(t time.Time) string { return t.Format("2006-01-02") }

// texto lê um valor JSON que o Sicoob manda ora como número, ora como texto.
func texto(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return strings.TrimSpace(x)
	case json.Number:
		return x.String()
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	}
	return fmt.Sprint(v)
}

// resultadoSicoob abre o envelope «resultado» das respostas da Cobrança (objeto, ou lista com o primeiro item, com o título dentro de «boleto»).
func resultadoSicoob(corpo []byte) (map[string]any, error) {
	var env struct {
		Resultado json.RawMessage `json:"resultado"`
	}
	if err := json.Unmarshal(corpo, &env); err != nil || len(env.Resultado) == 0 {
		return nil, &ErroBanco{Status: 200, Mensagem: "resposta do Sicoob inválida"}
	}
	raw := bytes.TrimSpace(env.Resultado)
	if bytes.Equal(raw, []byte("null")) { // «resultado»: null é o mesmo que sem resultado
		return nil, &ErroBanco{Status: 200, Mensagem: "resposta do Sicoob inválida"}
	}
	if len(raw) > 0 && raw[0] == '[' {
		var l []json.RawMessage
		if err := json.Unmarshal(raw, &l); err != nil || len(l) == 0 {
			return nil, &ErroBanco{Status: 200, Mensagem: "resposta do Sicoob inválida"}
		}
		raw = l[0]
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	var m map[string]any
	if err := d.Decode(&m); err != nil {
		return nil, &ErroBanco{Status: 200, Mensagem: "resposta do Sicoob inválida"}
	}
	if inner, ok := m["boleto"].(map[string]any); ok {
		m = inner
	}
	return m, nil
}

func (b *sicoob) EmitirCobranca(ctx context.Context, p CobrancaPedido) (string, error) {
	conta, _ := strconv.ParseInt(br.Digits(b.cred.Conta), 10, 64)
	emissao := p.Emissao
	if emissao.IsZero() {
		emissao = time.Now().In(brasilia)
	}
	dias := p.DiasAgenda
	if dias <= 0 {
		dias = 30
	}
	seu := SeuNumeroDoBanco(BancoSicoob, p.SeuNumero)
	corpo := map[string]any{
		"numeroCliente": b.numeroCliente(), "codigoModalidade": b.modalidade(), "numeroContaCorrente": conta, "codigoEspecieDocumento": sicoobEspecieDM,
		"dataEmissao": dataSicoob(emissao), "seuNumero": seu, "identificacaoBoletoEmpresa": seu, "identificacaoEmissaoBoleto": 1, "identificacaoDistribuicaoBoleto": 1,
		"valor": dinheiro(p.Valor), "dataVencimento": dataSicoob(p.Vencimento), "dataLimitePagamento": dataSicoob(p.Vencimento.AddDate(0, 0, dias)),
		"numeroParcela": 1, "aceite": false, "gerarPdf": false, "codigoCadastrarPIX": 1, // boleto híbrido: o mesmo título traz o QR Pix (confirmar: exige o serviço habilitado no contrato)
		"pagador": map[string]any{"numeroCpfCnpj": br.Digits(p.Pagador.Documento), "nome": pt.LimitarAparando(p.Pagador.Nome, 50), "endereco": pt.LimitarAparando(p.Pagador.Endereco, 40),
			"bairro": pt.LimitarAparando(p.Pagador.Bairro, 30), "cidade": pt.LimitarAparando(p.Pagador.Cidade, 40), "cep": br.Digits(p.Pagador.CEP), "uf": strings.ToUpper(pt.LimitarAparando(p.Pagador.UF, 2))},
	}
	if p.MultaPct.IsPositive() { // tipo 2 = percentual
		corpo["tipoMulta"], corpo["dataMulta"], corpo["valorMulta"] = 2, dataSicoob(p.Vencimento.AddDate(0, 0, 1)), dinheiro(p.MultaPct)
	} else {
		corpo["tipoMulta"], corpo["valorMulta"] = 0, 0
	}
	if p.MoraMensalPc.IsPositive() { // tipo 2 = taxa mensal
		corpo["tipoJurosMora"], corpo["dataJurosMora"], corpo["valorJurosMora"] = 2, dataSicoob(p.Vencimento.AddDate(0, 0, 1)), dinheiro(p.MoraMensalPc)
	} else {
		corpo["tipoJurosMora"], corpo["valorJurosMora"] = 3, 0 // isento
	}
	var msgs []string
	for _, m := range p.Mensagens {
		if m = strings.TrimSpace(m); m != "" && len(msgs) < 5 {
			msgs = append(msgs, pt.LimitarAparando(m, 80))
		}
	}
	if len(msgs) > 0 {
		corpo["mensagensInstrucao"] = msgs
	}
	r, _, err := b.chamarEm(ctx, b.base, http.MethodPost, sicoobCobranca+"/boletos", nil, corpo)
	if err != nil {
		return "", err
	}
	m, err := resultadoSicoob(r)
	if err != nil {
		return "", err
	}
	nosso := texto(m["nossoNumero"])
	if nosso == "" || nosso == "0" {
		return "", &ErroBanco{Status: 200, Mensagem: "resposta de emissão inválida"}
	}
	return nosso, nil
}

// situacaoSicoob traduz situacaoBoleto («Em Aberto», «Liquidado», «Baixado»...; confirmar a lista no sandbox).
func situacaoSicoob(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	switch {
	case textoPago(s, "liquid"):
		return CobRecebida
	case strings.Contains(s, "baix"), strings.Contains(s, "cancel"):
		return CobCancelada
	case strings.Contains(s, "protest"):
		return CobProtesto
	case strings.Contains(s, "rejeit"):
		return CobFalha
	case textoVencido(s):
		return CobAtrasada
	case s == "":
		return CobEmitindo
	}
	return CobAReceber
}

// valorHistoricoRe aceita só o valor em reais no formato brasileiro («R$ 1.234,56»), seguido do fim do texto ou de algo que não seja dígito.
var valorHistoricoRe = regexp.MustCompile(`R\$\s*(\d{1,3}(?:\.\d{3})*,\d{2})(?:\D|$)`)

// valorDoHistorico lê o valor pago da descrição do histórico de liquidação («... R$ 150,50»). Formato diferente do brasileiro não é
// adivinhado: devolve false e quem chama deixa a conferência para uma pessoa.
func valorDoHistorico(desc string) (decimal.Decimal, bool) {
	m := valorHistoricoRe.FindStringSubmatch(desc)
	if m == nil {
		return decimal.Zero, false
	}
	d, err := decimal.NewFromString(strings.ReplaceAll(strings.ReplaceAll(m[1], ".", ""), ",", "."))
	if err != nil || !d.IsPositive() {
		return decimal.Zero, false
	}
	return d, true
}

func (b *sicoob) ConsultarCobranca(ctx context.Context, codigo string) (Cobranca, error) {
	q := url.Values{"numeroCliente": {strconv.FormatInt(b.numeroCliente(), 10)}, "codigoModalidade": {strconv.Itoa(b.modalidade())}, "nossoNumero": {codigo}}
	r, _, err := b.chamarEm(ctx, b.base, http.MethodGet, sicoobCobranca+"/boletos", q, nil)
	if err != nil {
		return Cobranca{}, err
	}
	m, err := resultadoSicoob(r)
	if err != nil {
		return Cobranca{}, err
	}
	out := Cobranca{Codigo: codigo, SeuNumero: pt.Primeiro(texto(m["identificacaoBoletoEmpresa"]), texto(m["seuNumero"])), NossoNumero: pt.Primeiro(texto(m["nossoNumero"]), codigo),
		SituacaoBanco: texto(m["situacaoBoleto"]), Situacao: situacaoSicoob(texto(m["situacaoBoleto"])), CodigoBarras: br.Digits(texto(m["codigoBarras"])),
		LinhaDigitavel: br.Digits(texto(m["linhaDigitavel"])), PixCopiaECola: texto(m["qrCode"]), ValorNominal: dec(texto(m["valor"])), Vencimento: data10(texto(m["dataVencimento"])),
		OrigemRecebimento: "BOLETO"}
	if out.Situacao == CobRecebida {
		hist, _ := m["listaHistorico"].([]any)
		lido := false
		for _, h := range hist {
			hm, _ := h.(map[string]any)
			if texto(hm["tipoHistorico"]) != "6" { // 6 = liquidação (o mesmo código da baixa; confirmar no sandbox)
				continue
			}
			out.RecebidoEm = data10(texto(hm["dataHistorico"]))
			out.ValorRecebido, lido = valorDoHistorico(texto(hm["descricaoHistorico"]))
		}
		if !lido { // nunca baixa com o valor nominal no lugar do pago: sem o valor, o título fica para conferência de uma pessoa
			out.Situacao, out.ValorRecebido = CobMarcada, decimal.Zero
		} else if out.RecebidoEm.IsZero() {
			out.RecebidoEm = time.Now().In(brasilia)
		}
	}
	if out.Situacao == CobAReceber && !out.Vencimento.IsZero() && out.Vencimento.Format("2006-01-02") < br.Hoje() {
		out.Situacao = CobAtrasada
	}
	return out, nil
}

// BuscarCobranca: o Sicoob não procura pela referência (seuNumero). Vazio = desconhecida; a conferência é de uma pessoa (Info.SemBusca).
func (b *sicoob) BuscarCobranca(context.Context, string, time.Time, time.Time) (string, error) {
	return "", nil
}

// CancelarCobranca: POST /boletos/{nossoNumero}/baixar (baixa a pedido do beneficiário).
func (b *sicoob) CancelarCobranca(ctx context.Context, codigo, _ string) error {
	_, _, err := b.chamarEm(ctx, b.base, http.MethodPost, sicoobCobranca+"/boletos/"+url.PathEscape(codigo)+"/baixar", nil,
		map[string]any{"numeroCliente": b.numeroCliente(), "codigoModalidade": b.modalidade()})
	return err
}

func (b *sicoob) PDFCobranca(context.Context, string) ([]byte, error) {
	return nil, &ErroBanco{Status: 422, Mensagem: "o Sicoob não oferece o PDF do boleto por esta integração; use a linha digitável ou o Pix copia e cola"}
}

func (b *sicoob) CriarPix(ctx context.Context, p PixPedido) (Pix, error) {
	return b.pixCriar(ctx, b.base, sicoobPix, p)
}

func (b *sicoob) ConsultarPix(ctx context.Context, txid string) (Pix, error) {
	return b.pixConsultar(ctx, b.base, sicoobPix, txid)
}

// Extrato lê o extrato da conta (Conta-Corrente v4), mês a mês (o banco só aceita períodos dentro de um mês), e devolve o que cai entre as datas.
func (b *sicoob) Extrato(ctx context.Context, de, ate time.Time) (Extrato, error) {
	var out Extrato
	conta := br.Digits(b.cred.Conta)
	for ini := br.InicioMesEm(de, time.UTC); !ini.After(ate); ini = ini.AddDate(0, 1, 0) {
		q := url.Values{"numeroContaCorrente": {conta}, "agruparCNAB": {"false"}}
		r, _, err := b.chamarEm(ctx, b.base, http.MethodGet, fmt.Sprintf("%s/%d/%d", sicoobExtrato, int(ini.Month()), ini.Year()), q, nil)
		if err != nil {
			return out, err
		}
		var x struct {
			Resultado struct {
				Transacoes []struct {
					ID        string      `json:"transactionId"`
					Tipo      string      `json:"tipo"`
					Valor     json.Number `json:"valor"`
					Data      string      `json:"data"`
					Descricao string      `json:"descricao"`
					Documento string      `json:"numeroDocumento"`
					CPFCNPJ   string      `json:"cpfCnpj"`
					Info      string      `json:"descInfComplementar"`
				} `json:"transacoes"`
			} `json:"resultado"`
		}
		if err := json.Unmarshal(r, &x); err != nil {
			return out, &ErroBanco{Status: 200, Mensagem: "resposta do extrato inválida"}
		}
		for _, t := range x.Resultado.Transacoes {
			dia := data10(t.Data)
			if d := dataSicoob(dia); dia.IsZero() || d < dataSicoob(de) || d > dataSicoob(ate) {
				continue
			}
			v := dec(t.Valor)
			if strings.EqualFold(t.Tipo, "DEBITO") {
				v = v.Neg()
			}
			tipo, desc := "OUTROS", strings.TrimSpace(t.Descricao+" "+t.Info)
			switch u := strings.ToUpper(desc); {
			case strings.Contains(u, "PIX"):
				tipo = "PIX"
			case strings.Contains(u, "BOLETO"), strings.Contains(u, "COBRAN"):
				tipo = "BOLETO_COBRANCA"
			}
			out.Lancamentos = append(out.Lancamentos, Lancamento{ID: t.ID, Data: dia, Valor: v, Tipo: tipo, Descricao: desc, Documento: pt.Primeiro(t.CPFCNPJ, t.Documento)})
		}
	}
	return out, nil
}

// RegistrarWebhook registra o aviso só do Pix; o boleto é conferido pela consulta periódica.
func (b *sicoob) RegistrarWebhook(ctx context.Context, webhookURL, chavePix string) error {
	if !b.cred.Pix {
		return nil
	}
	if chavePix == "" {
		return &ErroBanco{Status: 422, Mensagem: "cadastre a chave Pix na conta bancária para registrar o aviso de Pix"}
	}
	return b.pixWebhook(ctx, b.base, sicoobPix, chavePix, webhookURL)
}

func (b *sicoob) ConsultarWebhook(context.Context) (string, error) { return "", nil }
