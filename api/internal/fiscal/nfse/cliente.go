package nfse

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"nitrous/api/internal/platform/rede"
	"strings"
	"time"

	"github.com/beevik/etree"
	"nitrous/api/internal/fiscal"
	"nitrous/api/internal/fiscal/sefaz"
)

// A API pública de geração DANFSe foi descontinuada (NT 008/2026).
// A integração do ERP deverá gerar o documento a partir do XML autorizado.
var ErrDANFSeIndisponivel = errors.New("API nacional de DANFSe descontinuada; gere o DANFSe no Nitrous a partir do XML da NFS-e, conforme NT 008/2026")

type Config struct {
	Ambiente    fiscal.Ambiente
	Certificado *sefaz.Certificado
	// Leiaute dos documentos deste cliente ("" = 1.01). Em produção o 1.02 tem endereço próprio.
	Leiaute string
	// URLBase é configuração administrativa, nunca entrada de usuário. Vazio usa
	// a Sefin Nacional oficial. Overrides são úteis ao homologar com httptest/mTLS.
	URLBase           string
	Raizes            *x509.CertPool
	Timeout           time.Duration
	ExecutavelXMLLint string
}

type Cliente struct {
	cfg  Config
	http *http.Client
}

var _ fiscal.EmissorNFSe = (*Cliente)(nil)

func URLBase(amb fiscal.Ambiente) (string, error) {
	switch amb {
	case fiscal.Producao:
		return "https://sefin.nfse.gov.br/SefinNacional", nil
	case fiscal.Homologacao:
		return "https://sefin.producaorestrita.nfse.gov.br/API/SefinNacional", nil
	}
	return "", fmt.Errorf("ambiente NFS-e inválido")
}

// urlProducao102 é o segundo endpoint de produção (Documentação Atual do portal, 18/12/2026: «Sefin Nacional v1.02», documentação em
// /v2/docs). A produção restrita publica um endereço só.
const urlProducao102 = "https://sefin.nfse.gov.br/v2"

// EnderecoProducao102Confirmado libera a chave do 1.02 em produção. Só muda no código, depois de conferido o endereço acima: com o
// endereço errado, a nota enviada ficaria sem resposta e presa nele.
const EnderecoProducao102Confirmado = false

func Novo(cfg Config) (*Cliente, error) {
	base, err := URLBase(cfg.Ambiente)
	if err != nil {
		return nil, err
	}
	if cfg.Leiaute, err = versaoDe(cfg.Leiaute); err != nil {
		return nil, err
	}
	if cfg.Leiaute == Versao102 && cfg.Ambiente == fiscal.Producao {
		base = urlProducao102
	}
	if cfg.URLBase == "" {
		cfg.URLBase = base
	}
	if _, motivo := rede.ValidarURL(cfg.URLBase, rede.Regras{SoHTTPS: true, ExigeHost: true, SemUsuario: true, SemQuery: true, SemFragmento: true}); motivo != rede.URLOk {
		return nil, fmt.Errorf("URL da Sefin Nacional deve usar HTTPS, sem credenciais, query ou fragmento")
	}
	cfg.URLBase = strings.TrimRight(cfg.URLBase, "/")
	if cfg.Timeout == 0 {
		cfg.Timeout = 30 * time.Second
	}
	if cfg.Timeout < 0 {
		return nil, fmt.Errorf("timeout NFS-e inválido")
	}
	tlsConfig, err := cfg.Certificado.ConfigTLS(cfg.Raizes)
	if err != nil {
		return nil, err
	}
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.TLSClientConfig = tlsConfig
	return &Cliente{cfg: cfg, http: &http.Client{Timeout: cfg.Timeout, Transport: tr, CheckRedirect: rede.SemRedirecionar}}, nil
}
func (c *Cliente) Close() { c.http.CloseIdleConnections() }

const limiteResposta = 8 * 1024 * 1024

