package sefaz

import (
	"bytes"
	"context"
	"crypto/x509"
	"fmt"
	"github.com/beevik/etree"
	"net/http"
	"nitrous/api/internal/fiscal"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/rede"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	// DiretorioSchemas sobrepõe o pacote oficial embutido no binário; vazio usa o embutido.
	DiretorioSchemas string
	// ExecutavelXMLLint permite indicar caminho absoluto; vazio usa xmllint do PATH.
	ExecutavelXMLLint string
	UF                string
	Ambiente          fiscal.Ambiente
	Modelo            int
	Certificado       *Certificado
	NFCe              ConfigNFCe
	ExclusivoIBSCBS   bool   // X-41: perfil de contribuinte exclusivo de IBS/CBS (rota SVRS, NF-e sem IE)
	Contingencia      string // vazio, SVC-AN (tpEmis 6) ou SVC-RS (tpEmis 7)
	// URLs substitui endereços por serviço para testes/homologação controlada.
	// Somente HTTPS; TLS continua verificando servidor e apresentando o A1.
	URLs    map[string]string
	Raizes  *x509.CertPool // nil usa as raízes do sistema mais as AC-Raiz da ICP-Brasil
	Timeout time.Duration
}
type Cliente struct {
	cfg  Config
	http *http.Client
}

var _ fiscal.Emissor = (*Cliente)(nil)

func Novo(cfg Config) (*Cliente, error) {
	if cfg.Certificado == nil {
		return nil, fmt.Errorf("certificado A1 obrigatório")
	}
	if cfg.Modelo == ModeloMDFe {
		if e := validarConfigMDFe(cfg); e != nil {
			return nil, e
		}
	} else if _, e := URLServicoPerfil(cfg.UF, cfg.Ambiente, cfg.Modelo, "Autorizacao", cfg.Contingencia, cfg.ExclusivoIBSCBS); e != nil {
		return nil, e
	}
	if cfg.Timeout == 0 {
		cfg.Timeout = 30 * time.Second
	}
	if cfg.Modelo == 65 && (cfg.NFCe.URLQRCode == "" || cfg.NFCe.URLConsulta == "") {
		qr, consulta, err := URLsConsultaNFCe(cfg.UF, cfg.Ambiente)
		if err != nil {
			return nil, err
		}
		if cfg.NFCe.URLQRCode == "" {
			cfg.NFCe.URLQRCode = qr
		}
		if cfg.NFCe.URLConsulta == "" {
			cfg.NFCe.URLConsulta = consulta
		}
	}
	cop := make(map[string]string, len(cfg.URLs))
	for k, v := range cfg.URLs {
		cop[k] = v
	}
	cfg.URLs = cop
	tr := http.DefaultTransport.(*http.Transport).Clone()
	raizes := cfg.Raizes
	if raizes == nil {
		var err error
		if raizes, err = raizesTLS(); err != nil {
			return nil, fmt.Errorf("raízes ICP-Brasil: %w", err)
		}
	}
	tlsConfig, err := cfg.Certificado.ConfigTLS(raizes)
	if err != nil {
		return nil, err
	}
	tr.TLSClientConfig = tlsConfig
	// Só HTTP/1.1: o IIS da SEFAZ-BA pede o certificado do cliente depois do
	// handshake e, em HTTP/2, responde HTTP_1_1_REQUIRED (homologação X-08).
	tr.Protocols = new(http.Protocols)
	tr.Protocols.SetHTTP1(true)
	return &Cliente{cfg: cfg, http: &http.Client{Timeout: cfg.Timeout, Transport: tr, CheckRedirect: rede.SemRedirecionar}}, nil
}
func (c *Cliente) Close() { c.http.CloseIdleConnections() }

var servicos = map[string][2]string{
	"ConsultaCadastro": {"CadConsultaCadastro4", "consultaCadastro"},
	"Manifestacao":     {"NFeRecepcaoEvento4", "nfeRecepcaoEvento"},
	"Distribuicao":     {"NFeDistribuicaoDFe", "nfeDistDFeInteresse"},
	"Autorizacao":      {"NFeAutorizacao4", "nfeAutorizacaoLote"}, "RetAutorizacao": {"NFeRetAutorizacao4", "nfeRetAutorizacaoLote"}, "Consulta": {"NFeConsultaProtocolo4", "nfeConsultaNF"}, "Evento": {"NFeRecepcaoEvento4", "nfeRecepcaoEvento"}, "Inutilizacao": {"NFeInutilizacao4", "nfeInutilizacaoNF"}, "Status": {"NFeStatusServico4", "nfeStatusServicoNF"},
}

