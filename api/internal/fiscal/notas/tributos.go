package notas

import (
	"nitrous/api/internal/fiscal"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/texto"
	"slices"
	"strings"
	"time"

	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/num"
)

// ---------- Regras de um grupo de tributação ----------

type RegraICMS struct {
	BeneficioDIFAL        *BeneficioDIFAL `json:"beneficio_difal,omitempty" required:"false" doc:"Benefício de origem/destino, conforme Convênio ICMS 236/2021, cláusula segunda, §5º"`
	AliquotaDestino       string          `json:"aliquota_destino,omitempty" required:"false" doc:"Alíquota interna do destino para DIFAL, sem FCP"`
	Situacao              string          `json:"situacao" doc:"CST (2 dígitos, regime normal) ou CSOSN (3 dígitos, Simples Nacional)"`
	Origem                int             `json:"origem" minimum:"0" maximum:"8" doc:"Origem da mercadoria, usada quando o produto não informa a sua"`
	Aliquota              string          `json:"aliquota,omitempty" required:"false" doc:"% de ICMS"`
	Reducao               string          `json:"reducao,omitempty" required:"false" doc:"% de redução da base"`
	MVA                   string          `json:"mva,omitempty" required:"false" doc:"% de margem de valor agregado (ST)"`
	AliquotaST            string          `json:"aliquota_st,omitempty" required:"false" doc:"% de ICMS ST"`
	ReducaoST             string          `json:"reducao_st,omitempty" required:"false" doc:"% de redução da base da ST"`
	AliquotaFCP           string          `json:"aliquota_fcp,omitempty" required:"false" doc:"% do Fundo de Combate à Pobreza"`
	Diferimento           string          `json:"diferimento,omitempty" required:"false" doc:"% de diferimento (CST 51)"`
	AliquotaCredito       string          `json:"aliquota_credito,omitempty" required:"false" doc:"% de crédito do Simples Nacional (CSOSN 101, 201 e 900)"`
	PartilhaInterestadual bool            `json:"partilha_interestadual,omitempty" required:"false" doc:"Informar partilha de ICMS interestadual (DIFAL)"`
	BaseDIFAL             string          `json:"base_difal,omitempty" required:"false" enum:"unica,dupla" doc:"Base do DIFAL: unica (padrão, LC 190/2022) ou dupla (ICMS do destino por dentro); vazio: padrão da UF de destino"`
	FCPDestinoTabela      bool            `json:"fcp_destino_tabela,omitempty" required:"false" doc:"Usar o FCP geral da UF de destino (tabela do sistema) quando o grupo não informa o próprio"`
	STRetidaManual        bool            `json:"st_retida_manual,omitempty" required:"false" doc:"Manter a situação do grupo (ex.: CST 00) mesmo quando o produto foi comprado com ICMS-ST retido; sem isto a venda usa CST 60 (CSOSN 500 no Simples) com os valores da compra (X-57)"`
	DescontarDesonerado   bool            `json:"descontar_desonerado,omitempty" required:"false" doc:"Descontar ICMS desonerado no total da nota"`
}

type RegraIPI struct {
	Situacao      string `json:"situacao" doc:"CST do IPI; vazio: não utilizar"`
	Aliquota      string `json:"aliquota,omitempty" required:"false" doc:"% de IPI"`
	Enquadramento string `json:"enquadramento,omitempty" required:"false" doc:"Código de enquadramento legal (3 dígitos)"`
}

type RegraPISCOFINS struct {
	Situacao string `json:"situacao" doc:"CST do imposto"`
	Aliquota string `json:"aliquota,omitempty" required:"false" doc:"% do imposto"`
}

type AliquotaIBS struct {
	Aliquota    string `json:"aliquota,omitempty" required:"false" doc:"% da alíquota"`
	Diferimento string `json:"diferimento,omitempty" required:"false" doc:"% de diferimento"`
	Reducao     string `json:"reducao,omitempty" required:"false" doc:"% de redução da alíquota"`
}

type RegraIBSCBS struct {
	Situacao      string      `json:"situacao" doc:"CST do IBS/CBS (Reforma Tributária)"`
	Classificacao string      `json:"classificacao,omitempty" required:"false" doc:"Código de classificação tributária"`
	CBS           AliquotaIBS `json:"cbs" doc:"Alíquota, diferimento e redução da CBS"`
	IBSEstadual   AliquotaIBS `json:"ibs_estadual" doc:"Alíquota, diferimento e redução do IBS da UF"`
	IBSMunicipal  AliquotaIBS `json:"ibs_municipal" doc:"Alíquota, diferimento e redução do IBS do município"`
}

