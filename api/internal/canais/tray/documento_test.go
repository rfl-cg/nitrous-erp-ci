package tray

import "testing"

// ROB-133: o campo cnpj com letras não perde o lugar para o cpf; sem CNPJ de 14 posições vale o cpf.
func TestDocumentoDoCompradorTray(t *testing.T) {
	casos := []struct{ nome, cnpj, cpf, doc, tipo, comprador string }{
		{"CNPJ com letras", "12.ABC.345/01DE-35", "529.982.247-25", "12ABC34501DE35", "PJ", "Loja Teste LTDA"},
		{"CNPJ numérico", "11.222.333/0001-81", "", "11222333000181", "PJ", "Loja Teste LTDA"},
		{"só CPF", "", "529.982.247-25", "52998224725", "PF", "Ana Teste"},
		{"cnpj com texto", "isento", "529.982.247-25", "52998224725", "PF", "Ana Teste"},
		{"nada", "", "", "", "", "Ana Teste"},
	}
	for _, c := range casos {
		p := pedidoTray{Cliente: &clienteTray{Nome: "Ana Teste", Razao: "Loja Teste LTDA", CNPJ: c.cnpj, CPF: c.cpf}}
		got := p.paraNeutro(true).Cliente
		if got.Documento != c.doc || got.Tipo != c.tipo || got.Nome != c.comprador {
			t.Errorf("%s: %q %q %q", c.nome, got.Documento, got.Tipo, got.Nome)
		}
	}
}
