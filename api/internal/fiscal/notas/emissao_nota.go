package notas

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/shopspring/decimal"

	"nitrous/api/internal/fiscal"
	"nitrous/api/internal/fiscal/sefaz"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/texto"
)

// ---------- Rascunho → fiscal.Nota ----------

// Tributações que o motor sabe escrever no XML. O resto é barrado antes de transmitir, com a explicação.
var (
	icmsEmitiveis = []string{"00", "10", "20", "30", "40", "41", "50", "60", "70", "51", "90", "900", "101", "102", "103", "201", "202", "203", "300", "400", "500"}
	ipiTributado  = []string{"00", "49", "50", "99"}
	ipiNaoTrib    = []string{"01", "02", "03", "04", "05", "51", "52", "53", "54", "55"}
)

// limpa tira espaços repetidos e quebras de linha (a SEFAZ rejeita texto com quebra) e corta no limite do campo.
func limpa(s string, max int) string {
	s = texto.Espacos(s)
	if max > 0 && utf8.RuneCountInString(s) > max {
		s = strings.TrimSpace(string([]rune(s)[:max]))
	}
	return s
}

// infoComplementar é o texto de infCpl (e do DANFE): o do rascunho mais os tributos aproximados (Lei 12.741) e, quando houver,
// as retenções federais.
func infoComplementar(n NotaFiscal, crt int) string {
	partes := []string{}
	if t := strings.TrimSpace(n.InfoComplementar); t != "" {
		partes = append(partes, texto.Espacos(strings.NewReplacer("\r", " ", "\n", "; ", "\t", " ").Replace(t)))
	}
	if v := num.DecOuZero(n.Totais.Tributos); v.IsPositive() && !strings.Contains(strings.ToLower(n.InfoComplementar), "valor aproximado dos tributos") {
		partes = append(partes, "Valor aproximado dos tributos: R$ "+br.Virgula(num.S2(v))+" (Lei 12.741/2012).")
	}
	// Textos obrigatórios no fim: o limite corta o que vem antes, nunca eles.
	var fim []string
	retencoes := textoRetencoes(n.RetencoesFederais, "")
	if retencoes != "" {
		fim = append(fim, retencoes)
	}
	if textoDIFALSimplesDevido(n, crt) && !strings.Contains(strings.ToUpper(n.InfoComplementar), "ADI 5469") {
		fim = append(fim, TextoDIFALSimples)
	}
	limite := 2000
	if len(fim) > 0 {
		limite -= utf8.RuneCountInString(strings.Join(fim, " ")) + 1 // reserva o lugar deles
	}
	s := strings.Join(partes, " ")
	if utf8.RuneCountInString(s) > limite {
		s = strings.TrimSpace(string([]rune(s)[:limite]))
	}
	// a retenção que a pessoa escreveu à mão sai da linha automática; vale o texto que de fato ficou depois do corte
	if retencoes != "" {
		if t := textoRetencoes(n.RetencoesFederais, s); t != "" {
			fim[0] = t
		} else {
			fim = fim[1:]
		}
	}
	return strings.TrimSpace(strings.Join(append([]string{s}, fim...), " "))
}

// TextoDIFALSimples vai no infCpl da venda interestadual a consumidor final não contribuinte feita por emitente
// do Simples Nacional, que não recolhe o DIFAL. Decisão X-57 (Rafael, 30/11/2026); fontes: ADI 5469 (STF, 2021)
// e Convênio ICMS 236/2021, omisso quanto ao Simples.
const TextoDIFALSimples = "ICMS DIFAL NÃO RECOLHIDO NOS TERMOS DA ADI 5469/2021 STF"

func textoDIFALSimplesDevido(n NotaFiscal, crt int) bool {
	return crt == 1 && n.TipoOperacao == 1 && n.Finalidade == 1 && n.Destino == 2 && n.ConsumidorFinal &&
		n.Destinatario != nil && n.Destinatario.IndicadorIE == 9
}