// RegraTributacao é uma linha do grupo: vale para os estados de UFs (vazio = qualquer estado de destino).
type RegraTributacao struct {
	UFs           []string       `json:"ufs" maxItems:"500" doc:"Estados de destino em que a regra se aplica; vazio: qualquer estado"`
	ICMS          RegraICMS      `json:"icms" doc:"Regra do ICMS"`
	IPI           RegraIPI       `json:"ipi" doc:"Regra do IPI"`
	PIS           RegraPISCOFINS `json:"pis" doc:"Regra do PIS"`
	COFINS        RegraPISCOFINS `json:"cofins" doc:"Regra da COFINS"`
	IBSCBS        RegraIBSCBS    `json:"ibscbs" doc:"Regra do IBS e da CBS (Reforma Tributária)"`
	TributosAprox string         `json:"tributos_aprox_pct,omitempty" required:"false" doc:"% aproximado de tributos (Lei 12.741) sobre o valor do item, da tabela do contador"`
}

var (
	cstICMS   = []string{"00", "10", "20", "30", "40", "41", "50", "51", "60", "70", "90"}
	csosnICMS = []string{"101", "102", "103", "201", "202", "203", "300", "400", "500", "900"}
	cstIPI    = []string{"00", "01", "02", "03", "04", "05", "49", "50", "51", "52", "53", "54", "55", "99"}
	cstPisCof = []string{"01", "02", "03", "04", "05", "06", "07", "08", "09", "49", "50", "51", "52", "53", "54", "55", "56", "60", "61", "62", "63", "64", "65", "66", "67", "70", "71", "72", "73", "74", "75", "98", "99"}
	cstIBSCBS = []string{"000", "010", "011", "200", "210", "220", "221", "222", "400", "410", "510", "550", "620", "800", "810", "820"}
)

func r2(d decimal.Decimal) decimal.Decimal { return d.Round(2) }
func s4(d decimal.Decimal) string          { return d.Round(4).StringFixed(4) }

func pct(base decimal.Decimal, p string) decimal.Decimal { return pctDec(base, num.TextoOuZero(p)) }

// pctDec aplica um percentual já em decimal (sem passar o número por texto).
func pctDec(base, p decimal.Decimal) decimal.Decimal {
	return base.Mul(p).Div(decimal.NewFromInt(100))
}

// ValidarRegra confere uma regra; campo é o prefixo do erro (ex.: "regras[0]").
func ValidarRegra(f apperr.Fields, campo string, r *RegraTributacao) {
	if !texto.CabeLista(f, campo+".ufs", len(r.UFs), texto.MaxOpcoes, "A lista de estados") {
		return
	}
	if r.UFs == nil {
		r.UFs = []string{}
	}
	for i, uf := range r.UFs {
		r.UFs[i] = strings.ToUpper(strings.TrimSpace(uf))
		if !br.UFValida(r.UFs[i]) {
			f.Add(campo+".ufs", "Estado inválido: "+uf+".")
		}
	}
	sit := strings.TrimSpace(r.ICMS.Situacao)
	r.ICMS.Situacao = sit
	if !slices.Contains(cstICMS, sit) && !slices.Contains(csosnICMS, sit) {
		f.Add(campo+".icms.situacao", "Escolha a situação tributária do ICMS (CST ou CSOSN).")
	}
	if r.ICMS.Origem < 0 || r.ICMS.Origem > 8 {
		f.Add(campo+".icms.origem", "Origem de 0 a 8.")
	}
	r.IPI.Situacao = strings.TrimSpace(r.IPI.Situacao)
	if r.IPI.Situacao != "" && !slices.Contains(cstIPI, r.IPI.Situacao) {
		f.Add(campo+".ipi.situacao", "CST do IPI inválido.")
	}
	for nome, p := range map[string]*RegraPISCOFINS{"pis": &r.PIS, "cofins": &r.COFINS} {
		p.Situacao = strings.TrimSpace(p.Situacao)
		if !slices.Contains(cstPisCof, p.Situacao) {
			f.Add(campo+"."+nome+".situacao", "Escolha a situação tributária.")
		}
	}
	r.IBSCBS.Situacao = strings.TrimSpace(r.IBSCBS.Situacao)
	if r.IBSCBS.Situacao == "" {
		r.IBSCBS.Situacao = "000"
	}
	if !slices.Contains(cstIBSCBS, r.IBSCBS.Situacao) {
		f.Add(campo+".ibscbs.situacao", "CST do IBS/CBS inválido.")
	}
	if bd := r.ICMS.BaseDIFAL; bd != "" && bd != string(BaseUnica) && bd != string(BaseDupla) {
		f.Add(campo+".icms.base_difal", "A base do DIFAL deve ser «unica» ou «dupla».")
	}
	if b := r.ICMS.BeneficioDIFAL; b != nil {
		if strings.TrimSpace(b.FundamentoLegal) == "" {
			f.Add(campo+".icms.beneficio_difal.fundamento_legal", "Informe o fundamento legal do benefício confirmado nas UFs.")
		}
	}
	for _, p := range percentuaisRegra(r, true) {
		if strings.TrimSpace(p.valor) == "" {
			continue
		}
		d, ok := num.Texto(p.valor)
		if !ok || d.IsNegative() || d.GreaterThan(decimal.NewFromInt(100)) {
			f.Add(campo+"."+p.chave, "Use um percentual entre 0 e 100.")
		}
	}
}

