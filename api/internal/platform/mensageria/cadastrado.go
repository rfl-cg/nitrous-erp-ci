package mensageria

// Telefone escrito no cadastro contra número de WhatsApp: a regra fica só aqui. Casa pelos 8 últimos dígitos (ignora o nono dígito) e
// pelo DDD quando o cadastro o tem: o mesmo final em outro DDD é outra pessoa.

import (
	"context"
	"strings"

	"github.com/jackc/pgx/v5"
)

// sqlDigitosTelefone são os dígitos de um telefone escrito de qualquer jeito, sem o 0 de tronco e sem o 55 do país (este só sai quando
// sobram DDD e número, para o DDD ficar nos dois primeiros dígitos).
func sqlDigitosTelefone(expr string) string {
	return `ltrim(regexp_replace(ltrim(regexp_replace(coalesce(` + expr + `, ''), '\D', '', 'g'), '0'), '^55(\d{10,12})$', '\1'), '0')`
}

// sqlMesmoNumero compara os dígitos d do cadastro com o final e o DDD de chaveDoContato.
func sqlMesmoNumero(d, fim, ddd string) string {
	return `right(` + d + `, 8) = ` + fim + ` AND (length(` + d + `) < 10 OR ` + ddd + ` = '' OR left(` + d + `, 2) = ` + ddd + `)`
}

// chaveDoContato separa o número de WhatsApp no final de 8 dígitos e no DDD (vazio quando o número não é brasileiro).
func chaveDoContato(contato string) (fim, ddd string, ok bool) {
	if len(contato) < 8 {
		return "", "", false
	}
	if len(contato) >= 12 && strings.HasPrefix(contato, "55") {
		ddd = contato[2:4]
	}
	return contato[len(contato)-8:], ddd, true
}

// sqlCadastrados devolve, dos contatos de $1 (com o final em $2 e o DDD em $3), os que estão em algum cadastro de pessoa: cliente,
// fornecedor, transportadora (também os inativos e os da lixeira), contato de cadastro, funcionário, usuário e contador. Na dúvida, é
// cadastrado: campo com dois números («… / …», «ramal») conta cada um. Uma consulta para todos: os telefones são lidos uma vez, um
// corte barato pelos 8 últimos dígitos (o pedaço só tem dígitos e «()+. -») deixa poucos para normalizar, e o cruzamento é por
// igualdade. Com 20 mil clientes, sem isso a conta passava de 10 s.
var sqlCadastrados = `WITH k AS (SELECT * FROM unnest($1::text[], $2::text[], $3::text[]) AS k(contato, fim, ddd)),
	v(n) AS (
		SELECT celular FROM pessoas UNION ALL SELECT telefone FROM pessoas
		UNION ALL SELECT valor FROM pessoa_contatos
		UNION ALL SELECT telefone FROM funcionarios UNION ALL SELECT celular1 FROM funcionarios UNION ALL SELECT celular2 FROM funcionarios
		UNION ALL SELECT numero FROM usuario_celular
		UNION ALL SELECT telefone FROM contab_vinculos),
	x(t) AS (SELECT unnest(regexp_split_to_array(v.n, '[^0-9()+. \-]+')) FROM v WHERE v.n <> ''),
	f AS MATERIALIZED (SELECT ` + sqlDigitosTelefone("t") + ` AS d FROM x WHERE right(translate(t, '()+. -', ''), 8) IN (SELECT fim FROM k))
	SELECT DISTINCT k.contato FROM k JOIN f ON ` + sqlMesmoNumero("f.d", "k.fim", "k.ddd")

// numerosCadastrados diz quais dos contatos estão em algum cadastro. É a resposta usada pela cota, pelo aviso de espaço e pelo apagar.
func numerosCadastrados(ctx context.Context, tx pgx.Tx, contatos []string) (map[string]bool, error) {
	var numeros, fins, ddds []string
	visto := map[string]bool{}
	for _, c := range contatos {
		fim, ddd, ok := chaveDoContato(c)
		if !ok || visto[c] {
			continue
		}
		visto[c] = true
		numeros, fins, ddds = append(numeros, c), append(fins, fim), append(ddds, ddd)
	}
	out := map[string]bool{}
	if len(numeros) == 0 {
		return out, nil
	}
	rows, err := tx.Query(ctx, sqlCadastrados, numeros, fins, ddds)
	if err != nil {
		return nil, err
	}
	achados, err := pgx.CollectRows(rows, pgx.RowTo[string])
	for _, c := range achados {
		out[c] = true
	}
	return out, err
}
