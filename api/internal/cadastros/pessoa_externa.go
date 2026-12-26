package cadastros

import (
	"unicode/utf8"

	"nitrous/api/internal/platform/texto"
)

// AjustarPessoaExterna prepara para o cadastro uma pessoa montada com texto de fora (comprador do marketplace, destinatário do
// XML de NF-e) (SEG-36): corta nome, razão social, telefones e o endereço (AjustarEnderecoExterno) no teto de texto.Max*, em vez
// de deixar o validar recusar a importação inteira por um texto que ninguém digitou. O e-mail não é cortado: um endereço cortado
// no meio é outro endereço (e iria a mensagens reais); o que passa de MaxEmail é descartado, e a pessoa nasce sem e-mail. O
// documento, o CEP e a UF seguem para o validar como vieram. Quem grava texto digitado (API, MCP, planilha) não passa por aqui.
func AjustarPessoaExterna(in PessoaInput) PessoaInput {
	in.Nome = texto.Limitar(in.Nome, texto.MaxNome)
	in.RazaoSocial = texto.Limitar(in.RazaoSocial, texto.MaxRazaoSocial)
	in.Responsavel = texto.Limitar(in.Responsavel, texto.MaxNome)
	in.Telefone = texto.Limitar(in.Telefone, texto.MaxTelefone)
	in.Celular = texto.Limitar(in.Celular, texto.MaxTelefone)
	in.Fax = texto.Limitar(in.Fax, texto.MaxTelefone)
	in.Site = texto.Limitar(in.Site, texto.MaxSite)
	if utf8.RuneCountInString(in.Email) > texto.MaxEmail {
		in.Email = ""
	}
	if in.Enderecos != nil {
		ends := make([]Endereco, len(in.Enderecos))
		for i, e := range in.Enderecos {
			ends[i] = AjustarEnderecoExterno(e)
		}
		in.Enderecos = ends
	}
	return in
}
