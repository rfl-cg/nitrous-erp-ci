package sefaz

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"nitrous/api/internal/platform/br"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/beevik/etree"

	"nitrous/api/internal/fiscal"
)

// Cliente do MDF-e (modelo 58). Não há um segundo cliente: o MDF-e usa o mesmo transporte da NF-e (mTLS com o A1, HTTP/1.1,
// SOAP 1.2, limites de resposta: Cliente.postarSOAP), o mesmo assinador (Certificado.Assinar), a mesma validação XSD
// (xmlfiscal.ValidarXSD, via validarXSD) e a mesma base de URLs (urls.json). Só mudam o espaço de nomes, o elemento de dados
// (mdfeDadosMsg) e os esquemas, em schemas/mdfe. Serviços: MDFeRecepcaoSinc, MDFeConsulta, MDFeStatusServico,
// MDFeConsNaoEnc e MDFeRecepcaoEvento, todos da SVRS (Ambiente Nacional): https://dfe-portal.svrs.rs.gov.br/Mdfe/Servicos.

// ErrMDFeProducaoBloqueada: o MDF-e só opera em homologação nesta versão. A produção só abre com decisão do Rafael
// (docs/PRODUCAO.md); até lá o bloqueio é do código, não de configuração, e vale para qualquer endereço (inclusive o de teste).
var ErrMDFeProducaoBloqueada = errors.New("MDF-e: a emissão em produção está bloqueada; use o ambiente de homologação")

// mdfeProducaoLiberada é a trava da produção. Variável (e não constante) só para o teste do bloqueio conferir os dois estados.
var mdfeProducaoLiberada = false

func validarConfigMDFe(cfg Config) error {
	if cfg.Ambiente != fiscal.Homologacao && !mdfeProducaoLiberada {
		return ErrMDFeProducaoBloqueada
	}
	if br.CodigoUF(cfg.UF) == "" {
		return fmt.Errorf("UF inválida")
	}
	return nil
}

// servicosMDFe: serviço → (namespace do WSDL, operação SOAP). Namespace: http://www.portalfiscal.inf.br/mdfe/wsdl/<serviço>.
var servicosMDFe = map[string]string{
	"MDFeAutorizacao": "MDFeRecepcaoSinc",
	"MDFeConsulta":    "MDFeConsulta",
	"MDFeStatus":      "MDFeStatusServico",
	"MDFeNaoEncerr":   "MDFeConsNaoEnc",
	"MDFeEvento":      "MDFeRecepcaoEvento",
}

var operacoesMDFe = map[string]string{
	"MDFeAutorizacao": "mdfeRecepcao",
	"MDFeConsulta":    "mdfeConsultaMDF",
	"MDFeStatus":      "mdfeStatusServicoMDF",
	"MDFeNaoEncerr":   "mdfeConsNaoEnc",
	"MDFeEvento":      "mdfeRecepcaoEvento",
}

func urlMDFe(c *Cliente, servico string) (string, error) {
	if err := validarConfigMDFe(c.cfg); err != nil {
		return "", err
	}
	if u := c.cfg.URLs[servico]; u != "" {
		return u, nil
	}
	u := tabela["58/SVRS/"+strconv.Itoa(int(c.cfg.Ambiente))+"/"+servicosMDFe[servico]]
	if u == "" {
		return "", fmt.Errorf("serviço %s do MDF-e indisponível no ambiente %d", servicosMDFe[servico], c.cfg.Ambiente)
	}
	return u, nil
}

func (c *Cliente) enviarMDFe(ctx context.Context, servico string, payload []byte) (*etree.Element, []byte, error) {
	nomeWS, ok := servicosMDFe[servico]
	if !ok || c.cfg.Modelo != ModeloMDFe {
		return nil, nil, fmt.Errorf("serviço inválido")
	}
	u, err := urlMDFe(c, servico)
	if err != nil {
		return nil, nil, err
	}
	if err = c.validarPayloadMDFe(ctx, servico, payload); err != nil {
		return nil, nil, err
	}
	ns := namespaceMDFe + "/wsdl/" + nomeWS
	soap := []byte(`<soap12:Envelope xmlns:soap12="http://www.w3.org/2003/05/soap-envelope"><soap12:Body><mdfeDadosMsg xmlns="` + ns + `">` + string(payload) + `</mdfeDadosMsg></soap12:Body></soap12:Envelope>`)
	return c.postarSOAP(ctx, u, ns, operacoesMDFe[servico], soap)
}

