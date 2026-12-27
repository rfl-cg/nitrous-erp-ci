package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/br"
	pt "nitrous/api/internal/platform/texto"
)

// Cliente do Bradesco (CON-02c): API de Cobrança Registrada com boleto híbrido (boleto com QR Pix no mesmo título), consulta e baixa do título,
// no portal https://developers.bradesco.com.br (gateway openapi.bradesco.com.br), com OAuth2 client_credentials sobre mTLS (o certificado da
// integração identifica a aplicação; client_id e client_secret vêm do portal de APIs).
//
// Fontes: a documentação oficial (portal do desenvolvedor e Manual de Integração da Cobrança) exige login e não se deixa ler por robô. Os
// caminhos, os campos e o desenho da autenticação vieram de integrações públicas de código aberto, só para conferir nomes (nenhum código
// foi copiado): ACBr (github.com/frones/ACBr: ACBrBoletoW_Bradesco.pas e ACBrBoletoRet_Bradesco.pas, ramo «portal developers» com
// certificado, que o ACBr trata separado do ramo «legado» com JWT assinado) e as discussões do fórum do ACBr sobre o boleto híbrido do
// Bradesco (projetoacbr.com.br, tópico «Implementar Boleto Hibrido Bradesco»). Tudo marcado «confirmar» precisa ser conferido no sandbox do
// Bradesco antes de qualquer uso real (docs/modulos/integracoes.md e PENDENCIAS.md).
//
// Particularidades:
//   - token: POST em /auth/server-mtls/v2/token com grant_type, client_id e client_secret (formulário, mTLS); sem escopos (confirmar);
//   - o beneficiário é o CNPJ da conexão (campo «convênio»), o produto é a carteira (campo «carteira», por exemplo 9) e a negociação é a
//     agência (4) mais a conta sem o dígito da conta bancária (11 posições na consulta e na baixa, 18 na emissão);
//   - o nosso número é nosso: os 11 últimos dígitos da referência da empresa, mais o dígito (módulo 11, base 7, sobre carteira e nosso
//     número). O código da cobrança é conhecido antes da emissão, então a busca de uma emissão sem resposta é uma consulta (como no BB);
//   - a API só emite boleto com Pix (contrato com o produto de cobrança com QR code habilitado, indicador 182 no contrato do cliente):
//     Pix cobrança avulso, aviso de Pix e extrato por API não fazem parte desta integração; o pagamento chega pela consulta periódica;
//   - a API exige contrato que só o cliente tem (negociação de cobrança ativa, credenciais do portal e certificado): por isso a conexão
//     nasce desligada (Info.DesligadoPorPadrao) e o banco simulado segue funcionando em desenvolvimento.

const (
	bradescoAPIProd    = "https://openapi.bradesco.com.br"
	bradescoAPISandbox = "https://openapisandbox.prebanco.com.br"
	bradescoToken      = "/auth/server-mtls/v2/token"
	bradescoRegistro   = "/boleto-hibrido/cobranca-registro/v1/gerarBoleto"
	bradescoConsulta   = "/boleto/cobranca-registro/v1/titulo-consultar"
	bradescoBaixa      = "/boleto/cobranca-registro/v1/titulo-baixar"
	bradescoBaixaCod   = "57" // código da baixa a pedido do beneficiário (confirmar)
	bradescoCodBanco   = 237
)

func init() {
	Registrar(BancoBradesco, func(c Credenciais, o Opcoes) (Banco, error) { return NovoBradesco(c, o) })
	RegistrarInfo(Info{Codigo: BancoBradesco, Nome: "Bradesco", SeuNumeroMax: 11, ExigeConta: true, GravaConvenio: true, Validar: validarBradesco, ValidarDaConta: validarContaBradesco, SemPix: true, SoCobrancaInicial: true, DesligadoPorPadrao: true})
}

type bradesco struct {
	*nucleo
	sandbox bool
}

// NovoBradesco monta o cliente. CNPJ do beneficiário, carteira, agência e conta são obrigatórios.
func NovoBradesco(c Credenciais, o Opcoes) (Banco, error) {
	if err := validarBradesco(c); err != nil {
		return nil, err
	}
	n, err := novoNucleo(c, o, bradescoAPIProd)
	if err != nil {
		return nil, err
	}
	b := &bradesco{nucleo: n, sandbox: c.Ambiente == Sandbox}
	if b.sandbox && o.BaseURL == "" {
		n.base = bradescoAPISandbox
	}
	n.pedirToken = b.pedirToken
	return b, nil
}

