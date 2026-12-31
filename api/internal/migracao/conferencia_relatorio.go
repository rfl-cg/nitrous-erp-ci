package migracao

import (
	"bytes"
	"fmt"

	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/pdfkit"
	"nitrous/api/internal/platform/planilha"
	"nitrous/api/internal/platform/texto"
)

var estadoConf = map[string]string{"ok": "Confere", "diferenca": "Diferença", "nao_conferido": "Não conferido"}

// relatorioConferencia monta o PDF (uma visão de uma ou duas folhas) e o CSV (as linhas e, abaixo de cada uma, os registros que
// divergem). O CSV traz só o id no GestãoClick e o nome mascarado: nunca CPF ou CNPJ.
func relatorioConferencia(c Conferencia, x ExecucaoGC) ([]byte, []byte, error) {
	csv, err := csvConferencia(c)
	if err != nil {
		return nil, nil, err
	}
	pdf, err := pdfConferencia(c, x)
	return pdf, csv, err
}

func csvConferencia(c Conferencia) ([]byte, error) {
	linhas := [][]string{}
	for _, l := range c.Linhas {
		linhas = append(linhas, []string{l.Titulo, estadoConf[l.Estado], l.Origem, l.Destino, l.Diferenca, fmt.Sprint(l.Erros), fmt.Sprint(l.Ignorados), "", "", l.Observacao})
		for _, d := range l.Divergencias {
			linhas = append(linhas, []string{l.Titulo, "Registro", "", "", "", "", "", d.ExternoID, d.Ref, d.Motivo})
		}
	}
	return planilha.ToCSV([]string{"Conferência", "Estado", "Origem", "Nitrous", "Diferença", "Erros", "Ignorados", "Id no GestãoClick", "Identificação (nome mascarado)", "Motivo"}, linhas)
}

func pdfConferencia(c Conferencia, x ExecucaoGC) ([]byte, error) {
	p := pdfkit.NovaA4(12, true)
	p.SetCreationDate(pdfkit.DataFixa) // PDF reprodutível
	p.SetFooterFunc(p.Rodape(-12, [3]int{110, 110, 110}, pdfkit.CelulaRodape{Alinhamento: "C", Texto: func(folha int) string {
		return fmt.Sprintf("Conferência da migração · folha %d", folha)
	}}))
	p.AddPage()
	const largUtil = 186.0
	linha := func(estilo string, tam float64, s string) {
		p.Texto(tam, estilo, 0, 6, largUtil, s)
	}
	linha("B", 16, "Conferência da migração do GestãoClick")
	linha("", 10, fmt.Sprintf("Conferida em %s por %s  ·  versão da conferência %d", br.DataHoraBREm(c.CriadoEm), c.CriadoPorNome, c.Versao))
	linha("", 10, fmt.Sprintf("Execução %s, iniciada por %s em %s", c.ExecucaoID.String()[:8], x.CriadoPorNome, br.DataHoraBREm(x.CriadoEm)))
	res := "Tudo confere com a origem."
	if c.Diferencas > 0 {
		res = fmt.Sprintf("%d conferência(s) não conferem.", c.Diferencas)
	}
	linha("B", 11, res)
	p.Ln(3)

	// tabela: a primeira coluna à esquerda, as demais à direita
	larg := []float64{70, 28, 24, 24, 24, 16}
	celulas := func(estilo string, alt float64, tam float64, v ...string) {
		p.SetFont("Helvetica", estilo, tam)
		p.SetTextColor(0, 0, 0)
		for i, t := range v {
			alin := "R"
			if i == 0 {
				alin = "L"
			}
			borda := ""
			if estilo == "B" {
				borda = "B"
			}
			p.CellFormat(larg[i], alt, p.Cod(texto.Reticencias(t, 40)), borda, 0, alin, false, 0, "")
		}
		p.Ln(alt)
	}
	celulas("B", 7, 8.5, "Conferência", "Estado", "Origem", "Nitrous", "Diferença", "Erros")
	for _, l := range c.Linhas {
		celulas("", 6, 8.5, l.Titulo, estadoConf[l.Estado], l.Origem, l.Destino, l.Diferenca, fmt.Sprint(l.Erros))
	}
	for _, l := range c.Linhas {
		if len(l.Divergencias) == 0 && l.Observacao == "" || l.Estado == "ok" && len(l.Divergencias) == 0 {
			continue
		}
		p.Ln(3)
		linha("B", 10, l.Titulo)
		if l.Observacao != "" {
			p.Texto(8.5, "", 0, 4.5, largUtil, l.Observacao)
		}
		for i, d := range l.Divergencias {
			if i == 40 {
				linha("", 8.5, fmt.Sprintf("… e mais %d (no CSV).", len(l.Divergencias)-i))
				break
			}
			p.Texto(8.5, "", 0, 4.5, largUtil, fmt.Sprintf("%s  %s  %s", d.ExternoID, texto.Reticencias(d.Ref, 40), d.Motivo))
		}
	}
	var buf bytes.Buffer
	if err := p.Output(&buf); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