// validarPayloadMDFe valida o que vai ao ar com o pacote oficial (sem XSD aprovada, nada é enviado). A recepção síncrona leva o
// MDFe em gzip + base64: o XML é aberto aqui e validado inteiro (esquema do documento + esquema do modal rodoviário, que o
// documento deixa passar com xs:any).
func (c *Cliente) validarPayloadMDFe(ctx context.Context, servico string, b []byte) error {
	if servico == "MDFeAutorizacao" {
		xml, err := descomprimirMDFe(b)
		if err != nil {
			return err
		}
		return c.validarMDFeAssinado(ctx, xml)
	}
	esquemas := map[string]string{"MDFeConsulta": "mdfe/consSitMDFe_v3.00.xsd", "MDFeStatus": "mdfe/consStatServMDFe_v3.00.xsd", "MDFeNaoEncerr": "mdfe/consMDFeNaoEnc_v3.00.xsd"}
	if servico == "MDFeEvento" {
		return c.validarEventoMDFe(ctx, b)
	}
	return c.validarXSD(ctx, esquemas[servico], b)
}

// validarMDFeAssinado valida o documento (com Signature e infMDFeSupl) e o grupo rodo contra os esquemas oficiais.
func (c *Cliente) validarMDFeAssinado(ctx context.Context, xml []byte) error {
	if err := c.validarXSD(ctx, "mdfe/mdfe_v3.00.xsd", xml); err != nil {
		return err
	}
	d := etree.NewDocument()
	if err := d.ReadFromBytes(xml); err != nil || d.Root() == nil {
		return fmt.Errorf("XML do MDF-e ilegível")
	}
	rodo := d.Root().FindElement("./infMDFe/infModal/rodo")
	if rodo == nil {
		return fmt.Errorf("modal rodoviário ausente no MDF-e")
	}
	cp := rodo.Copy()
	cp.CreateAttr("xmlns", namespaceMDFe)
	iso := etree.NewDocument()
	iso.SetRoot(cp)
	bm, err := iso.WriteToBytes()
	if err != nil {
		return err
	}
	return c.validarXSD(ctx, "mdfe/mdfeModalRodoviario_v3.00.xsd", bm)
}

var detalhesEventoMDFe = map[string]string{"110111": "mdfe/evCancMDFe_v3.00.xsd", "110112": "mdfe/evEncMDFe_v3.00.xsd", "110114": "mdfe/evIncCondutorMDFe_v3.00.xsd"}

// validarEventoMDFe valida o evento (esquema genérico) e o detEvento (esquema do tipo), como a NF-e faz com o seu.
func (c *Cliente) validarEventoMDFe(ctx context.Context, b []byte) error {
	if err := c.validarXSD(ctx, "mdfe/eventoMDFe_v3.00.xsd", b); err != nil {
		return err
	}
	d := etree.NewDocument()
	if err := d.ReadFromBytes(b); err != nil || d.Root() == nil {
		return fmt.Errorf("XML de evento inválido")
	}
	tipo := find(d.Root(), "tpEvento")
	if tipo == nil {
		return fmt.Errorf("tipo de evento ausente")
	}
	esquema, ok := detalhesEventoMDFe[tipo.Text()]
	if !ok {
		return fmt.Errorf("tipo de evento sem esquema suportado")
	}
	det := find(d.Root(), "detEvento")
	if det == nil || len(det.ChildElements()) != 1 {
		return fmt.Errorf("detalhe do evento ausente")
	}
	cp := det.ChildElements()[0].Copy()
	cp.CreateAttr("xmlns", namespaceMDFe)
	iso := etree.NewDocument()
	iso.SetRoot(cp)
	bd, err := iso.WriteToBytes()
	if err != nil {
		return err
	}
	return c.validarXSD(ctx, esquema, bd)
}

