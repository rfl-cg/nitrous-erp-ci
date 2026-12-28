package notas

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/fiscal/rejeicoes"
	"nitrous/api/internal/ibge"
	"nitrous/api/internal/itens"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
)

// FIS-01: «Conferir antes de emitir». Regras locais sobre a nota montada, antes de assinar e transmitir.
//
// Só vira erro (impede transmitir) o que a SEFAZ rejeita SEMPRE; o resto é aviso e a emissão segue (regra 11: nenhuma emissão que
// hoje passa pode passar a ser barrada sem prova de que a SEFAZ a rejeitaria). Cada regra é uma função pequena e cita o cStat que
// evita e a fonte oficial (MOC, Anexo I «Leiaute e Regras de Validação», e as Notas Técnicas do Portal Nacional da NF-e).
// O que já bloqueia a emissão hoje (natureza vazia, NCM sem 8 dígitos, total da nota × soma dos itens, IE do contribuinte em branco,
// CFOP × idDest, numeração) continua em paraNotaFiscal e em numeroConsumido: a conferência os mostra no mesmo painel
// (ConferirAntesDeEmitir) em vez de repeti-los aqui.

const (
	gravErro  = "erro"
	gravAviso = "aviso"
)

// ProblemaConferencia é uma linha do painel «Conferir antes de emitir».
type ProblemaConferencia struct {
	Regra     string `json:"regra" doc:"Identificador da regra (estável)"`
	Gravidade string `json:"gravidade" enum:"erro,aviso" doc:"erro impede a transmissão (a SEFAZ sempre rejeita); aviso deixa seguir"`
	Campo     string `json:"campo" doc:"Campo da nota, no mesmo caminho dos erros de validação (ex.: destinatario.documento, itens[0].ean)"`
	Item      int    `json:"item,omitempty" required:"false" doc:"Número do item (ordem), quando o problema é de um item"`
	Mensagem  string `json:"mensagem"`
	Correcao  string `json:"correcao" doc:"Como corrigir"`
	CStat     int    `json:"cstat,omitempty" required:"false" doc:"Código de rejeição da SEFAZ que a regra evita; vazio quando não há código oficial confirmado"`
	Fonte     string `json:"fonte" doc:"Fonte oficial da regra"`
}

// ConferenciaEmissao é o resultado de conferir uma nota.
type ConferenciaEmissao struct {
	NotaID     uuid.UUID             `json:"nota_id"`
	PodeEmitir bool                  `json:"pode_emitir" doc:"Não há erro: avisos não impedem a emissão"`
	Erros      int                   `json:"erros"`
	Avisos     int                   `json:"avisos"`
	Problemas  []ProblemaConferencia `json:"problemas"`
}

type regraPrevalidacao func(n NotaFiscal, ufEmitente string) []ProblemaConferencia

var regrasPrevalidacao = []regraPrevalidacao{
	regraDocumentoDestinatario, regraCFOPDirecao, regraCFOPUF, regraIEDestinatario,
	regraEnderecoDestinatario, regraGTIN, regraCEST, regraNCMExistente, regraTotalTributos,
}

// ConferirNota roda todas as regras locais sobre a nota gravada. Não acessa banco nem rede.
func ConferirNota(n NotaFiscal, ufEmitente string) []ProblemaConferencia {
	var out []ProblemaConferencia
	for _, r := range regrasPrevalidacao {
		out = append(out, r(n, ufEmitente)...)
	}
	return comTextoDoCatalogo(out)
}