func (c *Cliente) enviar(ctx context.Context, servico string, payload []byte) (*etree.Element, []byte, error) {
	if strings.HasPrefix(servico, "MDFe") {
		return c.enviarMDFe(ctx, servico, payload)
	}
	spec, ok := servicos[servico]
	if !ok {
		return nil, nil, fmt.Errorf("serviço inválido")
	}
	u := c.cfg.URLs[servico]
	if u == "" && (servico == "Manifestacao" || servico == "Distribuicao") {
		u = urlNacional(c.cfg.Ambiente, servico)
	}
	if u == "" {
		var err error
		u, err = URLServicoPerfil(c.cfg.UF, c.cfg.Ambiente, c.cfg.Modelo, servico, c.cfg.Contingencia, c.cfg.ExclusivoIBSCBS)
		if err != nil {
			return nil, nil, err
		}
	}
	if err := c.validarPayload(ctx, servico, payload); err != nil {
		return nil, nil, err
	}
	ns := namespace + "/wsdl/" + spec[0]
	soap := []byte(`<soap12:Envelope xmlns:soap12="http://www.w3.org/2003/05/soap-envelope"><soap12:Body><nfeDadosMsg xmlns="` + ns + `">` + string(payload) + `</nfeDadosMsg></soap12:Body></soap12:Envelope>`)
	if servico == "Distribuicao" {
		soap = []byte(`<soap12:Envelope xmlns:soap12="http://www.w3.org/2003/05/soap-envelope"><soap12:Body><nfeDistDFeInteresse xmlns="` + ns + `"><nfeDadosMsg>` + string(payload) + `</nfeDadosMsg></nfeDistDFeInteresse></soap12:Body></soap12:Envelope>`)
	}
	return c.postarSOAP(ctx, u, ns, spec[1], soap)
}

// postarSOAP faz o POST SOAP 1.2 pelo transporte mTLS do cliente (HTTPS obrigatório, HTTP/1.1, resposta limitada, falha SOAP
// tratada). É o trecho comum a todos os serviços da SEFAZ: NF-e/NFC-e e MDF-e passam por aqui.
func (c *Cliente) postarSOAP(ctx context.Context, u, ns, operacao string, soap []byte) (*etree.Element, []byte, error) {
	if len(u) < 8 || u[:8] != "https://" {
		return nil, nil, fmt.Errorf("webservice deve usar HTTPS")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u, bytes.NewReader(soap))
	if err != nil {
		return nil, nil, fmt.Errorf("endereço do webservice inválido")
	}
	req.Header.Set("Content-Type", `application/soap+xml; charset=utf-8; action="`+ns+`/`+operacao+`"`)
	resp, err := c.http.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, nil, ctx.Err()
		}
		return nil, nil, fmt.Errorf("falha de comunicação com SEFAZ; consulte a chave antes de reenviar")
	}
	defer resp.Body.Close()
	b, err := rede.LerCorpo(resp.Body, 8*1024*1024)
	if err != nil {
		return nil, nil, fmt.Errorf("resposta SEFAZ incompleta ou acima do limite")
	}
	if resp.StatusCode != 200 {
		return nil, nil, fmt.Errorf("SEFAZ respondeu HTTP %d", resp.StatusCode)
	}
	d := etree.NewDocument()
	if err = d.ReadFromBytes(b); err != nil || d.Root() == nil {
		return nil, nil, fmt.Errorf("resposta XML inválida da SEFAZ")
	}
	if find(d.Root(), "Fault") != nil {
		return nil, nil, fmt.Errorf("SEFAZ retornou falha SOAP")
	}
	return d.Root(), b, nil
}
func find(e *etree.Element, n string) *etree.Element {
	if e.Tag == n {
		return e
	}
	for _, ch := range e.ChildElements() {
		if v := find(ch, n); v != nil {
			return v
		}
	}
	return nil
}
func texto(e *etree.Element, n string) string {
	if v := e.FindElement(n); v != nil {
		return v.Text()
	}
	return ""
}
func retorno(e *etree.Element, raw []byte) (fiscal.Retorno, error) {
	if e == nil {
		return fiscal.Retorno{}, fmt.Errorf("resposta sem resultado fiscal")
	}
	v, err := strconv.Atoi(texto(e, "cStat"))
	if err != nil {
		return fiscal.Retorno{}, fmt.Errorf("resposta sem cStat válido")
	}
	return fiscal.Retorno{CStat: v, XMotivo: texto(e, "xMotivo"), Protocolo: texto(e, "nProt"), Chave: texto(e, "chNFe"), Alertas: alertas(e), XMLResposta: raw}, nil
}