// MontarEnvioSincronoMDFe comprime (gzip) e codifica (base64) o MDFe assinado, como a recepção síncrona exige. A compressão não
// altera os bytes assinados.
func MontarEnvioSincronoMDFe(xml []byte) []byte {
	var z bytes.Buffer
	w := gzip.NewWriter(&z)
	_, _ = w.Write(xml)
	_ = w.Close()
	return []byte(base64.StdEncoding.EncodeToString(z.Bytes()))
}

func descomprimirMDFe(b []byte) ([]byte, error) {
	raw, err := base64.StdEncoding.DecodeString(string(b))
	if err != nil {
		return nil, fmt.Errorf("envio do MDF-e não está em base64")
	}
	r, err := gzip.NewReader(bytes.NewReader(raw))
	if err != nil {
		return nil, fmt.Errorf("envio do MDF-e não está em gzip")
	}
	defer r.Close()
	xml, err := io.ReadAll(io.LimitReader(r, 8*1024*1024))
	if err != nil {
		return nil, fmt.Errorf("envio do MDF-e ilegível")
	}
	return xml, nil
}

func requisicaoMDFe(nome string) *etree.Document {
	d := etree.NewDocument()
	e := d.CreateElement(nome)
	e.CreateAttr("xmlns", namespaceMDFe)
	e.CreateAttr("versao", versaoMDFe)
	return d
}

// RetornoMDFe é a resposta de um serviço do MDF-e.
type RetornoMDFe struct {
	CStat       int
	XMotivo     string
	Chave       string
	Protocolo   string
	Autorizado  time.Time // dhRecbto do protocolo, quando há
	XMLResposta []byte
	// XMLProt é o protMDFe da autorização (autorização e consulta), para remontar o mdfeProc quando a resposta da autorização se perdeu.
	XMLProt []byte
	// XMLProc é o documento que se guarda: mdfeProc (MDFe + protMDFe) na autorização; procEventoMDFe no evento.
	XMLProc []byte
	// Eventos são os eventos já registrados que a consulta devolveu (cancelamento, encerramento, condutores).
	Eventos []EventoRegistradoMDFe
}

// EventoRegistradoMDFe é um evento já registrado na SEFAZ, lido da consulta.
type EventoRegistradoMDFe struct {
	Tipo      string
	Sequencia int
	Protocolo string
	CStat     int
	XMLProc   []byte
}

// CStat do MDF-e (MOC 3.00b e Manual do Contribuinte): resultado final dos serviços.
const (
	CStatMDFeAutorizado = 100
	CStatMDFeCancelado  = 101
	CStatMDFeEncerrado  = 132
	CStatMDFeNaoConsta  = 217 // MDF-e não consta na base de dados da SEFAZ (consulta)
	CStatMDFeEventoOK   = 135 // evento registrado e vinculado ao MDF-e
	CStatMDFeEventoSV   = 136 // evento registrado, sem vinculação (ex.: MDF-e ainda não na base)
	CStatMDFeEventoAl   = 134 // evento registrado e vinculado com alerta
)

func retornoMDFe(e *etree.Element, raw []byte) (RetornoMDFe, error) {
	if e == nil {
		return RetornoMDFe{}, fmt.Errorf("resposta sem resultado fiscal")
	}
	v, err := strconv.Atoi(strings.TrimSpace(texto(e, "cStat")))
	if err != nil {
		return RetornoMDFe{}, fmt.Errorf("resposta sem cStat válido")
	}
	return RetornoMDFe{CStat: v, XMotivo: texto(e, "xMotivo"), Protocolo: texto(e, "nProt"), Chave: texto(e, "chMDFe"), XMLResposta: raw}, nil
}

