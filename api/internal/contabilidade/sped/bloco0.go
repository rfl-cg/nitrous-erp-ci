package sped

import (
	"slices"
	"strings"
)

// Registros do bloco 0 que a EFD ICMS/IPI (Gerar) e a EFD Contribuições (GerarContrib) escrevem do mesmo jeito.
// Quem chama monta os dados; aqui ficam a ordem, o preenchimento e as colunas.

// escreverContador escreve o 0100.
func escreverContador(a *Arquivo, c Contador) {
	a.Reg("0100", c.Nome, c.CPF, c.CRC, c.CNPJ, c.CEP, c.End, c.Num, c.Compl, c.Bairro, c.Fone, "", c.Email, c.CodMun)
}

// escreverParticipantes escreve um 0150 por participante, ordenados por código (país 1058, Brasil).
func escreverParticipantes(a *Arquivo, partes []Participante) {
	partes = slices.Clone(partes)
	slices.SortFunc(partes, func(x, y Participante) int { return strings.Compare(x.Cod, y.Cod) })
	for _, p := range partes {
		a.Reg("0150", p.Cod, p.Nome, "1058", p.CNPJ, p.CPF, p.IE, p.CodMun, p.Suframa, p.End, p.Num, p.Compl, p.Bairro)
	}
}

// escreverUnidades escreve um 0190 por unidade, sem repetir e sem vazio, em ordem. Quem chama junta as unidades de
// produtos, itens dos documentos e, na EFD ICMS/IPI, do inventário.
func escreverUnidades(a *Arquivo, unidades ...string) {
	lista := slices.DeleteFunc(slices.Clone(unidades), func(u string) bool { return u == "" })
	slices.Sort(lista)
	for _, u := range slices.Compact(lista) {
		a.Reg("0190", u, u)
	}
}

// escreverProdutos escreve um 0200 por produto, ordenados por código (tipo «00» quando vazio). A EFD ICMS/IPI leva o
// CEST na última coluna (comCEST, 12 depois do REG); a Contribuições termina uma coluna antes (11).
func escreverProdutos(a *Arquivo, prods []Produto, comCEST bool) {
	prods = slices.Clone(prods)
	slices.SortFunc(prods, func(x, y Produto) int { return strings.Compare(x.Cod, y.Cod) })
	for _, p := range prods {
		tipo := p.Tipo
		if tipo == "" {
			tipo = "00"
		}
		campos := []string{"0200", p.Cod, p.Descr, p.Barras, "", p.Unid, tipo, p.NCM, "", "", "", ""}
		if comCEST {
			campos = append(campos, p.CEST)
		}
		a.Reg(campos...)
	}
}
