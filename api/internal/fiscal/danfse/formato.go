package danfse

import (
	"fmt"
	"strings"

	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/num"
)

// Mapeamentos de código para texto: os do gerador da Receita (NT 008 v1.02).
var (
	mapaTributacaoISSQN = map[int]string{1: "Operação Tributável", 2: "Imunidade", 3: "Exportação de Serviço", 4: "Não Incidência"}
	mapaOpcaoSN         = map[int]string{1: "Não Optante", 2: "Optante - MEI", 3: "Optante - ME/EPP"}
	mapaRegimeApuracao  = map[int]string{
		1: "Regime de apuração dos tributos federais e municipal pelo SN",
		2: "Regime de apuração dos tributos federais pelo SN e ISSQN por fora do SN",
	}
	mapaRegimeEspecial = map[int]string{
		0: "Nenhum", 1: "Ato Cooperado (Cooperativa)", 2: "Estimativa", 3: "Microempresa Municipal", 4: "Notário ou Registrador",
		5: "Profissional Autônomo", 6: "Sociedade de Profissionais", 9: "Outros",
	}
	mapaSuspensao    = map[int]string{1: "Exigibilidade Suspensa por Decisão Judicial", 2: "Exigibilidade Suspensa por Processo Administrativo"}
	mapaBeneficio    = map[int]string{1: "Isenção", 2: "Redução da BC em %", 3: "Redução da BC em R$", 4: "Alíquota Diferenciada"}
	mapaRetencaoISS  = map[int]string{1: "Não Retido", 2: "Retido pelo Tomador", 3: "Retido pelo Intermediário"}
	mapaRetPisCofins = map[int]string{
		0: "PIS/COFINS/CSLL Não Retidos", 1: "PIS/COFINS Retidos", 2: "PIS/COFINS Não Retidos", 3: "PIS/COFINS/CSLL Retidos",
		4: "PIS/COFINS Retidos, CSLL Não Retido", 5: "PIS Retido, COFINS/CSLL Não Retido", 6: "COFINS Retido, PIS/CSLL Não Retido",
		7: "PIS Não Retido, COFINS/CSLL Retidos", 8: "PIS/COFINS Não Retidos, CSLL Retido", 9: "COFINS Não Retido, PIS/CSLL Retidos",
	}
	mapaImunidade = map[int]string{
		1: "Patrimônio, renda ou serviços, uns dos outros (CF88, Art 150, VI, a)",
		2: "Templos de qualquer culto (CF88, Art 150, VI, b)",
		3: "Patrimônio, renda ou serviços dos partidos políticos, inclusive suas fundações, das entidades sindicais dos trabalhadores, das instituições de educação e de assistência social, sem fins lucrativos, atendidos os requisitos da lei (CF88, Art 150, VI, c)",
		4: "Livros, jornais, periódicos e o papel destinado a sua impressão (CF88, Art 150, VI, d)",
		5: "Fonogramas e videofonogramas musicais produzidos no Brasil contendo obras musicais ou literomusicais de autores brasileiros e/ou obras em geral interpretadas por artistas brasileiros bem como os suportes materiais ou arquivos digitais que os contenham, salvo na etapa de replicação industrial de mídias ópticas de leitura a laser (CF88, Art 150, VI, e)",
	}
	mapaTipoEmitente = map[int]string{1: "Prestador", 2: "Tomador", 3: "Intermediário"}
	mapaFinalidade   = map[int]string{0: "NFS-e regular", 1: "NFS-e de substituição", 2: "NFS-e de ajuste"}
	mapaCStat        = map[string]string{
		"100": "NFS-e Regular", "101": "NFS-e Cancelada", "102": "NFS-e Substituída", "103": "NFS-e de Decisão Judicial ou Administrativa",
		"104": "NFS-e Emitida em Contingência", "105": "NFS-e de Ajuste",
	}
	mapaAmbiente = map[string]string{"1": "Ambiente de Produção", "2": "Ambiente de Homologação"}
)

func mapear[K comparable](m map[K]string, k K) string {
	if v, ok := m[k]; ok && v != "" {
		return v
	}
	return "-"
}

func traco(s string) string {
	if s = strings.TrimSpace(s); s == "" {
		return "-"
	}
	return s
}

