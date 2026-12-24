package sped

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/texto"
)

// Dados mínimos para gerar a escrituração de uma empresa de teste ou de um período simples (perfil B, sem blocos
// B, D, G, H e K com movimento). Os valores monetários são decimal.Decimal; datas, time.Time.

type Empresa struct {
	Nome, CNPJ, UF, IE, CodMun, IM, Fantasia, CEP, Endereco, Numero, Bairro string
	IndAtividade                                                            int // 0 industrial ou equiparado, 1 outros
	CRT                                                                     int // 1 = Simples Nacional: não escritura EFD ICMS/IPI (veja ErrSimplesSemEFD)
	Perfil                                                                  string
}

type Contabilista struct{ Nome, CPF, CRC, CNPJ, CodMun string }

type Participante struct{ Codigo, Nome, CNPJ, CPF, IE, CodMun string }

type Item struct{ Codigo, Descricao, Unidade, NCM string }

type ItemDocumento struct {
	Codigo, Unidade, CFOP, CST                           string
	Quantidade, Valor, BaseICMS, AliquotaICMS, ValorICMS decimal.Decimal
}

type Documento struct {
	Saida                                   bool
	Participante                            string
	Modelo, Serie, Numero, Chave            string
	Emissao                                 time.Time
	Valor, Mercadorias, BaseICMS, ValorICMS decimal.Decimal
	Itens                                   []ItemDocumento
}

type Ajuste struct {
	Codigo, Descricao string
	Valor             decimal.Decimal
	IndBeneficio      string // só vai no leiaute 021 (E111)
}

// Obrigacao é uma obrigação de ICMS a recolher (registro E116, filho do E110). COD_OR segue a Tabela 5.4 do Ato COTEPE: 000 ICMS a
// recolher, 003 antecipação do diferencial de alíquotas, 005 antecipação tributária, 006 adicional do Fundo de Combate à Pobreza (FECEP).
// CodReceita é o código de receita da UF (na Bahia, o do DAE: 2036 para o FECEP, informado pela loja).
type Obrigacao struct {
	CodOR, CodReceita, Complemento string
	Valor                          decimal.Decimal
	Vencimento                     time.Time
	MesRef                         time.Time // mês da apuração; zero = mês do período
}

// CodORFECEP é o COD_OR do ICMS resultante da alíquota adicional dos itens do Fundo de Combate à Pobreza (Tabela 5.4).
const CodORFECEP = "006"

// ErrSimplesSemEFD: o optante pelo Simples Nacional não escritura a EFD ICMS/IPI (LC 123/2006, art. 26, § 15, e Resolução CGSN
// 140/2018, art. 65, só admitem a exigência estadual nos casos que preveem; o Ajuste SINIEF 02/2009, cláusula terceira, remete à legislação da UF).
var ErrSimplesSemEFD = fmt.Errorf("a empresa é optante pelo Simples Nacional: o ICMS é recolhido no DAS e não há EFD ICMS/IPI a gerar")

type Escrituracao struct {
	Obrigacoes    []Obrigacao
	Inicio, Fim   time.Time
	Empresa       Empresa
	Contabilista  *Contabilista
	Participantes []Participante
	Unidades      map[string]string
	Itens         []Item
	Documentos    []Documento
	Ajustes       []Ajuste
}

func data(t time.Time) string { return t.Format("02012006") }

func num(d decimal.Decimal) string { return br.VirgulaDe(d.Round(2), 2) }

func num6(d decimal.Decimal, casas int32) string {
	return br.VirgulaDe(d.Round(casas), casas)
}

type linhas struct {
	versao   string
	itens    []string
	err      error
	contagem map[string]int
}

func (l *linhas) add(campos ...string) {
	if l.err != nil {
		return
	}
	linha := "|" + strings.Join(campos, "|") + "|"
	if err := ValidarLinha(l.versao, linha); err != nil {
		l.err = err
		return
	}
	l.itens = append(l.itens, linha)
	l.contagem[campos[0]]++
}