// percentualRegra é um campo de percentual da regra de tributos: a chave do erro (relativa ao grupo) e o texto digitado.
type percentualRegra struct {
	chave, valor string
	ibscbs       bool // o cálculo só lê no regime normal
}

// percentuaisRegra lista, na ordem do cadastro, os campos de percentual da regra: o validador (ValidarRegra) e o cálculo
// (CalcularItem, que bloqueia a emissão em vez de zerar o campo que não lê) olham os mesmos campos. Os do benefício do DIFAL
// entram só com comBeneficio (o cálculo os confere à parte, no próprio DIFAL).
func percentuaisRegra(r *RegraTributacao, comBeneficio bool) []percentualRegra {
	l := []percentualRegra{
		{"icms.aliquota_destino", r.ICMS.AliquotaDestino, false}, {"icms.aliquota", r.ICMS.Aliquota, false}, {"icms.reducao", r.ICMS.Reducao, false},
		{"icms.mva", r.ICMS.MVA, false}, {"icms.aliquota_st", r.ICMS.AliquotaST, false}, {"icms.reducao_st", r.ICMS.ReducaoST, false},
		{"icms.aliquota_fcp", r.ICMS.AliquotaFCP, false}, {"icms.diferimento", r.ICMS.Diferimento, false},
		{"icms.aliquota_credito", r.ICMS.AliquotaCredito, false}, {"ipi.aliquota", r.IPI.Aliquota, false}, {"pis.aliquota", r.PIS.Aliquota, false},
		{"cofins.aliquota", r.COFINS.Aliquota, false}, {"tributos_aprox_pct", r.TributosAprox, false},
		{"ibscbs.cbs.aliquota", r.IBSCBS.CBS.Aliquota, true}, {"ibscbs.ibs_estadual.aliquota", r.IBSCBS.IBSEstadual.Aliquota, true},
		{"ibscbs.ibs_municipal.aliquota", r.IBSCBS.IBSMunicipal.Aliquota, true},
		{"ibscbs.cbs.diferimento", r.IBSCBS.CBS.Diferimento, true}, {"ibscbs.cbs.reducao", r.IBSCBS.CBS.Reducao, true},
		{"ibscbs.ibs_estadual.diferimento", r.IBSCBS.IBSEstadual.Diferimento, true}, {"ibscbs.ibs_estadual.reducao", r.IBSCBS.IBSEstadual.Reducao, true},
		{"ibscbs.ibs_municipal.diferimento", r.IBSCBS.IBSMunicipal.Diferimento, true}, {"ibscbs.ibs_municipal.reducao", r.IBSCBS.IBSMunicipal.Reducao, true},
	}
	if b := r.ICMS.BeneficioDIFAL; comBeneficio && b != nil {
		l = append(l, percentualRegra{"icms.beneficio_difal.reducao_destino", b.ReducaoDestino, false}, percentualRegra{"icms.beneficio_difal.reducao_fcp", b.ReducaoFCP, false})
	}
	return l
}

// ---------- Cálculo de um item ----------

type RetencaoST struct {
	Base       string `json:"base" jsonschema:"base de cálculo do ICMS-ST retido em reais, texto decimal (vírgula também é aceita; no máximo 2 casas)"`
	Aliquota   string `json:"aliquota" jsonschema:"alíquota do ICMS-ST retido em %, texto decimal (vírgula também é aceita)"`
	Valor      string `json:"valor" jsonschema:"valor do ICMS-ST retido em reais, texto decimal (vírgula também é aceita; no máximo 2 casas)"`
	Substituto string `json:"substituto" jsonschema:"ICMS próprio do substituto em reais, texto decimal (vírgula também é aceita; no máximo 2 casas)"`
}

