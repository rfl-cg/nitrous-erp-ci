package sefaz

import (
	"fmt"
	"nitrous/api/internal/platform/br"
	"regexp"
	"strings"
	"time"

	"github.com/beevik/etree"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/fiscal"
)

// MDF-e (modelo 58), leiaute 3.00 (MOC 3.00b e NT 2025.001 v1.05; pacote PL_MDFe_300b_NT012025_1.05, veja schemas/ORIGEM.md).
// Este arquivo só monta o XML; a assinatura (Certificado.Assinar, a mesma da NF-e), a validação XSD e o envio ficam no cliente
// (mdfe.go). Escopo desta etapa: modal rodoviário, emitente transportador de carga própria (tpEmit 2) com NF-e por município de
// descarregamento. CT-e e MDF-e de transporte nos documentos ficam para quando houver a operação (Backlog).

const (
	// ModeloMDFe é o modelo do documento (campo mod).
	ModeloMDFe = 58
	// namespaceMDFe é o espaço de nomes do leiaute e dos serviços do MDF-e.
	namespaceMDFe = "http://www.portalfiscal.inf.br/mdfe"
	versaoMDFe    = "3.00"
	// URLQRCodeMDFe é o endereço do QR Code do MDF-e (MOC 3.00b, §9.2.1): chMDFe e tpAmb como parâmetros.
	URLQRCodeMDFe = "https://dfe-portal.svrs.rs.gov.br/mdfe/QRCode"
)

// MDFeMunicipio é um município (código IBGE de 7 dígitos e nome).
type MDFeMunicipio struct {
	Codigo string
	Nome   string
}

// MDFeEndereco é o endereço do emitente (enderEmit).
type MDFeEndereco struct {
	Logradouro, Numero, Complemento, Bairro string
	CodMunicipio, Municipio                 string
	CEP, UF, Fone, Email                    string
}

// MDFeVeiculo é o veículo de tração ou o reboque. RNTRC e propriedade só saem quando informados.
type MDFeVeiculo struct {
	Placa, RENAVAM string
	TaraKG, CapKG  int
	CapM3          int
	TipoRodado     string // tpRod (só tração): 01 truck, 02 toco, 03 cavalo mecânico, 04 van, 05 utilitário, 06 outros
	TipoCarroceria string // tpCar: 00 não aplicável, 01 aberta, 02 fechada/baú, 03 graneleira, 04 porta-contêiner, 05 sider
	UF             string
}

// MDFeCondutor é o motorista (xNome e CPF).
type MDFeCondutor struct{ Nome, CPF string }

// MDFeDescarga reúne as NF-e entregues no mesmo município (infMunDescarga).
type MDFeDescarga struct {
	Municipio MDFeMunicipio
	ChavesNFe []string
}

// MDFeSeguro é o seguro da carga (grupo seg, opcional para carga própria). RespSeg: 1 emitente, 2 contratante.
type MDFeSeguro struct {
	RespSeg        string
	CNPJResp       string
	NomeSeguradora string
	CNPJSeguradora string
	Apolice        string
	Averbacoes     []string
}

// MDFe é o manifesto a gerar.
type MDFe struct {
	UF             string // UF do emitente (cUF)
	Ambiente       fiscal.Ambiente
	TipoEmitente   int // tpEmit; 0 usa 2 (transportador de carga própria)
	Serie          int
	Numero         int
	CodigoNumerico string // cMDF, 8 dígitos, diferente do número
	Emissao        time.Time
	VersaoAplic    string // verProc
	UFInicio       string
	UFFim          string
	Carregamento   []MDFeMunicipio // infMunCarrega, de 1 a 50
	Percurso       []string        // UFs do percurso entre a UF de início e a final (até 25)
	InicioViagem   *time.Time

	CNPJ     string
	IE       string
	Nome     string
	Fantasia string
	Endereco MDFeEndereco

	RNTRC      string // 8 dígitos; opcional para carga própria
	Tracao     MDFeVeiculo
	Reboques   []MDFeVeiculo
	Condutores []MDFeCondutor
	Lacres     []string

	Descargas []MDFeDescarga
	Seguro    *MDFeSeguro

	ValorCarga decimal.Decimal
	UnidadeKG  bool // cUnid 01 (KG); falso 02 (TON)
	PesoCarga  decimal.Decimal

	InfComplementar string
}