// regraDataSaida: na NF-e de saída, a data de saída não pode ser anterior à emissão (cStat 506). Fica fora de regrasPrevalidacao
// porque a hora que conta não é a gravada no rascunho, e sim a do envio, que quem chama informa. A data nunca é mexida sozinha.
func regraDataSaida(n NotaFiscal, emissao time.Time, ufEmitente string) []ProblemaConferencia {
	if n.Modelo != NFe || n.TipoOperacao != 1 || n.DataSaida == nil || !n.DataSaida.Truncate(time.Second).Before(emissao.Truncate(time.Second)) {
		return nil
	}
	fuso := fusoUF(ufEmitente)
	hora := func(t time.Time) string { return br.DataHoraBRDe(t.In(fuso)) + fmt.Sprintf(":%02d", t.Second()) } // com segundos: «saída = agora» cai no mesmo minuto
	return comTextoDoCatalogo([]ProblemaConferencia{{Regra: "data_saida", Gravidade: gravErro, Campo: "data_saida", CStat: 506, Fonte: "MOC NF-e (Anexo I)",
		Mensagem: fmt.Sprintf("A data de saída (%s) é anterior à hora da emissão, que é o momento do envio (%s). Deixe a saída vazia («Usar a hora da emissão», na tela) ou informe um horário posterior.", hora(*n.DataSaida), hora(emissao)),
		Correcao: "Edite a nota e ajuste a data de saída para igual ou posterior à emissão."}})
}

// comTextoDoCatalogo troca a correção e a fonte pelas do catálogo de rejeições (FIS-02, fiscal/rejeicoes) quando o cStat que a regra
// evita consta dele: o texto de «como corrigir» fica num lugar só e é o mesmo que a nota rejeitada mostra. A mensagem (que cita o
// campo e o valor da nota) e o cStat sem linha no catálogo (sem texto oficial lido) continuam como a regra os escreveu.
func comTextoDoCatalogo(ps []ProblemaConferencia) []ProblemaConferencia {
	for i := range ps {
		if r, ok := rejeicoes.Buscar(ps[i].CStat); ok && ps[i].CStat != 0 {
			ps[i].Correcao, ps[i].Fonte = r.Correcao, r.Fonte
		}
	}
	return ps
}

func campoItem(i int, campo string) string { return fmt.Sprintf("itens[%d].%s", i, campo) }

func ehExterior(d *NotaDestinatario) bool { return d == nil || d.UF == "EX" }

// destinatarioConferido diz se o grupo dest vai ao XML e é do Brasil: só o que a SEFAZ recebe é conferido. NFC-e sem CPF/CNPJ não leva o
// grupo dest (paraNotaFiscal), então o que estiver preenchido ali (IE, CEP, município) não pode barrar a emissão. O exterior ainda
// não é emitido pelo Nitrous (paraNotaFiscal bloqueia), e o idEstrangeiro não é conferido.
func destinatarioConferido(n NotaFiscal) *NotaDestinatario {
	d := n.Destinatario
	if ehExterior(d) || n.Destino == 3 || (n.Modelo == NFCe && br.Doc(d.Documento) == "") {
		return nil
	}
	return d
}

// regraDocumentoDestinatario: CPF ou CNPJ do destinatário com dígito verificador errado.
// cStat 208 (CNPJ do destinatário inválido) e 237 (CPF do destinatário inválido); tamanho diferente de 11 e 14: esquema (225). MOC, Anexo I, grupo E (E02 e E03).
//
// Dígitos todos iguais e diferentes de zero (CPF 111.111.111-11 fecha o dígito verificador): a SEFAZ só rejeita CPF e CNPJ zerados
// (E02-10), então esse caso é aviso. Mesma validação do cadastro (br.ValidCPF e br.ValidCNPJ, que já aceita o CNPJ alfanumérico).
func regraDocumentoDestinatario(n NotaFiscal, _ string) []ProblemaConferencia {
	d := destinatarioConferido(n)
	if d == nil {
		return nil
	}
	doc := br.Doc(d.Documento)
	var cstat int
	var nome string
	switch {
	case doc == "":
		return nil
	case len(doc) == 11 && !br.ValidCPF(doc):
		if strings.Count(doc, doc[:1]) == len(doc) && doc[0] != '0' {
			return []ProblemaConferencia{{Regra: "documento_destinatario", Gravidade: gravAviso, Campo: "destinatario.documento",
				Mensagem: "O CPF do destinatário tem todos os números iguais.", Correcao: "Confira o CPF no cadastro do cliente: a SEFAZ pode recusar um CPF assim.",
				Fonte: "MOC NF-e, Anexo I, grupo E (E03)"}}
		}
		cstat, nome = 237, "CPF"
	case len(doc) == 14 && !br.ValidCNPJ(doc):
		cstat, nome = 208, "CNPJ"
	case len(doc) != 11 && len(doc) != 14:
		cstat, nome = 225, "CPF ou CNPJ"
	default:
		return nil
	}
	return []ProblemaConferencia{{Regra: "documento_destinatario", Gravidade: gravErro, Campo: "destinatario.documento",
		Mensagem: "O " + nome + " do destinatário não é válido (dígito verificador ou tamanho).", Correcao: "Corrija o número no cadastro do cliente ou na nota; a SEFAZ rejeita documento inválido.",
		CStat: cstat, Fonte: "MOC NF-e, Anexo I, grupo E (E02/E03); Portal Nacional da NF-e"}}
}