// alertas lê os xMsg do infProt (autorização com alerta, cStat 120: pares cMsg/xMsg, até 5).
func alertas(e *etree.Element) []string {
	var out []string
	for _, m := range e.SelectElements("xMsg") {
		if t := strings.TrimSpace(m.Text()); t != "" && len(out) < 5 {
			out = append(out, t)
		}
	}
	return out
}
func requisicao(nome string) *etree.Document {
	d := etree.NewDocument()
	e := d.CreateElement(nome)
	e.CreateAttr("xmlns", namespace)
	e.CreateAttr("versao", "4.00")
	return d
}
func (c *Cliente) Autorizar(ctx context.Context, n fiscal.Nota) (fiscal.Retorno, error) {
	if n.UF != c.cfg.UF || n.Ambiente != c.cfg.Ambiente || n.Modelo != c.cfg.Modelo {
		return fiscal.Retorno{}, fmt.Errorf("nota incompatível com configuração do emissor")
	}
	tp := n.TipoEmissao
	if tp == 0 {
		tp = 1
	}
	esperado := 1
	if c.cfg.Contingencia == "SVC-AN" {
		esperado = 6
	}
	if c.cfg.Contingencia == "SVC-RS" {
		esperado = 7
	}
	if tp != esperado && !(esperado == 1 && n.Modelo == 65 && tp == 9) {
		return fiscal.Retorno{}, fmt.Errorf("tipo de emissão incompatível com autorizador")
	}
	if tp == 9 && !br.DigitosExatos(n.CodigoNumerico, 8) {
		return fiscal.Retorno{}, fmt.Errorf("transmissão offline exige o cNF fixado na preparação")
	}
	xml, chave, err := c.prepararNota(n)
	if err != nil {
		return fiscal.Retorno{}, err
	}
	return c.AutorizarXML(ctx, n, xml, chave)
}

