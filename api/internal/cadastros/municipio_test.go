package cadastros

import (
	"testing"

	"nitrous/api/internal/platform/apperr"
)

// TEST-102: resolverMunicipio, com a tabela do IBGE embutida (sem banco). Códigos conferidos em ibge/municipios.tsv:
// São Paulo/SP 3550308, Campinas/SP 3509502, Salvador/BA 2927408, Bom Jesus/PB 2502201 (o nome existe em vários estados).
func TestResolverMunicipio(t *testing.T) {
	const naoAcha = "Município não encontrado na tabela do IBGE. Escolha a cidade na lista."
	casos := []struct {
		nome                        string
		cidade, uf, codigo          string
		wantCidade, wantUF, wantCod string
		wantErr                     map[string]string
	}{
		{nome: "código válido sem cidade traz o nome oficial e a UF", codigo: "3550308", wantCidade: "São Paulo", wantUF: "SP", wantCod: "3550308"},
		{nome: "código válido, cidade só espaços", cidade: "  ", uf: "SP", codigo: "3550308", wantCidade: "São Paulo", wantUF: "SP", wantCod: "3550308"},
		{nome: "código com máscara vira só dígitos", codigo: "35.50308", wantCidade: "São Paulo", wantUF: "SP", wantCod: "3550308"},
		{nome: "código, cidade igual sem acento nem caixa: mantém o texto digitado", cidade: "sao PAULO", uf: "SP", codigo: "3550308", wantCidade: "sao PAULO", wantUF: "SP", wantCod: "3550308"},
		{nome: "código e cidade batem, UF vazia: completa a UF", cidade: "São Paulo", codigo: "3550308", wantCidade: "São Paulo", wantUF: "SP", wantCod: "3550308"},
		{nome: "código de outro estado", cidade: "São Paulo", uf: "BA", codigo: "3550308", wantCidade: "São Paulo", wantUF: "BA", wantCod: "3550308",
			wantErr: map[string]string{"end.codigo_ibge": "O município escolhido não é do estado BA. Escolha a cidade na lista."}},
		{nome: "UF em minúscula não casa com o código (a validação de endereço põe a UF em maiúscula antes)", uf: "sp", codigo: "3550308", wantUF: "sp", wantCod: "3550308",
			wantErr: map[string]string{"end.codigo_ibge": "O município escolhido não é do estado sp. Escolha a cidade na lista."}},
		{nome: "código que não existe", cidade: "São Paulo", uf: "SP", codigo: "9999999", wantCidade: "São Paulo", wantUF: "SP", wantCod: "9999999", wantErr: map[string]string{"end.codigo_ibge": naoAcha}},
		{nome: "código curto", uf: "SP", codigo: "355030", wantUF: "SP", wantCod: "355030", wantErr: map[string]string{"end.codigo_ibge": naoAcha}},
		{nome: "código com sete dígitos mas lixo no meio", codigo: "35a50308", wantCod: "3550308", wantCidade: "São Paulo", wantUF: "SP"},
		{nome: "código sem dígito vale como vazio", cidade: "Salvador", uf: "BA", codigo: "abc", wantCidade: "Salvador", wantUF: "BA", wantCod: "2927408"},
		{nome: "cidade trocada à mão descarta o código antigo e acha o novo", cidade: "Campinas", uf: "SP", codigo: "3550308", wantCidade: "Campinas", wantUF: "SP", wantCod: "3509502"},
		{nome: "cidade trocada para uma inexistente zera o código", cidade: "Cidade Inventada", uf: "SP", codigo: "3550308", wantCidade: "Cidade Inventada", wantUF: "SP", wantCod: ""},
		{nome: "sem código, cidade e UF casam", cidade: "Salvador", uf: "BA", wantCidade: "Salvador", wantUF: "BA", wantCod: "2927408"},
		{nome: "sem código, cidade em outra grafia", cidade: " SALVADOR ", uf: "BA", wantCidade: " SALVADOR ", wantUF: "BA", wantCod: "2927408"},
		{nome: "sem código, cidade existe mas em outro estado", cidade: "Salvador", uf: "SP", wantCidade: "Salvador", wantUF: "SP", wantCod: ""},
		{nome: "nome ambíguo sem UF não chuta", cidade: "Bom Jesus", wantCidade: "Bom Jesus", wantCod: ""},
		{nome: "nome ambíguo com UF acha um só", cidade: "Bom Jesus", uf: "PB", wantCidade: "Bom Jesus", wantUF: "PB", wantCod: "2502201"},
		{nome: "cidade desconhecida fica sem código e sem erro", cidade: "Nárnia", uf: "SP", wantCidade: "Nárnia", wantUF: "SP", wantCod: ""},
		{nome: "tudo vazio fica vazio e sem erro", wantCod: ""},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			f := apperr.Fields{}
			cidade, uf, cod := c.cidade, c.uf, c.codigo
			resolverMunicipio(f, "end", &cidade, &uf, &cod)
			if cidade != c.wantCidade || uf != c.wantUF || cod != c.wantCod {
				t.Errorf("cidade=%q uf=%q código=%q; quer %q %q %q", cidade, uf, cod, c.wantCidade, c.wantUF, c.wantCod)
			}
			if len(f) != len(c.wantErr) {
				t.Errorf("erros = %v, quer %v", f, c.wantErr)
			}
			for k, v := range c.wantErr {
				if f[k] != v {
					t.Errorf("erro de %q = %q, quer %q", k, f[k], v)
				}
			}
		})
	}
}

// O nome do campo de erro leva o índice do endereço (enderecos[2].codigo_ibge): a tela marca o campo certo.
func TestResolverMunicipioCampoDoErro(t *testing.T) {
	f := apperr.Fields{}
	cidade, uf, cod := "", "", "0000000"
	resolverMunicipio(f, "enderecos[2]", &cidade, &uf, &cod)
	if _, ok := f["enderecos[2].codigo_ibge"]; !ok || len(f) != 1 {
		t.Fatalf("erros = %v", f)
	}
}