// regraCFOPDirecao: CFOP de entrada (1, 2, 3) em nota de saída e CFOP de saída (5, 6, 7) em nota de entrada.
// cStat 518 e 519 (MOC, Anexo I, grupo I, I08). Só aviso: a rejeição é opcional por UF (518/523 variam) e tem exceções.
func regraCFOPDirecao(n NotaFiscal, _ string) []ProblemaConferencia {
	var out []ProblemaConferencia
	for i, it := range n.Itens {
		if len(it.CFOP) != 4 {
			continue
		}
		primeiro := it.CFOP[0]
		switch {
		case n.TipoOperacao == 1 && primeiro >= '1' && primeiro <= '3':
			out = append(out, ProblemaConferencia{Regra: "cfop_direcao", Gravidade: gravAviso, Campo: campoItem(i, "cfop"), Item: it.Ordem,
				Mensagem: fmt.Sprintf("Item %d: o CFOP %s é de entrada, mas a nota é de saída.", it.Ordem, it.CFOP), Correcao: "Use um CFOP começado por 5, 6 ou 7, ou mude o tipo da nota para entrada.",
				CStat: 518, Fonte: "MOC NF-e, Anexo I, grupo I (I08)"})
		case n.TipoOperacao == 0 && primeiro >= '5' && primeiro <= '7':
			out = append(out, ProblemaConferencia{Regra: "cfop_direcao", Gravidade: gravAviso, Campo: campoItem(i, "cfop"), Item: it.Ordem,
				Mensagem: fmt.Sprintf("Item %d: o CFOP %s é de saída, mas a nota é de entrada.", it.Ordem, it.CFOP), Correcao: "Use um CFOP começado por 1, 2 ou 3, ou mude o tipo da nota para saída.",
				CStat: 519, Fonte: "MOC NF-e, Anexo I, grupo I (I08)"})
		}
	}
	return out
}

