// Package calendario é o calendário de obrigações fiscais das lojas (FIS-03), só leitura: calcula, por regime tributário da loja
// (CRT em fiscal_lojas), a data de cada obrigação do mês e a ajusta para dia útil pela regra DA PRÓPRIA obrigação (antecipa ou
// prorroga). Nada é pago, emitido nem enviado; a tela diz «confira com a sua contabilidade».
//
// As regras são uma tabela versionada no código (sem banco), conferida só em fonte oficial em 04/12/2026 (rever a cada janeiro).
// Cada regra grava a URL oficial, a norma (lei, instrução, artigo) e a data da conferência (teste: nenhuma regra sem fonte).
// Obrigação cuja data não foi confirmada em página oficial NÃO entra; a lista do que ficou de fora está em PENDENCIAS.md.
//
// Conferidas em 04/12/2026:
//   - DAS do Simples Nacional: dia 20 do mês seguinte; sem expediente bancário, vence no dia útil seguinte (Portal do Simples
//     Nacional, Agenda: «se não houver expediente bancário no dia 20, o DAS vence no próximo dia útil»; texto da LC 123/2006, art. 21, III,
//     delega o dia ao CGSN, e o portal publica «até o dia 20 do mês subsequente»).
//   - PIS/Pasep e Cofins: dia 25 do mês seguinte; fora de dia útil, antecipa para o dia útil anterior (Lei 11.933/2009, arts. 1º a 3º,
//     parágrafo único; planalto.gov.br).
//   - IRPJ (estimativa mensal do Lucro Real, art. 6º, e cota do trimestre do Presumido, art. 5º): último dia útil do mês seguinte
//     (Lei 9.430/1996, arts. 5º e 6º; planalto.gov.br).
//   - CSLL: as mesmas datas do IRPJ, porque o art. 28 da Lei 9.430/1996 manda aplicar à CSLL os arts. 5º e 6º (planalto.gov.br).
//
// FIS-05: fiscal_lojas.regime_lucro separa o Presumido (IRPJ e CSLL só em jan, abr, jul e out, o trimestre encerrado) do Real
// (todo mês). Vazio (não informado) mantém o IRPJ e a CSLL todo mês, com a nota «Presumido só paga em jan, abr, jul e out».
package calendario

import "time"

// Regimes: CRT 1 e 2 (Simples Nacional, com ou sem excesso de sublimite) e CRT 3 (regime normal: Lucro Presumido ou Real; o cadastro
// da loja não distingue os dois).
const (
	RegimeSimples = "simples"
	RegimeNormal  = "normal"
)

// Regime de lucro da loja de regime normal (fiscal_lojas.regime_lucro; vazio = não informado).
const (
	LucroPresumido = "presumido"
	LucroReal      = "real"
)

// LucroValido diz se v é um valor aceito de regime_lucro (vazio vale: não informado).
func LucroValido(v string) bool { return v == "" || v == LucroPresumido || v == LucroReal }

// Quando a data cai em fim de semana ou feriado.
const (
	Antecipa = "antecipa" // vence no dia útil anterior
	Prorroga = "prorroga" // vence no dia útil seguinte
)

// Fonte é a origem oficial de uma regra.
type Fonte struct {
	URL       string // página oficial (gov.br, planalto.gov.br, SEFAZ)
	Norma     string // lei, instrução normativa ou resolução, com o artigo
	Conferido string // AAAA-MM-DD em que a regra foi conferida na fonte
}

// Regra é uma obrigação mensal.
type Regra struct {
	ID                string
	Titulo            string
	Detalhe           string
	Regimes           []string
	PorLucro          bool   // IRPJ e CSLL: o regime de lucro da loja decide se a data vale todo mês (Real) ou só no fim do trimestre (Presumido)
	UltimaCompetencia string // AAAA-MM da última competência em que a obrigação existe (tributo extinto); vazio = sem fim
	Dia               int    // dia do mês seguinte à competência; 0 = último dia do mês seguinte
	ForaDeDiaUtil     string // Antecipa ou Prorroga (a de «último dia útil» é Dia 0 + Antecipa)
	Fonte             Fonte
	Rota              string // tela do Nitrous relacionada (vazio: nenhuma)
}