// validarBradesco confere o que o Bradesco exige da conexão além do par certificado e chave.
func validarBradesco(c Credenciais) error {
	if !br.SoDigitos(c.Convenio) || !br.ValidCNPJ(c.Convenio) {
		return fmt.Errorf("informe o CNPJ do beneficiário (14 dígitos, o titular do contrato de cobrança do Bradesco)")
	}
	return validarContaBradesco(c.Agencia, c.Conta, c.Carteira)
}

// antesDoHifen devolve o texto até o hífen («12345-6» → «12345»): a negociação do Bradesco leva agência e conta sem o dígito.
func antesDoHifen(s string) string {
	if i := strings.IndexByte(s, '-'); i >= 0 {
		s = s[:i]
	}
	return br.Digits(s)
}

// validarContaBradesco confere agência (até 4 dígitos), conta sem o dígito (até 7) e carteira (produto, até 3 dígitos).
func validarContaBradesco(agencia, conta, carteira string) error {
	if a := antesDoHifen(agencia); a == "" || len(a) > 4 {
		return fmt.Errorf("informe a agência do Bradesco (até 4 dígitos, sem o dígito) na conta bancária")
	}
	if n := antesDoHifen(conta); n == "" || len(n) > 7 {
		return fmt.Errorf("informe a conta do Bradesco (até 7 dígitos; o dígito vem depois do hífen) na conta bancária")
	}
	if !codigoNumerico(carteira, 3) {
		return fmt.Errorf("informe a carteira de cobrança do Bradesco (produto, por exemplo 9)")
	}
	return nil
}

func (b *bradesco) Codigo() string { return BancoBradesco }

// pedirToken: formulário com grant_type, client_id e client_secret, sobre mTLS.
func (b *bradesco) pedirToken(ctx context.Context) (*http.Request, error) {
	form := url.Values{"grant_type": {"client_credentials"}, "client_id": {b.cred.ClientID}, "client_secret": {b.cred.ClientSecret}}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, b.alvo(b.base)+bradescoToken, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	return req, nil
}

func (b *bradesco) produto() string { return strings.TrimLeft(br.Digits(b.cred.Carteira), "0") }

// negociacao: agência (4) + conta sem dígito, com a conta completada com zeros até largura-4 (11 na consulta e na baixa, 18 na emissão).
func (b *bradesco) negociacao(largura int) string {
	return padEsq(antesDoHifen(b.cred.Agencia), 4) + padEsq(antesDoHifen(b.cred.Conta), largura-4)
}

// beneficiario parte o CNPJ como as chamadas pedem: raiz (8), filial (4) e controle (2).
func (b *bradesco) beneficiario() (raiz, filial, controle string) {
	d := br.Digits(b.cred.Convenio)
	return d[:8], d[8:12], d[12:14]
}

// bradescoNossoNumero: os 11 últimos dígitos da referência da empresa (o código da cobrança no Nitrous).
func bradescoNossoNumero(seuNumero string) string {
	return padEsq(br.Digits(SeuNumeroDoBanco(BancoBradesco, seuNumero)), 11)
}

// bradescoDV é o dígito do nosso número (vai no título emitido e em Cobranca.NossoNumero; confirmar se a consulta e a baixa o usam: hoje usam só os 11 dígitos): módulo 11 com pesos 2 a 7 (da direita), sobre a carteira com 2 dígitos e o nosso número;
// resto 0 dá «0», resto 1 dá «P», os demais, 11 menos o resto (confirmar no sandbox).
func bradescoDV(carteira, nosso string) string {
	base := padEsq(strings.TrimLeft(carteira, "0"), 2) + nosso
	soma, peso := 0, 2
	for i := len(base) - 1; i >= 0; i-- {
		soma += int(base[i]-'0') * peso
		if peso++; peso > 7 {
			peso = 2
		}
	}
	switch r := soma % 11; r {
	case 0:
		return "0"
	case 1:
		return "P"
	default:
		return strconv.Itoa(11 - r)
	}
}

func dataBradesco(t time.Time) string { return t.Format("02.01.2006") }