// regraCFOPUF: CFOP de operação interna (1 e 5) com destinatário de outro estado, e interestadual (2 e 6) no mesmo estado do emitente.
// cStat 521 (operação interna e UF do emitente difere da UF do destinatário) e 523 (CFOP não é de operação estadual e UF do emitente
// igual à do destinatário). MOC, Anexo I, grupo I (I08). Só aviso (regra 11): têm exceções (UFCons; indPres=1 com modFrete=9; 521 só com
// idDest=1 e indIEDest=1; 523 com finNFe=3 e CFOP 6206; CNPJ do emitente diferente do destinatário) que a nota não permite afirmar. Só NF-e: a NFC-e pode ter destinatário de outro estado. 5.929 e 6.929
// (lançamento por cupom fiscal) ficam de fora, como em fiscal.ValidarNota.
func regraCFOPUF(n NotaFiscal, ufEmitente string) []ProblemaConferencia {
	d := n.Destinatario
	if n.Modelo != NFe || ehExterior(d) || d.UF == "" || ufEmitente == "" {
		return nil
	}
	mesma := d.UF == ufEmitente
	var out []ProblemaConferencia
	for i, it := range n.Itens {
		if len(it.CFOP) != 4 || it.CFOP == "5929" || it.CFOP == "6929" {
			continue
		}
		switch primeiro := it.CFOP[0]; {
		case (primeiro == '1' || primeiro == '5') && !mesma:
			out = append(out, ProblemaConferencia{Regra: "cfop_uf", Gravidade: gravAviso, Campo: campoItem(i, "cfop"), Item: it.Ordem,
				Mensagem: fmt.Sprintf("Item %d: o CFOP %s é de operação dentro do estado, mas o destinatário é de %s e o emitente é de %s.", it.Ordem, it.CFOP, d.UF, ufEmitente),
				Correcao: "Use o CFOP interestadual (começado por 2 ou 6) ou corrija o estado do destinatário.", CStat: 521, Fonte: "MOC NF-e, Anexo I, grupo I (I08)"})
		case (primeiro == '2' || primeiro == '6') && mesma:
			out = append(out, ProblemaConferencia{Regra: "cfop_uf", Gravidade: gravAviso, Campo: campoItem(i, "cfop"), Item: it.Ordem,
				Mensagem: fmt.Sprintf("Item %d: o CFOP %s é de operação interestadual, mas o destinatário e o emitente são de %s.", it.Ordem, it.CFOP, ufEmitente),
				Correcao: "Use o CFOP de operação dentro do estado (começado por 1 ou 5) ou corrija o estado do destinatário.", CStat: 523, Fonte: "MOC NF-e, Anexo I, grupo I (I08)"})
		}
	}
	return out
}

// regraIEDestinatario: inscrição estadual e indicador (indIEDest) incoerentes.
// IE de contribuinte vazia já bloqueia em paraNotaFiscal. Aqui: IE de tamanho que o esquema recusa (2 a 14 posições, XSD, cStat 225,
// erro) e combinações que a SEFAZ trata como inconsistência (indIEDest 2 ou 9 com IE preenchida; NF-e para não contribuinte (9) sem
// marcar consumidor final) — avisos, porque a regra exata varia por UF e ainda não há cStat oficial confirmado.
// Fonte: MOC NF-e, Anexo I, grupo E (E16a, E17); NT 2025.001 para o indIEDest 2 (já em fiscal/validar_nt.go).
func regraIEDestinatario(n NotaFiscal, _ string) []ProblemaConferencia {
	d := destinatarioConferido(n)
	if d == nil {
		return nil
	}
	ie := br.Digits(d.IE)
	var out []ProblemaConferencia
	const fonte = "MOC NF-e, Anexo I, grupo E (E16a, E17); esquema XML do Portal Nacional da NF-e"
	if d.IndicadorIE == 1 && (len(ie) == 1 || len(ie) > 14) {
		out = append(out, ProblemaConferencia{Regra: "ie_destinatario", Gravidade: gravErro, Campo: "destinatario.ie",
			Mensagem: "A inscrição estadual do destinatário deve ter de 2 a 14 números.", Correcao: "Confira a inscrição estadual no cadastro do cliente (a consulta de cadastro da SEFAZ mostra a correta).",
			CStat: 225, Fonte: fonte})
	}
	if (d.IndicadorIE == 2 || d.IndicadorIE == 9) && ie != "" {
		out = append(out, ProblemaConferencia{Regra: "ie_indicador", Gravidade: gravAviso, Campo: "destinatario.indicador_ie",
			Mensagem: "A inscrição estadual está preenchida, mas o destinatário não está marcado como contribuinte do ICMS.", Correcao: "Marque «Contribuinte do ICMS» ou remova a inscrição estadual.", Fonte: fonte})
	}
	if n.Modelo == NFe && d.IndicadorIE == 9 && !n.ConsumidorFinal {
		out = append(out, ProblemaConferencia{Regra: "ie_consumidor_final", Gravidade: gravAviso, Campo: "consumidor_final",
			Mensagem: "O destinatário é não contribuinte, mas a nota não está marcada como consumidor final.", Correcao: "Marque «Consumidor final» ou informe o destinatário como contribuinte.", Fonte: fonte})
	}
	return out
}

