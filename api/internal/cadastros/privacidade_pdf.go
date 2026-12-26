package cadastros

import (
	"fmt"
	"sort"
	"strings"

	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/pdfkit"
)

// relatorioPDF é o «Relatório de dados» do titular em A4. Mesmo padrão do resumo do pacote do contador (fiscal/pacote/resumo_pdf.go).
func relatorioPDF(r RelatorioTitular) ([]byte, error) {
	f := pdfkit.NovaFolha(15)
	f.P.SetCreationDate(r.GeradoEm)
	linha, p := f.Linha, f.P
	linha("B", 16, 7, "Relatório de dados do titular")
	linha("", 10, 5, r.Empresa)
	linha("", 9, 5, "Gerado em "+br.DataHoraBREm(r.GeradoEm)+"  ·  Prazo para atender: "+br.DataBR(r.PrazoEm))
	p.Ln(3)

	t := r.Titular
	linha("B", 11, 6, "Cadastro")
	campos := [][2]string{{"Código", fmt.Sprint(t.Codigo)}, {"Nome", t.Nome}, {"Razão social", t.RazaoSocial}, {"CPF / CNPJ", t.DocumentoFormatado}, {"RG", t.RG},
		{"Nascimento", br.DataBR(t.DataNascimento)}, {"E-mail", t.Email}, {"Telefone", t.Telefone}, {"Celular", t.Celular}, {"Observações", t.Observacoes}}
	for _, c := range campos {
		if strings.TrimSpace(c[1]) != "" {
			linha("", 10, 5, c[0]+": "+c[1])
		}
	}
	for _, e := range t.Enderecos {
		linha("", 10, 5, "Endereço: "+strings.TrimSpace(fmt.Sprintf("%s, %s %s - %s - %s/%s CEP %s", e.Logradouro, e.Numero, e.Complemento, e.Bairro, e.Cidade, e.UF, e.CEP)))
	}
	for _, c := range t.Contatos {
		linha("", 10, 5, "Contato: "+strings.TrimSpace(c.Nome+" "+c.Valor))
	}
	p.Ln(3)

	for _, s := range r.Secoes {
		linha("B", 11, 6, fmt.Sprintf("%s (%d)", s.Rotulo, s.Quantidade))
		for _, reg := range s.Registros {
			linha("", 8.5, 4.2, "- "+registroTexto(reg))
		}
		if len(s.Registros) < s.Quantidade {
			linha("I", 8.5, 4.2, fmt.Sprintf("… e mais %d. O arquivo JSON traz o que couber no limite de 500 linhas por assunto.", s.Quantidade-len(s.Registros)))
		}
		p.Ln(2)
	}
	linha("I", 9, 4.5, r.Aviso)
	return f.Bytes()
}

// registroTexto escreve uma linha do relatório como «campo: valor · campo: valor», na ordem alfabética dos campos.
func registroTexto(m map[string]any) string {
	chaves := make([]string, 0, len(m))
	for k := range m {
		chaves = append(chaves, k)
	}
	sort.Strings(chaves)
	var ps []string
	for _, k := range chaves {
		if m[k] == nil || fmt.Sprint(m[k]) == "" {
			continue
		}
		ps = append(ps, fmt.Sprintf("%s: %v", strings.ReplaceAll(k, "_", " "), m[k]))
	}
	return strings.Join(ps, " · ")
}
