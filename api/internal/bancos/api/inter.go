package api

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/br"
	pt "nitrous/api/internal/platform/texto"
)

// Cliente do Banco Inter (API Banking, Cobrança v3 «boleto com Pix», Pix e Extrato). Autenticação: mTLS com o certificado da
// integração (.crt e .key do portal do Inter) mais OAuth2 client_credentials. O token vale cerca de uma hora e é reaproveitado.
// Os caminhos e campos seguem a documentação pública do Inter (developers.inter.co); confira-os no sandbox antes da produção.

const (
	urlInterProducao = "https://cdpj.partners.bancointer.com.br"
	urlInterSandbox  = "https://cdpj-sandbox.partners.uatinter.co"
)

func init() {
	Registrar(BancoInter, func(c Credenciais, o Opcoes) (Banco, error) { return NovoInter(c, o) })
	RegistrarInfo(Info{Codigo: BancoInter, Nome: "Banco Inter", SeuNumeroMax: 15, PDF: true})
}

type inter struct{ *nucleo }

// NovoInter monta o cliente. O certificado e a chave são carregados aqui; um par inválido falha antes de qualquer chamada.
func NovoInter(c Credenciais, o Opcoes) (Banco, error) {
	base := urlInterProducao
	if c.Ambiente == Sandbox {
		base = urlInterSandbox
	}
	n, err := novoNucleo(c, o, base)
	if err != nil {
		return nil, err
	}
	i := &inter{n}
	n.pedirToken = i.pedirToken
	n.cabecalhos = func(req *http.Request) {
		if c.ContaCorrente != "" {
			req.Header.Set("x-conta-corrente", c.ContaCorrente)
		}
	}
	return i, nil
}

func (i *inter) Codigo() string { return BancoInter }

func (i *inter) escopos() string {
	var e []string
	if i.cred.Cobranca {
		e = append(e, "boleto-cobranca.read", "boleto-cobranca.write")
	}
	if i.cred.Pix {
		e = append(e, "cob.read", "cob.write", "pix.read")
	}
	if i.cred.Extrato {
		e = append(e, "extrato.read")
	}
	if i.cred.Cobranca || i.cred.Pix {
		e = append(e, "webhook.read", "webhook.write")
	}
	return strings.Join(e, " ")
}

// pedirToken monta o pedido OAuth2 do Inter (formulário com client_id, client_secret e os escopos ligados na conexão).
func (i *inter) pedirToken(ctx context.Context) (*http.Request, error) {
	form := url.Values{"client_id": {i.cred.ClientID}, "client_secret": {i.cred.ClientSecret}, "grant_type": {"client_credentials"}, "scope": {i.escopos()}}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, i.alvo(i.base)+"/oauth/v2/token", strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	return req, nil
}

func erroDe(status int, corpo []byte, espera time.Duration) error {
	var e struct {
		Title, Detail, Message, Error, ErrorDescription string
		Mensagem                                        string `json:"mensagem"`
		MensagemErro                                    string `json:"mensagem_erro"`
		Violacoes                                       []struct {
			Razao string `json:"razao"`
		} `json:"violacoes"`
		// Erros: lista de falhas («erros»: [{codigo, mensagem}]), como o Banco do Brasil responde.
		Erros []struct {
			Mensagem string `json:"mensagem"`
			Message  string `json:"message"`
		} `json:"erros"`
		// Mensagens: idem sob o nome «mensagens» (Sicoob: {"mensagens":[{"codigo","mensagem"}]}).
		Mensagens []struct {
			Mensagem string `json:"mensagem"`
		} `json:"mensagens"`
		// Details: {name, value} por campo recusado (Bradesco: «value» traz o motivo).
		Details []struct {
			Value string `json:"value"`
		} `json:"details"`
	}
	_ = json.Unmarshal(corpo, &e) //json:ok corpo de erro do Inter: se vier torto, a mensagem cai no texto padrão
	msg := pt.Primeiro(e.Detail, e.Message, e.Mensagem, e.MensagemErro, e.ErrorDescription, e.Title, e.Error)
	if msg == "" && len(e.Violacoes) > 0 {
		msg = e.Violacoes[0].Razao
	}
	if msg == "" && len(e.Erros) > 0 {
		msg = pt.Primeiro(e.Erros[0].Mensagem, e.Erros[0].Message)
	}
	if msg == "" && len(e.Mensagens) > 0 {
		msg = e.Mensagens[0].Mensagem
	}
	if msg == "" && len(e.Details) > 0 { // só quando nada mais explica a recusa (Bradesco: «value» traz o motivo)
		msg = e.Details[0].Value
	}
	msg = pt.LimitarBytes(msg, 200)
	return &ErroBanco{Status: status, Mensagem: msg, Espera: espera}
}