// regraEnderecoDestinatario: CEP e código de município (IBGE) do destinatário. Só quando o enderDest vai ao XML (destinatarioTemEndereco:
// NF-e sempre; NFC-e com CPF/CNPJ e logradouro): a NFC-e sem endereço não é conferida.
// CEP com números, mas em tamanho diferente de 8: o esquema recusa (cStat 225, erro; o XML leva só os números do CEP, então um CEP sem
// nenhum número sai em branco e passa). CEP zerado: aviso.
// Município de outro estado que o do endereço: erro, cStat 275 (E10-20): os 2 primeiros dígitos do cMun são o código IBGE da UF
// (compara com br.CodigoUF, vale também para município novo ausente da nossa tabela). Município fora da tabela do IBGE: aviso,
// cStat 274 (E10-10). O tamanho do código (7) já bloqueia em avisosNota.
func regraEnderecoDestinatario(n NotaFiscal, _ string) []ProblemaConferencia {
	d := destinatarioConferido(n)
	if d == nil || !destinatarioTemEndereco(d, n.Modelo) {
		return nil
	}
	const fonteCEP = "MOC NF-e, Anexo I, grupo E (E10 enderDest/CEP); esquema XML do Portal Nacional da NF-e"
	const fonteMun = "MOC NF-e, Anexo I, grupo E (E10-10 e E10-20, cMun); tabela de municípios do IBGE"
	var out []ProblemaConferencia
	if bruto := strings.TrimSpace(d.CEP); bruto != "" {
		cep := br.Digits(bruto)
		switch {
		case cep != "" && len(cep) != 8:
			out = append(out, ProblemaConferencia{Regra: "cep_destinatario", Gravidade: gravErro, Campo: "destinatario.cep", Mensagem: "O CEP do destinatário deve ter 8 números.",
				Correcao: "Corrija o CEP no cadastro do cliente ou na nota.", CStat: 225, Fonte: fonteCEP})
		case cep != "" && br.SoZeros(cep):
			out = append(out, ProblemaConferencia{Regra: "cep_destinatario", Gravidade: gravAviso, Campo: "destinatario.cep", Mensagem: "O CEP do destinatário está zerado.",
				Correcao: "Informe o CEP correto do endereço.", Fonte: fonteCEP})
		}
	}
	if cod := br.Digits(d.CodigoMunicipio); len(cod) == 7 {
		if cuf := br.CodigoUF(d.UF); cuf != "" && cod[:2] != cuf {
			out = append(out, ProblemaConferencia{Regra: "municipio_destinatario", Gravidade: gravErro, Campo: "destinatario.codigo_municipio",
				Mensagem: fmt.Sprintf("O código de município %s não é do estado do destinatário (%s).", cod, d.UF), Correcao: "Corrija o estado ou escolha a cidade correta na lista.",
				CStat: 275, Fonte: fonteMun})
		} else if _, achou := ibge.PorCodigo(cod); !achou {
			out = append(out, ProblemaConferencia{Regra: "municipio_destinatario", Gravidade: gravAviso, Campo: "destinatario.codigo_municipio",
				Mensagem: "O código " + cod + " não está na tabela de municípios do IBGE.", Correcao: "Escolha a cidade na lista do cadastro para preencher o código IBGE.",
				CStat: 274, Fonte: fonteMun})
		}
	}
	return out
}