// AutorizarXML transmite o documento já assinado sem alterar a assinatura ou o QR.
func (c *Cliente) AutorizarXML(ctx context.Context, n fiscal.Nota, xml []byte, chave string) (fiscal.Retorno, error) {
	var err error
	nd := etree.NewDocument()
	if err = nd.ReadFromBytes(xml); err != nil {
		return fiscal.Retorno{}, err
	}
	d := requisicao("enviNFe")
	tag(d.Root(), "idLote", strconv.Itoa(n.Numero))
	tag(d.Root(), "indSinc", "1")
	d.Root().AddChild(nd.Root().Copy())
	b, _ := d.WriteToBytes()
	// X-18: o envelope que vai ao ar (NFe copiado para o enviNFe) tem de continuar assinado corretamente (digest + RSA), inclusive no
	// XML offline guardado. Sem conferir a identidade do certificado (esperado = nil): o XML guardado (NFC-e tpEmis 9 ou nota assinada
	// antes de uma renovação do A1) pode ter sido assinado por um certificado anterior, e recusar aqui bloquearia uma venda legítima;
	// quem decide se aquele certificado vale é a SEFAZ. A conferência de identidade fica só em Certificado.Assinar.
	if err = VerificarAssinatura(b, "infNFe", nil); err != nil {
		return fiscal.Retorno{}, fmt.Errorf("lote enviNFe: %w", err)
	}
	res, raw, err := c.enviar(ctx, "Autorizacao", b)
	if err != nil {
		return fiscal.Retorno{}, err
	}
	prot := find(res, "protNFe")
	if prot == nil {
		return retorno(find(res, "retEnviNFe"), raw)
	}
	r, err := retorno(find(prot, "infProt"), raw)
	if err != nil {
		return r, err
	}
	if r.Chave != chave {
		return fiscal.Retorno{}, fmt.Errorf("SEFAZ devolveu protocolo de outra chave")
	}
	if r.Autorizada() {
		if r.Protocolo == "" {
			return fiscal.Retorno{}, fmt.Errorf("autorização sem protocolo")
		}
		proc := requisicao("nfeProc")
		proc.Root().AddChild(nd.Root().Copy())
		proc.Root().AddChild(prot.Copy())
		r.XMLAutorizado, _ = proc.WriteToBytes()
		// X-18: o nfeProc que será gravado também tem de trazer o NFe com assinatura válida (digest + RSA). A nota já está autorizada na
		// SEFAZ: devolvemos r junto do erro por completeza, mas o chamador (notas.Service) descarta r quando err != nil; ele segue por
		// falhaEnvio e, na NFC-e normal, por confirmarPendente (consulta pela chave), que remonta o documento sem duplicar a nota.
		// Na prática o envelope enviNFe acima já passou na mesma verificação, então este ramo é só defesa.
		if err = VerificarAssinatura(r.XMLAutorizado, "infNFe", nil); err != nil {
			return r, fmt.Errorf("nfeProc autorizado: %w", err)
		}
	}
	return r, nil
}
func (c *Cliente) Consultar(ctx context.Context, k string) (fiscal.Retorno, error) {
	if e := c.validarChave(k); e != nil {
		return fiscal.Retorno{}, e
	}
	d := requisicao("consSitNFe")
	numero(d.Root(), "tpAmb", int(c.cfg.Ambiente))
	tag(d.Root(), "xServ", "CONSULTAR")
	tag(d.Root(), "chNFe", k)
	b, _ := d.WriteToBytes()
	e, raw, err := c.enviar(ctx, "Consulta", b)
	if err != nil {
		return fiscal.Retorno{}, err
	}
	r, err := retorno(find(e, "retConsSitNFe"), raw)
	if p := find(e, "infProt"); p != nil {
		r.Protocolo = texto(p, "nProt")
		if r.Alertas == nil {
			r.Alertas = alertas(p)
		}
	}
	return r, err
}
func (c *Cliente) validarChave(k string) error {
	if err := ValidarChave(k); err != nil {
		return err
	}
	if k[:2] != br.CodigoUF(c.cfg.UF) || k[20:22] != strconv.Itoa(c.cfg.Modelo) {
		return fmt.Errorf("chave incompatível com UF ou modelo do emissor")
	}
	return nil
}
func (c *Cliente) StatusServico(ctx context.Context) (fiscal.Retorno, error) {
	d := requisicao("consStatServ")
	numero(d.Root(), "tpAmb", int(c.cfg.Ambiente))
	tag(d.Root(), "cUF", br.CodigoUF(c.cfg.UF))
	tag(d.Root(), "xServ", "STATUS")
	b, _ := d.WriteToBytes()
	e, raw, err := c.enviar(ctx, "Status", b)
	if err != nil {
		return fiscal.Retorno{}, err
	}
	return retorno(find(e, "retConsStatServ"), raw)
}

// ConsultarRecibo permite recuperar lotes assíncronos preexistentes. Autorizar usa indSinc=1.
func (c *Cliente) ConsultarRecibo(ctx context.Context, recibo string) (fiscal.Retorno, error) {
	if !br.DigitosExatos(recibo, 15) {
		return fiscal.Retorno{}, fmt.Errorf("recibo deve conter 15 dígitos")
	}
	d := requisicao("consReciNFe")
	numero(d.Root(), "tpAmb", int(c.cfg.Ambiente))
	tag(d.Root(), "nRec", recibo)
	b, _ := d.WriteToBytes()
	e, raw, err := c.enviar(ctx, "RetAutorizacao", b)
	if err != nil {
		return fiscal.Retorno{}, err
	}
	p := find(e, "infProt")
	if p == nil {
		p = find(e, "retConsReciNFe")
	}
	return retorno(p, raw)
}

