// Package endereco é o dono único do «endereço principal da pessoa» (DUP-178). A pessoa tem vários endereços (`pessoa_enderecos`)
// e o principal é o marcado como tal; sem marca, o de menor `ordem`; empatando, o de menor `id` (desempate determinístico: antes
// ficava por conta do plano). Telas, relatórios, rotas, boletos e notas leem o principal por aqui, nunca com a consulta própria:
// se a regra mudar (por exemplo, ignorar endereço inativo), muda num lugar só. A guarda `TestGuardaEnderecoPrincipalSoAqui`
// (platform/db) reprova `FROM pessoa_enderecos … ORDER BY principal` fora deste pacote.
package endereco

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/db"
)

// OrdemPrincipal é a ordem que escolhe o endereço principal: o marcado, depois a ordem do cadastro, depois o id.
const OrdemPrincipal = "ORDER BY principal DESC, ordem, id"

// Coluna é uma coluna de `pessoa_enderecos` que a junção lateral pode trazer. É um conjunto fechado: nome de coluna nunca vem
// de texto recebido.
type Coluna string

// As colunas que `Lateral` aceita.
const (
	CEP         Coluna = "cep"
	Logradouro  Coluna = "logradouro"
	Numero      Coluna = "numero"
	Complemento Coluna = "complemento"
	Bairro      Coluna = "bairro"
	Cidade      Coluna = "cidade"
	UF          Coluna = "uf"
	CodigoIBGE  Coluna = "codigo_ibge"
)

var colunasValidas = map[Coluna]bool{CEP: true, Logradouro: true, Numero: true, Complemento: true, Bairro: true, Cidade: true, UF: true, CodigoIBGE: true}

// reAlias aceita só `nome` e `tabela.coluna` em minúsculas (alias e coluna da pessoa são sempre literais do código).
var (
	reAlias  = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)
	rePessoa = regexp.MustCompile(`^[a-z][a-z0-9_]*\.[a-z][a-z0-9_]*$`)
)

// Lateral devolve `LEFT JOIN LATERAL (SELECT <colunas> FROM pessoa_enderecos WHERE pessoa_id = <pessoaCol> ORDER BY principal
// DESC, ordem, id LIMIT 1) <alias> ON true`: o endereço principal da pessoa como tabela de nome `alias`, com NULL em cada coluna
// quando a pessoa não tem endereço. `pessoaCol` é a coluna da consulta que guarda o id da pessoa, qualificada («p.id»,
// «p.cliente_id»). Alias, coluna da pessoa e colunas vêm de literais do código; valor fora do formato ou coluna fora do conjunto
// fechado é erro de programação e dá panic (nunca chega a montar SQL com texto recebido).
func Lateral(alias, pessoaCol string, colunas ...Coluna) string {
	if !reAlias.MatchString(alias) {
		panic(fmt.Sprintf("endereco.Lateral: alias inválido %q", alias))
	}
	if !rePessoa.MatchString(pessoaCol) {
		panic(fmt.Sprintf("endereco.Lateral: coluna da pessoa inválida %q (use tabela.coluna)", pessoaCol))
	}
	if len(colunas) == 0 {
		panic("endereco.Lateral: sem colunas")
	}
	nomes := make([]string, len(colunas))
	for i, c := range colunas {
		if !colunasValidas[c] {
			panic(fmt.Sprintf("endereco.Lateral: coluna %q fora do conjunto fechado", string(c)))
		}
		nomes[i] = string(c)
	}
	return "LEFT JOIN LATERAL (SELECT " + strings.Join(nomes, ", ") + " FROM pessoa_enderecos WHERE pessoa_id = " + pessoaCol + " " + OrdemPrincipal + " LIMIT 1) " + alias + " ON true"
}

// Endereco é o endereço principal já lido, com texto vazio no lugar de NULL.
type Endereco struct {
	CEP, Logradouro, Numero, Complemento, Bairro, Cidade, UF, CodigoIBGE string
}

const sqlPrincipal = `SELECT coalesce(cep,''), coalesce(logradouro,''), coalesce(numero,''), coalesce(complemento,''), coalesce(bairro,''), coalesce(cidade,''), coalesce(uf,''), coalesce(codigo_ibge,'')
	FROM pessoa_enderecos WHERE pessoa_id = $1 ` + OrdemPrincipal + ` LIMIT 1`

// Principal lê o endereço principal da pessoa (leitura pontual, uma linha). Pessoa sem endereço devolve `achou=false` sem erro;
// qualquer outro erro de banco volta ao chamador (`db.Opcional`, ROB-51).
func Principal(ctx context.Context, tx pgx.Tx, pessoa uuid.UUID) (e Endereco, achou bool, err error) {
	achou, err = db.Opcional(tx.QueryRow(ctx, sqlPrincipal, pessoa), &e.CEP, &e.Logradouro, &e.Numero, &e.Complemento, &e.Bairro, &e.Cidade, &e.UF, &e.CodigoIBGE)
	return e, achou, err
}