type EntradaCalculo struct {
	RetencaoST                                      *RetencaoST
	Interestadual, ConsumidorFinal, NaoContribuinte bool
	UFOrigem, UFDestino                             string // DIFAL: alíquota interna do destino (tabela) e interestadual do Simples
	CRT                                             int    // ICMS: 1 = CSOSN; 2 (excesso de sublimite) e 3 = CST
	Regra                                           RegraTributacao
	Quantidade                                      decimal.Decimal
	ValorUnit                                       decimal.Decimal
	Desconto                                        decimal.Decimal
	Frete                                           decimal.Decimal
	Seguro                                          decimal.Decimal
	Outras                                          decimal.Decimal
	NCM, Descricao                                  string // FECEP automático por NCM (tabela da UF do emitente)
	OrigemItem                                      *int   // origem do produto; vazio = a do grupo
	ICMSForaBasePISCOFINS                           bool   // "Tirar o ICMS da base do PIS e COFINS"
	// Emissao é a data da nota no fuso da loja. Vazia calcula como até 2026; de 2027 em diante não há PIS nem Cofins (extintos).
	Emissao time.Time
}

type ICMSItem struct {
	ValorSubstituto string `json:"valor_substituto"`
	Situacao        string `json:"situacao"`
	Origem          int    `json:"origem"`
	Base            string `json:"base"`
	Aliquota        string `json:"aliquota"`
	Valor           string `json:"valor"`
	ValorDiferido   string `json:"valor_diferido"`
	BaseST          string `json:"base_st"`
	AliquotaST      string `json:"aliquota_st"`
	ValorST         string `json:"valor_st"`
	BaseSTRetida    string `json:"base_st_retida"`
	ValorSTRetido   string `json:"valor_st_retido"`
	ValorFCP        string `json:"valor_fcp"`
	AliquotaCredito string `json:"aliquota_credito"`
	ValorCredito    string `json:"valor_credito"`
}

type IPIItem struct {
	PercentualDevolvido string `json:"percentual_devolvido,omitempty"`

	Situacao      string `json:"situacao"`
	Enquadramento string `json:"enquadramento"`
	Base          string `json:"base"`
	Aliquota      string `json:"aliquota"`
	Valor         string `json:"valor"`
}

type PISCOFINSItem struct {
	Situacao string `json:"situacao"`
	Base     string `json:"base"`
	Aliquota string `json:"aliquota"`
	Valor    string `json:"valor"`
}

type IBSCBSItem struct {
	Situacao      string `json:"situacao"`
	Classificacao string `json:"classificacao"`
	Base          string `json:"base"`
	ValorCBS      string `json:"valor_cbs"`
	ValorIBSUF    string `json:"valor_ibs_uf"`
	ValorIBSMun   string `json:"valor_ibs_mun"`
	Informativo   bool   `json:"informativo" doc:"Verdadeiro no Simples Nacional ou com IBS/CBS desativado na loja: sem efeito na nota e os valores são zero"`
	// Cálculo do motor RTC (fiscal/ibscbs); vazio em rascunho antigo, que ainda tem só o cálculo informativo acima.
	Estado          string             `json:"estado,omitempty" required:"false" doc:"CALCULADO, INCONSISTENCIA_ENTRADA ou NAO_IMPLEMENTADO (motor da Receita); nenhum ou simples quando não se calcula"`
	ValorIBS        string             `json:"valor_ibs,omitempty" required:"false" doc:"vIBS: IBS da UF + IBS do município"`
	Emite           bool               `json:"emite,omitempty" required:"false" doc:"A loja está em «emitir»: este item é incluído no XML e no IBSCBSTot"`
	Grupo           bool               `json:"grupo,omitempty" required:"false" doc:"A situação tributária gera o grupo gIBSCBS de valores (isenção e imunidade não geram)"`
	CBS             *IBSCBSTributoItem `json:"cbs,omitempty" required:"false"`
	IBSUF           *IBSCBSTributoItem `json:"ibs_uf,omitempty" required:"false"`
	IBSMun          *IBSCBSTributoItem `json:"ibs_mun,omitempty" required:"false"`
	Tratamento      string             `json:"tratamento,omitempty" required:"false"`
	Fundamento      string             `json:"fundamento,omitempty" required:"false" doc:"Fundamentação legal (texto curto)"`
	Erros           []string           `json:"erros,omitempty" required:"false"`
	Alertas         []string           `json:"alertas,omitempty" required:"false" doc:"Conferências que não impedem a emissão (ex.: alíquota da regra diferente da oficial)"`
	DataFatoGerador string             `json:"data_fato_gerador,omitempty" required:"false" doc:"Data em que o cálculo vale; a emissão em outro ano exige recalcular"`
	Simples         *IBSCBSSimplesItem `json:"simples,omitempty" required:"false" doc:"Simples Nacional a partir de 2027: evento de tributação (informativo)"`
}

