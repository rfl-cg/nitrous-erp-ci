package migracao

import "testing"

func TestSugerirTolerante(t *testing.T) {
	casos := []struct {
		tipo    Tipo
		colunas []string
		quer    map[string]string
	}{
		{Pessoas, []string{"Nome/Razão Social", "CPF/CNPJ", "  E-MAIL ", "Inscrição Estadual", "Cidade", "UF", "Limite de Crédito"},
			map[string]string{"Nome/Razão Social": "razao_social", "CPF/CNPJ": "documento", "  E-MAIL ": "email", "Inscrição Estadual": "ie", "Cidade": "cidade", "UF": "uf", "Limite de Crédito": "limite_credito"}},
		{Pessoas, []string{"RAZAO SOCIAL", "Nome fantasia", "cnpj", "Fone"},
			map[string]string{"RAZAO SOCIAL": "razao_social", "Nome fantasia": "nome", "cnpj": "documento", "Fone": "telefone"}},
		{Itens, []string{"Código", "Código de Barras", "Nome", "Grupo", "Unid.", "Preço de Custo", "Valor de Venda (R$)", "NCM"},
			map[string]string{"Código": "codigo", "Código de Barras": "codigo_barras", "Nome": "nome", "Grupo": "grupo", "Unid.": "unidade", "Preço de Custo": "custo", "Valor de Venda (R$)": "valor_venda", "NCM": "ncm"}},
		{Saldos, []string{"Cód. Interno", "EAN", "Qtd. em Estoque"},
			map[string]string{"EAN": "codigo_barras", "Qtd. em Estoque": "quantidade"}},
		{Contas, []string{"Data de Vencimento", "Valor Total", "Cliente", "CPF/CNPJ", "Nº Documento", "Data de Emissão"},
			map[string]string{"Data de Vencimento": "vencimento", "Valor Total": "valor", "Cliente": "pessoa_nome", "CPF/CNPJ": "pessoa_documento", "Nº Documento": "numero_documento", "Data de Emissão": "competencia"}},
	}
	for _, c := range casos {
		got := sugerir(c.tipo, c.colunas)
		for col, campo := range c.quer {
			if got[col] != campo {
				t.Errorf("%s: coluna %q → %q, esperava %q (mapa: %v)", c.tipo, col, got[col], campo, got)
			}
		}
		usados := map[string]string{}
		for col, campo := range got {
			if outra, dup := usados[campo]; dup {
				t.Errorf("%s: campo %q ligado a duas colunas (%q e %q)", c.tipo, campo, outra, col)
			}
			usados[campo] = col
		}
	}
}

func TestValores(t *testing.T) {
	dec := map[string]string{"1.234,56": "1234.56", "R$ 1.234,56": "1234.56", "1234.56": "1234.56", "12,5": "12.5", "1.500": "1500", "1,234.56": "1234.56", "-3,00": "-3.00", "0": "0", "": "",
		"1 234,56": "1234.56", "0.500": "0.500", "R$ 1.500": "1500", "1,5": "1.5", "-1.500": "-1500"}
	for in, quer := range dec {
		if got, ok := decimalDe(in); !ok || got != quer {
			t.Errorf("decimalDe(%q) = %q, %v; esperava %q", in, got, ok, quer)
		}
	}
	// «1.2,3» e «12.34,56» viravam 12.3 e 1234.56; são recusados como nas outras importações (ROB-142).
	for _, ruim := range []string{"abc", "1,2,3", "12x", "1.2,3", "12.34,56", "1.234.56"} {
		if _, ok := decimalDe(ruim); ok {
			t.Errorf("decimalDe(%q) deveria falhar", ruim)
		}
	}
	datas := map[string]string{"05/11/2026": "2026-11-05", "2026-11-05": "2026-11-05", "05-11-2026": "2026-11-05", "05/11/26": "2026-11-05", "05/11/2026 10:30": "2026-11-05", "": ""}
	for in, quer := range datas {
		if got, ok := dataDe(in); !ok || got != quer {
			t.Errorf("dataDe(%q) = %q, %v; esperava %q", in, got, ok, quer)
		}
	}
	if _, ok := dataDe("31/02/2026"); ok {
		t.Error("data inexistente deveria falhar")
	}
	if b := simNao("Não"); b == nil || *b {
		t.Error("simNao(Não)")
	}
	if b := simNao("ATIVO"); b == nil || !*b {
		t.Error("simNao(ATIVO)")
	}
}