// regraGTIN: código de barras (cEAN) com dígito verificador errado. A SEFAZ valida o GTIN de 8, 12, 13 e 14 posições
// (NT 2021.003 — Validação do GTIN, em vigor para todos os grupos de produtos). Código do item sem GTIN (vazio, «SEM GTIN» ou com
// outro tamanho) não entra: a emissão já o envia como «SEM GTIN». Reaproveita a conferência do cadastro de itens (itens.GTINValido).
// Código de circulação restrita (prefixo 2, o da balança e dos códigos internos da loja) não é GTIN registrado e a SEFAZ o trata
// à parte: com dígito errado só avisa, não barra.
func regraGTIN(n NotaFiscal, _ string) []ProblemaConferencia {
	var out []ProblemaConferencia
	for i, it := range n.Itens {
		ean := strings.TrimSpace(it.EAN)
		if ean == "" || !br.SoDigitos(ean) || itens.GTINValido(ean) {
			continue
		}
		grav := gravErro
		if gtinRestrito(ean) {
			grav = gravAviso
		}
		out = append(out, ProblemaConferencia{Regra: "gtin", Gravidade: grav, Campo: campoItem(i, "ean"), Item: it.Ordem,
			Mensagem: fmt.Sprintf("Item %d: o código de barras %s não confere com o dígito verificador do GTIN.", it.Ordem, ean), Correcao: "Corrija o código de barras no cadastro do produto ou remova-o se o produto não tiver GTIN.",
			CStat: 611, Fonte: "NT 2021.003 (Validação do GTIN), Portal Nacional da NF-e; MOC NF-e, grupo I (I03-10)"})
	}
	return out
}

// gtinRestrito diz se o código começa pelo prefixo 2 (circulação restrita; no GTIN-14 o prefixo vem depois do dígito indicador).
func gtinRestrito(ean string) bool {
	if len(ean) == 14 {
		return ean[1] == '2'
	}
	return ean[0] == '2'
}

// regraCEST: CEST do item. Formato fora de 7 números: o esquema recusa (cStat 225, erro). Item com ICMS-ST (CST 10, 30, 60, 70 ou
// CSOSN 201, 202, 203, 500; ou CST 90 e CSOSN 900 com vICMSST diferente de zero, N23-10) sem CEST: aviso, cStat 806, MOC grupo I (I05c) e Convênio ICMS 142/2018 (cláusula 2ª). A tabela de
// NCM × CEST do convênio ainda NÃO está carregada no sistema (registrado em PENDENCIAS.md), então a falta do CEST só avisa:
// nem todo item com ICMS-ST está no anexo do convênio. O Nitrous não emite o grupo ICMSPart (partilha), que a regra N23-10 dispensa.
func regraCEST(n NotaFiscal, _ string) []ProblemaConferencia {
	st := map[string]bool{"10": true, "30": true, "60": true, "70": true, "201": true, "202": true, "203": true, "500": true}
	var out []ProblemaConferencia
	for i, it := range n.Itens {
		cest := strings.TrimSpace(it.CEST)
		sit := it.Impostos.ICMS.Situacao
		comST := st[sit] || ((sit == "90" || sit == "900") && num.DecOuZero(it.Impostos.ICMS.ValorST).Sign() != 0)
		switch {
		case cest != "" && (!br.DigitosExatos(cest, 7)):
			out = append(out, ProblemaConferencia{Regra: "cest", Gravidade: gravErro, Campo: campoItem(i, "cest"), Item: it.Ordem,
				Mensagem: fmt.Sprintf("Item %d: o CEST %q deve ter 7 números.", it.Ordem, cest), Correcao: "Corrija o CEST no cadastro do produto (tabela do Convênio ICMS 142/2018).",
				CStat: 225, Fonte: "MOC NF-e, grupo I (I05c); esquema XML do Portal Nacional da NF-e"})
		case cest == "" && comST:
			out = append(out, ProblemaConferencia{Regra: "cest", Gravidade: gravAviso, Campo: campoItem(i, "cest"), Item: it.Ordem,
				Mensagem: fmt.Sprintf("Item %d: o item tem ICMS-ST (situação %s) e não tem CEST. Se o NCM %s consta do Convênio ICMS 142/2018, o CEST é obrigatório.", it.Ordem, it.Impostos.ICMS.Situacao, it.NCM),
				Correcao: "Consulte o CEST do produto no Convênio ICMS 142/2018 (CONFAZ) e preencha no cadastro do produto.", CStat: 806, Fonte: "Convênio ICMS 142/2018 (CONFAZ); MOC NF-e, grupo I (I05c)"})
		}
	}
	return out
}

