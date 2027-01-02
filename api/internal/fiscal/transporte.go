package fiscal

import (
	"regexp"
	"strconv"
	"strings"

	"github.com/shopspring/decimal"

	"nitrous/api/internal/fiscal/tabelas"
	"nitrous/api/internal/ibge"
	"nitrous/api/internal/platform/br"
)

// Grupos opcionais da NF-e (MOC 7.0, Anexo I, grupos W e X): veículo e reboques, retenção do ICMS do serviço de transporte
// (transp/retTransp) e retenção de tributos federais (total/retTrib). Ausentes, nada muda no XML.

// MaxReboques é o limite do grupo reboque no leiaute.
const MaxReboques = 5

// VeiculoNFe é o veículo do transporte ou um reboque (TVeiculo).
type VeiculoNFe struct {
	Placa string `json:"placa" maxLength:"10" jsonschema:"placa do veículo, ex.: ABC1D23"`
	UF    string `json:"uf" maxLength:"2" jsonschema:"sigla do estado da placa (EX para o exterior)"`
	RNTC  string `json:"rntc,omitempty" required:"false" maxLength:"20" jsonschema:"registro do transportador de carga na ANTT (RNTC)"`
}

// RetencaoICMSTransporte é o grupo retTransp: ICMS do frete retido pelo remetente. Valores em texto decimal.
type RetencaoICMSTransporte struct {
	Servico         string `json:"servico" jsonschema:"valor do serviço de transporte (vServ), texto decimal"`
	Base            string `json:"base" jsonschema:"base de cálculo da retenção (vBCRet), texto decimal"`
	Aliquota        string `json:"aliquota" jsonschema:"alíquota da retenção em % (pICMSRet), texto decimal"`
	ICMS            string `json:"icms,omitempty" required:"false" jsonschema:"ICMS retido (vICMSRet); calculado pelo sistema como base × alíquota"`
	CFOP            string `json:"cfop" maxLength:"4" jsonschema:"CFOP de prestação de transporte, ex.: 5353"`
	CodigoMunicipio string `json:"codigo_municipio" maxLength:"7" jsonschema:"código IBGE do município do fato gerador (cMunFG)"`
}

// RetencoesFederaisNFe é o grupo retTrib: tributos federais retidos na operação. Zero ou vazio fica fora do XML.
type RetencoesFederaisNFe struct {
	PIS             string `json:"pis,omitempty" required:"false" jsonschema:"PIS retido, texto decimal"`
	COFINS          string `json:"cofins,omitempty" required:"false" jsonschema:"COFINS retida, texto decimal"`
	CSLL            string `json:"csll,omitempty" required:"false" jsonschema:"CSLL retida, texto decimal"`
	BaseIRRF        string `json:"base_irrf,omitempty" required:"false" jsonschema:"base de cálculo do IRRF, texto decimal"`
	IRRF            string `json:"irrf,omitempty" required:"false" jsonschema:"IRRF retido, texto decimal"`
	BasePrevidencia string `json:"base_previdencia,omitempty" required:"false" jsonschema:"base da retenção da Previdência, texto decimal"`
	Previdencia     string `json:"previdencia,omitempty" required:"false" jsonschema:"retenção da Previdência, texto decimal"`
}

// padraoPlaca é o do tipo TVeiculo/placa do esquema oficial.
var padraoPlaca = regexp.MustCompile(`^([A-Z]{2,3}[0-9]{4}|[A-Z]{3,4}[0-9]{3}|[A-Z0-9]{7})$`)

// Normalizar arruma placa, UF e RNTC como vão no XML.
func (v VeiculoNFe) Normalizar() VeiculoNFe {
	return VeiculoNFe{Placa: br.Placa(v.Placa), UF: strings.ToUpper(strings.TrimSpace(v.UF)), RNTC: strings.TrimSpace(v.RNTC)}
}

func conferirVeiculo(campo, quem string, v VeiculoNFe, problema func(campo, msg string)) {
	if !padraoPlaca.MatchString(v.Placa) {
		problema(campo+".placa", "Informe a placa "+quem+" (ex.: ABC1D23 ou ABC1234).")
	}
	if !br.UFValida(v.UF) && v.UF != "EX" {
		problema(campo+".uf", "Informe o estado da placa "+quem+".")
	}
	if len([]rune(v.RNTC)) > 20 {
		problema(campo+".rntc", "O RNTC "+quem+" tem até 20 caracteres.")
	}
}