var (
	reMDFePlaca   = regexp.MustCompile(`^([A-Z]{3}[0-9][0-9A-Z][0-9]{2}|[A-Z]{3}[0-9]{4})$`)
	reMDFeDig8    = regexp.MustCompile(`^[0-9]{8}$`)
	reMDFeCNPJ14  = regexp.MustCompile(`^[0-9]{14}$`)
	reMDFeRENAVAM = regexp.MustCompile(`^[0-9]{9,11}$`)
	reMDFeRNTRC   = reMDFeDig8
	reMDFeCNPJ    = regexp.MustCompile(`^[A-Z0-9]{12}[0-9]{2}$`)
	reMDFeCPF     = regexp.MustCompile(`^[0-9]{11}$`)
	reMDFeMun     = regexp.MustCompile(`^[0-9]{7}$`)
	reMDFeChaveNF = regexp.MustCompile(`^[0-9]{6}[A-Z0-9]{12}[0-9]{26}$`)
)

// ChaveMDFe monta a chave de 44 posições: cUF, AAMM, CNPJ, mod 58, série, número, tpEmis, cMDF e DV.
func ChaveMDFe(m MDFe) (string, error) {
	uf := br.CodigoUF(m.UF)
	if uf == "" {
		return "", fmt.Errorf("UF do emitente inválida")
	}
	// O pacote 3.00b (NT 2025.001 v1.05) ainda fixa o Id do MDFe em «MDFe» + 44 dígitos, apesar de o tipo TCnpj já aceitar letras:
	// um CNPJ alfanumérico não passa no esquema oficial. Fica recusado aqui, com o motivo, até o pacote seguinte liberar.
	if !reMDFeCNPJ14.MatchString(m.CNPJ) {
		return "", fmt.Errorf("CNPJ do emitente inválido (o esquema atual do MDF-e só aceita CNPJ numérico no Id)")
	}
	if !reMDFeDig8.MatchString(m.CodigoNumerico) || m.CodigoNumerico == fmt.Sprintf("%08d", m.Numero) {
		return "", fmt.Errorf("código numérico (cMDF) deve ter 8 dígitos e diferir do número do MDF-e")
	}
	if m.Serie < 0 || m.Serie > 999 || m.Numero < 1 || m.Numero > 999999999 {
		return "", fmt.Errorf("série ou número do MDF-e fora da faixa")
	}
	base := fmt.Sprintf("%s%s%s%d%03d%09d%d%s", uf, m.Emissao.Format("0601"), m.CNPJ, ModeloMDFe, m.Serie, m.Numero, 1, m.CodigoNumerico)
	dv, err := fiscal.DigitoVerificador(base)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%s%d", base, dv), nil
}