// regraNCMExistente: capítulo do NCM que não existe na Nomenclatura Comum do Mercosul (00, 77, 98 e 99 não são capítulos de
// mercadoria: o 77 é reservado e o 98 e o 99 são de uso especial). A SEFAZ rejeita NCM inexistente (cStat 778, MOC grupo I, I05);
// sem a tabela completa de NCM no sistema, só os capítulos impossíveis são conferidos, e como aviso (o 8 dígitos já bloqueia).
func regraNCMExistente(n NotaFiscal, _ string) []ProblemaConferencia {
	var out []ProblemaConferencia
	for i, it := range n.Itens {
		if !br.DigitosExatos(it.NCM, 8) {
			continue
		}
		switch it.NCM[:2] {
		case "00", "77", "98", "99":
			out = append(out, ProblemaConferencia{Regra: "ncm_existente", Gravidade: gravAviso, Campo: campoItem(i, "ncm"), Item: it.Ordem,
				Mensagem: fmt.Sprintf("Item %d: o NCM %s começa por um capítulo que não existe para mercadoria.", it.Ordem, it.NCM), Correcao: "Confira o NCM do produto na tabela do Siscomex e corrija no cadastro.",
				CStat: 778, Fonte: "MOC NF-e, grupo I (I05); Nomenclatura Comum do Mercosul (TEC)"})
		}
	}
	return out
}

var cem = decimal.NewFromInt(100)

func centavosDe(s string) int64 { return num.DecOuZero(s).Mul(cem).Round(0).IntPart() }

// regraTotalTributos: total dos tributos aproximados (vTotTrib, Lei 12.741/2012) diferente da soma dos itens, em centavos inteiros
// (tolerância de 1 centavo por item, do arredondamento de cada um). A SEFAZ não rejeita (informação adicional): só aviso.
func regraTotalTributos(n NotaFiscal, _ string) []ProblemaConferencia {
	var soma int64
	for _, it := range n.Itens {
		soma += centavosDe(it.Impostos.TributosAprox)
	}
	dif := centavosDe(n.Totais.Tributos) - soma
	if dif < 0 {
		dif = -dif
	}
	if dif <= int64(len(n.Itens)) {
		return nil
	}
	return []ProblemaConferencia{{Regra: "total_tributos", Gravidade: gravAviso, Campo: "totais.tributos",
		Mensagem: fmt.Sprintf("O total de tributos (%s) não confere com a soma dos itens (%d,%02d).", n.Totais.Tributos, soma/100, soma%100),
		Correcao: "Salve o rascunho novamente para recalcular os tributos.", Fonte: "Lei 12.741/2012; MOC NF-e, grupo W (W16 vTotTrib)"}}
}

// erroPrevalidacao devolve o erro 422 (RFC 9457, com os campos em errors[]) quando há erro; avisos nunca barram.
func erroPrevalidacao(ps []ProblemaConferencia) error {
	campos := map[string]string{}
	var msgs []string
	for _, p := range ps {
		if p.Gravidade != gravErro {
			continue
		}
		msgs = append(msgs, p.Mensagem)
		if _, ok := campos[p.Campo]; !ok {
			campos[p.Campo] = p.Mensagem + " " + p.Correcao
		}
	}
	if len(msgs) == 0 {
		return nil
	}
	return &apperr.Error{Kind: apperr.KindInvalid, Msg: "A nota não pode ser emitida. Corrija os itens que a SEFAZ rejeita: " + strings.Join(msgs, " "), Fields: campos}
}