// ConferirTransporte aplica as regras oficiais aos grupos opcionais do transporte. destino é o idDest (2 = interestadual);
// problema recebe o campo (relativo a transporte) e a mensagem. O salvar da nota e a emissão usam a mesma conferência.
func ConferirTransporte(modelo, destino int, t Transporte, problema func(campo, msg string)) {
	if t.Veiculo == nil && len(t.Reboques) == 0 && t.Retencao == nil {
		return
	}
	if modelo != 55 {
		problema("transporte", "A NFC-e não aceita veículo, reboque nem retenção do ICMS do transporte.") // rejeições 755, 756 e 757
		return
	}
	if destino == 2 && (t.Veiculo != nil || len(t.Reboques) > 0) {
		problema("veiculo", "Em operação interestadual a NF-e não admite veículo nem reboque (rejeição 868).")
	}
	if t.Veiculo != nil {
		conferirVeiculo("veiculo", "do veículo", *t.Veiculo, problema)
	}
	if len(t.Reboques) > MaxReboques {
		problema("reboques", "A NF-e aceita no máximo 5 reboques.")
	}
	for i, r := range t.Reboques {
		conferirVeiculo("reboques["+strconv.Itoa(i)+"]", "do reboque", r, problema)
	}
	if t.Retencao != nil {
		conferirRetencaoTransporte(*t.Retencao, problema)
	}
}

func decimalDoTexto(s string) (decimal.Decimal, bool) {
	d, err := decimal.NewFromString(strings.TrimSpace(s))
	return d, err == nil && !d.IsNegative()
}

func conferirRetencaoTransporte(r RetencaoICMSTransporte, problema func(campo, msg string)) {
	servico, okS := decimalDoTexto(r.Servico)
	if !okS || !servico.IsPositive() {
		problema("retencao_icms.servico", "Informe o valor do serviço de transporte.")
	}
	base, okB := decimalDoTexto(r.Base)
	if !okB || !base.IsPositive() {
		problema("retencao_icms.base", "Informe a base de cálculo da retenção.")
	}
	aliquota, okA := decimalDoTexto(r.Aliquota)
	if !okA || !aliquota.IsPositive() || aliquota.GreaterThan(decimal.NewFromInt(100)) {
		problema("retencao_icms.aliquota", "Informe a alíquota da retenção, até 100%.")
	}
	if icms, ok := decimalDoTexto(r.ICMS); okB && okA && (!ok || icms.Sub(base.Mul(aliquota).Shift(-2)).Abs().GreaterThan(tolerancia)) {
		problema("retencao_icms.icms", "O ICMS retido não confere com base × alíquota.")
	}
	if c, ok := tabelas.PorCFOP(r.CFOP); !ok || !c.Transporte { // rejeição 722
		problema("retencao_icms.cfop", "Informe um CFOP de prestação de serviço de transporte (ex.: 5353).")
	}
	if _, ok := ibge.PorCodigo(r.CodigoMunicipio); !ok { // rejeição 288
		problema("retencao_icms.codigo_municipio", "Informe o município do fato gerador do transporte.")
	}
}

// Vazia diz se não há nenhum valor retido nem base.
func (r RetencoesFederaisNFe) Vazia() bool {
	for _, v := range r.campos() {
		if d, err := decimal.NewFromString(strings.TrimSpace(v[1])); v[1] != "" && (err != nil || !d.IsZero()) {
			return false
		}
	}
	return true
}

// campos lista, na ordem do leiaute de retTrib, o nome do campo da API e o valor.
func (r RetencoesFederaisNFe) campos() [][2]string {
	return [][2]string{{"pis", r.PIS}, {"cofins", r.COFINS}, {"csll", r.CSLL}, {"base_irrf", r.BaseIRRF}, {"irrf", r.IRRF},
		{"base_previdencia", r.BasePrevidencia}, {"previdencia", r.Previdencia}}
}

func (v *validador) transporteERetencoes(n Nota) {
	ConferirTransporte(n.Modelo, n.Destino, n.Transporte, func(_, msg string) { v.add("%s", msg) })
	r := n.Totais.Retencoes
	if r == nil {
		return
	}
	if n.Modelo != 55 {
		v.add("A NFC-e não aceita retenção de tributos federais.")
	}
	for _, c := range r.campos() {
		v.naoNegativo("Retenção ("+c[0]+")", c[1])
	}
}