// AutorizarMDFe assina (se o XML ainda não tem Signature), acrescenta o QR Code, valida pelo XSD e transmite à recepção
// síncrona. Devolve o mdfeProc quando autorizado (cStat 100).
func (c *Cliente) AutorizarMDFe(ctx context.Context, xml []byte, chave string) (RetornoMDFe, error) {
	if err := validarConfigMDFe(c.cfg); err != nil {
		return RetornoMDFe{}, err
	}
	if c.cfg.Modelo != ModeloMDFe {
		return RetornoMDFe{}, fmt.Errorf("cliente não configurado para MDF-e")
	}
	assinado, err := c.AssinarMDFe(xml, chave)
	if err != nil {
		return RetornoMDFe{}, err
	}
	res, raw, err := c.enviar(ctx, "MDFeAutorizacao", MontarEnvioSincronoMDFe(assinado))
	if err != nil {
		return RetornoMDFe{}, err
	}
	return processarAutorizacaoMDFe(res, raw, assinado, chave)
}

func processarAutorizacaoMDFe(res *etree.Element, raw, assinado []byte, chave string) (RetornoMDFe, error) {
	ret := find(res, "retMDFe")
	if ret == nil {
		return RetornoMDFe{}, fmt.Errorf("resposta sem retMDFe")
	}
	prot := find(ret, "protMDFe")
	if prot == nil {
		// Rejeição antes do protocolo (esquema, duplicidade, SEFAZ fora): o cStat vem no próprio retMDFe.
		return retornoMDFe(ret, raw)
	}
	r, err := retornoMDFe(find(prot, "infProt"), raw)
	if err != nil {
		return r, err
	}
	if r.Chave != chave {
		return RetornoMDFe{}, fmt.Errorf("SEFAZ devolveu protocolo de outra chave")
	}
	if r.CStat == CStatMDFeAutorizado {
		if len(r.Protocolo) != 15 {
			return RetornoMDFe{}, fmt.Errorf("autorização sem protocolo")
		}
		r.Autorizado = lerDataMDFe(texto(find(prot, "infProt"), "dhRecbto"))
		r.XMLProt = xmlDe(prot)
		if r.XMLProc, err = MontarProcMDFe(assinado, r.XMLProt); err != nil {
			return r, err
		}
	}
	return r, nil
}

func xmlDe(e *etree.Element) []byte {
	d := etree.NewDocument()
	d.SetRoot(e.Copy())
	b, _ := d.WriteToBytes()
	return b
}

// MontarProcMDFe junta o MDFe assinado ao protocolo (mdfeProc, o documento autorizado que se guarda) e confere a assinatura.
func MontarProcMDFe(assinado, protMDFe []byte) ([]byte, error) {
	nd, pd := etree.NewDocument(), etree.NewDocument()
	if err := nd.ReadFromBytes(assinado); err != nil || nd.Root() == nil {
		return nil, fmt.Errorf("XML do MDF-e ilegível")
	}
	if err := pd.ReadFromBytes(protMDFe); err != nil || pd.Root() == nil || pd.Root().Tag != "protMDFe" {
		return nil, fmt.Errorf("protocolo do MDF-e ilegível")
	}
	proc := requisicaoMDFe("mdfeProc")
	proc.Root().AddChild(nd.Root().Copy())
	proc.Root().AddChild(pd.Root().Copy())
	b, err := proc.WriteToBytes()
	if err != nil {
		return nil, err
	}
	if err = VerificarAssinatura(b, "infMDFe", nil); err != nil {
		return nil, fmt.Errorf("mdfeProc autorizado: %w", err)
	}
	return b, nil
}

func lerDataMDFe(s string) time.Time {
	for _, f := range []string{time.RFC3339, "2006-01-02T15:04:05"} {
		if t, err := time.Parse(f, strings.TrimSpace(s)); err == nil {
			return t
		}
	}
	return time.Time{}
}