func compactar(xml []byte) (string, error) {
	var b bytes.Buffer
	w := gzip.NewWriter(&b)
	if _, err := w.Write(xml); err != nil {
		return "", err
	}
	if err := w.Close(); err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(b.Bytes()), nil
}
func descompactar(s string) ([]byte, error) {
	b, err := base64.StdEncoding.DecodeString(s)
	if err != nil {
		return nil, fmt.Errorf("resposta NFS-e contém Base64 inválido")
	}
	r, err := gzip.NewReader(bytes.NewReader(b))
	if err != nil {
		return nil, fmt.Errorf("resposta NFS-e contém GZip inválido")
	}
	defer r.Close()
	xml, err := rede.LerCorpo(r, limiteResposta)
	if err != nil {
		return nil, fmt.Errorf("XML NFS-e incompleto ou acima do limite")
	}
	return xml, nil
}

type resposta struct {
	TipoAmbiente fiscal.Ambiente   `json:"tipoAmbiente"`
	IdDPS        string            `json:"idDps"`
	Chave        string            `json:"chaveAcesso"`
	XML          string            `json:"nfseXmlGZipB64"`
	Evento       string            `json:"eventoXmlGZipB64"`
	Erros        []fiscal.ErroNFSe `json:"erros"`
	Erro         *fiscal.ErroNFSe  `json:"erro"`
	Alertas      []fiscal.ErroNFSe `json:"alertas"`
}

// Rejeição de negócio retorna RetornoNFSe.Erros; transporte/protocolo retorna error.
func (c *Cliente) requisitar(ctx context.Context, metodo, caminho string, body any) (resposta, error) {
	var in io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return resposta{}, err
		}
		in = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, metodo, c.cfg.URLBase+caminho, in)
	if err != nil {
		return resposta{}, fmt.Errorf("requisição NFS-e inválida")
	}
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return resposta{}, ctx.Err()
		}
		return resposta{}, fmt.Errorf("falha de comunicação com Sefin Nacional; consulte o Id da DPS ou os eventos antes de reenviar")
	}
	defer resp.Body.Close()
	b, err := rede.LerCorpo(resp.Body, limiteResposta)
	if err != nil {
		return resposta{}, fmt.Errorf("resposta NFS-e incompleta ou acima do limite")
	}
	var r resposta
	if err = json.Unmarshal(b, &r); err != nil {
		return r, fmt.Errorf("Sefin Nacional respondeu HTTP %d com JSON inválido", resp.StatusCode)
	}
	if r.TipoAmbiente != c.cfg.Ambiente {
		return resposta{}, fmt.Errorf("resposta NFS-e pertence a outro ambiente ou não informa o ambiente")
	}
	if r.Erro != nil {
		r.Erros = append(r.Erros, *r.Erro)
	}
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return r, nil
	}
	if (resp.StatusCode == 400 || resp.StatusCode == 404 || resp.StatusCode == 409 || resp.StatusCode == 422) && len(r.Erros) > 0 {
		return r, nil
	}
	motivo := "falha no serviço; consulte antes de reenviar"
	switch resp.StatusCode {
	case 401, 403:
		motivo = "acesso negado; confira certificado A1, autor e credenciamento municipal"
	case 404:
		motivo = "documento ou serviço não encontrado"
	case 429:
		motivo = "limite de requisições atingido; aguarde antes de consultar novamente"
	}
	return resposta{}, fmt.Errorf("Sefin Nacional HTTP %d: %s", resp.StatusCode, motivo)
}

func retorno(r resposta) fiscal.RetornoNFSe {
	return fiscal.RetornoNFSe{IdDPS: r.IdDPS, Chave: r.Chave, Erros: r.Erros, Alertas: r.Alertas}
}

func lerXML(b []byte, nome string) (*etree.Element, error) {
	if bytes.Contains(bytes.ToUpper(b), []byte("<!DOCTYPE")) || bytes.Contains(bytes.ToUpper(b), []byte("<!ENTITY")) {
		return nil, fmt.Errorf("DTD e entidades não permitidos na resposta NFS-e")
	}
	d := etree.NewDocument()
	if err := d.ReadFromBytes(b); err != nil || d.Root() == nil || d.Root().Tag != nome || d.Root().NamespaceURI() != Namespace {
		return nil, fmt.Errorf("XML nacional de %s inválido", nome)
	}
	return d.Root(), nil
}