func icmsParaMotor(it NotaItem, f *problemas) fiscal.ICMS {
	ic := it.Impostos.ICMS
	sit := ic.Situacao
	out := fiscal.ICMS{Origem: ic.Origem}
	if !slices.Contains(icmsEmitiveis, sit) {
		nome := map[string]string{"51": "com diferimento (CST 51)", "90": "outros (CST 90)", "900": "outros (CSOSN 900)"}[sit]
		if nome == "" {
			nome = "situação " + sit
		}
		f.item(it, "o ICMS "+nome+" ainda não é emitido pelo Nitrous. Use outra situação tributária no grupo de tributação ou emita por outro sistema.")
		return out
	}

	if len(sit) == 3 {
		out.CSOSN = sit
	} else {
		out.CST = sit
	}
	var reducao, mva, reducaoST string
	if p := it.Impostos.Parametros; p != nil {
		reducao, mva, reducaoST = p.Regra.ICMS.Reducao, p.Regra.ICMS.MVA, p.Regra.ICMS.ReducaoST
	}
	switch sit {
	case "00", "10", "20", "70", "51", "90", "900":
		out.ModalidadeBC, out.Base, out.Aliquota, out.Valor = "3", ic.Base, ic.Aliquota, ic.Valor
		if sit == "20" || sit == "70" || sit == "51" || sit == "90" || sit == "900" {
			out.Reducao = s4(num.DecOuZero(reducao))
		}
	case "60", "500":
		if ic.BaseSTRetida != "" { // vazio = ST retida não informada: o grupo opcional sai omitido
			out.BaseSTRetida, out.AliquotaST, out.ValorSTRetido, out.ValorSubstituto = ic.BaseSTRetida, ic.AliquotaST, ic.ValorSTRetido, ic.ValorSubstituto
		}
	case "101":
		out.AliquotaCredito, out.Credito = ic.AliquotaCredito, ic.ValorCredito
	}
	switch sit {
	case "10", "30", "70", "201", "202", "203", "90", "900":
		if (sit == "90" || sit == "900") && !num.DecOuZero(ic.BaseST).IsPositive() {
			break
		}
		out.ModalidadeBCST, out.BaseST, out.AliquotaST, out.ValorST = "4", ic.BaseST, ic.AliquotaST, ic.ValorST
		if num.DecOuZero(mva).IsPositive() {
			out.MVA = s4(num.DecOuZero(mva))
		}
		if num.DecOuZero(reducaoST).IsPositive() {
			out.ReducaoST = s4(num.DecOuZero(reducaoST))
		}
		if sit == "201" {
			out.AliquotaCredito, out.Credito = ic.AliquotaCredito, ic.ValorCredito
		}
	}
	if p := it.Impostos.Parametros; p != nil {
		out.BaseFCP, out.AliquotaFCP, out.ValorFCP = ic.Base, s4(num.DecOuZero(p.Regra.ICMS.AliquotaFCP)), ic.ValorFCP
		out.ValorOperacao, out.Diferimento, out.ValorDiferido = num.S2(num.DecOuZero(ic.Valor).Add(num.DecOuZero(ic.ValorDiferido))), s4(num.DecOuZero(p.Regra.ICMS.Diferimento)), ic.ValorDiferido
	}
	if sit == "900" {
		out.AliquotaCredito, out.Credito = ic.AliquotaCredito, ic.ValorCredito
	}
	return out
}

// problemas acumula o que impede a emissão, em linguagem de quem usa o sistema.
type problemas struct {
	lista  []string
	campos map[string]string // campo da nota -> mensagem (ponteiro do erro RFC 9457), além da lista
}

func (p *problemas) add(msg string) { p.lista = append(p.lista, msg) }

// addCampo registra o problema e o aponta para um campo da nota (ex.: pagamentos[0].transacao_id).
func (p *problemas) addCampo(campo, msg string) {
	p.lista = append(p.lista, msg)
	if p.campos == nil {
		p.campos = map[string]string{}
	}
	if _, ok := p.campos[campo]; !ok {
		p.campos[campo] = msg
	}
}

// erro devolve o erro 422 da emissão, com os campos apontados quando houver.
func (p *problemas) erro(prefixo string) error {
	e := &apperr.Error{Kind: apperr.KindInvalid, Msg: prefixo + p.texto()}
	if len(p.campos) > 0 {
		e.Fields = p.campos
	}
	return e
}
func (p *problemas) item(it NotaItem, msg string) {
	p.lista = append(p.lista, fmt.Sprintf("Item %d (%s): %s", it.Ordem, it.Descricao, msg))
}
func (p *problemas) texto() string { return strings.Join(p.lista, " ") }

