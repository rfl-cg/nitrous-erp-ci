package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/br"
	pt "nitrous/api/internal/platform/texto"
)

// Cliente do Sicredi (CON-02d): API de Cobrança (boleto registrado, com Pix quando o contrato tem o «boleto híbrido»), consulta por nosso
// número e baixa do título, no portal do desenvolvedor https://developers.sicredi.com.br (gateway api-parceiro.sicredi.com.br).
//
// Fontes (lidas em 03/12/2026, sem login): documentação oficial pública «API Cobrança Sicredi - Informações Gerais»
// (developers.sicredi.com.br/public/docs/getting-started-billing) e «Cadastrar Boleto»
// (developers.sicredi.com.br/public/reference/cadastrarboleto); o catálogo de APIs do portal marca a Cobrança como «sem mTLS». A consulta e
// a baixa foram conferidas só pelos exemplos da documentação de início e por integrações públicas de código aberto (SDK PHP
// betocampoy/champs-sdk-sicredi, MIT), só para conferir nomes (nenhum código foi copiado). Os campos do retorno da consulta (situação,
// dadosLiquidacao) e a escala dos valores ficam «confirmar» no sandbox (docs/modulos/integracoes.md e PENDENCIAS.md).
//
// Particularidades:
//   - autenticação própria: OAuth2 «password» (não client_credentials), POST em /auth/openapi/token com formulário grant_type, username
//     (código do beneficiário, 5 dígitos, mais a cooperativa, 4 dígitos), password (código de acesso gerado no Internet Banking) e scope
//     «cobranca», mais os cabeçalhos x-api-key (chave da aplicação no portal) e context «COBRANCA». O token vale uns 5 minutos (lido da
//     resposta). Sem certificado: Info.SemCertificado;
//   - na conexão, a chave da aplicação vai no campo client_id, o código de acesso no client_secret, o código do beneficiário no campo
//     «convênio», o posto (2 dígitos) no campo «carteira» e a cooperativa é a agência da conta bancária;
//   - toda chamada leva Authorization, x-api-key, cooperativa e posto; o código do beneficiário vai no corpo (emissão), na query (consulta)
//     e no cabeçalho (baixa);
//   - o nosso número (9 dígitos) é gerado pelo banco e volta na emissão; a consulta é por ele. Não há busca pela referência (seuNumero),
//     então uma emissão sem resposta pede conferência de uma pessoa (Info.SemBusca);
//   - o boleto híbrido (tipoCobranca HIBRIDO) precisa da modalidade habilitada no Portal PJ; informar início de juros ou multa o converte em
//     boleto normal, por isso só se enviam os percentuais. Sem a modalidade o boleto sai sem QR (confirmar a resposta no sandbox);
//   - o aviso (webhook) existe só em produção, sem assinatura e com corpo não publicado: esta integração confere a baixa pela consulta
//     periódica, e o aviso só vale quando o Nitrous consulta o título no banco (a orientação do próprio Sicredi);
//   - a API exige contrato que só o cliente tem (cobrança na modalidade API, código do beneficiário, código de acesso e chave da aplicação):
//     por isso a conexão nasce desligada (Info.DesligadoPorPadrao) e o banco simulado segue funcionando em desenvolvimento;
//   - Pix cobrança avulso e extrato ficam fora (a API Pix do Sicredi é outra, com mTLS): Info.SemPix.

const (
	sicrediAPIProd    = "https://api-parceiro.sicredi.com.br"
	sicrediAPISandbox = "https://api-parceiro.sicredi.com.br/sb"
	sicrediToken      = "/auth/openapi/token"
	sicrediBoletos    = "/cobranca/boleto/v1/boletos"
	sicrediEspecieDM  = "DUPLICATA_MERCANTIL_INDICACAO"
)