// ConferirAntesDeEmitir reúne, para o painel da tela e para o MCP, tudo o que impede ou ameaça a emissão: o que a montagem da nota já
// bloqueia (erro, como hoje), a numeração e as regras novas de ConferirNota. Só lê; não grava nem fala com a SEFAZ.
func (s *Service) ConferirAntesDeEmitir(ctx context.Context, modelo int, id uuid.UUID) (ConferenciaEmissao, error) {
	if err := modeloValido(modelo); err != nil {
		return ConferenciaEmissao{}, err
	}
	if err := perms.Require(ctx, "fiscal.notas.ver"); err != nil {
		return ConferenciaEmissao{}, err
	}
	out := ConferenciaEmissao{NotaID: id, Problemas: []ProblemaConferencia{}}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		nota, err := s.lerNota(ctx, tx, id, modelo)
		if err != nil {
			return err
		}
		if nota.Status != "rascunho" && nota.Status != "rejeitada" {
			return apperr.Conflict("Só um rascunho ou uma nota rejeitada pode ser conferida antes de emitir.")
		}
		cfg, err := lerConfig(ctx, tx, nota.LojaID, false)
		if err != nil {
			return err
		}
		ambiente := cfg.NFe.Ambiente
		if modelo == NFCe {
			ambiente = cfg.NFCe.Ambiente
		}
		const fonteMontagem = "Regras da emissão do Nitrous; MOC NF-e (Anexo I)"
		add := func(regra, campo, msg string) {
			out.Problemas = append(out.Problemas, ProblemaConferencia{Regra: regra, Gravidade: gravErro, Campo: campo, Mensagem: msg, Correcao: "Corrija a nota e confira novamente.", Fonte: fonteMontagem})
		}
		consumido, err := numeroConsumido(ctx, tx, modelo, nota.LojaID, nota.Serie, nota.Ambiente, nota.Numero)
		if err != nil {
			return err
		}
		if consumido {
			add("numeracao", "numero", "Esta numeração já foi consumida por outra chave na SEFAZ. Escolha outro número.")
		}
		nota.prepararEmissao()
		for _, b := range nota.BloqueiosEmissao {
			add("bloqueio_tributario", "itens", b)
		}
		agora := s.agoraDaEmissao()
		if !nota.EmissaoIncerta && nota.FormaEmissao != 9 { // a conferência olha o que o «Emitir» mandaria: a data é a do envio
			nota.Emissao = agora
		}
		_, probs := s.paraNotaFiscal(ctx, nota, cfg, ambiente, "", agora)
		if !nota.EmissaoIncerta {
			probs.exigirTransporteLigado(nota, cfg)
			probs.exigirVolumeValido(nota)
		}
		for _, msg := range probs.lista {
			campo := ""
			for c, m := range probs.campos {
				if m == msg {
					campo = c
				}
			}
			add("montagem", campo, msg)
		}
		out.Problemas = append(out.Problemas, ConferirNota(nota, cfg.UF)...)
		out.Problemas = append(out.Problemas, problemasVirada(cfg, ambiente, agora)...)
		if complementarDe2026(nota) {
			out.Problemas = append(out.Problemas, ProblemaConferencia{Regra: "complementar_2026", Gravidade: gravAviso, Campo: "itens", Mensagem: avisoComplementarDe2026,
				Correcao: "Ajuste os impostos da nota se a operação for até 31/12/2026.", Fonte: "LC 214/2025, art. 408, §1º"})
		}
		if !nota.EmissaoIncerta && nota.FormaEmissao != 9 { // o envio de agora levaria a hora de agora
			out.Problemas = append(out.Problemas, regraDataSaida(nota, agora, cfg.UF)...)
		}
		return nil
	})
	if err != nil {
		return ConferenciaEmissao{}, err
	}
	sort.SliceStable(out.Problemas, func(i, j int) bool {
		return out.Problemas[i].Gravidade == gravErro && out.Problemas[j].Gravidade != gravErro
	})
	for _, p := range out.Problemas {
		if p.Gravidade == gravErro {
			out.Erros++
		} else {
			out.Avisos++
		}
	}
	out.PodeEmitir = out.Erros == 0
	return out, nil
}