func (c *Cliente) prepararNota(n fiscal.Nota) ([]byte, string, error) {
	xml, chave, err := GerarXML(n)
	if err != nil {
		return nil, "", err
	}
	xml, err = c.cfg.Certificado.Assinar(xml, "infNFe")
	if err != nil {
		return nil, "", err
	}
	nd := etree.NewDocument()
	_ = nd.ReadFromBytes(xml)
	if n.Modelo == 65 {
		var qr string
		var e error
		switch {
		case c.cfg.NFCe.QRVersao3 && n.TipoEmissao == 9:
			qr, e = qrCodeV3Offline(chave, n.Ambiente, n.Emissao, nd.Root().SelectElement("infNFe"), c.cfg.NFCe, c.cfg.Certificado)
		case c.cfg.NFCe.QRVersao3:
			qr, e = QRCodeV3(chave, n.Ambiente, c.cfg.NFCe.URLQRCode)
		case n.TipoEmissao == 9:
			qr, e = QRCodeOffline(chave, n.Ambiente, n.Emissao, n.Totais.Nota, find(nd.Root(), "DigestValue").Text(), c.cfg.NFCe)
		default:
			qr, e = QRCode(chave, n.Ambiente, c.cfg.NFCe)
		}
		if e != nil {
			return nil, "", e
		}
		if c.cfg.NFCe.URLConsulta == "" {
			return nil, "", fmt.Errorf("URL de consulta NFC-e obrigatória")
		}
		sup := etree.NewElement("infNFeSupl")
		tag(sup, "qrCode", qr)
		tag(sup, "urlChave", c.cfg.NFCe.URLConsulta)
		nd.Root().InsertChildAt(1, sup)
		xml, _ = nd.WriteToBytes()
	}
	// X-18: o documento final (com o suplemento da NFC-e, depois do round-trip do etree) ainda tem de ter a assinatura válida.
	// Só digest + RSA: a identidade do A1 já foi conferida em Certificado.Assinar.
	if err := VerificarAssinatura(xml, "infNFe", nil); err != nil {
		return nil, "", fmt.Errorf("XML final da nota: %w", err)
	}

	return xml, chave, nil
}

var _ fiscal.EmissorContingencia = (*Cliente)(nil)

// PrepararOffline assina e valida sem rede. O chamador persiste o XML/chave e,
// quando a conexão voltar, usa Autorizar com os mesmos dados e cNF fixo.
func (c *Cliente) PrepararOffline(ctx context.Context, n fiscal.Nota) (fiscal.DocumentoContingencia, error) {
	if err := ctx.Err(); err != nil {
		return fiscal.DocumentoContingencia{}, err
	}
	if n.Modelo != 65 || n.TipoEmissao != 9 || n.UF != c.cfg.UF || n.Modelo != c.cfg.Modelo || n.Ambiente != c.cfg.Ambiente || !br.DigitosExatos(n.CodigoNumerico, 8) {
		return fiscal.DocumentoContingencia{}, fmt.Errorf("preparação offline exige NFC-e tpEmis 9 compatível com emissor e cNF fixo")
	}
	b, chave, err := c.prepararNota(n)
	if err != nil {
		return fiscal.DocumentoContingencia{}, err
	}
	if err = c.validarXSD(ctx, "nfe_v4.00.xsd", b); err != nil {
		return fiscal.DocumentoContingencia{}, err
	}
	return fiscal.DocumentoContingencia{Chave: chave, XML: b}, nil
}

// AssinarNota monta e assina o XML da nota (com o suplemento da NFC-e), sem enviar nada à SEFAZ. Com o mesmo
// cNF, o resultado é o mesmo XML que Autorizar enviaria (RSA PKCS#1 v1.5 é determinístico): serve para
// remontar o nfeProc depois de uma consulta quando a resposta da autorização se perdeu.
func (c *Cliente) AssinarNota(n fiscal.Nota) ([]byte, string, error) {
	if n.UF != c.cfg.UF || n.Ambiente != c.cfg.Ambiente || n.Modelo != c.cfg.Modelo {
		return nil, "", fmt.Errorf("nota incompatível com configuração do emissor")
	}
	if n.TipoEmissao == 0 {
		n.TipoEmissao = 1
	}
	return c.prepararNota(n)
}