// dec fica aqui e não vira num.DecOuZero: a resposta do Inter vem como número JSON (float64 ou json.Number) ou texto, e o
// texto com vírgula troca todas as vírgulas por ponto. Recebe any, outra assinatura.
func dec(v any) decimal.Decimal {
	switch x := v.(type) {
	case float64:
		return decimal.NewFromFloat(x)
	case string:
		d, err := decimal.NewFromString(strings.ReplaceAll(x, ",", "."))
		if err == nil {
			return d
		}
	case json.Number:
		d, err := decimal.NewFromString(x.String())
		if err == nil {
			return d
		}
	}
	return decimal.Zero
}

func tipoPessoa(doc string) string {
	if len(doc) == 14 {
		return "JURIDICA"
	}
	return "FISICA"
}

func (i *inter) EmitirCobranca(ctx context.Context, p CobrancaPedido) (string, error) {
	dias := p.DiasAgenda
	if dias <= 0 {
		dias = 30
	}
	corpo := map[string]any{
		"seuNumero": p.SeuNumero, "valorNominal": p.Valor.Round(2).InexactFloat64(), "dataVencimento": p.Vencimento.Format("2006-01-02"), "numDiasAgenda": dias,
		"pagador": map[string]any{"cpfCnpj": p.Pagador.Documento, "tipoPessoa": tipoPessoa(p.Pagador.Documento), "nome": p.Pagador.Nome,
			"endereco": p.Pagador.Endereco, "bairro": p.Pagador.Bairro, "cidade": p.Pagador.Cidade, "uf": p.Pagador.UF, "cep": p.Pagador.CEP},
	}
	if p.MultaPct.IsPositive() {
		corpo["multa"] = map[string]any{"codigo": "PERCENTUAL", "taxa": p.MultaPct.Round(2).InexactFloat64(), "valor": 0}
	}
	if p.MoraMensalPc.IsPositive() {
		corpo["mora"] = map[string]any{"codigo": "TAXAMENSAL", "taxa": p.MoraMensalPc.Round(2).InexactFloat64(), "valor": 0}
	}
	if len(p.Mensagens) > 0 {
		m := map[string]any{}
		for n, t := range p.Mensagens {
			if n < 5 {
				m["linha"+strconv.Itoa(n+1)] = t
			}
		}
		corpo["mensagem"] = m
	}
	b, _, err := i.chamar(ctx, http.MethodPost, "/cobranca/v3/cobrancas", nil, corpo)
	if err != nil {
		return "", err
	}
	var r struct {
		Codigo string `json:"codigoSolicitacao"`
	}
	if err := json.Unmarshal(b, &r); err != nil || r.Codigo == "" {
		return "", &ErroBanco{Status: 200, Mensagem: "resposta de emissão inválida"}
	}
	return r.Codigo, nil
}

func situacaoCobranca(s string) string {
	switch strings.ToUpper(s) {
	case "RECEBIDO":
		return CobRecebida
	case "MARCADO_RECEBIDO":
		return CobMarcada
	case "CANCELADO":
		return CobCancelada
	case "EXPIRADO":
		return CobExpirada
	case "ATRASADO":
		return CobAtrasada
	case "FALHA_EMISSAO":
		return CobFalha
	case "PROTESTO":
		return CobProtesto
	case "EM_PROCESSAMENTO", "":
		return CobEmitindo
	}
	return CobAReceber // A_RECEBER e EMITIDA
}

func data10(s string) time.Time {
	if len(s) >= 10 {
		if t, ok := br.DataISO(s[:10]); ok {
			return t
		}
	}
	return time.Time{}
}

func (i *inter) ConsultarCobranca(ctx context.Context, codigo string) (Cobranca, error) {
	b, _, err := i.chamar(ctx, http.MethodGet, "/cobranca/v3/cobrancas/"+url.PathEscape(codigo), nil, nil)
	if err != nil {
		return Cobranca{}, err
	}
	var r struct {
		Cobranca struct {
			Codigo, SeuNumero, Situacao string
			Venc                        string      `json:"dataVencimento"`
			DataSit                     string      `json:"dataSituacao"`
			Nominal                     json.Number `json:"valorNominal"`
			Recebido                    json.Number `json:"valorTotalRecebimento"`
			Origem                      string      `json:"origemRecebimento"`
		} `json:"cobranca"`
		Boleto struct {
			Nosso  string `json:"nossoNumero"`
			Barras string `json:"codigoBarras"`
			Linha  string `json:"linhaDigitavel"`
		} `json:"boleto"`
		Pix struct {
			TxID  string `json:"txid"`
			Copia string `json:"pixCopiaECola"`
		} `json:"pix"`
	}
	if err := json.Unmarshal(b, &r); err != nil {
		return Cobranca{}, &ErroBanco{Status: 200, Mensagem: "resposta da consulta inválida"}
	}
	c := r.Cobranca
	out := Cobranca{Codigo: codigo, SeuNumero: c.SeuNumero, SituacaoBanco: c.Situacao, Situacao: situacaoCobranca(c.Situacao),
		NossoNumero: r.Boleto.Nosso, CodigoBarras: r.Boleto.Barras, LinhaDigitavel: r.Boleto.Linha, TxID: r.Pix.TxID, PixCopiaECola: r.Pix.Copia,
		ValorNominal: dec(c.Nominal), ValorRecebido: dec(c.Recebido), Vencimento: data10(c.Venc), OrigemRecebimento: strings.ToUpper(c.Origem)}
	if out.Situacao == CobRecebida {
		out.RecebidoEm = data10(c.DataSit)
	}
	return out, nil
}