func contribParaMotor(it NotaItem, nome string, v PISCOFINSItem, f *problemas) fiscal.Contribuicao {
	if v.Situacao == "03" {
		f.item(it, "o "+nome+" por quantidade (CST 03) ainda não é emitido pelo Nitrous.")
	}
	return fiscal.Contribuicao{CST: v.Situacao, Base: v.Base, Aliquota: v.Aliquota, Valor: v.Valor}
}

// destinatarioTemEndereco é o único critério de o XML levar o enderDest (E05), usado pelo montador, pelos avisos da nota e pelo IBS/CBS:
// NF-e sempre; NFC-e só com logradouro, e sem CPF/CNPJ o grupo dest inteiro sai da nota. O leiaute 4.00 deixa o enderDest opcional (o cMun
// vem dentro dele) e o MOC 7.0, Anexo I, só o exige na NF-e (regra E05-10, rejeição 726) e na NFC-e com entrega em domicílio, indPres=4
// (regra E05-20, rejeição 788, conferida em fiscal.ValidarNota).
func destinatarioTemEndereco(d *NotaDestinatario, modelo int) bool {
	if d == nil || (modelo == NFCe && br.Doc(d.Documento) == "") {
		return false
	}
	return d.Logradouro != "" || modelo == NFe
}

// msgSomaPagamentos é o aviso do rascunho e o erro da emissão da NFC-e quando os pagamentos não fecham com a nota.
func msgSomaPagamentos(soma decimal.Decimal, total string) string {
	return fmt.Sprintf("A soma dos pagamentos (%s) é diferente do total da nota (%s).", br.Moeda(num.S2(soma)), br.Moeda(total))
}