func init() {
	Registrar(BancoSicredi, func(c Credenciais, o Opcoes) (Banco, error) { return NovoSicredi(c, o) })
	RegistrarInfo(Info{Codigo: BancoSicredi, Nome: "Sicredi", SeuNumeroMax: 10, ExigeConta: true, GravaConvenio: true, Validar: validarSicredi, ValidarDaConta: validarContaSicredi, SemCertificado: true, SemBusca: true, SemPix: true, SoCobrancaInicial: true, DesligadoPorPadrao: true})
}

type sicredi struct {
	*nucleo
}

// NovoSicredi monta o cliente. Chave da aplicação, código de acesso, código do beneficiário, cooperativa e posto são obrigatórios.
func NovoSicredi(c Credenciais, o Opcoes) (Banco, error) {
	if err := validarSicredi(c); err != nil {
		return nil, err
	}
	if strings.TrimSpace(c.ClientID) == "" || strings.TrimSpace(c.ClientSecret) == "" {
		return nil, fmt.Errorf("informe a chave da aplicação (x-api-key) e o código de acesso do Sicredi")
	}
	n, err := novoNucleoSemCert(c, o, sicrediAPIProd)
	if err != nil {
		return nil, err
	}
	b := &sicredi{nucleo: n}
	if c.Ambiente == Sandbox && o.BaseURL == "" {
		n.base = sicrediAPISandbox
	}
	n.pedirToken = b.pedirToken
	n.cabecalhos = func(req *http.Request) {
		req.Header.Set("x-api-key", c.ClientID)
		req.Header.Set("cooperativa", b.cooperativa())
		req.Header.Set("posto", b.posto())
	}
	return b, nil
}

// validarSicredi confere o que o Sicredi exige da conexão: código do beneficiário (5 dígitos), cooperativa e posto.
func validarSicredi(c Credenciais) error {
	if !br.DigitosExatos(c.Convenio, 5) || br.SoZeros(c.Convenio) {
		return fmt.Errorf("informe o código do beneficiário do Sicredi (5 dígitos, dado pela cooperativa na contratação da cobrança)")
	}
	return validarContaSicredi(c.Agencia, c.Conta, c.Carteira)
}

// validarContaSicredi confere a cooperativa (agência, 4 dígitos), a conta (só precisa existir) e o posto (1 ou 2 dígitos, campo «carteira»).
func validarContaSicredi(agencia, conta, posto string) error {
	if a := br.Digits(agencia); len(a) != 4 {
		return fmt.Errorf("informe a cooperativa do Sicredi (4 dígitos) no campo Agência da conta bancária")
	}
	if n := br.Digits(conta); n == "" || len(n) > 12 || br.SoZeros(n) || !br.SoDigitos(strings.ReplaceAll(conta, "-", "")) {
		return fmt.Errorf("informe a conta corrente do Sicredi, com o dígito, na conta bancária")
	}
	if !codigoNumerico(posto, 2) {
		return fmt.Errorf("informe o posto do Sicredi (1 ou 2 dígitos, por exemplo 03) no campo carteira")
	}
	return nil
}

func (b *sicredi) Codigo() string { return BancoSicredi }

func (b *sicredi) cooperativa() string { return br.Digits(b.cred.Agencia) }
func (b *sicredi) posto() string       { return padEsq(br.Digits(b.cred.Carteira), 2) }

// pedirToken: formulário «password» com usuário = beneficiário + cooperativa e senha = código de acesso.
func (b *sicredi) pedirToken(ctx context.Context) (*http.Request, error) {
	form := url.Values{"grant_type": {"password"}, "username": {br.Digits(b.cred.Convenio) + b.cooperativa()}, "password": {b.cred.ClientSecret}, "scope": {"cobranca"}}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, b.alvo(b.base)+sicrediToken, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("x-api-key", b.cred.ClientID)
	req.Header.Set("context", "COBRANCA")
	return req, nil
}