func preencherNota(r resposta, chave, id string) (fiscal.RetornoNFSe, error) {
	ret := retorno(r)
	if len(ret.Erros) > 0 {
		return ret, nil
	}
	if (chave != "" && r.Chave != chave) || (id != "" && r.IdDPS != id) || r.XML == "" {
		return fiscal.RetornoNFSe{}, fmt.Errorf("resposta NFS-e sem chave/XML ou vinculada a outra DPS/chave")
	}
	xml, err := descompactar(r.XML)
	if err != nil {
		return fiscal.RetornoNFSe{}, err
	}
	// O padrão da chave é o do leiaute do documento que veio.
	if !chaveValida(r.Chave, LeiauteDoXML(xml)) {
		return fiscal.RetornoNFSe{}, fmt.Errorf("resposta NFS-e com chave inválida")
	}
	root, err := lerXML(xml, "NFSe")
	if err != nil {
		return fiscal.RetornoNFSe{}, err
	}
	inf := root.FindElement("infNFSe")
	if inf == nil || inf.SelectAttrValue("Id", "") != "NFS"+r.Chave {
		return fiscal.RetornoNFSe{}, fmt.Errorf("XML NFS-e não corresponde à chave retornada")
	}
	if id != "" {
		dps := inf.FindElement("DPS/infDPS")
		if dps == nil || dps.SelectAttrValue("Id", "") != id {
			return fiscal.RetornoNFSe{}, fmt.Errorf("XML NFS-e não corresponde à DPS enviada")
		}
	}
	if e := inf.FindElement("cLocIncid"); e != nil {
		ret.MunicipioIncidencia = e.Text()
	}
	ret.XML = xml
	return ret, nil
}

// ErroAntesDoEnvio é a falha local (montar, assinar, validar ou compactar a DPS): nada saiu do servidor, então a nota não fica
// esperando resposta.
type ErroAntesDoEnvio struct{ Causa error }

func (e ErroAntesDoEnvio) Error() string { return e.Causa.Error() }
func (e ErroAntesDoEnvio) Unwrap() error { return e.Causa }

// prepararDPS é tudo o que a emissão faz antes de abrir a conexão.
func (c *Cliente) prepararDPS(ctx context.Context, n fiscal.DPS) (string, string, error) {
	if n.Ambiente != c.cfg.Ambiente {
		return "", "", fmt.Errorf("DPS incompatível com ambiente do emissor")
	}
	if v, err := versaoDe(n.Leiaute); err != nil || v != c.cfg.Leiaute {
		return "", "", fmt.Errorf("DPS incompatível com o leiaute do emissor")
	}
	xml, id, err := GerarDPS(n)
	if err != nil {
		return "", "", err
	}
	xml, err = c.cfg.Certificado.Assinar(xml, "infDPS")
	if err != nil {
		return "", "", err
	}
	if err = ValidarXSD(ctx, n.Ambiente, Esquema("DPS", c.cfg.Leiaute), xml, c.cfg.ExecutavelXMLLint); err != nil {
		return "", "", err
	}
	gz, err := compactar(xml)
	return gz, id, err
}