// agrupar escreve o valor absoluto com 2 casas, ponto de milhar e vírgula decimal.
func agrupar(d decimal.Decimal) string {
	s := d.Abs().StringFixed(2)
	p := strings.SplitN(s, ".", 2)
	return br.Milhar(p[0]) + "," + p[1]
}

func sinal(d decimal.Decimal) string {
	if d.IsNegative() {
		return "-"
	}
	return ""
}

// reais: "R$ 1.234,56"; reaisOuTraco devolve "-" para vazio ou zero (como o gerador da Receita).
func reais(s string) string { d := num.DecOuZero(s); return "R$ " + sinal(d) + agrupar(d) }

func reaisOuTraco(s string) string {
	if d := num.DecOuZero(s); !d.IsZero() {
		return "R$ " + sinal(d) + agrupar(d)
	}
	return "-"
}

func pct(s string) string {
	if d := num.DecOuZero(s); !d.IsZero() {
		return br.VirgulaDe(d, 2) + "%"
	}
	return "-"
}

func data(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return "-"
	}
	if len(s) >= 10 && s[4] == '-' && s[7] == '-' {
		return s[8:10] + "/" + s[5:7] + "/" + s[0:4]
	}
	return s
}

func dataHora(s string) string {
	s = strings.TrimSpace(s)
	if len(s) >= 19 && s[10] == 'T' {
		return data(s[:10]) + " " + s[11:19]
	}
	return data(s)
}

func documento(s string) string {
	s = br.Digits(s)
	switch len(s) {
	case 11:
		return fmt.Sprintf("%s.%s.%s-%s", s[0:3], s[3:6], s[6:9], s[9:11])
	case 14:
		return fmt.Sprintf("%s.%s.%s/%s-%s", s[0:2], s[2:5], s[5:8], s[8:12], s[12:14])
	}
	return s
}

func telefone(s string) string {
	d := br.Digits(s)
	switch len(d) {
	case 10:
		return "(" + d[:2] + ") " + d[2:6] + "-" + d[6:]
	case 11:
		return "(" + d[:2] + ") " + d[2:7] + "-" + d[7:]
	}
	return strings.TrimSpace(s)
}

func cep(s string) string {
	if d := br.Digits(s); len(d) == 8 {
		return d[:2] + "." + d[2:5] + "-" + d[5:]
	}
	return strings.TrimSpace(s)
}

func ibgeCEP(ibge, c string) string {
	ibge, c = strings.TrimSpace(ibge), cep(c)
	switch {
	case ibge != "" && c != "":
		return ibge + " / " + c
	case ibge != "":
		return ibge
	case c != "":
		return c
	}
	return "-"
}

func municipioUF(m, uf string) string {
	m, uf = strings.TrimSpace(m), strings.TrimSpace(uf)
	switch {
	case m != "" && uf != "":
		return m + " / " + uf
	case m != "":
		return m
	case uf != "":
		return uf
	}
	return "-"
}

func codigoTribNacional(s string) string {
	s = strings.ReplaceAll(strings.TrimSpace(s), ".", "")
	if len(s) == 6 {
		return s[0:2] + "." + s[2:4] + "." + s[4:6]
	}
	return s
}

func nbs(s string) string {
	if d := br.Digits(s); len(d) == 9 {
		return d[:1] + "." + d[1:5] + "." + d[5:7] + "." + d[7:]
	}
	return strings.TrimSpace(s)
}

func endereco1(partes ...string) string {
	var p []string
	for _, x := range partes {
		if x = strings.TrimSpace(x); x != "" {
			p = append(p, x)
		}
	}
	if len(p) == 0 {
		return "-"
	}
	return strings.Join(p, ", ")
}

func juntar(sep string, vs ...string) string {
	temInfo := false
	out := make([]string, len(vs))
	for i, v := range vs {
		out[i] = traco(v)
		if out[i] != "-" {
			temInfo = true
		}
	}
	if !temInfo {
		return "-"
	}
	return strings.Join(out, sep)
}

// Não usa texto.Limitar: acrescenta «...» e apara o fim do corte.
// truncar mantém até n caracteres (runas); o que passar vira os n primeiros mais reticências, como a NT 008 manda para a
// descrição do serviço e as informações complementares.
func truncar(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return strings.TrimRight(string(r[:n]), " \n") + "..."
}