func (b *sicredi) EmitirCobranca(ctx context.Context, p CobrancaPedido) (string, error) {
	doc := br.Digits(p.Pagador.Documento)
	tipo := "PESSOA_FISICA"
	if len(doc) == 14 {
		tipo = "PESSOA_JURIDICA"
	}
	dias := p.DiasAgenda
	if dias <= 0 {
		dias = 30
	}
	pagador := map[string]any{"tipoPessoa": tipo, "documento": doc, "nome": pt.LimitarAparando(p.Pagador.Nome, 40), "endereco": pt.LimitarAparando(p.Pagador.Endereco, 40), "cidade": pt.LimitarAparando(p.Pagador.Cidade, 40),
		"uf": strings.ToUpper(pt.LimitarAparando(p.Pagador.UF, 2)), "cep": padEsq(br.Digits(p.Pagador.CEP), 8)}
	corpo := map[string]any{"tipoCobranca": "HIBRIDO", "codigoBeneficiario": br.Digits(b.cred.Convenio), "pagador": pagador, "especieDocumento": sicrediEspecieDM,
		"seuNumero": SeuNumeroDoBanco(BancoSicredi, p.SeuNumero), "dataVencimento": p.Vencimento.Format("2006-01-02"), "valor": dinheiro(p.Valor), "validadeAposVencimento": dias}
	if p.MultaPct.IsPositive() {
		corpo["tipoMulta"], corpo["multa"] = "B - PERCENTUAL", dinheiro(p.MultaPct)
	}
	if p.MoraMensalPc.IsPositive() {
		corpo["tipoJuros"], corpo["tipoJurosPercentual"], corpo["juros"] = "B - PERCENTUAL", "MENSAL", dinheiro(p.MoraMensalPc)
	}
	var msgs []string
	for _, m := range p.Mensagens {
		if m = pt.LimitarAparando(m, 80); m != "" && len(msgs) < 4 {
			msgs = append(msgs, m)
		}
	}
	if len(msgs) > 0 {
		corpo["mensagens"] = msgs
	}
	r, st, err := b.chamarEm(ctx, b.base, http.MethodPost, sicrediBoletos, nil, corpo)
	if err != nil {
		return "", err
	}
	var out struct {
		NossoNumero string `json:"nossoNumero"`
	}
	if jerr := json.Unmarshal(r, &out); jerr != nil || br.Digits(out.NossoNumero) == "" {
		return "", &ErroBanco{Status: st, Mensagem: "resposta de emissão inválida"}
	}
	return br.Digits(out.NossoNumero), nil
}

// situacaoSicredi traduz a situação do boleto («EM CARTEIRA», «EM CARTEIRA PIX», «LIQUIDADO», «LIQUIDADO PIX», «BAIXADO POR SOLICITACAO»...; a lista
// vem da documentação e de integrações abertas; confirmar no sandbox).
func situacaoSicredi(s string) string {
	s = strings.ToUpper(strings.TrimSpace(s))
	switch {
	case s == "":
		return CobEmitindo
	case strings.HasPrefix(s, "LIQUIDADO"):
		return CobRecebida
	case strings.HasPrefix(s, "BAIXADO"):
		return CobCancelada
	case strings.Contains(s, "PROTEST"), strings.Contains(s, "CARTORIO"):
		return CobProtesto
	case strings.HasPrefix(s, "REJEIT"):
		return CobFalha
	case strings.HasPrefix(s, "VENCIDO"):
		return CobAtrasada
	}
	return CobAReceber // EM CARTEIRA, EM CARTEIRA PIX, NEGATIVADO
}

// lerDataSicredi lê a data como o banco a devolve: ISO com hora e fuso (2026-11-16T22:01:43-03:00) ou só a data.
func lerDataSicredi(s string) time.Time {
	s = strings.TrimSpace(s)
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t.In(brasilia)
	}
	return data10(s)
}

