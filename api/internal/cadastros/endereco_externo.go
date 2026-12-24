package cadastros

import "nitrous/api/internal/platform/texto"

// AjustarEnderecoExterno corta cada campo de texto do endereço no teto de texto.Max* (SEG-35). É para quem monta o endereço
// com texto de fora (pedido do marketplace, XML de NF-e): ali ninguém digitou o texto e ninguém pode encurtá-lo, e o teto do
// cadastro recusaria a pessoa inteira (a importação do pedido ou da nota pararia). Quem grava texto digitado (API, MCP,
// planilha) não passa por aqui: recebe o erro de campo do validar. O CEP e a UF seguem para o validar como vieram.
func AjustarEnderecoExterno(e Endereco) Endereco {
	e.Logradouro = texto.Limitar(e.Logradouro, texto.MaxEndereco)
	e.Numero = texto.Limitar(e.Numero, texto.MaxNumeroEndereco)
	e.Complemento = texto.Limitar(e.Complemento, texto.MaxComplemento)
	e.Bairro = texto.Limitar(e.Bairro, texto.MaxEndereco)
	e.Cidade = texto.Limitar(e.Cidade, texto.MaxEndereco)
	return e
}