// ImpostosItem é o resultado do cálculo e fica gravado em nota_itens.tributos.
type DIFALItem struct {
	BaseFCP               string `json:"base_fcp"`
	Base                  string `json:"base"`
	AliquotaDestino       string `json:"aliquota_destino"`
	AliquotaInterestadual string `json:"aliquota_interestadual"`
	AliquotaFCP           string `json:"aliquota_fcp"`
	ValorDestino          string `json:"valor_destino"`
	ValorFCP              string `json:"valor_fcp"`
}

type ImpostosItem struct {
	DIFAL            *DIFALItem             `json:"difal,omitempty" required:"false"`
	ICMS             ICMSItem               `json:"icms"`
	IPI              *IPIItem               `json:"ipi,omitempty" required:"false"`
	PIS              PISCOFINSItem          `json:"pis"`
	COFINS           PISCOFINSItem          `json:"cofins"`
	IBSCBS           IBSCBSItem             `json:"ibscbs"`
	TributosAprox    string                 `json:"tributos_aprox"`
	Avisos           []string               `json:"avisos" doc:"O que impediu ou limitou o cálculo (por exemplo, regime incompatível com a situação tributária)"`
	Parametros       *ParametrosTributarios `json:"parametros,omitempty" required:"false" doc:"Cópia imutável da regra e do contexto usados neste cálculo; ausente em XML importado ou rascunho legado"`
	BloqueiosEmissao []string               `json:"bloqueios_emissao" doc:"Regras ainda não suportadas que impedem emitir este item"`
}

type ParametrosTributarios struct {
	CRT                   int             `json:"crt"`
	Regra                 RegraTributacao `json:"regra"`
	Origem                int             `json:"origem"`
	ICMSForaBasePISCOFINS bool            `json:"icms_fora_base_piscofins"`
}

func zero2() string { return "0.00" }

func icmsVazio(sit string, origem int) ICMSItem {
	return ICMSItem{Situacao: sit, Origem: origem, Base: zero2(), Aliquota: "0.0000", Valor: zero2(), ValorDiferido: zero2(), BaseST: zero2(), AliquotaST: "0.0000",
		ValorST: zero2(), BaseSTRetida: zero2(), ValorSTRetido: zero2(), ValorFCP: zero2(), AliquotaCredito: "0.0000", ValorCredito: zero2()}
}

func pcVazio(sit string) PISCOFINSItem {
	return PISCOFINSItem{Situacao: sit, Base: zero2(), Aliquota: "0.0000", Valor: zero2()}
}