// Gerar monta o arquivo da EFD ICMS/IPI (Latin-1, CRLF) no leiaute do período (020 em 2026, 021 em 2027). Cada linha é
// conferida contra o leiaute antes de entrar no arquivo.
func Gerar(e Escrituracao) ([]byte, error) {
	if e.Empresa.CRT == 1 {
		return nil, ErrSimplesSemEFD
	}
	versao, err := Versao(e.Inicio)
	if err != nil {
		return nil, err
	}
	if e.Fim.Year() != e.Inicio.Year() || e.Fim.Before(e.Inicio) {
		return nil, fmt.Errorf("o período da EFD fica dentro de um só ano (início e fim no mesmo leiaute)")
	}
	emp := e.Empresa
	perfil := emp.Perfil
	if perfil == "" {
		perfil = "B"
	}
	l := &linhas{versao: versao, contagem: map[string]int{}}

	// Bloco 0
	l.add("0000", versao, "0", data(e.Inicio), data(e.Fim), emp.Nome, emp.CNPJ, "", emp.UF, emp.IE, emp.CodMun, emp.IM, "", perfil, fmt.Sprint(emp.IndAtividade))
	l.add("0001", "0")
	l.add("0005", emp.Fantasia, emp.CEP, emp.Endereco, emp.Numero, "", emp.Bairro, "", "", "")
	if c := e.Contabilista; c != nil {
		l.add("0100", c.Nome, c.CPF, c.CRC, c.CNPJ, "", "", "", "", "", "", "", "", c.CodMun)
	}
	for _, p := range e.Participantes {
		l.add("0150", p.Codigo, p.Nome, "1058", p.CNPJ, p.CPF, p.IE, p.CodMun, "", "", "", "", "")
	}
	unidades := make([]string, 0, len(e.Unidades))
	for u := range e.Unidades {
		unidades = append(unidades, u)
	}
	sort.Strings(unidades)
	for _, u := range unidades {
		l.add("0190", u, e.Unidades[u])
	}
	for _, it := range e.Itens {
		l.add("0200", it.Codigo, it.Descricao, "", "", it.Unidade, "00", it.NCM, "", "", "", "", "")
	}
	l.add("0990", fmt.Sprint(len(l.itens)+1))

	// Blocos sem movimento: B, D, G, H e K
	sem := func(bloco string) {
		l.add(bloco+"001", "1")
		l.add(bloco+"990", "2")
	}
	sem("B")

	// Bloco C
	inicioC := len(l.itens)
	if len(e.Documentos) == 0 {
		l.add("C001", "1")
	} else {
		l.add("C001", "0")
	}
	var debitos, creditos decimal.Decimal
	for _, d := range e.Documentos {
		ind := "0"
		if d.Saida {
			ind = "1"
			debitos = debitos.Add(d.ValorICMS)
		} else {
			creditos = creditos.Add(d.ValorICMS)
		}
		emit := "0"
		if !d.Saida {
			emit = "1"
		}
		l.add("C100", ind, emit, d.Participante, d.Modelo, "00", d.Serie, d.Numero, d.Chave, data(d.Emissao), data(d.Emissao), num(d.Valor), "0", "0,00", "0,00", num(d.Mercadorias), "9",
			"0,00", "0,00", "0,00", num(d.BaseICMS), num(d.ValorICMS), "0,00", "0,00", "0,00", "0,00", "0,00", "0,00", "0,00")
		type chave struct{ cst, cfop, aliq string }
		consolidado := map[chave][3]decimal.Decimal{}
		for i, it := range d.Itens {
			c170 := []string{"C170", fmt.Sprint(i + 1), it.Codigo, "", num6(it.Quantidade, 5), it.Unidade, num(it.Valor), "0,00", "0", it.CST, it.CFOP, "", num(it.BaseICMS), num(it.AliquotaICMS), num(it.ValorICMS),
				"0,00", "", "0,00", "0"} // até IND_APUR; CST_IPI em diante (19 campos) ficam vazios
			l.add(append(c170, make([]string, 19)...)...)
			k := chave{it.CST, it.CFOP, num(it.AliquotaICMS)}
			v := consolidado[k]
			consolidado[k] = [3]decimal.Decimal{v[0].Add(it.Valor), v[1].Add(it.BaseICMS), v[2].Add(it.ValorICMS)}
		}
		ks := make([]chave, 0, len(consolidado))
		for k := range consolidado {
			ks = append(ks, k)
		}
		sort.Slice(ks, func(i, j int) bool { return fmt.Sprint(ks[i]) < fmt.Sprint(ks[j]) })
		for _, k := range ks {
			v := consolidado[k]
			l.add("C190", k.cst, k.cfop, k.aliq, num(v[0]), num(v[1]), num(v[2]), "0,00", "0,00", "0,00", "0,00", "")
		}
	}
	l.add("C990", fmt.Sprint(len(l.itens)-inicioC+1))
	sem("D")

	// Bloco E: apuração do ICMS das operações próprias
	inicioE := len(l.itens)
	l.add("E001", "0")
	l.add("E100", data(e.Inicio), data(e.Fim))
	apurado := debitos.Sub(creditos)
	recolher, saldoCredor := decimal.Zero, decimal.Zero
	if apurado.IsPositive() {
		recolher = apurado
	} else {
		saldoCredor = apurado.Neg()
	}
	z := "0,00"
	l.add("E110", num(debitos), z, z, z, num(creditos), z, z, z, z, num(apurado), z, num(recolher), num(saldoCredor), z)
	for _, a := range e.Ajustes {
		if versao == "021" {
			l.add("E111", a.Codigo, a.Descricao, num(a.Valor), a.IndBeneficio)
		} else {
			l.add("E111", a.Codigo, a.Descricao, num(a.Valor))
		}
	}
	for _, o := range e.Obrigacoes {
		mes := o.MesRef
		if mes.IsZero() {
			mes = e.Inicio
		}
		l.add("E116", o.CodOR, num(o.Valor), data(o.Vencimento), o.CodReceita, "", "", "", o.Complemento, mes.Format("012006"))
	}
	l.add("E990", fmt.Sprint(len(l.itens)-inicioE+1))
	sem("G")
	sem("H")
	sem("K")

	// Bloco 1
	l.add("1001", "0")
	l.add("1010", "N", "N", "N", "N", "N", "N", "N", "N", "N", "N", "N", "N", "N")
	l.add("1990", "3")

	// Bloco 9
	if l.err != nil {
		return nil, l.err
	}
	// 9900 traz uma linha por tipo de registro, inclusive os do próprio bloco 9 (9001, 9900, 9990 e 9999).
	for _, r := range []string{"9001", "9900", "9990", "9999"} {
		l.contagem[r] = 1
	}
	regs := make([]string, 0, len(l.contagem))
	for r := range l.contagem {
		regs = append(regs, r)
	}
	sort.Strings(regs)
	l.contagem["9900"] = len(regs)
	corpo := append([]string{}, l.itens...)
	corpo = append(corpo, "|9001|0|")
	for _, r := range regs {
		corpo = append(corpo, fmt.Sprintf("|9900|%s|%d|", r, l.contagem[r]))
	}
	corpo = append(corpo, fmt.Sprintf("|9990|%d|", len(regs)+3), fmt.Sprintf("|9999|%d|", len(corpo)+2))
	for _, linha := range corpo {
		if err := ValidarLinha(versao, linha); err != nil {
			return nil, err
		}
	}
	// ISO 8859-1, a codificação exigida pelo manual (§2.1.1, a); o que não existe nela vira «?» ou perde o acento.
	return texto.Latin1(strings.Join(corpo, "\r\n") + "\r\n"), nil
}