// ValidarMDFe confere o que o esquema não cobre (regras do MOC que a SEFAZ aplicaria) antes de gerar o XML.
func ValidarMDFe(m MDFe) error {
	if m.Ambiente != fiscal.Homologacao && m.Ambiente != fiscal.Producao {
		return fmt.Errorf("ambiente inválido")
	}
	if br.CodigoUF(m.UFInicio) == "" {
		return fmt.Errorf("UF de início do percurso inválida")
	}
	if br.CodigoUF(m.UFFim) == "" {
		return fmt.Errorf("UF final do percurso inválida")
	}
	if len(m.Carregamento) < 1 || len(m.Carregamento) > 50 {
		return fmt.Errorf("informe de 1 a 50 municípios de carregamento")
	}
	for _, c := range m.Carregamento {
		if !reMDFeMun.MatchString(c.Codigo) || strings.TrimSpace(c.Nome) == "" {
			return fmt.Errorf("município de carregamento inválido")
		}
	}
	if err := ValidarPercurso(m.UFInicio, m.UFFim, m.Percurso, ufsDasEntregas(m)); err != nil {
		return err
	}
	if len(m.Percurso) > 25 {
		return fmt.Errorf("o percurso admite até 25 UFs")
	}
	for _, u := range m.Percurso {
		if br.CodigoUF(u) == "" {
			return fmt.Errorf("UF do percurso inválida")
		}
	}
	if !reMDFePlaca.MatchString(m.Tracao.Placa) {
		return fmt.Errorf("placa do veículo inválida")
	}
	if m.Tracao.TaraKG < 0 || m.Tracao.TaraKG > 999999 || m.Tracao.TipoRodado == "" || m.Tracao.TipoCarroceria == "" {
		return fmt.Errorf("dados do veículo incompletos (tara, tipo de rodado e de carroceria)")
	}
	if len(m.Reboques) > 3 {
		return fmt.Errorf("o MDF-e admite até 3 reboques")
	}
	for _, r := range m.Reboques {
		if !reMDFePlaca.MatchString(r.Placa) || r.CapKG <= 0 {
			return fmt.Errorf("reboque inválido (placa e capacidade em kg)")
		}
	}
	if m.Tracao.RENAVAM != "" && !reMDFeRENAVAM.MatchString(m.Tracao.RENAVAM) {
		return fmt.Errorf("RENAVAM deve ter de 9 a 11 dígitos")
	}
	if m.RNTRC != "" && !reMDFeRNTRC.MatchString(m.RNTRC) {
		return fmt.Errorf("RNTRC deve ter 8 dígitos")
	}
	if len(m.Condutores) < 1 || len(m.Condutores) > 10 {
		return fmt.Errorf("informe de 1 a 10 condutores")
	}
	for _, c := range m.Condutores {
		if len(strings.TrimSpace(c.Nome)) < 2 || !reMDFeCPF.MatchString(c.CPF) {
			return fmt.Errorf("condutor inválido (nome e CPF)")
		}
	}
	if len(m.Descargas) < 1 || len(m.Descargas) > 1000 {
		return fmt.Errorf("informe ao menos um município de descarregamento")
	}
	vistas := map[string]bool{}
	for _, d := range m.Descargas {
		if !reMDFeMun.MatchString(d.Municipio.Codigo) || strings.TrimSpace(d.Municipio.Nome) == "" {
			return fmt.Errorf("município de descarregamento inválido")
		}
		if len(d.ChavesNFe) == 0 {
			return fmt.Errorf("município de descarregamento sem NF-e")
		}
		for _, k := range d.ChavesNFe {
			if !reMDFeChaveNF.MatchString(k) || k[20:22] != "55" {
				return fmt.Errorf("chave de NF-e inválida no manifesto")
			}
			if vistas[k] {
				return fmt.Errorf("a mesma NF-e aparece duas vezes no manifesto")
			}
			vistas[k] = true
		}
	}
	if m.ValorCarga.Sign() <= 0 || m.PesoCarga.Sign() <= 0 {
		return fmt.Errorf("valor e peso da carga devem ser maiores que zero")
	}
	return nil
}