// Tabela é o conjunto de regras conferidas.
var Tabela = []Regra{
	{
		ID: "das_simples", Titulo: "DAS do Simples Nacional", Detalhe: "Vence o imposto do mês anterior",
		Regimes: []string{RegimeSimples}, Dia: 20, ForaDeDiaUtil: Prorroga,
		Fonte: Fonte{
			URL:       "https://www8.receita.fazenda.gov.br/SimplesNacional/ConteudoApoio/Agenda/Agenda.aspx",
			Norma:     "LC 123/2006, art. 21, III (dia fixado pelo CGSN: até o dia 20 do mês subsequente); Agenda do Portal do Simples Nacional: sem expediente bancário, o DAS vence no próximo dia útil",
			Conferido: "2026-12-04",
		},
	},
	{
		ID: "pis_cofins", Titulo: "PIS e Cofins", Detalhe: "Vencem as contribuições do mês anterior",
		Regimes: []string{RegimeNormal}, Dia: 25, ForaDeDiaUtil: Antecipa,
		UltimaCompetencia: "2026-12", // extintos a partir de 2027 (EC 132/2023, ADCT, art. 126, II): o último vencimento é em janeiro de 2027
		Fonte: Fonte{
			URL:       "https://www.planalto.gov.br/ccivil_03/_ato2007-2010/2009/lei/l11933.htm",
			Norma:     "Lei 11.933/2009, arts. 1º, II, 2º e 3º (art. 18 da MP 2.158-35/2001, art. 10 da Lei 10.637/2002 e art. 11 da Lei 10.833/2003): dia 25 do mês seguinte; se não for dia útil, antecipa para o dia útil anterior",
			Conferido: "2026-12-04",
		},
	},
	{
		ID: "irpj", Titulo: "IRPJ", Detalhe: "Estimativa mensal (Lucro Real) ou cota do trimestre encerrado (Lucro Presumido, em jan, abr, jul e out)",
		Regimes: []string{RegimeNormal}, PorLucro: true, Dia: 0, ForaDeDiaUtil: Antecipa,
		Fonte: Fonte{
			URL:       "https://www.planalto.gov.br/ccivil_03/leis/l9430.htm",
			Norma:     "Lei 9.430/1996, art. 6º, caput (estimativa mensal) e art. 5º, caput (trimestre): até o último dia útil do mês subsequente",
			Conferido: "2026-12-04",
		},
	},
	{
		ID: "csll", Titulo: "CSLL", Detalhe: "Estimativa mensal (Lucro Real) ou cota do trimestre encerrado (Lucro Presumido, em jan, abr, jul e out)",
		Regimes: []string{RegimeNormal}, PorLucro: true, Dia: 0, ForaDeDiaUtil: Antecipa,
		Fonte: Fonte{
			URL:       "https://www.planalto.gov.br/ccivil_03/leis/l9430.htm",
			Norma:     "Lei 9.430/1996, arts. 5º, 6º e 28 (o art. 28 aplica à CSLL as regras dos arts. 5º e 6º): até o último dia útil do mês subsequente",
			Conferido: "2026-12-04",
		},
	},
}

// Detalhes de IRPJ e CSLL quando o regime de lucro da loja é conhecido.
const (
	detalheTrimestre = "Cota do trimestre encerrado (Lucro Presumido: vence em jan, abr, jul e out)"
	detalheMensal    = "Estimativa mensal (Lucro Real). Se a empresa apura por trimestre, escolha Presumido para ver as datas trimestrais."
)

// detalhe é o texto da obrigação para o regime de lucro da loja (vazio: o da própria regra, que cita os dois casos).
func (r Regra) detalhe(lucro string) string {
	if r.PorLucro {
		switch lucro {
		case LucroPresumido:
			return detalheTrimestre
		case LucroReal:
			return detalheMensal
		}
	}
	return r.Detalhe
}

// vaiNoMes diz se a regra tem vencimento no mês do vencimento `mes`: o Presumido paga IRPJ e CSLL só no mês seguinte ao fim do
// trimestre (jan, abr, jul, out; Lei 9.430/1996, art. 5º); o Real, todo mês (art. 6º); vazio, todo mês, como antes do FIS-05.
func (r Regra) vaiNoMes(mes time.Month, lucro string) bool {
	if !r.PorLucro || lucro != LucroPresumido {
		return true
	}
	return mes%3 == 1
}

// Ocorrencia é uma obrigação com a data já ajustada.
type Ocorrencia struct {
	Regra       string
	Titulo      string
	Detalhe     string
	Regime      string
	Competencia string // AAAA-MM do mês a que se refere
	Nominal     string // AAAA-MM-DD da lei, antes do ajuste
	Data        string // AAAA-MM-DD já ajustada para dia útil
	Ajustada    bool
	Rota        string
	Fonte       Fonte
}

// RegimeDoCRT traduz o CRT de fiscal_lojas ("" quando desconhecido).
func RegimeDoCRT(crt int) string {
	switch crt {
	case 1, 2:
		return RegimeSimples
	case 3:
		return RegimeNormal
	}
	return ""
}

func (r Regra) vale(regime string) bool {
	for _, x := range r.Regimes {
		if x == regime {
			return true
		}
	}
	return false
}

// vencimento devolve a data nominal e a ajustada do vencimento que cai no mês (ano, mes).
func (r Regra) vencimento(ano int, mes time.Month, uf string) (nominal, ajustada time.Time) {
	loc := time.UTC
	if r.Dia == 0 {
		nominal = time.Date(ano, mes+1, 0, 0, 0, 0, 0, loc)
	} else {
		nominal = time.Date(ano, mes, r.Dia, 0, 0, 0, 0, loc)
	}
	return nominal, ajusta(nominal, r.ForaDeDiaUtil, uf)
}