// CalcularItem aplica uma regra de tributação a um item. Não faz arredondamento fiscal além de duas casas por valor
// e não substitui a conferência do contador; o que não foi possível calcular vai em Avisos.
func CalcularItem(e EntradaCalculo) ImpostosItem {
	r := e.Regra
	prod := r2(e.Quantidade.Mul(e.ValorUnit))
	base := prod.Add(e.Frete).Add(e.Seguro).Add(e.Outras).Sub(e.Desconto)
	out := ImpostosItem{Avisos: []string{}, BloqueiosEmissao: []string{}, TributosAprox: zero2()}
	if base.IsNegative() {
		base = decimal.Zero
		out.Avisos = append(out.Avisos, "O desconto é maior que o valor do item.")
	}
	simples := e.CRT == 1 || e.CRT == 2
	simplesICMS := e.CRT == 1
	origem := r.ICMS.Origem
	if e.OrigemItem != nil {
		origem = *e.OrigemItem
	}
	// Copia também a lista para não compartilhar memória mutável com o cadastro.
	r.UFs = slices.Clone(r.UFs)
	var avisoFECEP string
	if g, aliq := fecepAutomatico(e, r); g != nil {
		r.ICMS.AliquotaFCP = aliq
		avisoFECEP = "FECEP de " + aliq + "% aplicado pelo NCM (" + g.Nome + "; " + g.BaseLegal + "). Para outro percentual, informe o FCP no grupo de tributação do produto."
	}
	if r.ICMS.BeneficioDIFAL != nil {
		b := *r.ICMS.BeneficioDIFAL
		r.ICMS.BeneficioDIFAL = &b
	}
	if avisoFECEP != "" {
		out.Avisos = append(out.Avisos, avisoFECEP)
	}
	out.Parametros = &ParametrosTributarios{CRT: e.CRT, Regra: r, Origem: origem, ICMSForaBasePISCOFINS: e.ICMSForaBasePISCOFINS}
	if r.ICMS.DescontarDesonerado {
		out.BloqueiosEmissao = append(out.BloqueiosEmissao, "Desconto do ICMS desonerado ainda não calculado: emissão bloqueada até a integração X-05.")
	}
	// Percentual da regra que não é número (regra gravada antes de o validador conferir, «1e1», texto grande demais) não vira
	// zero em silêncio: o item não emite até alguém revisar o grupo.
	for _, p := range percentuaisRegra(&r, false) {
		if _, ok := num.Texto(p.valor); !ok && strings.TrimSpace(p.valor) != "" && !(p.ibscbs && simples) {
			out.BloqueiosEmissao = append(out.BloqueiosEmissao, "Regra fiscal com número inválido em "+p.chave+": revise o grupo de tributação.")
		}
	}
	out.Avisos = append(out.Avisos, out.BloqueiosEmissao...)

	// IPI primeiro: entra na base da ST.
	ipi := decimal.Zero
	if r.IPI.Situacao != "" {
		it := &IPIItem{Situacao: r.IPI.Situacao, Enquadramento: r.IPI.Enquadramento, Base: zero2(), Aliquota: "0.0000", Valor: zero2()}
		switch r.IPI.Situacao {
		case "00", "49", "50", "99":
			ipi = r2(pct(base, r.IPI.Aliquota))
			it.Base, it.Aliquota, it.Valor = num.S2(base), s4(num.TextoOuZero(r.IPI.Aliquota)), num.S2(ipi)
		}
		out.IPI = it
	}

	// ICMS
	sit := r.ICMS.Situacao
	ic := icmsVazio(sit, origem)
	proprio, st, credito, retida, reduz := false, false, false, false, false
	switch {
	case sit == "":
		out.Avisos = append(out.Avisos, "Defina a situação tributária do ICMS no grupo de tributação.")
	case len(sit) == 3 && !simplesICMS:
		out.Avisos = append(out.Avisos, "A situação "+sit+" (CSOSN) é do Simples Nacional, e a loja está no regime normal. Ajuste o grupo de tributação.")
	case len(sit) == 2 && simplesICMS:
		out.Avisos = append(out.Avisos, "A situação "+sit+" (CST) é do regime normal, e a loja está no Simples Nacional (use CSOSN). Ajuste o grupo de tributação.")
	default:
		switch sit {
		case "00":
			proprio = true
		case "10":
			proprio, st = true, true
		case "20":
			proprio, reduz = true, true
		case "30":
			st = true
		case "51":
			proprio, reduz = true, true
		case "60", "500":
			retida = true
		case "70":
			proprio, st, reduz = true, true, true
		case "90", "900":
			proprio, reduz = true, true
			st = num.TextoOuZero(r.ICMS.MVA).IsPositive() || num.TextoOuZero(r.ICMS.AliquotaST).IsPositive()
			credito = sit == "900"
		case "101":
			credito = true
		case "201":
			st, credito = true, true
		case "202", "203":
			st = true
		}
	}
	valorProprio := decimal.Zero
	if sit == "900" && num.TextoOuZero(r.ICMS.AliquotaFCP).IsPositive() {
		msg := "O CSOSN 900 não admite FCP próprio (vFCP): remova a alíquota de FCP do grupo de tributação."
		out.BloqueiosEmissao = append(out.BloqueiosEmissao, msg)
		out.Avisos = append(out.Avisos, msg)
	}
	if st && !num.TextoOuZero(r.ICMS.AliquotaST).IsPositive() {
		msg := "Configure a alíquota da ST no grupo de tributação antes de emitir."
		out.BloqueiosEmissao = append(out.BloqueiosEmissao, msg)
		out.Avisos = append(out.Avisos, msg)
	}
	baseICMS := base
	if e.ConsumidorFinal {
		baseICMS = baseICMS.Add(ipi)
	}
	if proprio {
		bc := baseICMS
		if reduz {
			bc = baseICMS.Mul(decimal.NewFromInt(100).Sub(num.TextoOuZero(r.ICMS.Reducao))).Div(decimal.NewFromInt(100))
		}
		bc = r2(bc)
		valorProprio = r2(pct(bc, r.ICMS.Aliquota))
		ic.Base, ic.Aliquota = num.S2(bc), s4(num.TextoOuZero(r.ICMS.Aliquota))
		if sit == "51" {
			dif := r2(valorProprio.Mul(num.TextoOuZero(r.ICMS.Diferimento)).Div(decimal.NewFromInt(100)))
			ic.ValorDiferido = num.S2(dif)
			valorProprio = valorProprio.Sub(dif)
		}
		ic.Valor = num.S2(valorProprio)
		if num.TextoOuZero(r.ICMS.AliquotaFCP).IsPositive() {
			ic.ValorFCP = num.S2(r2(pct(bc, r.ICMS.AliquotaFCP)))
		}
	}
	if st {
		bst := base.Add(ipi)
		if num.TextoOuZero(r.ICMS.MVA).IsPositive() {
			bst = bst.Mul(decimal.NewFromInt(100).Add(num.TextoOuZero(r.ICMS.MVA))).Div(decimal.NewFromInt(100))
		}
		if num.TextoOuZero(r.ICMS.ReducaoST).IsPositive() {
			bst = bst.Mul(decimal.NewFromInt(100).Sub(num.TextoOuZero(r.ICMS.ReducaoST))).Div(decimal.NewFromInt(100))
		}
		bst = r2(bst)
		deducao := valorProprio
		if simplesICMS && (sit == "201" || sit == "202" || sit == "203") {
			// Resolução CGSN 140/2018, art. 28: dedução da operação própria,
			// sem destacar ICMS próprio nem usar o crédito do Simples.
			deducao = r2(pct(base, r.ICMS.Aliquota))
		}
		vst := r2(pct(bst, r.ICMS.AliquotaST)).Sub(deducao)
		if vst.IsNegative() {
			vst = decimal.Zero
		}
		ic.BaseST, ic.AliquotaST, ic.ValorST = num.S2(bst), s4(num.TextoOuZero(r.ICMS.AliquotaST)), num.S2(vst)
	}
	if retida {
		switch {
		case e.RetencaoST == nil || e.RetencaoST.vazia():
			// O grupo de ST retida é opcional no leiaute: sem os valores da aquisição ele sai omitido, nunca estimado.
			// Texto vazio (e não "0.00") é o que diz "não informado"; zero informado continua valendo como zero.
			ic.BaseSTRetida, ic.AliquotaST, ic.ValorSTRetido, ic.ValorSubstituto = "", "", "", ""
		case !e.RetencaoST.valida():
			out.BloqueiosEmissao = append(out.BloqueiosEmissao, "Preencha base, alíquota, valor retido e valor do substituto da aquisição. Informe zero explicitamente quando legítimo.")
			out.Avisos = append(out.Avisos, out.BloqueiosEmissao[len(out.BloqueiosEmissao)-1])
		default:
			ic.BaseSTRetida = num.S2(num.TextoOuZero(e.RetencaoST.Base))
			ic.AliquotaST = s4(num.TextoOuZero(e.RetencaoST.Aliquota))
			ic.ValorSTRetido = num.S2(num.TextoOuZero(e.RetencaoST.Valor))
			ic.ValorSubstituto = num.S2(num.TextoOuZero(e.RetencaoST.Substituto))
		}
	}

	if credito {
		ic.AliquotaCredito = s4(num.TextoOuZero(r.ICMS.AliquotaCredito))
		ic.ValorCredito = num.S2(r2(pct(base, r.ICMS.AliquotaCredito)))
	}
	var difalErro string
	if e.CRT == 1 && r.ICMS.PartilhaInterestadual {
		out.Avisos = append(out.Avisos, "O Simples Nacional não calcula nem informa o DIFAL (ADI 5469 do STF); a opção do grupo de tributação foi ignorada.")
	}
	out.DIFAL, difalErro = calcularDIFAL(e, baseICMS)
	if difalErro != "" {
		out.BloqueiosEmissao = append(out.BloqueiosEmissao, difalErro)
		out.Avisos = append(out.Avisos, difalErro)
	}
	if out.DIFAL != nil {
		ic.ValorFCP = zero2() // FCP do destino pertence ao grupo ICMSUFDest.
	}
	out.ICMS = ic

	// PIS e COFINS
	baseCont := base
	if e.ICMSForaBasePISCOFINS {
		baseCont = baseCont.Sub(num.DecOuZero(ic.Valor))
		if baseCont.IsNegative() {
			baseCont = decimal.Zero
		}
	}
	calc := func(rg RegraPISCOFINS, nome string) PISCOFINSItem {
		it := pcVazio(rg.Situacao)
		switch rg.Situacao {
		case "01", "02", "49", "98", "99":
			it.Base, it.Aliquota = num.S2(baseCont), s4(num.TextoOuZero(rg.Aliquota))
			it.Valor = num.S2(r2(pct(baseCont, rg.Aliquota)))
		case "03":
			out.Avisos = append(out.Avisos, "O "+nome+" por quantidade (CST 03) ainda não é calculado; informe o valor depois.")
		default:
			if num.TextoOuZero(rg.Aliquota).IsPositive() && rg.Situacao >= "50" {
				it.Base, it.Aliquota = num.S2(baseCont), s4(num.TextoOuZero(rg.Aliquota))
				it.Valor = num.S2(r2(pct(baseCont, rg.Aliquota)))
			}
		}
		return it
	}
	if fiscal.PISCOFINSExtinto(e.Emissao) {
		out.PIS, out.COFINS = pcVazio(""), pcVazio("")
	} else {
		out.PIS, out.COFINS = calc(r.PIS, "PIS"), calc(r.COFINS, "COFINS")
	}

	// IBS/CBS: informativo. No Simples Nacional a Reforma ainda não tem efeito.
	ib := IBSCBSItem{Situacao: r.IBSCBS.Situacao, Classificacao: r.IBSCBS.Classificacao, Base: zero2(), ValorCBS: zero2(), ValorIBSUF: zero2(), ValorIBSMun: zero2(), Informativo: simples}
	if !simples && r.IBSCBS.Situacao != "" {
		ib.Base = num.S2(base)
		liquido := func(a AliquotaIBS) decimal.Decimal {
			v := pct(base, a.Aliquota)
			v = v.Mul(decimal.NewFromInt(100).Sub(num.TextoOuZero(a.Reducao))).Div(decimal.NewFromInt(100))
			return r2(v.Mul(decimal.NewFromInt(100).Sub(num.TextoOuZero(a.Diferimento))).Div(decimal.NewFromInt(100)))
		}
		ib.ValorCBS, ib.ValorIBSUF, ib.ValorIBSMun = num.S2(liquido(r.IBSCBS.CBS)), num.S2(liquido(r.IBSCBS.IBSEstadual)), num.S2(liquido(r.IBSCBS.IBSMunicipal))
	}
	out.IBSCBS = ib

	if num.TextoOuZero(r.TributosAprox).IsPositive() {
		out.TributosAprox = num.S2(r2(pct(prod, r.TributosAprox)))
	}
	return out
}

