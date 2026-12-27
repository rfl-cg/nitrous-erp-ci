package notas

import (
	"encoding/json"
	"regexp"
	"strings"

	"github.com/shopspring/decimal"

	"nitrous/api/internal/fiscal"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/num"
)

// retencoesJSON grava NULL quando não há retenção.
func retencoesJSON(r *fiscal.RetencoesFederaisNFe) []byte {
	if r == nil {
		return nil
	}
	b, _ := json.Marshal(r)
	return b
}

// textoRetencoes é a linha do infCpl (e do DANFE) com os tributos federais retidos, que o documento precisa informar: IN SRF
// 459/2004, art. 1º, § 10 (serviços entre empresas) e IN RFB 1.234/2012, art. 2º, § 6º (venda a órgão público). Sem valor
// retido, vazio: a nota sai como antes. O tributo que já está em `digitado` (o texto da pessoa) com o mesmo valor não se repete.
func textoRetencoes(r *fiscal.RetencoesFederaisNFe, digitado string) string {
	if r == nil {
		return ""
	}
	digitado = strings.ToLower(digitado)
	var partes []string
	for _, x := range []struct{ nome, escrito, valor, base string }{
		{"PIS", "pis", r.PIS, ""}, {"COFINS", "cofins", r.COFINS, ""}, {"CSLL", "csll", r.CSLL, ""},
		{"IRRF", "irrf", r.IRRF, r.BaseIRRF}, {"Previdência", "previdência|previdencia|inss", r.Previdencia, r.BasePrevidencia}} {
		v := num.DecOuZero(x.valor)
		if !v.IsPositive() {
			continue
		}
		p := x.nome + " R$ " + br.Virgula(num.S2(v))
		b := num.DecOuZero(x.base)
		if b.IsPositive() {
			p += " (base R$ " + br.Virgula(num.S2(b)) + ")"
		}
		if !retencaoEscrita(digitado, x.escrito, v, b) {
			partes = append(partes, p)
		}
	}
	if len(partes) == 0 {
		return ""
	}
	return "Retenções na fonte: " + strings.Join(partes, "; ") + "."
}

// O que vale como «escrito à mão»: uma frase do texto que declara o próprio tributo como retido, com o valor. Só três formas:
// «PIS retido R$ 6,50», «Retenção de PIS R$ 6,50» e a lista aberta por «Retenções:» ou «Valor retido:». Percentual não é valor.
var (
	fimDeFrase = regexp.MustCompile(`[.!?]+(?:\s+|$)|[\r\n]+`)
	negacao    = regexp.MustCompile(`(?:^|\PL)(?:não|nao|sem|dispensad[oa]|isent[oa])(?:\PL|$)`)
	cabecalho  = regexp.MustCompile(`^\s*(?:retenç(?:ão|ões)|retenc(?:ao|oes)|valor(?:es)?\s+retidos?|tributos?\s+retidos?)(?:\s+na\s+fonte)?\s*:\s*`)
	// um item da lista: tributo, «retido» opcional, valor com centavos, base opcional e o separador (ou o fim da frase)
	itemDaLista = regexp.MustCompile(`^(?:pis|cofins|csll|irrf|inss|previdência|previdencia)(?:\s+retid[oa])?[\s:=-]*(?:r\$\s*)?\d+(?:\.\d{3})*,\d{2}(?:\s*\(\s*base[^()]*\))?\s*(?:[;,]\s*|\s+e\s+|$)`)
	semValorAi  = regexp.MustCompile(`^(?:\d|[.,]\d|\s*%|\s*por\s+cento)`) // o número continua, ou é percentual
)

// retencaoEscrita diz se alguma frase do texto (minúsculo) declara o tributo retido com o valor exato («6,50», «1.030,00» ou
// «1030,00») e, havendo base, também com a base. Na dúvida é falso: repetir é melhor que omitir.
func retencaoEscrita(texto, nomes string, valor, base decimal.Decimal) bool {
	em := func(d decimal.Decimal) string {
		s := d.StringFixed(2)
		return "(?:" + regexp.QuoteMeta(br.Virgula(s)) + "|" + regexp.QuoteMeta(br.Moeda(s)) + ")"
	}
	trecho := `(?:` + nomes + `)(?:\s+retid[oa](?:\s+na\s+fonte)?)?[\s:=-]*(?:r\$\s*)?` + em(valor)
	// x:ok regexp: `nomes` é literal da lista acima e os valores vêm escapados
	direto := regexp.MustCompile(`(?:^|\PL)(?:(?:` + nomes + `)\s+retid[oa](?:\s+na\s+fonte)?[\s:=-]*(?:r\$\s*)?` + em(valor) +
		`|(?:retenção|retencao)(?:\s+na\s+fonte)?(?:\s+(?:de|do|da))?\s+` + trecho + `)`)
	naLista := regexp.MustCompile(`^` + trecho) // x:ok regexp: idem
	var comBase *regexp.Regexp
	if base.IsPositive() {
		comBase = regexp.MustCompile(`^\s*[(,]?\s*base(?:\s+de\s+c[áa]lculo)?(?:\s+de)?[\s:=]*(?:r\$\s*)?` + em(base)) // x:ok regexp: idem
	}
	// vale diz se, depois do valor, o número acabou e a base (quando há) vem em seguida
	vale := func(resto string) bool {
		if semValorAi.MatchString(resto) {
			return false
		}
		if comBase == nil {
			return true
		}
		m := comBase.FindStringIndex(resto)
		return m != nil && !semValorAi.MatchString(resto[m[1]:])
	}
	for _, frase := range fimDeFrase.Split(texto, -1) {
		if negacao.MatchString(frase) {
			continue
		}
		for _, m := range direto.FindAllStringIndex(frase, -1) {
			if vale(frase[m[1]:]) {
				return true
			}
		}
		c := cabecalho.FindStringIndex(frase)
		if c == nil {
			continue
		}
		// os itens em seguida, um a um; a lista acaba no primeiro trecho que não é item
		for resto := frase[c[1]:]; ; {
			if m := naLista.FindStringIndex(resto); m != nil && vale(resto[m[1]:]) {
				return true
			}
			item := itemDaLista.FindStringIndex(resto)
			if item == nil {
				break
			}
			resto = resto[item[1]:]
		}
	}
	return false
}