// lerDataBradesco lê a data como o banco a devolve: só dígitos (ddmmaaaa, com ou sem pontuação) ou ISO (aaaa-mm-dd, com hora opcional).
func lerDataBradesco(s string) time.Time {
	s = strings.TrimSpace(s)
	if t := data10(s); !t.IsZero() {
		return t
	}
	if d := br.Digits(s); len(d) >= 8 {
		if t, err := time.Parse("02012006", d[:8]); err == nil {
			return t
		}
	}
	return time.Time{}
}

func centavos(d decimal.Decimal) int64 { return d.Shift(2).Round(0).IntPart() }

func (b *bradesco) EmitirCobranca(ctx context.Context, p CobrancaPedido) (string, error) {
	doc := br.Digits(p.Pagador.Documento)
	tipo := "1"
	if len(doc) == 14 {
		tipo = "2"
	}
	cep := br.Digits(p.Pagador.CEP)
	cepA, cepB := padEsq(cep, 8)[:5], padEsq(cep, 8)[5:]
	emissao := p.Emissao
	if emissao.IsZero() {
		emissao = time.Now().In(brasilia)
	}
	raiz, filial, controle := b.beneficiario()
	nosso := bradescoNossoNumero(p.SeuNumero)
	seu := SeuNumeroDoBanco(BancoBradesco, p.SeuNumero)
	corpo := map[string]any{
		"registrarTitulo": 1, "codUsuario": "APISERVIC", "nroCpfCnpjBenef": raiz, "filCpfCnpjBenef": filial, "digCpfCnpjBenef": controle,
		"tipoAcesso": 2, "cpssoaJuridContr": 0, "ctpoContrNegoc": 0, "nseqContrNegoc": 0, "cidtfdProdCobr": b.produto(), "cnegocCobr": b.negociacao(18),
		"codigoBanco": bradescoCodBanco, "filler": "", "eNseqContrNegoc": 0, "tipoRegistro": 1, "cprodtServcOper": 0,
		"ctitloCobrCdent": nosso + bradescoDV(b.produto(), nosso), "ctitloCliCdent": seu,
		"demisTitloCobr": dataBradesco(emissao), "dvctoTitloCobr": dataBradesco(p.Vencimento), "cidtfdTpoVcto": 0, "cindcdEconmMoeda": "9",
		"vnmnalTitloCobr": centavos(p.Valor), "qmoedaNegocTitlo": 0, "cespceTitloCobr": 2, "cindcdAceitSacdo": "N", "ctpoProteTitlo": 0, "ctpoPrzProte": 0,
		"ctpoProteDecurs": 0, "ctpoPrzDecurs": 0, "cctrlPartcTitlo": 0, "cformaEmisPplta": "02", "cindcdPgtoParcial": "N", "qtdePgtoParcial": 0, "filler1": "",
		"ctpoPrzCobr": 0, "pdescBonifPgto": "", "vdescBonifPgto": "", "dlimBonifPgto": "", "vabtmtTitloCobr": 0, "viofPgtoTitlo": 0, "filler2": "",
		"isacdoTitloCobr": pt.LimitarAparando(p.Pagador.Nome, 70), "elogdrSacdoTitlo": pt.LimitarAparando(p.Pagador.Endereco, 40), "enroLogdrSacdo": strconv.Itoa(numeroDoEndereco(p.Pagador.Endereco)),
		"ecomplLogdrSacdo": "", "ccepSacdoTitlo": cepA, "ccomplCepSacdo": cepB, "ebairoLogdrSacdo": pt.LimitarAparando(p.Pagador.Bairro, 40), "imunSacdoTitlo": pt.LimitarAparando(p.Pagador.Cidade, 30),
		"csglUfSacdo": strings.ToUpper(pt.LimitarAparando(p.Pagador.UF, 2)), "indCpfCnpjSacdo": tipo, "nroCpfCnpjSacdo": doc, "renderEletrSacdo": "", "cdddFoneSacdo": "", "cfoneSacdoTitlo": "",
		"bancoDeb": 0, "agenciaDeb": 0, "agenciaDebDv": 0, "contaDeb": 0, "bancoCentProt": 0, "agenciaDvCentPr": 0,
		"isacdrAvalsTitlo": "", "nroCpfCnpjSacdr": "0", "ccepSacdrTitlo": "0", "ccomplCepSacdr": "0", "elogdrSacdrAvals": "", "enroLogdrSacdr": "0", "ecomplLogdrSacdr": "",
		"ebairoLogdrSacdr": "", "imunSacdrAvals": "", "csglUfSacdr": "", "indCpfCnpjSacdr": "0", "renderEletrSacdr": "", "cdddFoneSacdr": "0", "cfoneSacdrTitlo": "0",
		"filler3": 0, "fase": 1, "cindcdCobrMisto": "S", "ialiasAdsaoCta": "", "iconcPgtoSpi": "", "caliasAdsaoCta": "", "ilinkGeracQrcd": "", "wqrcdPdraoMercd": "",
		"validadeAposVencimento": "", "filler4": "", "idLoc": "",
	}
	if p.MultaPct.IsPositive() { // percentual a partir de 1 dia após o vencimento
		corpo["pmultaAplicVcto"], corpo["vmultaAtrsoPgto"], corpo["qdiaInicMulta"] = dinheiro(p.MultaPct), 0, 1
	} else {
		corpo["pmultaAplicVcto"], corpo["vmultaAtrsoPgto"], corpo["qdiaInicMulta"] = 0, 0, 0
	}
	if p.MoraMensalPc.IsPositive() { // percentual ao mês (o campo recebe o percentual com 2 casas; confirmar a escala no sandbox)
		corpo["ptxJuroVcto"], corpo["vdiaJuroMora"], corpo["qdiaInicJuro"] = dinheiro(p.MoraMensalPc), 0, 1
	} else {
		corpo["ptxJuroVcto"], corpo["vdiaJuroMora"], corpo["qdiaInicJuro"] = 0, 0, 0
	}
	r, st, err := b.chamarEm(ctx, b.base, http.MethodPost, bradescoRegistro, nil, corpo)
	if err != nil {
		return "", err
	}
	var out map[string]any
	if jerr := json.Unmarshal(r, &out); jerr != nil {
		return "", &ErroBanco{Status: st, Mensagem: "resposta de emissão inválida"}
	}
	if st == http.StatusMultiStatus { // 207: o banco recusou campos do título
		return "", &ErroBanco{Status: http.StatusBadRequest, Mensagem: motivoBradesco(r)}
	}
	if texto(out["ctitloCobrCdent"]) == "" && texto(out["linhaDig10"]) == "" {
		return "", &ErroBanco{Status: st, Mensagem: "resposta de emissão inválida"}
	}
	return nosso, nil
}