// AssinarMDFe assina o MDFe (a mesma assinatura da NF-e, referência #MDFe<chave>) e coloca o infMDFeSupl com o QR Code antes da
// Signature (ordem do esquema). Idempotente: um XML que já tem Signature volta como está depois de conferido.
func (c *Cliente) AssinarMDFe(xml []byte, chave string) ([]byte, error) {
	if err := validarConfigMDFe(c.cfg); err != nil {
		return nil, err
	}
	d := etree.NewDocument()
	if err := d.ReadFromBytes(xml); err != nil || d.Root() == nil || d.Root().Tag != "MDFe" {
		return nil, fmt.Errorf("XML do MDF-e inválido")
	}
	if inf := d.Root().SelectElement("infMDFe"); inf == nil || inf.SelectAttrValue("Id", "") != "MDFe"+chave {
		return nil, fmt.Errorf("chave não confere com o XML do MDF-e")
	}
	if d.Root().SelectElement("Signature") != nil {
		if err := VerificarAssinatura(xml, "infMDFe", nil); err != nil {
			return nil, err
		}
		return xml, nil
	}
	b, err := c.cfg.Certificado.Assinar(xml, "infMDFe")
	if err != nil {
		return nil, err
	}
	d = etree.NewDocument()
	if err = d.ReadFromBytes(b); err != nil {
		return nil, err
	}
	sup := etree.NewElement("infMDFeSupl")
	tag(sup, "qrCodMDFe", QRCodeMDFe(chave, c.cfg.Ambiente))
	d.Root().InsertChildAt(1, sup)
	b, err = d.WriteToBytes()
	if err != nil {
		return nil, err
	}
	if err = VerificarAssinatura(b, "infMDFe", nil); err != nil {
		return nil, fmt.Errorf("XML final do MDF-e: %w", err)
	}
	return b, nil
}

// ConsultarMDFe consulta a situação pela chave (100 autorizado, 101 cancelado, 132 encerrado).
func (c *Cliente) ConsultarMDFe(ctx context.Context, chave string) (RetornoMDFe, error) {
	if err := validarChaveMDFe(chave); err != nil {
		return RetornoMDFe{}, err
	}
	d := requisicaoMDFe("consSitMDFe")
	numero(d.Root(), "tpAmb", int(c.cfg.Ambiente))
	tag(d.Root(), "xServ", "CONSULTAR")
	tag(d.Root(), "chMDFe", chave)
	b, _ := d.WriteToBytes()
	e, raw, err := c.enviar(ctx, "MDFeConsulta", b)
	if err != nil {
		return RetornoMDFe{}, err
	}
	ret := find(e, "retConsSitMDFe")
	r, err := retornoMDFe(ret, raw)
	if err != nil {
		return r, err
	}
	r.Chave = chave
	if p := find(ret, "protMDFe"); p != nil {
		if inf := find(p, "infProt"); inf != nil {
			r.Protocolo = texto(inf, "nProt")
			r.Autorizado = lerDataMDFe(texto(inf, "dhRecbto"))
			r.XMLProt = xmlDe(p)
		}
	}
	for _, pe := range ret.SelectElements("procEventoMDFe") {
		ev := EventoRegistradoMDFe{Tipo: texto(pe, "eventoMDFe/infEvento/tpEvento")}
		ev.Sequencia, _ = strconv.Atoi(texto(pe, "eventoMDFe/infEvento/nSeqEvento"))
		ev.Protocolo = texto(pe, "retEventoMDFe/infEvento/nProt")
		ev.CStat, _ = strconv.Atoi(texto(pe, "retEventoMDFe/infEvento/cStat"))
		nd := etree.NewDocument()
		nd.SetRoot(pe.Copy())
		ev.XMLProc, _ = nd.WriteToBytes()
		r.Eventos = append(r.Eventos, ev)
	}
	return r, nil
}

// StatusMDFe consulta o serviço (situação do autorizador).
func (c *Cliente) StatusMDFe(ctx context.Context) (RetornoMDFe, error) {
	d := requisicaoMDFe("consStatServMDFe")
	numero(d.Root(), "tpAmb", int(c.cfg.Ambiente))
	tag(d.Root(), "xServ", "STATUS")
	b, _ := d.WriteToBytes()
	e, raw, err := c.enviar(ctx, "MDFeStatus", b)
	if err != nil {
		return RetornoMDFe{}, err
	}
	return retornoMDFe(find(e, "retConsStatServMDFe"), raw)
}