// ---------- Escolha da regra ----------

// EscolherRegra prefere o regime da loja, com regra da UF de destino ou geral.
func EscolherRegra(regras []RegraTributacao, ufDestino string, crt int) (RegraTributacao, bool) {
	// Mantém a seleção e os avisos existentes quando o grupo só tem regras de outro regime.
	compativeis := make([]RegraTributacao, 0, len(regras))
	for _, r := range regras {
		if (crt == 1 && len(r.ICMS.Situacao) == 3) || ((crt == 2 || crt == 3) && len(r.ICMS.Situacao) == 2) {
			compativeis = append(compativeis, r)
		}
	}
	if len(compativeis) > 0 {
		regras = compativeis
	}
	var geral *RegraTributacao
	for i := range regras {
		if len(regras[i].UFs) == 0 {
			if geral == nil {
				geral = &regras[i]
			}
			continue
		}
		if slices.Contains(regras[i].UFs, ufDestino) {
			return regras[i], true
		}
	}
	if geral != nil {
		return *geral, true
	}
	if len(compativeis) == 0 && len(regras) > 0 {
		return regras[0], true
	}
	return RegraTributacao{}, false
}

// ---------- Totais da nota ----------

type TotaisNota struct {
	Produtos, Frete, Seguro, Desconto, Outras    decimal.Decimal
	BaseICMS, ICMS, BaseST, ST, IPI, PIS, COFINS decimal.Decimal
	Tributos, Total                              decimal.Decimal
}

