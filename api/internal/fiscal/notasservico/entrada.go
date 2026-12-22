package notasservico

import (
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/texto"
)

// validarEntrada confere o tamanho dos textos do tomador que a PESSOA digitou (SEG-36): nome, endereço, telefone e e-mail, nos
// mesmos tetos do cadastro de clientes. Só os pontos de entrada de quem digita chamam (Calcular, Criar e Atualizar); a nota
// gerada de venda ou de recebimento, e a duplicada de uma nota gravada, entram por criarTx sem conferir, e o resolverTomador
// completa pelo cadastro o que faltar (dado antigo maior que o teto continua legível). A NFS-e importada de XML grava o tomador
// direto, sem passar por aqui.
func validarEntrada(in NotaServicoInput, f apperr.Fields) {
	t := in.Tomador
	if t == nil {
		return
	}
	texto.Cabe(f, "tomador.nome", t.Nome, texto.MaxRazaoSocial, "O nome do tomador")
	texto.CabeEndereco(f, "tomador.", t.Logradouro, t.Numero, t.Complemento, t.Bairro, t.Cidade)
	texto.Cabe(f, "tomador.telefone", t.Telefone, texto.MaxTelefone, "O telefone")
	texto.Cabe(f, "tomador.email", t.Email, texto.MaxEmail, "O e-mail")
}
