// Package cadastro completa as partes de uma nota fiscal (destinatário da NF-e, tomador da NFS-e) com o cadastro de pessoas
// (DUP-179). A regra é uma só: o que veio preenchido na nota manda; **só o campo que veio vazio** é completado pelo cadastro, e o
// código do município só vem do cadastro quando a cidade e a UF da nota são as do cadastro. Antes cada nota tinha a sua cópia
// (e a função `pre`, que preenche o campo vazio, estava escrita três vezes).
package cadastro

import (
	"context"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/ibge"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/endereco"
)

// PreencherVazio grava `v` em `*dst` quando `*dst` está vazio (só espaços também conta como vazio).
func PreencherVazio(dst *string, v string) {
	if strings.TrimSpace(*dst) == "" {
		*dst = v
	}
}

// Parte aponta para os campos que o destinatário e o tomador têm em comum. Ponteiro nulo é campo que a nota não tem.
type Parte struct {
	Nome, Documento, IM, Email, Telefone                                      *string
	CEP, Logradouro, Numero, Complemento, Bairro, Cidade, UF, CodigoMunicipio *string
}

// Pessoa são os campos do cadastro que só a NF-e usa (o comum já foi para a Parte). O chamador aplica a regra própria em cima deles.
type Pessoa struct {
	IE, Suframa, Pais string
	TipoContribuinte  *int16
	OrgaoPublico      bool
}

const sqlPessoa = `SELECT p.nome, coalesce(p.razao_social,''), coalesce(p.documento,''), coalesce(p.ie,''), coalesce(p.im,''), coalesce(p.suframa,''), p.tipo_contribuinte, p.orgao_publico,
	coalesce(p.email,''), coalesce(coalesce(p.celular, p.telefone),''), p.pais FROM pessoas p WHERE p.id = $1 AND p.deleted_at IS NULL`

// linha é o que a consulta da pessoa devolve.
type linha struct {
	nome, razao, doc, im, email, tel string
	Pessoa
}

// CompletarPelaPessoa lê a pessoa (e o endereço principal) e completa o que estiver vazio em `alvo`. Pessoa que não existe (ou
// apagada) devolve `achou=false` sem erro e deixa `alvo` como veio; qualquer outro erro de banco volta ao chamador. Quem chama já
// conferiu (`confere`) que a pessoa é da empresa. Erro ao ler o endereço não derruba a nota: o endereço da nota fica como veio.
func CompletarPelaPessoa(ctx context.Context, tx pgx.Tx, pessoa uuid.UUID, alvo Parte) (p Pessoa, achou bool, err error) {
	var l linha
	achou, err = db.Opcional(tx.QueryRow(ctx, sqlPessoa, pessoa), &l.nome, &l.razao, &l.doc, &l.IE, &l.im, &l.Suframa, &l.TipoContribuinte, &l.OrgaoPublico, &l.email, &l.tel, &l.Pais)
	if err != nil || !achou {
		return Pessoa{}, false, err
	}
	end, achouEnd, e := endereco.Principal(ctx, tx, pessoa)
	completar(alvo, l, end, e == nil && achouEnd)
	return l.Pessoa, true, nil
}

// completar é a regra, sem banco: a ordem do que preenche e do que fica é a de sempre (razão social antes do nome; o código do
// município olha a cidade e a UF **antes** de elas serem completadas).
func completar(a Parte, l linha, end endereco.Endereco, comEndereco bool) {
	if l.razao != "" {
		pre(a.Nome, l.razao)
	}
	pre(a.Nome, l.nome)
	pre(a.Documento, l.doc)
	pre(a.IM, l.im)
	pre(a.Email, l.email)
	pre(a.Telefone, l.tel)
	if !comEndereco {
		return
	}
	// O código do município só vem do cadastro quando a cidade e a UF da nota (se informadas) são as do cadastro.
	if (vazio(a.Cidade) || ibge.Normalizar(*a.Cidade) == ibge.Normalizar(end.Cidade)) && (vazio(a.UF) || strings.EqualFold(strings.TrimSpace(*a.UF), end.UF)) {
		pre(a.CodigoMunicipio, end.CodigoIBGE)
	}
	pre(a.CEP, end.CEP)
	pre(a.Logradouro, end.Logradouro)
	pre(a.Numero, end.Numero)
	pre(a.Complemento, end.Complemento)
	pre(a.Bairro, end.Bairro)
	pre(a.Cidade, end.Cidade)
	pre(a.UF, end.UF)
}

// pre ignora o campo que a nota não tem (ponteiro nulo).
func pre(dst *string, v string) {
	if dst != nil {
		PreencherVazio(dst, v)
	}
}

func vazio(s *string) bool { return s == nil || strings.TrimSpace(*s) == "" }