// motivoBradesco lê o primeiro motivo de recusa de uma resposta 207/400 («details»: [{name, value}] primeiro; senão a mensagem geral).
func motivoBradesco(corpo []byte) string {
	var e struct {
		Details []struct{ Value string } `json:"details"`
	}
	_ = json.Unmarshal(corpo, &e) //json:ok corpo de erro do Bradesco: se vier torto, a mensagem cai no texto padrão
	if len(e.Details) > 0 && strings.TrimSpace(e.Details[0].Value) != "" {
		return corpo200(e.Details[0].Value)
	}
	if e, ok := erroDe(http.StatusBadRequest, corpo, 0).(*ErroBanco); ok && e.Mensagem != "" {
		return e.Mensagem
	}
	return "o Bradesco recusou o título"
}

func corpo200(s string) string { return pt.LimitarAparando(s, 200) }

// situacaoBradesco traduz a situação do título («Liquidado», «Em aberto», «Vencido», «Baixado»...; confirmar a lista no sandbox).
func situacaoBradesco(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	switch {
	case textoPago(s, "liquid", "pago"):
		return CobRecebida
	case strings.Contains(s, "baix"), strings.Contains(s, "cancel"):
		return CobCancelada
	case strings.Contains(s, "expir"):
		return CobExpirada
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

func (b *bradesco) chaveTitulo(nosso string) map[string]any {
	raiz, filial, controle := b.beneficiario()
	return map[string]any{"cpfCnpj": map[string]any{"cpfCnpj": raiz, "filial": filial, "controle": controle}, "produto": b.produto(),
		"negociacao": b.negociacao(11), "nossoNumero": nosso, "sequencia": "0"}
}

func (b *bradesco) ConsultarCobranca(ctx context.Context, codigo string) (Cobranca, error) {
	corpo := b.chaveTitulo(codigo)
	corpo["status"] = 0
	r, _, err := b.chamarEm(ctx, b.base, http.MethodPost, bradescoConsulta, nil, corpo)
	if err != nil {
		return Cobranca{}, err
	}
	d := json.NewDecoder(strings.NewReader(string(r)))
	d.UseNumber()
	var m map[string]any
	if err := d.Decode(&m); err != nil {
		return Cobranca{}, &ErroBanco{Status: 200, Mensagem: "resposta da consulta inválida"}
	}
	if l, ok := m["content"].([]any); ok { // lista com o título no primeiro item
		if len(l) == 0 {
			return Cobranca{}, &ErroBanco{Status: http.StatusNotFound, Mensagem: "título não encontrado"}
		}
		m, _ = l[0].(map[string]any)
	}
	if m == nil {
		return Cobranca{}, &ErroBanco{Status: 200, Mensagem: "resposta da consulta inválida"}
	}
	sit := pt.Primeiro(texto(m["situacao"]), texto(m["descricaoSituacao"]), texto(m["codStatus10"]))
	out := Cobranca{Codigo: codigo, SeuNumero: pt.Primeiro(texto(m["seuNumero"]), texto(m["snumero10"])), NossoNumero: codigo + bradescoDV(b.produto(), codigo), SituacaoBanco: sit, Situacao: situacaoBradesco(sit),
		CodigoBarras: br.Digits(pt.Primeiro(texto(m["codigoBarras"]), texto(m["codBarras10"]))), LinhaDigitavel: br.Digits(pt.Primeiro(texto(m["linhaDigitavel"]), texto(m["linhaDig10"]))),
		TxID: texto(m["iconcPgtoSpi"]), PixCopiaECola: pt.Primeiro(texto(m["wqrcdPdraoMercd"]), texto(m["qrCode"])), ValorNominal: dec(texto(m["valorNominal"])),
		Vencimento: lerDataBradesco(pt.Primeiro(texto(m["dataVencimento"]), texto(m["dataVencto10"]))), OrigemRecebimento: "BOLETO"}
	if out.Situacao == CobRecebida {
		out.ValorRecebido = dec(texto(m["valorTotalRecebimento"]))
		out.RecebidoEm = lerDataBradesco(pt.Primeiro(texto(m["dataHoraSituacao"]), texto(m["dataRecebimento"])))
		if !out.ValorRecebido.IsPositive() || !valorPlausivel(out.ValorRecebido, out.ValorNominal) { // nunca baixa com o valor nominal no lugar do pago: sem o valor, fica para conferência de uma pessoa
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

// BuscarCobranca: o código é conhecido antes da emissão (11 últimos dígitos do seuNumero), então basta consultá-lo; título inexistente = vazio.
func (b *bradesco) BuscarCobranca(ctx context.Context, seuNumero string, _, _ time.Time) (string, error) {
	cod := bradescoNossoNumero(seuNumero)
	if _, err := b.ConsultarCobranca(ctx, cod); err != nil {
		if tituloInexistente(err) {
			return "", nil
		}
		return "", err
	}
	return cod, nil
}

// CancelarCobranca: baixa a pedido do beneficiário.
func (b *bradesco) CancelarCobranca(ctx context.Context, codigo, _ string) error {
	corpo := b.chaveTitulo(codigo)
	corpo["codigoBaixa"] = bradescoBaixaCod
	_, _, err := b.chamarEm(ctx, b.base, http.MethodPost, bradescoBaixa, nil, corpo)
	return err
}

func (b *bradesco) PDFCobranca(context.Context, string) ([]byte, error) {
	return nil, &ErroBanco{Status: 422, Mensagem: "o Bradesco não oferece o PDF do boleto por esta integração; use a linha digitável ou o Pix copia e cola"}
}

func (b *bradesco) CriarPix(context.Context, PixPedido) (Pix, error) {
	return Pix{}, &ErroBanco{Status: 422, Mensagem: "o Bradesco só emite o boleto com Pix por esta integração; o Pix cobrança avulso não está disponível"}
}

func (b *bradesco) ConsultarPix(context.Context, string) (Pix, error) {
	return Pix{}, &ErroBanco{Status: 422, Mensagem: "o Bradesco só emite o boleto com Pix por esta integração; o Pix cobrança avulso não está disponível"}
}

func (b *bradesco) Extrato(context.Context, time.Time, time.Time) (Extrato, error) {
	return Extrato{}, &ErroBanco{Status: 422, Mensagem: "o Bradesco não oferece o extrato por esta integração; use o arquivo OFX na conciliação"}
}

// RegistrarWebhook: não há aviso de pagamento nesta integração; o boleto é conferido pela consulta periódica.
func (b *bradesco) RegistrarWebhook(context.Context, string, string) error { return nil }

func (b *bradesco) ConsultarWebhook(context.Context) (string, error) { return "", nil }