// paraNotaFiscal converte o rascunho gravado (com a tributação persistida de cada item) no documento do motor.
// Não calcula imposto: usa os valores gravados e confere se são coerentes com o que o motor consegue escrever.
func (s *Service) paraNotaFiscal(ctx context.Context, n NotaFiscal, cfg FiscalConfig, ambiente int, cnf string, agora time.Time) (fiscal.Nota, *problemas) {
	f := &problemas{}
	uf := cfg.UF
	fuso := fusoUF(uf)
	out := fiscal.Nota{
		Modelo: n.Modelo, Serie: n.Serie, Numero: int(n.Numero), Ambiente: fiscal.Ambiente(ambiente), UF: uf, CodigoMunicipio: cfg.CodigoMunicipio,
		NaturezaOperacao: limpa(n.NaturezaNome, 60), Emissao: n.Emissao.In(fuso), TipoEmissao: 1, TipoOperacao: n.TipoOperacao, Destino: n.Destino, Finalidade: n.Finalidade,
		Presenca: n.Presenca, CodigoNumerico: cnf, AutorizadosXML: autorizadosXML(cfg, n.Modelo), InformacoesAdicionais: infoComplementar(n, cfg.CRT), InformacoesFisco: limpa(n.InfoFisco, 2000),
	}
	if n.ConsumidorFinal {
		out.ConsumidorFinal = 1
	}
	out.IndIntermed = n.IndIntermed
	if out.IndIntermed == nil {
		out.IndIntermed = indIntermedPadrao(n.Presenca, n.TipoOperacao, n.Finalidade, cfopsDosItens(n.Itens)) // rascunho de antes do cadastro de intermediadores
	}
	if out.IndIntermed != nil && *out.IndIntermed == 1 {
		out.Intermediador = &fiscal.Intermediador{CNPJ: n.IntermediadorCNPJ, IDCadastro: n.IDCadIntTran}
	}
	if n.DataSaida != nil && n.Modelo == NFe {
		out.DataSaida = n.DataSaida.In(fuso)
	}
	if n.Modelo == NFe {
		out.NFeReferenciadas = n.NFeReferenciadas
		out.OrigensDFe = n.origensDFe
	}
	if out.NaturezaOperacao == "" {
		f.add("Informe a natureza da operação.")
	}
	if n.Emissao.After(agora.Add(5 * time.Minute)) {
		f.add("A data de emissão está no futuro. Ajuste a data e a hora da nota.")
	}
	if n.Destino == 3 || (n.Destinatario != nil && n.Destinatario.UF == "EX") {
		f.add("Operações com o exterior ainda não são emitidas pelo Nitrous.")
	}
	for _, k := range n.NFeReferenciadas {
		if err := sefaz.ValidarChave(k); err != nil {
			f.add("Nota referenciada " + k + ": " + err.Error() + ".")
		}
	}

	// Emitente: a loja.
	if len(cfg.Pendencias) > 0 {
		f.add("Dados fiscais da loja incompletos: " + strings.Join(cfg.Pendencias, ", ") + ".")
	}
	ie := strings.ToUpper(strings.TrimSpace(cfg.IE))
	if ie != "ISENTO" {
		ie = br.Digits(ie)
	}
	exclusivo := cfg.PerfilEmissor == PerfilExclusivoIBSCBS
	semICMS := exclusivo && !fiscal.DispensaExclusivoIBSCBS(out)
	if exclusivo {
		ie = "" // X-41: o contribuinte exclusivo de IBS/CBS emite sem IE (NT 2026.007)
		if n.Modelo == NFCe {
			f.add("O perfil de contribuinte exclusivo de IBS/CBS só emite NF-e: a NFC-e exige inscrição estadual (rejeição 156).")
		}
	}
	out.Emitente = fiscal.Emitente{ExclusivoIBSCBS: exclusivo, CNPJ: br.Doc(cfg.CNPJ), IE: ie, Nome: limpa(cfg.RazaoSocial, 60), Fantasia: limpa(cfg.Fantasia, 60), CRT: cfg.CRT,
		Endereco: fiscal.Endereco{Logradouro: limpa(cfg.Logradouro, 60), Numero: limpa(cfg.Numero, 60), Complemento: limpa(cfg.Complemento, 60), Bairro: limpa(cfg.Bairro, 60),
			CodigoMunicipio: cfg.CodigoMunicipio, Municipio: limpa(cfg.Cidade, 60), UF: uf, CEP: br.Digits(cfg.CEP), Telefone: telefone(cfg.Telefone)}}
	if out.Emitente.Endereco.Numero == "" {
		out.Emitente.Endereco.Numero = "S/N"
	}
	// Simples Nacional na RTC (NT 2026.005): tpRegimeIBSCBS no emitente e cAtivSN em cada item, só para notas emitidas a partir de fiscal.InicioSimplesRTC
	// (o esquema 010h só vale na SEFAZ a partir daí) e só quando o CRT e o regime da loja os exigem. O cAtivSN de cada item sai de atividadeSNItem:
	// a escolha do item, o 90 sugerido a partir de 2027 ou a atividade gravada na loja (sem padrão: vazio não vai ao XML).
	out.Emitente.RegimeIBSCBS = regimeNaEmissao(cfg, out.Emissao)

	// Destinatário.
	if n.DevolucaoVendaID != nil && n.Destinatario == nil {
		f.add("Informe o CPF ou CNPJ e os dados do destinatário antes de emitir a devolução.")
	}
	if d := n.Destinatario; d != nil {
		dest := &fiscal.Destinatario{Documento: br.Doc(d.Documento), Nome: limpa(d.Nome, 60), Email: limpa(d.Email, 60), IndicadorIE: d.IndicadorIE}
		if dest.IndicadorIE == 1 {
			dest.IE = br.Digits(d.IE)
			if dest.IE == "" {
				f.add("O destinatário é contribuinte do ICMS: informe a inscrição estadual dele.")
			}
		}
		if destinatarioTemEndereco(d, n.Modelo) {
			num := limpa(d.Numero, 60)
			if num == "" {
				num = "S/N"
			}
			dest.Endereco = &fiscal.Endereco{Logradouro: limpa(d.Logradouro, 60), Numero: num, Complemento: limpa(d.Complemento, 60), Bairro: limpa(d.Bairro, 60),
				CodigoMunicipio: br.Digits(d.CodigoMunicipio), Municipio: limpa(d.Cidade, 60), UF: d.UF, CEP: br.Digits(d.CEP), Telefone: telefone(d.Telefone)}
		}
		if dest.Documento == "" && n.Modelo == NFCe {
			// Consumidor sem identificação: o grupo dest sai da nota.
			out.Destinatario = nil
		} else {
			out.Destinatario = dest
		}
	}

	out.Retirada, out.Entrega = n.Retirada.paraLocalFiscal(), n.Entrega.paraLocalFiscal() // X-39 (NT 2026.007)
	out.Exportacao = n.Exportacao.paraMotor()

	// Itens.
	soma := struct{ prod, desc, frete, seg, outras, st, ipi, ipiDev decimal.Decimal }{}
	casasUnitario := int32(6)
	if n.DevolucaoVendaID != nil || n.DevolucaoCompraID != nil {
		casasUnitario = 10
	}
	for _, it := range n.Itens {
		if it.Impostos.Parametros == nil {
			f.item(it, "recalcule o rascunho (salve a nota novamente) para gravar os parâmetros tributários antes de emitir.")
		}
		cod := limpa(it.Codigo, 60)
		if cod == "" {
			cod = fmt.Sprint(it.Ordem)
		}
		ean := br.Digits(it.EAN)
		if !slices.Contains([]int{8, 12, 13, 14}, len(ean)) {
			ean = ""
		}
		un := limpa(it.Unidade, 6)
		if un == "" {
			un = "UN"
		}
		fi := fiscal.Item{DFeReferenciado: it.DFeReferenciado, Codigo: cod, EAN: ean, Descricao: limpa(it.Descricao, 120), NCM: it.NCM, CEST: it.CEST, CFOP: it.CFOP, Unidade: un,
			Quantidade: num.DecOuZero(it.Quantidade).StringFixed(4), ValorUnitario: valorUnitarioFiscal(num.DecOuZero(it.ValorUnit), casasUnitario), ValorTotal: num.S2(num.DecOuZero(it.Subtotal)),
			IBSCBS: ibscbsParaMotor(it, cfg, out.Emissao, n.DevolucaoVendaID != nil || n.DevolucaoCompraID != nil, f)}
		if semICMS {
			fi.ICMS = fiscal.ICMS{} // X-41: NF-e sem IE não leva ICMS (rejeição 161)
		} else {
			fi.ICMS = icmsParaMotor(it, f)
		}
		fi.AtividadeSN, _ = atividadeSNItem(cfg, out.Emissao, n.Finalidade, n.TipoOperacao, it.CFOP, it.AtividadeSN)
		if len(it.NCM) != 8 {
			f.item(it, "informe o NCM (8 números).")
		}
		if len(it.CFOP) != 4 {
			f.item(it, "informe o CFOP (4 números).")
		}
		if v := num.DecOuZero(it.Frete); v.IsPositive() {
			fi.Frete = num.S2(v)
		}
		if v := num.DecOuZero(it.Seguro); v.IsPositive() {
			fi.Seguro = num.S2(v)
		}
		if v := num.DecOuZero(it.Desconto); v.IsPositive() {
			fi.Desconto = num.S2(v)
		}
		if v := num.DecOuZero(it.Outras); v.IsPositive() {
			fi.OutrasDespesas = num.S2(v)
		}
		if ip := it.Impostos.IPI; ip != nil {
			enq := strings.TrimSpace(ip.Enquadramento)
			if enq == "" {
				enq = "999"
			}
			switch {
			case ip.PercentualDevolvido != "":
				fi.IPIDevolvido = &fiscal.IPIDevolvido{Percentual: ip.PercentualDevolvido, Valor: ip.Valor}
				soma.ipiDev = soma.ipiDev.Add(num.DecOuZero(ip.Valor))
			case slices.Contains(ipiTributado, ip.Situacao):
				fi.IPI = &fiscal.IPI{CST: ip.Situacao, Enquadramento: enq, Base: ip.Base, Aliquota: ip.Aliquota, Valor: ip.Valor}
			case slices.Contains(ipiNaoTrib, ip.Situacao):
				fi.IPI = &fiscal.IPI{CST: ip.Situacao, Enquadramento: enq}
			default:
				f.item(it, "o CST "+ip.Situacao+" do IPI ainda não é emitido pelo Nitrous.")
			}
		}
		if !fiscal.PISCOFINSExtinto(out.Emissao) {
			fi.PIS = contribParaMotor(it, "PIS", it.Impostos.PIS, f)
			fi.COFINS = contribParaMotor(it, "COFINS", it.Impostos.COFINS, f)
			// Rascunho calculado com data de 2027 e enviado ainda em 2026: os itens estão sem PIS e Cofins, que ainda valem.
			if fi.PIS.CST == "" && fi.COFINS.CST == "" && it.Impostos.Parametros != nil && n.Finalidade != 5 && n.Finalidade != 6 {
				f.item(it, "confira a data de emissão e salve o rascunho novamente para calcular o PIS e a Cofins (eles valem até 31/12/2026).")
			}
		}
		if d := it.Impostos.DIFAL; d != nil && !semICMS {
			fi.DIFAL = &fiscal.DIFAL{Base: d.Base, BaseFCP: d.BaseFCP, AliquotaDestino: d.AliquotaDestino, AliquotaInterestadual: d.AliquotaInterestadual, AliquotaFCP: d.AliquotaFCP, ValorDestino: d.ValorDestino, ValorFCP: d.ValorFCP}
		}
		out.Itens = append(out.Itens, fi)
		soma.prod = soma.prod.Add(num.DecOuZero(it.Subtotal))
		soma.desc, soma.frete, soma.seg, soma.outras = soma.desc.Add(num.DecOuZero(it.Desconto)), soma.frete.Add(num.DecOuZero(it.Frete)), soma.seg.Add(num.DecOuZero(it.Seguro)), soma.outras.Add(num.DecOuZero(it.Outras))
		soma.st = soma.st.Add(num.DecOuZero(it.Impostos.ICMS.ValorST))
		if it.Impostos.IPI != nil {
			soma.ipi = soma.ipi.Add(num.DecOuZero(it.Impostos.IPI.Valor))
		}
	}
	if len(n.Itens) == 0 {
		f.add("A nota não tem produtos.")
	}

	// Totais: o vNF precisa fechar com a soma dos itens (regra da SEFAZ); senão o rascunho está defasado.
	t := n.Totais
	vnf := soma.prod.Sub(soma.desc).Add(soma.st).Add(soma.frete).Add(soma.seg).Add(soma.outras).Add(soma.ipi)
	if !vnf.Round(2).Equal(num.DecOuZero(t.Total)) {
		f.add(fmt.Sprintf("O total da nota (%s) não confere com a soma dos itens (%s). Salve o rascunho novamente para recalcular.", t.Total, num.S2(vnf)))
	}
	troco := decimal.Zero
	for _, p := range n.Pagamentos {
		troco = troco.Add(num.DecOuZero(p.Troco))
	}
	if semICMS {
		t.BaseICMS, t.ICMS, t.BaseST, t.ST = "0.00", "0.00", "0.00", "0.00"
	}
	out.Totais = fiscal.Totais{BaseICMS: t.BaseICMS, ICMS: t.ICMS, ICMSDesonerado: "0.00", BaseST: t.BaseST, ST: t.ST, Produtos: t.Produtos, Frete: t.Frete, Seguro: t.Seguro, Desconto: t.Desconto,
		IPI: num.S2(num.DecOuZero(t.IPI).Sub(soma.ipiDev)), IPIDevolvido: num.S2(soma.ipiDev), PIS: t.PIS, COFINS: t.COFINS, OutrasDespesas: t.Outras, Nota: t.Total, Tributos: t.Tributos, IBSCBS: totaisIBSCBSParaMotor(n, cfg, out.Emissao)}
	for _, it := range n.Itens {
		out.Totais.FCP = num.S2(num.DecOuZero(out.Totais.FCP).Add(num.DecOuZero(it.Impostos.ICMS.ValorFCP)))
	}
	if troco.IsPositive() {
		out.Totais.Troco = num.S2(troco)
	}

	s.preencherValorLiquido(ctx, &out, n.Itens, cfg)
	s.preencherVinculosPagamento(ctx, &out, n, cfg, f)

	for _, aviso := range avisosNFCeBA(n, uf) {
		f.add(aviso)
	}

	// Transporte.
	out.Transporte = fiscal.Transporte{ModalidadeFrete: n.Transporte.Modalidade}
	if n.Transporte.Modalidade != 9 {
		doc := br.Doc(n.Transporte.Documento)
		if len(doc) == 11 || len(doc) == 14 {
			out.Transporte.Transportador = &fiscal.Transportador{Documento: doc, Nome: limpa(n.Transporte.Nome, 60), IE: br.Digits(n.Transporte.IE), Endereco: limpa(n.Transporte.Endereco, 60),
				Municipio: limpa(n.Transporte.Cidade, 60), UF: n.Transporte.UF}
		}
	}
	// Veículo, reboques e retenções (nota-55); a chave da empresa é conferida em exigirTransporteLigado.
	extra := n.Transporte.paraMotor()
	if n.Transporte.Modalidade != 9 {
		out.Transporte.Veiculo, out.Transporte.Reboques, out.Transporte.Retencao = extra.Veiculo, extra.Reboques, extra.Retencao
	}
	out.Totais.Retencoes = n.RetencoesFederais
	fiscal.TirarPISCOFINSExtintos(&out)
	// Volumes: vão como a nota os guarda (e o DANFE os imprime), sem nenhum campo o grupo não entra.
	out.Transporte.Volume = volumeParaMotor(n.Transporte.Volume)

	// Pagamentos.
	pag := decimal.Zero
	for _, p := range n.Pagamentos {
		fp := fiscal.Pagamento{Meio: p.Meio, Valor: num.S2(num.DecOuZero(p.Valor))}
		if p.Meio == "03" || p.Meio == "04" {
			fp.Integracao = 2
			fp.Autorizacao = limpa(p.Autorizacao, 20)
		}
		out.Pagamentos = append(out.Pagamentos, fp)
		pag = pag.Add(num.DecOuZero(p.Valor))
	}
	if len(out.Pagamentos) == 0 {
		if n.Modelo == NFCe {
			f.add("A NFC-e exige ao menos uma forma de pagamento.")
		} else {
			out.Pagamentos = []fiscal.Pagamento{{Meio: "90", Valor: "0.00"}}
		}
	} else if n.Modelo == NFCe && !pag.Sub(troco).Equal(num.DecOuZero(t.Total)) {
		f.add(msgSomaPagamentos(pag.Sub(troco), t.Total))
	}

	// O motor assume produtos: nota só de serviço não passa por aqui, mas conferimos o vNF mínimo.
	if num.DecOuZero(t.Total).IsNegative() {
		f.add("O total da nota não pode ser negativo.")
	}
	if err := fiscal.ValidarTributacaoModelo(out); err != nil {
		f.add(err.Error())
	}
	if err := sefaz.ValidarCalculoDIFAL(out); err != nil {
		f.add(err.Error())
	}
	// X-17: conferência aritmética e das regras da SEFAZ; só quando a conversão dos itens não achou outro problema (evita ruído).
	if len(f.lista) == 0 {
		var ev *fiscal.ErroValidacao
		if err := fiscal.ValidarNota(out); errors.As(err, &ev) {
			for _, d := range ev.Divergencias {
				f.add(d)
			}
		} else if err != nil {
			f.add(err.Error())
		}
	}
	return out, f
}