// BuscarCobranca lista as cobranças do período filtrando pelo seuNumero (campo e filtro conforme a documentação v3; confirmar no sandbox).
func (i *inter) BuscarCobranca(ctx context.Context, seuNumero string, de, ate time.Time) (string, error) {
	q := url.Values{"dataInicial": {de.Format("2006-01-02")}, "dataFinal": {ate.Format("2006-01-02")}, "filtrarDataPor": {"EMISSAO"}, "seuNumero": {seuNumero}, "itensPorPagina": {"100"}}
	for pagina := 0; pagina < 5; pagina++ {
		q.Set("paginaAtual", strconv.Itoa(pagina))
		b, _, err := i.chamar(ctx, http.MethodGet, "/cobranca/v3/cobrancas", q, nil)
		if err != nil {
			return "", err
		}
		var r struct {
			TotalPaginas int `json:"totalPaginas"`
			Cobrancas    []struct {
				Cobranca struct {
					Codigo    string `json:"codigoSolicitacao"`
					SeuNumero string `json:"seuNumero"`
				} `json:"cobranca"`
			} `json:"cobrancas"`
		}
		if err := json.Unmarshal(b, &r); err != nil {
			return "", &ErroBanco{Status: 200, Mensagem: "resposta da busca inválida"}
		}
		for _, c := range r.Cobrancas {
			if c.Cobranca.SeuNumero == seuNumero && c.Cobranca.Codigo != "" { // o filtro do banco pode ser por prefixo: confere igual
				return c.Cobranca.Codigo, nil
			}
		}
		if pagina+1 >= r.TotalPaginas {
			break
		}
	}
	return "", nil
}

func (i *inter) CancelarCobranca(ctx context.Context, codigo, motivo string) error {
	if strings.TrimSpace(motivo) == "" {
		motivo = "Cancelado pelo Nitrous ERP"
	}
	_, _, err := i.chamar(ctx, http.MethodPost, "/cobranca/v3/cobrancas/"+url.PathEscape(codigo)+"/cancelar", nil, map[string]any{"motivoCancelamento": motivo})
	return err
}

func (i *inter) PDFCobranca(ctx context.Context, codigo string) ([]byte, error) {
	b, _, err := i.chamar(ctx, http.MethodGet, "/cobranca/v3/cobrancas/"+url.PathEscape(codigo)+"/pdf", nil, nil)
	if err != nil {
		return nil, err
	}
	var r struct {
		PDF string `json:"pdf"`
	}
	if err := json.Unmarshal(b, &r); err != nil || r.PDF == "" {
		return nil, &ErroBanco{Status: 200, Mensagem: "o banco não devolveu o PDF"}
	}
	pdf, err := base64.StdEncoding.DecodeString(r.PDF)
	if err != nil {
		return nil, &ErroBanco{Status: 200, Mensagem: "PDF inválido"}
	}
	return pdf, nil
}

func (i *inter) CriarPix(ctx context.Context, p PixPedido) (Pix, error) {
	return i.pixCriar(ctx, i.base, "/pix/v2", p)
}

func (i *inter) ConsultarPix(ctx context.Context, txid string) (Pix, error) {
	return i.pixConsultar(ctx, i.base, "/pix/v2", txid)
}