// NaoEncerradosMDFe lista as chaves de MDF-e autorizados e ainda não encerrados do emitente (consulta de não encerrados).
func (c *Cliente) NaoEncerradosMDFe(ctx context.Context, cnpj string) (RetornoMDFe, []string, error) {
	if !reMDFeCNPJ.MatchString(cnpj) {
		return RetornoMDFe{}, nil, fmt.Errorf("CNPJ inválido")
	}
	d := requisicaoMDFe("consMDFeNaoEnc")
	numero(d.Root(), "tpAmb", int(c.cfg.Ambiente))
	tag(d.Root(), "xServ", "CONSULTAR NÃO ENCERRADOS")
	tag(d.Root(), "CNPJ", cnpj)
	b, _ := d.WriteToBytes()
	e, raw, err := c.enviar(ctx, "MDFeNaoEncerr", b)
	if err != nil {
		return RetornoMDFe{}, nil, err
	}
	ret := find(e, "retConsMDFeNaoEnc")
	r, err := retornoMDFe(ret, raw)
	var chaves []string
	if ret != nil {
		for _, inf := range ret.SelectElements("infMDFe") {
			if k := texto(inf, "chMDFe"); k != "" {
				chaves = append(chaves, k)
			}
		}
	}
	return r, chaves, err
}

// EventoMDFe é um evento do emitente: cancelamento (110111), encerramento (110112) ou inclusão de condutor (110114).
type EventoMDFe struct {
	Chave         string
	Tipo          string
	Sequencia     int // 1 no cancelamento e no encerramento; 1 a 99 na inclusão de condutor
	Data          time.Time
	Protocolo     string // nProt da autorização (cancelamento e encerramento)
	Justificativa string // 15 a 255 caracteres (cancelamento)
	// Encerramento
	DataEncerramento time.Time
	UFEncerramento   string
	MunEncerramento  string // código IBGE de 7 dígitos
	// Inclusão de condutor
	CondutorNome string
	CondutorCPF  string
}