func telefone(s string) string {
	d := br.Digits(s)
	if len(d) < 6 || len(d) > 14 {
		return ""
	}
	return d
}

// cnpjSEFAZBA é o CNPJ que a SEFAZ-BA manda informar no autXML quando a loja não tem
// escritório de contabilidade (rejeição 486, validada desde 01/01/2016).
const cnpjSEFAZBA = "13937073000156"

// autorizadosXML são os CPF/CNPJ da configuração fiscal que podem baixar o XML (grupo autXML): documentos normalizados, no máximo 10.
// A BA exige o grupo na NF-e (rejeição 486): sem autorizado configurado, vai o CNPJ da SEFAZ-BA, como a própria rejeição orienta.
func autorizadosXML(cfg FiscalConfig, modelo int) []string {
	out := []string{}
	for _, d := range cfg.XMLAutorizados {
		if d = br.Doc(d); d != "" {
			out = append(out, d)
		}
	}
	if len(out) == 0 && modelo == NFe && cfg.UF == "BA" {
		out = append(out, cnpjSEFAZBA)
	}
	return out
}

// Mantém a apresentação histórica e preserva a precisão adicional permitida pelo leiaute.
func valorUnitarioFiscal(v decimal.Decimal, casas int32) string {
	if !v.Equal(v.Truncate(casas)) {
		return v.Round(10).String()
	}
	return v.StringFixed(casas)
}