func (c *Cliente) Emitir(ctx context.Context, n fiscal.DPS) (fiscal.RetornoNFSe, error) {
	gz, id, err := c.prepararDPS(ctx, n)
	if err != nil {
		return fiscal.RetornoNFSe{}, ErroAntesDoEnvio{err}
	}
	r, err := c.requisitar(ctx, http.MethodPost, "/nfse", struct {
		DPS string `json:"dpsXmlGZipB64"`
	}{gz})
	if err != nil {
		return fiscal.RetornoNFSe{}, err
	}
	return preencherNota(r, "", id)
}
func (c *Cliente) Consultar(ctx context.Context, chave string) (fiscal.RetornoNFSe, error) {
	if !chaveValida(chave, c.cfg.Leiaute) {
		return fiscal.RetornoNFSe{}, fmt.Errorf("chave NFS-e nacional inválida; informe 50 posições")
	}
	r, err := c.requisitar(ctx, http.MethodGet, "/nfse/"+chave, nil)
	if err != nil {
		return fiscal.RetornoNFSe{}, err
	}
	return preencherNota(r, chave, "")
}
func (c *Cliente) ConsultarDPS(ctx context.Context, id string) (fiscal.RetornoNFSe, error) {
	if !idDPSRE.MatchString(id) {
		return fiscal.RetornoNFSe{}, fmt.Errorf("identificador DPS inválido")
	}
	r, err := c.requisitar(ctx, http.MethodGet, "/dps/"+id, nil)
	if err != nil {
		return fiscal.RetornoNFSe{}, err
	}
	ret := retorno(r)
	if len(ret.Erros) > 0 {
		return ret, nil
	}
	if r.IdDPS != id || !chaveValida(r.Chave, c.cfg.Leiaute) {
		return fiscal.RetornoNFSe{}, fmt.Errorf("consulta DPS retornou identificador ou chave inválidos")
	}
	return ret, nil
}
func (c *Cliente) Cancelar(ctx context.Context, ev fiscal.CancelamentoNFSe) (fiscal.RetornoNFSe, error) {
	if v, err := versaoDe(ev.Leiaute); err != nil || v != c.cfg.Leiaute {
		return fiscal.RetornoNFSe{}, fmt.Errorf("evento incompatível com o leiaute do emissor")
	}
	xml, id, err := GerarCancelamento(c.cfg.Ambiente, ev)
	if err != nil {
		return fiscal.RetornoNFSe{}, err
	}
	xml, err = c.cfg.Certificado.Assinar(xml, "infPedReg")
	if err != nil {
		return fiscal.RetornoNFSe{}, err
	}
	if err = ValidarXSD(ctx, c.cfg.Ambiente, Esquema("pedRegEvento", c.cfg.Leiaute), xml, c.cfg.ExecutavelXMLLint); err != nil {
		return fiscal.RetornoNFSe{}, err
	}
	gz, err := compactar(xml)
	if err != nil {
		return fiscal.RetornoNFSe{}, err
	}
	r, err := c.requisitar(ctx, http.MethodPost, "/nfse/"+ev.Chave+"/eventos", struct {
		Evento string `json:"pedidoRegistroEventoXmlGZipB64"`
	}{gz})
	if err != nil {
		return fiscal.RetornoNFSe{}, err
	}
	ret := retorno(r)
	if len(ret.Erros) > 0 {
		return ret, nil
	}
	xml, err = descompactar(r.Evento)
	if err != nil {
		return fiscal.RetornoNFSe{}, err
	}
	root, err := lerXML(xml, "evento")
	if err != nil {
		return fiscal.RetornoNFSe{}, err
	}
	inf := root.FindElement("infEvento")
	if inf == nil {
		return fiscal.RetornoNFSe{}, fmt.Errorf("retorno sem evento NFS-e")
	}
	ped := inf.FindElement("pedRegEvento/infPedReg")
	if inf.SelectAttrValue("Id", "") != "EVT"+ev.Chave+"101101001" || ped == nil || ped.SelectAttrValue("Id", "") != id || ped.FindElement("chNFSe") == nil || ped.FindElement("chNFSe").Text() != ev.Chave || ped.FindElement("e101101") == nil {
		return fiscal.RetornoNFSe{}, fmt.Errorf("evento devolvido não corresponde ao cancelamento solicitado")
	}
	ret.Chave = ev.Chave
	ret.IdEvento = inf.SelectAttrValue("Id", "")
	ret.XMLEvento = xml
	return ret, nil
}
func (c *Cliente) Substituir(ctx context.Context, n fiscal.DPS, s fiscal.SubstituicaoNFSe) (fiscal.RetornoNFSe, error) {
	if n.Substituicao != nil {
		return fiscal.RetornoNFSe{}, ErroAntesDoEnvio{fmt.Errorf("DPS já contém substituição; informe-a somente uma vez")}
	}
	n.Substituicao = &s
	return c.Emitir(ctx, n)
}
func (c *Cliente) BaixarXML(ctx context.Context, chave string) ([]byte, error) {
	r, err := c.Consultar(ctx, chave)
	if err != nil {
		return nil, err
	}
	if len(r.Erros) > 0 {
		return nil, fmt.Errorf("%s", r.Mensagem())
	}
	return r.XML, nil
}
func (c *Cliente) BaixarDANFSe(ctx context.Context, _ string) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return nil, ErrDANFSeIndisponivel
}