func lerPix(b []byte, txid string) (Pix, error) {
	var r struct {
		TxID   string `json:"txid"`
		Status string `json:"status"`
		Copia  string `json:"pixCopiaECola"`
		Brcode string `json:"brcode"` // Sicoob devolve o copia e cola neste nome
		Valor  struct {
			Original json.Number `json:"original"`
		} `json:"valor"`
		Pix []struct {
			EndToEnd string      `json:"endToEndId"`
			Valor    json.Number `json:"valor"`
			Horario  string      `json:"horario"`
			Devol    []struct {
				Valor  json.Number `json:"valor"`
				Status string      `json:"status"`
			} `json:"devolucoes"`
		} `json:"pix"`
	}
	if err := json.Unmarshal(b, &r); err != nil {
		return Pix{}, &ErroBanco{Status: 200, Mensagem: "resposta Pix inválida"}
	}
	out := Pix{TxID: pt.Primeiro(r.TxID, txid), Status: strings.ToLower(r.Status), CopiaECola: pt.Primeiro(r.Copia, r.Brcode), Valor: dec(r.Valor.Original)}
	for _, p := range r.Pix {
		out.ValorPago = out.ValorPago.Add(dec(p.Valor))
		out.EndToEnd = p.EndToEnd
		for _, d := range p.Devol {
			if !strings.EqualFold(d.Status, "NAO_REALIZADO") { // devolvido ou em processamento já tira o dinheiro
				out.Devolvido = out.Devolvido.Add(dec(d.Valor))
			}
		}
		if t, err := time.Parse(time.RFC3339, p.Horario); err == nil {
			out.PagoEm = t
		}
	}
	return out, nil
}

func (i *inter) Extrato(ctx context.Context, de, ate time.Time) (Extrato, error) {
	var out Extrato
	for pagina := 0; pagina < 50; pagina++ {
		q := url.Values{"dataInicio": {de.Format("2006-01-02")}, "dataFim": {ate.Format("2006-01-02")}, "pagina": {strconv.Itoa(pagina)}, "tamanhoPagina": {"100"}}
		b, _, err := i.chamar(ctx, http.MethodGet, "/banking/v2/extrato/completo", q, nil)
		if err != nil {
			return out, err
		}
		var r struct {
			UltimaPagina bool `json:"ultimaPagina"`
			Transacoes   []struct {
				ID        string         `json:"idTransacao"`
				Tipo      string         `json:"tipoTransacao"`
				Operacao  string         `json:"tipoOperacao"`
				Valor     json.Number    `json:"valor"`
				Titulo    string         `json:"titulo"`
				Descricao string         `json:"descricao"`
				Data      string         `json:"dataTransacao"`
				Detalhes  map[string]any `json:"detalhes"` // as chaves variam por tipo de transação (confirmar no sandbox)
			} `json:"transacoes"`
		}
		if err := json.Unmarshal(b, &r); err != nil {
			return out, &ErroBanco{Status: 200, Mensagem: "resposta do extrato inválida"}
		}
		for _, t := range r.Transacoes {
			v := dec(t.Valor)
			if strings.EqualFold(t.Operacao, "D") {
				v = v.Neg()
			}
			out.Lancamentos = append(out.Lancamentos, Lancamento{ID: t.ID, Data: data10(t.Data), Valor: v, Tipo: t.Tipo,
				Descricao: strings.TrimSpace(t.Titulo + " " + t.Descricao), Documento: documentoDosDetalhes(t.Detalhes)})
		}
		if r.UltimaPagina || len(r.Transacoes) == 0 {
			break
		}
	}
	return out, nil
}

func (i *inter) RegistrarWebhook(ctx context.Context, webhookURL, chavePix string) error {
	if i.cred.Cobranca {
		if _, _, err := i.chamar(ctx, http.MethodPut, "/cobranca/v3/cobrancas/webhook", nil, map[string]any{"webhookUrl": webhookURL}); err != nil {
			return err
		}
	}
	if i.cred.Pix && chavePix != "" {
		if err := i.pixWebhook(ctx, i.base, "/pix/v2", chavePix, webhookURL); err != nil {
			return err
		}
	}
	return nil
}

func (i *inter) ConsultarWebhook(ctx context.Context) (string, error) {
	if !i.cred.Cobranca {
		return "", nil
	}
	b, _, err := i.chamar(ctx, http.MethodGet, "/cobranca/v3/cobrancas/webhook", nil, nil)
	if err != nil {
		if ErroEhNaoEncontrado(err) {
			return "", nil
		}
		return "", err
	}
	var r struct {
		URL string `json:"webhookUrl"`
	}
	_ = json.Unmarshal(b, &r) //json:ok resposta do Inter ao consultar o webhook: torta vale «sem URL cadastrada»
	return r.URL, nil
}

// ErroEhNaoEncontrado diz se o erro é um 404 do banco.
func ErroEhNaoEncontrado(err error) bool {
	e, ok := err.(*ErroBanco)
	return ok && e.Status == http.StatusNotFound
}

// documentoDosDetalhes pega o CPF/CNPJ da outra parte, seja qual for o nome da chave nos detalhes (cpfCnpj, cpfCnpjPagador, cpfCnpjRecebedor...).
func documentoDosDetalhes(d map[string]any) string {
	chaves := make([]string, 0, len(d))
	for k := range d {
		chaves = append(chaves, k)
	}
	sort.Strings(chaves)
	for _, k := range chaves {
		if v, ok := d[k].(string); ok && strings.Contains(strings.ToLower(k), "cpfcnpj") && strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}