// GerarXMLMDFe devolve o XML do MDF-e sem assinatura e sem o suplemento do QR Code, e a chave de acesso.
func GerarXMLMDFe(m MDFe) ([]byte, string, error) {
	if err := ValidarMDFe(m); err != nil {
		return nil, "", err
	}
	chave, err := ChaveMDFe(m)
	if err != nil {
		return nil, "", err
	}
	tpEmit := m.TipoEmitente
	if tpEmit == 0 {
		tpEmit = 2
	}
	d := etree.NewDocument()
	root := d.CreateElement("MDFe")
	root.CreateAttr("xmlns", namespaceMDFe)
	inf := root.CreateElement("infMDFe")
	inf.CreateAttr("Id", "MDFe"+chave)
	inf.CreateAttr("versao", versaoMDFe)

	ide := inf.CreateElement("ide")
	tag(ide, "cUF", br.CodigoUF(m.UF))
	numero(ide, "tpAmb", int(m.Ambiente))
	numero(ide, "tpEmit", tpEmit)
	tag(ide, "mod", "58")
	numero(ide, "serie", m.Serie)
	numero(ide, "nMDF", m.Numero)
	tag(ide, "cMDF", m.CodigoNumerico)
	tag(ide, "cDV", chave[43:])
	tag(ide, "modal", "1")
	tag(ide, "dhEmi", m.Emissao.Format("2006-01-02T15:04:05-07:00"))
	tag(ide, "tpEmis", "1")
	tag(ide, "procEmi", "0")
	tag(ide, "verProc", limitar(strings.TrimSpace(m.VersaoAplic), 20, "Nitrous-1.0"))
	tag(ide, "UFIni", m.UFInicio)
	tag(ide, "UFFim", m.UFFim)
	for _, c := range m.Carregamento {
		e := ide.CreateElement("infMunCarrega")
		tag(e, "cMunCarrega", c.Codigo)
		tag(e, "xMunCarrega", textoMDFe(c.Nome, 60))
	}
	for _, u := range m.Percurso {
		tag(ide.CreateElement("infPercurso"), "UFPer", u)
	}
	if m.InicioViagem != nil {
		tag(ide, "dhIniViagem", m.InicioViagem.Format("2006-01-02T15:04:05-07:00"))
	}

	emit := inf.CreateElement("emit")
	tag(emit, "CNPJ", m.CNPJ)
	if ie := strings.TrimSpace(m.IE); ie != "" && strings.ToUpper(ie) != "ISENTO" {
		tag(emit, "IE", ie)
	}
	tag(emit, "xNome", textoMDFe(m.Nome, 60))
	if f := strings.TrimSpace(m.Fantasia); f != "" {
		tag(emit, "xFant", textoMDFe(f, 60))
	}
	e := m.Endereco
	end := emit.CreateElement("enderEmit")
	tag(end, "xLgr", textoMDFe(e.Logradouro, 60))
	tag(end, "nro", textoMDFe(limitar(e.Numero, 60, "S/N"), 60))
	if c := strings.TrimSpace(e.Complemento); c != "" {
		tag(end, "xCpl", textoMDFe(c, 60))
	}
	tag(end, "xBairro", textoMDFe(e.Bairro, 60))
	tag(end, "cMun", e.CodMunicipio)
	tag(end, "xMun", textoMDFe(e.Municipio, 60))
	if e.CEP != "" {
		tag(end, "CEP", e.CEP)
	}
	tag(end, "UF", e.UF)
	if e.Fone != "" {
		tag(end, "fone", e.Fone)
	}
	if e.Email != "" {
		tag(end, "email", e.Email)
	}

	modal := inf.CreateElement("infModal")
	modal.CreateAttr("versaoModal", versaoMDFe)
	rodo := modal.CreateElement("rodo")
	if m.RNTRC != "" {
		tag(rodo.CreateElement("infANTT"), "RNTRC", m.RNTRC)
	}
	t := m.Tracao
	vt := rodo.CreateElement("veicTracao")
	tag(vt, "placa", t.Placa)
	if t.RENAVAM != "" {
		tag(vt, "RENAVAM", t.RENAVAM)
	}
	numero(vt, "tara", t.TaraKG)
	if t.CapKG > 0 {
		numero(vt, "capKG", t.CapKG)
	}
	if t.CapM3 > 0 {
		numero(vt, "capM3", t.CapM3)
	}
	for _, c := range m.Condutores {
		cd := vt.CreateElement("condutor")
		tag(cd, "xNome", textoMDFe(c.Nome, 60))
		tag(cd, "CPF", c.CPF)
	}
	tag(vt, "tpRod", t.TipoRodado)
	tag(vt, "tpCar", t.TipoCarroceria)
	if t.UF != "" {
		tag(vt, "UF", t.UF)
	}
	for _, r := range m.Reboques {
		vr := rodo.CreateElement("veicReboque")
		tag(vr, "placa", r.Placa)
		if r.RENAVAM != "" {
			tag(vr, "RENAVAM", r.RENAVAM)
		}
		numero(vr, "tara", r.TaraKG)
		numero(vr, "capKG", r.CapKG)
		if r.CapM3 > 0 {
			numero(vr, "capM3", r.CapM3)
		}
		car := r.TipoCarroceria
		if car == "" {
			car = "00"
		}
		tag(vr, "tpCar", car)
		if r.UF != "" {
			tag(vr, "UF", r.UF)
		}
	}
	for _, l := range m.Lacres {
		if l = strings.TrimSpace(l); l != "" {
			tag(rodo.CreateElement("lacRodo"), "nLacre", textoMDFe(l, 20))
		}
	}

	doc := inf.CreateElement("infDoc")
	totNFe := 0
	for _, dc := range m.Descargas {
		md := doc.CreateElement("infMunDescarga")
		tag(md, "cMunDescarga", dc.Municipio.Codigo)
		tag(md, "xMunDescarga", textoMDFe(dc.Municipio.Nome, 60))
		for _, k := range dc.ChavesNFe {
			tag(md.CreateElement("infNFe"), "chNFe", k)
			totNFe++
		}
	}
	if s := m.Seguro; s != nil {
		seg := inf.CreateElement("seg")
		resp := seg.CreateElement("infResp")
		tag(resp, "respSeg", s.RespSeg)
		if len(s.CNPJResp) == 14 {
			tag(resp, "CNPJ", s.CNPJResp)
		} else {
			tag(resp, "CPF", s.CNPJResp)
		}
		if s.CNPJSeguradora != "" {
			is := seg.CreateElement("infSeg")
			tag(is, "xSeg", textoMDFe(s.NomeSeguradora, 30))
			tag(is, "CNPJ", s.CNPJSeguradora)
		}
		if s.Apolice != "" {
			tag(seg, "nApol", textoMDFe(s.Apolice, 20))
		}
		for _, a := range s.Averbacoes {
			tag(seg, "nAver", textoMDFe(a, 40))
		}
	}
	tot := inf.CreateElement("tot")
	numero(tot, "qNFe", totNFe)
	tag(tot, "vCarga", m.ValorCarga.StringFixed(2))
	if m.UnidadeKG {
		tag(tot, "cUnid", "01")
	} else {
		tag(tot, "cUnid", "02")
	}
	tag(tot, "qCarga", m.PesoCarga.StringFixed(4))
	if cpl := strings.TrimSpace(m.InfComplementar); cpl != "" {
		tag(inf.CreateElement("infAdic"), "infCpl", textoMDFe(cpl, 5000))
	}
	b, err := d.WriteToBytes()
	return b, chave, err
}

// QRCodeMDFe é o texto do QR Code da emissão normal (MOC 3.00b, §9.2.1): URL, chMDFe e tpAmb.
func QRCodeMDFe(chave string, amb fiscal.Ambiente) string {
	return fmt.Sprintf("%s?chMDFe=%s&tpAmb=%d", URLQRCodeMDFe, chave, int(amb))
}

func ufsDasEntregas(m MDFe) []string {
	var out []string
	for _, d := range m.Descargas {
		if len(d.Municipio.Codigo) == 7 {
			if uf := br.UFDeCodigo(d.Municipio.Codigo[:2]); uf != "" {
				out = append(out, uf)
			}
		}
	}
	return out
}

// textoMDFe tira os espaços das pontas e limita o tamanho (o esquema recusa texto com espaço nas pontas).
func textoMDFe(s string, max int) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > max {
		s = strings.TrimSpace(string(r[:max]))
	}
	return s
}

func limitar(s string, max int, padrao string) string {
	if s == "" {
		return padrao
	}
	return textoMDFe(s, max)
}
