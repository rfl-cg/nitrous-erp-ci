package notas

import (
	"fmt"
	"unicode/utf8"

	"nitrous/api/internal/cadastros"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/texto"
)

// validarEntrada confere o tamanho dos textos que a PESSOA digitou numa nota (SEG-36): a descrição dos itens, o destinatário, os
// locais de retirada e entrega e o transporte. Quem chama é só o ponto de entrada de quem digita (Calcular, Criar e Atualizar,
// que a API, o MCP e a tela usam); o `montar` não confere, porque a devolução, a contingência e as notas geradas de pedido e de
// transferência montam o NotaInput a partir de dado gravado, e o erro de um texto que ninguém digitou (e que a tela nem mostra)
// não teria como ser corrigido. Esses fluxos cortam a descrição em cortarDescricoes. A NF-e continua cortando no emissor (xNome,
// xLgr e xProd têm 60 a 120 caracteres no XML): o teto daqui é o do cadastro, não o do XML. Só o que veio na entrada é conferido;
// o que o `montar` completa pelo cadastro não entra, porque dado antigo maior que o teto continua legível.
func validarEntrada(in NotaInput, f apperr.Fields) {
	validarItensEntrada(in.Itens, f)
	validarTextosEntrada(in, f)
}

// validarItensEntrada confere a descrição de cada item.
func validarItensEntrada(itens []NotaItemInput, f apperr.Fields) {
	for i, it := range itens {
		texto.Cabe(f, fmt.Sprintf("itens[%d].descricao", i), it.Descricao, texto.MaxDescricaoItem, "A descrição")
	}
}

// validarTextosEntrada confere o destinatário, os locais e o transporte (tudo, menos os itens).
func validarTextosEntrada(in NotaInput, f apperr.Fields) {
	if d := in.Destinatario; d != nil {
		texto.Cabe(f, "destinatario.nome", d.Nome, texto.MaxRazaoSocial, "O nome do destinatário")
		texto.CabeEndereco(f, "destinatario.", d.Logradouro, d.Numero, d.Complemento, d.Bairro, d.Cidade)
		texto.Cabe(f, "destinatario.telefone", d.Telefone, texto.MaxTelefone, "O telefone")
		texto.Cabe(f, "destinatario.email", d.Email, texto.MaxEmail, "O e-mail")
	}
	for campo, l := range map[string]*NotaLocal{LocalRetirada: in.Retirada, LocalEntrega: in.Entrega} {
		if l != nil {
			texto.CabeEndereco(f, campo+".", l.Logradouro, l.Numero, l.Complemento, l.Bairro, l.Cidade)
			texto.Cabe(f, campo+".telefone", l.Telefone, texto.MaxTelefone, "O telefone")
		}
	}
	if t := in.Transporte; t != nil {
		texto.Cabe(f, "transporte.nome", t.Nome, texto.MaxNome, "O nome da transportadora")
		texto.Cabe(f, "transporte.endereco", t.Endereco, texto.MaxEndereco, "O endereço da transportadora")
		texto.Cabe(f, "transporte.cidade", t.Cidade, texto.MaxEndereco, "A cidade da transportadora")
		texto.Cabe(f, "transporte.volume.marca", t.Volume.Marca, texto.MaxRotulo, "A marca dos volumes")
	}
}

// cortarDescricoes corta a descrição de cada item em MaxDescricaoItem (em caracteres, sem 422) e devolve a posição (a partir de 1)
// dos itens que foram cortados. É para quem monta o NotaInput a partir de dado gravado (devolução, contingência, nota de pedido
// ou de transferência): o XML do emissor corta a descrição em 120 de qualquer jeito, então a nota sai igual; o que mudava era o
// 422 num campo que ninguém digitou. Quem chama registra os cortados no log de auditoria (campo `descricoes_cortadas`). O slice
// de itens do chamador é copiado antes de mudar.
func cortarDescricoes(in *NotaInput) []int {
	var cortados []int
	copiado := false
	for i, it := range in.Itens {
		if utf8.RuneCountInString(it.Descricao) <= texto.MaxDescricaoItem {
			continue
		}
		curta := texto.Limitar(it.Descricao, texto.MaxDescricaoItem)
		if !copiado {
			in.Itens, copiado = append([]NotaItemInput(nil), in.Itens...), true
		}
		in.Itens[i].Descricao = curta
		cortados = append(cortados, i+1)
	}
	return cortados
}

// dadosAuditoriaCorte acrescenta ao registro de auditoria da nota as posições (a partir de 1) das descrições que cortarDescricoes
// encurtou; sem corte, o registro fica como era.
func dadosAuditoriaCorte(dados map[string]any, cortadas []int) map[string]any {
	if len(cortadas) > 0 {
		dados["descricoes_cortadas"] = cortadas
		dados["descricao_max"] = texto.MaxDescricaoItem
	}
	return dados
}

// enderecoNoTeto corta os cinco textos de um endereço montado de dado gravado ou de XML de fornecedor (o nro da NF-e vai a 60
// caracteres, o teto da entrada é 20) em cadastros.AjustarEnderecoExterno, para o rascunho que nasce dele continuar editável: o
// destinatário e o local são conferidos em validarTextosEntrada e pelo maxLength do schema (SEG-36).
func enderecoNoTeto(logradouro, numero, complemento, bairro, cidade string) (string, string, string, string, string) {
	e := cadastros.AjustarEnderecoExterno(cadastros.Endereco{Logradouro: logradouro, Numero: numero, Complemento: complemento, Bairro: bairro, Cidade: cidade})
	return e.Logradouro, e.Numero, e.Complemento, e.Bairro, e.Cidade
}