// temExtras diz se a nota usa veículo, reboque ou alguma retenção.
func temExtras(t *NotaTransporte, r *fiscal.RetencoesFederaisNFe) bool {
	return t != nil && (t.Veiculo != nil || len(t.Reboques) > 0 || t.RetencaoICMS != nil) || r != nil && !r.Vazia()
}

func (t NotaTransporte) paraMotor() fiscal.Transporte {
	return fiscal.Transporte{ModalidadeFrete: t.Modalidade, Veiculo: t.Veiculo, Reboques: t.Reboques, Retencao: t.RetencaoICMS}
}

// montarTransporteExtras arruma e confere os grupos opcionais do transporte: placa e UF em maiúsculas, decimais com ponto e o
// ICMS retido calculado aqui (base × alíquota), nunca o que veio de fora. Devolve as retenções federais (nil = nenhuma).
func montarTransporteExtras(f apperr.Fields, modelo, destino int, tr *NotaTransporte, entrada *fiscal.RetencoesFederaisNFe, ligado bool) *fiscal.RetencoesFederaisNFe {
	if !temExtras(tr, entrada) {
		tr.Veiculo, tr.Reboques, tr.RetencaoICMS = nil, nil, nil
		return nil
	}
	if !ligado {
		f.Add("transporte", msgTransporteDesligado)
		return entrada
	}
	if tr.Veiculo != nil {
		v := tr.Veiculo.Normalizar()
		tr.Veiculo = &v
	}
	if len(tr.Reboques) > 0 {
		reboques := make([]fiscal.VeiculoNFe, 0, len(tr.Reboques))
		for _, r := range tr.Reboques {
			reboques = append(reboques, r.Normalizar())
		}
		tr.Reboques = reboques
	}
	if tr.RetencaoICMS != nil {
		r := *tr.RetencaoICMS
		base := num.DecCampo(f, "transporte.retencao_icms.base", r.Base, false)
		aliquota := num.DecCampo(f, "transporte.retencao_icms.aliquota", r.Aliquota, false).Round(4)
		r.Servico = num.S2(num.DecCampo(f, "transporte.retencao_icms.servico", r.Servico, false))
		r.Base, r.Aliquota = num.S2(base), aliquota.StringFixed(2)
		if aliquota.Exponent() < -2 && !aliquota.Equal(aliquota.Round(2)) {
			r.Aliquota = aliquota.StringFixed(4)
		}
		r.ICMS = num.S2(base.Round(2).Mul(aliquota).Shift(-2))
		r.CFOP, r.CodigoMunicipio = br.Digits(r.CFOP), strings.TrimSpace(r.CodigoMunicipio)
		tr.RetencaoICMS = &r
	}
	fiscal.ConferirTransporte(modelo, destino, tr.paraMotor(), func(campo, msg string) {
		if campo != "transporte" {
			campo = "transporte." + campo
		}
		f.Add(campo, msg)
	})
	if entrada == nil {
		return nil
	}
	if modelo != NFe {
		f.Add("retencoes_federais", "A NFC-e não aceita retenção de tributos federais.")
		return entrada
	}
	ret := *entrada
	for _, c := range []struct {
		campo string
		valor *string
	}{{"pis", &ret.PIS}, {"cofins", &ret.COFINS}, {"csll", &ret.CSLL}, {"base_irrf", &ret.BaseIRRF}, {"irrf", &ret.IRRF},
		{"base_previdencia", &ret.BasePrevidencia}, {"previdencia", &ret.Previdencia}} {
		d := num.DecCampo(f, "retencoes_federais."+c.campo, *c.valor, false)
		*c.valor = ""
		if d.IsPositive() {
			*c.valor = num.S2(d)
		}
	}
	if ret.Vazia() {
		return nil
	}
	return &ret
}

// semExtras tira da entrada o veículo, os reboques e as retenções (cópia: a nota de origem não muda).
func semExtras(in *NotaInput) {
	in.RetencoesFederais = nil
	if in.Transporte != nil {
		t := *in.Transporte
		t.Veiculo, t.Reboques, t.RetencaoICMS = nil, nil, nil
		in.Transporte = &t
	}
}

// exigirTransporteLigado barra a emissão do rascunho que usa veículo ou retenções depois de o recurso ser desligado.
func (p *problemas) exigirTransporteLigado(n NotaFiscal, cfg FiscalConfig) {
	if !cfg.transporteRetencoes && temExtras(&n.Transporte, n.RetencoesFederais) {
		p.addCampo("transporte", msgTransporteDesligado)
	}
}
