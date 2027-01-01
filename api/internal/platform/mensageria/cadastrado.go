package mensageria

// Telefone escrito no cadastro contra número de WhatsApp, em duas regras. A estrita diz quem é o cliente da conversa: casa pelos 8
// últimos dígitos (ignora o nono dígito) e pelo DDD quando o cadastro o tem, porque o mesmo final em outro DDD é outra pessoa. A folgada
// (numerosCadastrados) só protege arquivo de ser apagado em lote: na dúvida, o número é cadastrado.

import (
	"context"
	"strings"

	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/db"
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

// sqlCadastrados devolve, dos contatos de $1 (com o final de 8 dígitos em $2), os que estão em algum cadastro de pessoa: cliente,
// fornecedor, transportadora (também os inativos e os da lixeira), contato de cadastro, funcionário, usuário e contador. Vale o final
// aparecer em qualquer lugar dos dígitos de um campo de telefone: assim entram o número colado com hífen ou espaço especial, dois números
// no mesmo campo e o ramal; outro DDD também. Uma consulta para todos: os dígitos de cada campo saem uma vez (MATERIALIZED) e cada
// trecho de 8 é procurado entre os finais por tabela de dispersão.
var sqlCadastrados = `WITH k AS (SELECT * FROM unnest($1::text[], $2::text[]) AS k(contato, fim)),
	v(n) AS (
		SELECT celular FROM pessoas UNION ALL SELECT telefone FROM pessoas
		UNION ALL SELECT valor FROM pessoa_contatos
		UNION ALL SELECT telefone FROM funcionarios UNION ALL SELECT celular1 FROM funcionarios UNION ALL SELECT celular2 FROM funcionarios
		UNION ALL SELECT numero FROM usuario_celular
		UNION ALL SELECT telefone FROM contab_vinculos),
	d AS MATERIALIZED (SELECT regexp_replace(v.n, '[^0-9]+', '', 'g') AS d FROM v WHERE v.n <> ''),
	j AS (SELECT d, generate_series(1, length(d) - 7) AS i FROM d),
	f AS MATERIALIZED (SELECT DISTINCT substr(d, i, 8) AS fim FROM j WHERE substr(d, i, 8) IN (SELECT fim FROM k))
	SELECT k.contato FROM k JOIN f USING (fim)`

// numerosCadastrados diz quais dos contatos estão em algum cadastro. É a resposta usada pela cota, pelo aviso de espaço e pelo apagar.
func numerosCadastrados(ctx context.Context, tx pgx.Tx, contatos []string) (map[string]bool, error) {
	var numeros, fins []string
	visto := map[string]bool{}
	for _, c := range contatos {
		fim, _, ok := chaveDoContato(c)
		if !ok || visto[c] {
			continue
		}
		visto[c] = true
		numeros, fins = append(numeros, c), append(fins, fim)
	}
	out := map[string]bool{}
	if len(numeros) == 0 {
		return out, nil
	}
	// a estimativa do generate_series é alta demais e liga o JIT, que custa quase 1 s aqui
	if err := db.SemJIT(ctx, tx); err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, sqlCadastrados, numeros, fins)
	if err != nil {
		return nil, err
	}
	achados, err := pgx.CollectRows(rows, pgx.RowTo[string])
	for _, c := range achados {
		out[c] = true
	}
	return out, err
}