// EventoMDFe assina e envia o evento ao MDFeRecepcaoEvento. 135 e 136 registram o evento.
func (c *Cliente) EventoMDFe(ctx context.Context, v EventoMDFe) (RetornoMDFe, error) {
	if err := validarConfigMDFe(c.cfg); err != nil {
		return RetornoMDFe{}, err
	}
	if err := validarChaveMDFe(v.Chave); err != nil {
		return RetornoMDFe{}, err
	}
	if v.Chave[:2] != br.CodigoUF(c.cfg.UF) {
		return RetornoMDFe{}, fmt.Errorf("chave incompatível com a UF do emissor")
	}
	if v.Data.IsZero() || v.Sequencia < 1 || v.Sequencia > 99 {
		return RetornoMDFe{}, fmt.Errorf("sequência ou data do evento inválida")
	}
	switch v.Tipo {
	case "110111":
		if l := utf8.RuneCountInString(strings.TrimSpace(v.Justificativa)); l < 15 || l > 255 || v.Sequencia != 1 || !br.DigitosExatos(v.Protocolo, 15) {
			return RetornoMDFe{}, fmt.Errorf("cancelamento exige protocolo de 15 dígitos e justificativa de 15 a 255 caracteres")
		}
	case "110112":
		if v.Sequencia != 1 || !br.DigitosExatos(v.Protocolo, 15) || !reMDFeMun.MatchString(v.MunEncerramento) || v.MunEncerramento[:2] != br.CodigoUF(v.UFEncerramento) || v.DataEncerramento.IsZero() {
			return RetornoMDFe{}, fmt.Errorf("encerramento exige protocolo, data e município de encerramento da UF informada")
		}
	case "110114":
		if len(strings.TrimSpace(v.CondutorNome)) < 2 || !reMDFeCPF.MatchString(v.CondutorCPF) {
			return RetornoMDFe{}, fmt.Errorf("inclusão de condutor exige nome e CPF")
		}
	default:
		return RetornoMDFe{}, fmt.Errorf("tipo de evento do MDF-e não suportado")
	}
	d := requisicaoMDFe("eventoMDFe")
	inf := d.Root().CreateElement("infEvento")
	inf.CreateAttr("Id", fmt.Sprintf("ID%s%s%02d", v.Tipo, v.Chave, v.Sequencia))
	tag(inf, "cOrgao", br.CodigoUF(c.cfg.UF))
	numero(inf, "tpAmb", int(c.cfg.Ambiente))
	tag(inf, "CNPJ", v.Chave[6:20])
	tag(inf, "chMDFe", v.Chave)
	tag(inf, "dhEvento", v.Data.Format("2006-01-02T15:04:05-07:00"))
	tag(inf, "tpEvento", v.Tipo)
	numero(inf, "nSeqEvento", v.Sequencia)
	det := inf.CreateElement("detEvento")
	det.CreateAttr("versaoEvento", versaoMDFe)
	switch v.Tipo {
	case "110111":
		e := det.CreateElement("evCancMDFe")
		tag(e, "descEvento", "Cancelamento")
		tag(e, "nProt", v.Protocolo)
		tag(e, "xJust", strings.TrimSpace(v.Justificativa))
	case "110112":
		e := det.CreateElement("evEncMDFe")
		tag(e, "descEvento", "Encerramento")
		tag(e, "nProt", v.Protocolo)
		tag(e, "dtEnc", v.DataEncerramento.Format("2006-01-02"))
		tag(e, "cUF", br.CodigoUF(v.UFEncerramento))
		tag(e, "cMun", v.MunEncerramento)
	case "110114":
		e := det.CreateElement("evIncCondutorMDFe")
		tag(e, "descEvento", "Inclusao Condutor")
		cd := e.CreateElement("condutor")
		tag(cd, "xNome", textoMDFe(v.CondutorNome, 60))
		tag(cd, "CPF", v.CondutorCPF)
	}
	b, _ := d.WriteToBytes()
	b, err := c.cfg.Certificado.Assinar(b, "infEvento")
	if err != nil {
		return RetornoMDFe{}, err
	}
	evXML := b
	e, raw, err := c.enviar(ctx, "MDFeEvento", b)
	if err != nil {
		return RetornoMDFe{}, err
	}
	ret := find(e, "retEventoMDFe")
	infRet := find(ret, "infEvento")
	if ret == nil || infRet == nil {
		return RetornoMDFe{}, fmt.Errorf("resposta sem retEventoMDFe")
	}
	r, err := retornoMDFe(infRet, raw)
	if err != nil {
		return r, err
	}
	registrado := r.CStat == CStatMDFeEventoOK || r.CStat == CStatMDFeEventoSV || r.CStat == CStatMDFeEventoAl
	if registrado && (r.Chave != v.Chave || texto(infRet, "tpEvento") != v.Tipo || texto(infRet, "nSeqEvento") != strconv.Itoa(v.Sequencia) || !br.DigitosExatos(r.Protocolo, 15)) {
		return RetornoMDFe{}, fmt.Errorf("resposta da SEFAZ incompatível com o evento enviado")
	}
	if registrado {
		ed := etree.NewDocument()
		_ = ed.ReadFromBytes(evXML)
		proc := requisicaoMDFe("procEventoMDFe")
		proc.Root().AddChild(ed.Root().Copy())
		proc.Root().AddChild(ret.Copy())
		r.XMLProc, _ = proc.WriteToBytes()
	}
	return r, nil
}

// EventoMDFeRegistrado diz se o cStat do evento é de evento registrado (134, 135 ou 136).
func EventoMDFeRegistrado(cstat int) bool {
	return cstat == CStatMDFeEventoOK || cstat == CStatMDFeEventoSV || cstat == CStatMDFeEventoAl
}

func validarChaveMDFe(k string) error {
	if len(k) != 44 || !reMDFeChaveNF.MatchString(k) || k[20:22] != "58" {
		return fmt.Errorf("chave do MDF-e inválida")
	}
	return ValidarChave(k)
}