func (b *sicredi) ConsultarCobranca(ctx context.Context, codigo string) (Cobranca, error) {
	q := url.Values{"codigoBeneficiario": {br.Digits(b.cred.Convenio)}, "nossoNumero": {codigo}}
	r, _, err := b.chamarEm(ctx, b.base, http.MethodGet, sicrediBoletos, q, nil)
	if err != nil {
		return Cobranca{}, err
	}
	d := json.NewDecoder(strings.NewReader(string(r)))
	d.UseNumber()
	var m map[string]any
	if err := d.Decode(&m); err != nil || m == nil {
		return Cobranca{}, &ErroBanco{Status: 200, Mensagem: "resposta da consulta inválida"}
	}
	sit := texto(m["situacao"])
	out := Cobranca{Codigo: codigo, SeuNumero: texto(m["seuNumero"]), NossoNumero: pt.Primeiro(texto(m["nossoNumero"]), codigo), SituacaoBanco: sit, Situacao: situacaoSicredi(sit),
		CodigoBarras: br.Digits(texto(m["codigoBarras"])), LinhaDigitavel: br.Digits(texto(m["linhaDigitavel"])), TxID: pt.Primeiro(texto(m["txId"]), texto(m["txid"])),
		PixCopiaECola: pt.Primeiro(texto(m["codigoQrCode"]), texto(m["qrCode"])), ValorNominal: dec(texto(m["valorNominal"])), Vencimento: data10(texto(m["dataVencimento"])), OrigemRecebimento: "BOLETO"}
	if strings.Contains(strings.ToUpper(sit), "PIX") {
		out.OrigemRecebimento = "PIX"
	}
	if out.Situacao == CobRecebida {
		liq, _ := m["dadosLiquidacao"].(map[string]any)
		out.ValorRecebido = dec(texto(liq["valor"]))
		out.RecebidoEm = lerDataSicredi(texto(liq["data"]))
		// nunca baixa com o valor nominal no lugar do pago; sem o valor, ou com um valor fora de escala, fica para conferência de uma pessoa
		if !out.ValorRecebido.IsPositive() || !valorPlausivel(out.ValorRecebido, out.ValorNominal) {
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

// BuscarCobranca: o Sicredi não procura pela referência (seuNumero). Vazio = desconhecida; a conferência é de uma pessoa (Info.SemBusca).
func (b *sicredi) BuscarCobranca(context.Context, string, time.Time, time.Time) (string, error) {
	return "", nil
}

// CancelarCobranca: PATCH /boletos/{nossoNumero}/baixa, com o código do beneficiário no cabeçalho (aceito de forma assíncrona: 202).
func (b *sicredi) CancelarCobranca(ctx context.Context, codigo, _ string) error {
	_, _, err := b.chamarComCabecalhos(ctx, b.base, http.MethodPatch, sicrediBoletos+"/"+url.PathEscape(codigo)+"/baixa", nil, nil, map[string]string{"codigoBeneficiario": br.Digits(b.cred.Convenio)})
	return err
}

func (b *sicredi) PDFCobranca(context.Context, string) ([]byte, error) {
	return nil, &ErroBanco{Status: 422, Mensagem: "o Sicredi não oferece o PDF do boleto por esta integração; use a linha digitável ou o Pix copia e cola"}
}

func (b *sicredi) CriarPix(context.Context, PixPedido) (Pix, error) {
	return Pix{}, &ErroBanco{Status: 422, Mensagem: "o Sicredi só emite o boleto com Pix por esta integração; o Pix cobrança avulso não está disponível"}
}

func (b *sicredi) ConsultarPix(context.Context, string) (Pix, error) {
	return Pix{}, &ErroBanco{Status: 422, Mensagem: "o Sicredi só emite o boleto com Pix por esta integração; o Pix cobrança avulso não está disponível"}
}

func (b *sicredi) Extrato(context.Context, time.Time, time.Time) (Extrato, error) {
	return Extrato{}, &ErroBanco{Status: 422, Mensagem: "o Sicredi não oferece o extrato por esta integração; use o arquivo OFX na conciliação"}
}

// RegistrarWebhook: o aviso do Sicredi (só em produção, sem assinatura) não faz parte desta integração; o boleto é conferido pela consulta periódica.
func (b *sicredi) RegistrarWebhook(context.Context, string, string) error { return nil }

func (b *sicredi) ConsultarWebhook(context.Context) (string, error) { return "", nil }
