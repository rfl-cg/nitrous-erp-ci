package sped

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/shopspring/decimal"
	"nitrous/api/internal/fiscal"
	"nitrous/api/internal/platform/br"
)

const (
	Bloqueante = "bloqueante"
	Aviso      = "aviso"
)

// Pendencia é uma checagem que falhou antes de gerar. As bloqueantes impedem o arquivo; as de aviso saem no resumo.
type PendenciaSPED struct {
	Gravidade  string `json:"gravidade" enum:"bloqueante,aviso"`
	Codigo     string `json:"codigo"`
	Texto      string `json:"texto"`
	Referencia string `json:"referencia,omitempty" doc:"Nota, item ou participante a corrigir"`
}

var reCNPJ = regexp.MustCompile(`^[0-9A-Z]{12}\d{2}$`)

// Validar confere os dados contra o que o PVA e a EFD exigem, com mensagens que dizem o que corrigir e onde.
// Participante sem documento ou município, item sem NCM, nota sem CFOP ou CST, chave inválida, entrada sem itens, inventário sem custo
// e, com a apuração da ST desligada, as saídas com substituição tributária bloqueiam; fornecedor sem IE e CST de PIS/COFINS ausente avisam.
// Com a chave desligada, o DIFAL e o FCP do destino (E300) não são conferidos aqui: quem coleta os documentos avisa com o valor.
// Com ela ligada, validarDifalST confere o que o E200 e o E300 exigem.
func Validar(in Entrada) []PendenciaSPED {
	var out []PendenciaSPED
	add := func(g, cod, ref, f string, a ...any) {
		out = append(out, PendenciaSPED{g, cod, fmt.Sprintf(f, a...), ref})
	}
	e := in.Estab
	if !reCNPJ.MatchString(e.CNPJ) {
		add(Bloqueante, "estab_cnpj", e.Nome, "O CNPJ da loja é inválido ou está vazio (Fiscal › Impostos e certificado › Configurações).")
	}
	if e.IE == "" {
		add(Bloqueante, "estab_ie", e.Nome, "A loja não tem inscrição estadual (o SPED Fiscal é por IE).")
	}
	if e.UF == "" || !br.DigitosExatos(e.CodMun, 7) {
		add(Bloqueante, "estab_municipio", e.Nome, "A loja precisa de UF e do código IBGE do município (Fiscal › Impostos e certificado › Configurações).")
	}
	if e.CRT == 1 || e.CRT == 2 {
		add(Aviso, "estab_simples", e.Nome, "A loja tem «EFD obrigatória» ativada (Fiscal › Impostos e certificado › Configurações) ou é do Simples com excesso de sublimite: os CSOSN saem convertidos para CST.")
	}
	if in.Contador.Nome == "" || !br.DigitosExatos(strings.TrimSpace(in.Contador.CPF), 11) {
		add(Bloqueante, "contador_cpf", in.Contador.Nome, "O registro 0100 precisa do nome e do CPF do contador (completados no aceite do convite).")
	}
	if in.Contador.CRC == "" {
		add(Aviso, "contador_crc", in.Contador.Nome, "O contador não informou o CRC: o PVA pode pedir.")
	}
	add(Aviso, "contador_endereco", in.Contador.Nome, "O endereço do escritório não está cadastrado: o registro 0100 sai sem endereço nem município.")
	partes := map[string]Participante{}
	for _, p := range in.Participantes {
		partes[p.Cod] = p
		ref := p.Nome
		if !(br.DigitosExatos(p.CNPJ, 14) || reCNPJ.MatchString(p.CNPJ)) && !br.DigitosExatos(p.CPF, 11) {
			add(Bloqueante, "part_documento", ref, "Participante sem CNPJ ou CPF válido (registro 0150).")
		}
		if !br.DigitosExatos(p.CodMun, 7) {
			add(Bloqueante, "part_municipio", ref, "Participante sem o código IBGE do município (registro 0150).")
		}
		if p.CNPJ != "" && p.IE == "" {
			add(Aviso, "part_ie", ref, "Participante pessoa jurídica sem inscrição estadual.")
		}
	}
	prods := map[string]Produto{}
	for _, p := range in.Produtos {
		prods[p.Cod] = p
		switch {
		case br.DigitosExatos(p.NCM, 8), p.NCM == "" && (p.Tipo == "07" || p.Tipo == "08"): // uso e consumo e ativo: o Guia dispensa o NCM
		case p.NCM == "" && p.Excluido:
			add(Aviso, "item_ncm", p.Cod+" "+p.Descr, "Item excluído e sem NCM: o cadastro não pode mais ser editado, então o arquivo é gerado sem o NCM dele (0200). Confira no PVA.")
		case p.NCM == "" && p.NCMDispensavel:
			add(Aviso, "item_ncm", p.Cod+" "+p.Descr, "Item sem NCM, só no estoque (K200). O Guia só o exige de quem não é indústria para item importado, exportado ou sujeito à substituição tributária (0200, campo 08): confira se é o caso e preencha o cadastro.")
		default:
			add(Bloqueante, "item_ncm", p.Cod+" "+p.Descr, "Item sem NCM de 8 dígitos (registro 0200).")
		}
		if p.Unid == "" {
			add(Bloqueante, "item_unidade", p.Cod+" "+p.Descr, "Item sem unidade (registro 0200).")
		}
	}
	var soma decimal.Decimal
	for _, d := range in.Docs {
		ref := fmt.Sprintf("%s/%s", d.Num, d.Ser)
		if !br.DigitosExatos(d.Chave, 44) {
			add(Bloqueante, "doc_chave", ref, "Nota com chave de acesso inválida.")
		}
		if d.semMovimento() {
			continue
		}
		if d.Oper == "0" && len(d.Itens) == 0 {
			add(Bloqueante, "doc_sem_itens", ref, "Nota de entrada sem itens (lançada sem o XML): o C170 precisa dos itens.")
		}
		if d.CodPart == "" && d.Mod == "55" {
			add(Bloqueante, "doc_sem_participante", ref, "NF-e sem participante (destinatário ou fornecedor).")
		}
		if d.CodPart != "" {
			if _, ok := partes[d.CodPart]; !ok {
				add(Bloqueante, "doc_participante", ref, "Participante da nota não está no registro 0150.")
			}
		}
		if d.Oper == "0" && d.CodPart != "" {
			if p, ok := partes[d.CodPart]; ok && p.CNPJ != "" && p.IE == "" {
				add(Aviso, "forn_sem_ie", ref, "Fornecedor sem IE: confira a nota de entrada.")
			}
		}
		var oprItens decimal.Decimal
		for _, it := range d.Itens {
			iref := fmt.Sprintf("%s item %d %s", ref, it.Num, it.CodItem)
			if !br.DigitosExatos(it.CFOP, 4) {
				add(Bloqueante, "doc_cfop", iref, "Item sem CFOP.")
			}
			if !br.DigitosExatos(it.CST, 3) {
				add(Bloqueante, "doc_cst", iref, "Item sem CST do ICMS (origem + situação, 3 dígitos).")
			}
			if _, ok := prods[it.CodItem]; !ok {
				add(Bloqueante, "doc_item_0200", iref, "Item da nota não está no registro 0200.")
			}
			if d.Oper == "0" && it.CSTPIS == "" && !fiscal.PISCOFINSExtinto(d.DtDoc) {
				add(Aviso, "doc_cst_pis", iref, "Item de entrada sem CST de PIS/COFINS (crédito perdido).")
			}
			if in.DifalST == nil && len(it.CST) == 3 && (it.CST[1:] == "10" || it.CST[1:] == "30" || it.CST[1:] == "70") && d.Oper == "1" {
				add(Bloqueante, "doc_st", iref, "Operação com substituição tributária do ICMS (CST %s): a apuração da ST (blocos E200 e seguintes) está fora do escopo desta versão.", it.CST)
			}
			if d.Oper == "0" && ((len(it.CST) == 3 && (it.CST[1:] == "10" || it.CST[1:] == "30" || it.CST[1:] == "70")) || it.VlST.IsPositive()) {
				if in.DifalST == nil {
					add(Aviso, "doc_st_entrada", iref, "Entrada com ICMS-ST (CST %s): o ressarcimento e a apuração da ST (E200 e seguintes) estão fora do escopo; o CFOP de entrada foi derivado do CFOP do fornecedor e deve ser conferido (ex.: 5.405 passa a 1.403, não 1.405).", it.CST)
				} else {
					add(Aviso, "doc_st_entrada", iref, "Entrada com ICMS-ST (CST %s, CFOP %s): confira o CFOP. Nas compras ele foi derivado do CFOP do fornecedor (ex.: 5.405 passa a 1.403, não 1.405), e é ele que determina se a ST fica sem crédito ou entra no E210 como devolução ou ressarcimento.", it.CST, it.CFOP)
				}
			}
			oprItens = oprItens.Add(it.VlItem).Sub(it.VlDesc).Add(it.VlIPI).Add(it.VlST).Add(it.VlFCPST)
		}
		soma = soma.Add(d.VlDoc)
		if len(d.Itens) > 0 && d.VlDoc.Sub(oprItens).Abs().GreaterThan(decimal.RequireFromString("1.00")) {
			add(Aviso, "doc_total", ref, "O total da nota (%s) difere da soma dos itens (%s): frete, seguro ou outras despesas fora dos itens.", Val(d.VlDoc), Val(oprItens))
		}
	}
	if in.Inventario != nil {
		for _, it := range in.Inventario.Itens {
			if !it.VlUnit.IsPositive() {
				add(Bloqueante, "inv_sem_custo", it.Cod, "Item do inventário sem custo: informe o custo no cadastro do item.")
			}
		}
	}
	if in.DifalST != nil {
		out = append(out, validarDifalST(in)...)
	}
	out = append(out, validarBlocosForaDoArquivo(in)...)
	out = append(out, validarEstoque(in)...)
	if len(in.Docs) == 0 {
		add(Aviso, "sem_movimento", "", "Nenhuma nota no mês para esta loja: o arquivo é gerado sem movimento.")
	}
	return out
}

// Bloqueantes conta as pendências que impedem a geração.
func Bloqueantes(p []PendenciaSPED) int {
	n := 0
	for _, x := range p {
		if x.Gravidade == Bloqueante {
			n++
		}
	}
	return n
}