type LinhaTotais struct {
	Produtos, Frete, Seguro, Desconto, Outras decimal.Decimal
	Impostos                                  ImpostosItem
}

func SomarTotais(linhas []LinhaTotais) TotaisNota {
	var t TotaisNota
	for _, l := range linhas {
		t.Produtos = t.Produtos.Add(l.Produtos)
		t.Frete = t.Frete.Add(l.Frete)
		t.Seguro = t.Seguro.Add(l.Seguro)
		t.Desconto = t.Desconto.Add(l.Desconto)
		t.Outras = t.Outras.Add(l.Outras)
		t.BaseICMS = t.BaseICMS.Add(num.DecOuZero(l.Impostos.ICMS.Base))
		t.ICMS = t.ICMS.Add(num.DecOuZero(l.Impostos.ICMS.Valor))
		t.BaseST = t.BaseST.Add(num.DecOuZero(l.Impostos.ICMS.BaseST))
		t.ST = t.ST.Add(num.DecOuZero(l.Impostos.ICMS.ValorST))
		if l.Impostos.IPI != nil {
			t.IPI = t.IPI.Add(num.DecOuZero(l.Impostos.IPI.Valor))
		}
		t.PIS = t.PIS.Add(num.DecOuZero(l.Impostos.PIS.Valor))
		t.COFINS = t.COFINS.Add(num.DecOuZero(l.Impostos.COFINS.Valor))
		t.Tributos = t.Tributos.Add(num.DecOuZero(l.Impostos.TributosAprox))
	}
	// vNF = vProd - vDesc + vST + vFrete + vSeg + vOutro + vIPI
	t.Total = t.Produtos.Sub(t.Desconto).Add(t.ST).Add(t.Frete).Add(t.Seguro).Add(t.Outras).Add(t.IPI)
	return t
}
