package notas

import (
	"context"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/itens"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/texto"
)

// ---------- Regras fiscais que citam um cadastro pelo nome ----------
//
// As regras fiscais do produto, do grupo de produtos e das «Regras por NCM» guardam o NOME do grupo de tributação e o da natureza
// de operação (itens.RegraFiscal). Renomear ou excluir o cadastro sem olhar essas regras desliga a regra sem avisar ninguém.

const (
	campoGrupo    = "grupo_tributacao"
	campoNatureza = "natureza"
)

// chaveNomeSQL é o nome como o motor o compara (itens.RegraDaNatureza e grupos.porNome): sem caixa e sem espaços nas pontas,
// contando como espaço o mesmo que o strings.TrimSpace.
func chaveNomeSQL(expr string) string {
	return `lower(btrim(` + expr + `, E' \t\n\r\f\x0B\u0085\u00A0\u2028\u2029\u3000'))`
}

func regraCitaCondSQL(regra, campo, nome string) string {
	return chaveNomeSQL(regra+"->>'"+campo+"'") + ` = ` + chaveNomeSQL(nome)
}

// regraCitaSQL é verdadeira quando alguma regra fiscal da coluna `col` cita no `campo` o `nome` (expressão SQL).
func regraCitaSQL(col, campo, nome string) string {
	return `EXISTS(SELECT 1 FROM jsonb_array_elements(` + col + `) r WHERE ` + regraCitaCondSQL("r", campo, nome) + `)`
}

// tabelasDeRegras são os três lugares que guardam regras fiscais.
var tabelasDeRegras = []struct{ tabela, coluna string }{
	{"itens", "regras_fiscais"},
	{"grupos_produtos", "regras_fiscais"},
	{"fiscal_regras_ncm", "regras"},
}

// preencherUsoNasRegras conta, para cada natureza, as regras fiscais que a citam, e marca a que tem outra de mesmo nome (sem caixa
// nem espaços): aí as regras continuam valendo pela outra. Uma consulta para todas, porque a lista abre nas telas de nota.
// Produto excluído não conta, e as variações contam como o produto delas (elas copiam as regras do pai).
func preencherUsoNasRegras(ctx context.Context, tx pgx.Tx, naturezas []NaturezaOperacao) error {
	if len(naturezas) == 0 {
		return nil
	}
	ids := make([]uuid.UUID, len(naturezas))
	posicao := make(map[uuid.UUID]int, len(naturezas))
	for i, n := range naturezas {
		ids[i], posicao[n.ID] = n.ID, i
	}
	// x:ok sql: só constantes deste arquivo; os ids vão em $1
	rows, err := tx.Query(ctx, `WITH citadas AS (
		SELECT 'i' onde, coalesce(i.pai_id, i.id) id, r::text regra, `+chaveNomeSQL("r->>'natureza'")+` chave
			FROM itens i CROSS JOIN LATERAL jsonb_array_elements(i.regras_fiscais) r WHERE i.deleted_at IS NULL AND i.regras_fiscais <> '[]'::jsonb
		UNION ALL SELECT 'g', p.id, r::text, `+chaveNomeSQL("r->>'natureza'")+` FROM grupos_produtos p CROSS JOIN LATERAL jsonb_array_elements(p.regras_fiscais) r
		UNION ALL SELECT 'n', m.id, r::text, `+chaveNomeSQL("r->>'natureza'")+` FROM fiscal_regras_ncm m CROSS JOIN LATERAL jsonb_array_elements(m.regras) r)
		SELECT n.id, count(DISTINCT (c.onde, c.id, c.regra)) FILTER (WHERE c.id IS NOT NULL)::int,
			count(DISTINCT c.id) FILTER (WHERE c.onde = 'i')::int,
			count(DISTINCT c.id) FILTER (WHERE c.onde = 'g')::int,
			count(DISTINCT c.id) FILTER (WHERE c.onde = 'n')::int,
			EXISTS(SELECT 1 FROM fiscal_naturezas o WHERE o.id <> n.id AND `+chaveNomeSQL("o.nome")+` = `+chaveNomeSQL("n.nome")+`)
		FROM fiscal_naturezas n LEFT JOIN citadas c ON c.chave = `+chaveNomeSQL("n.nome")+`
		WHERE n.id = ANY($1) GROUP BY n.id`, ids)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id uuid.UUID
		var u NaturezaOperacao
		if err := rows.Scan(&id, &u.EmRegras, &u.EmItens, &u.EmGruposProdutos, &u.EmRegrasNCM, &u.NomeRepetido); err != nil {
			return err
		}
		n := &naturezas[posicao[id]]
		n.EmRegras, n.EmItens, n.EmGruposProdutos, n.EmRegrasNCM, n.NomeRepetido = u.EmRegras, u.EmItens, u.EmGruposProdutos, u.EmRegrasNCM, u.NomeRepetido
	}
	return rows.Err()
}

// ondeCitaNatureza escreve em português onde a natureza é citada: «2 produtos, 1 grupo de produtos e 1 regra por NCM».
func ondeCitaNatureza(n NaturezaOperacao) string {
	var partes []string
	if n.EmItens > 0 {
		partes = append(partes, texto.Plural(n.EmItens, "produto", "produtos"))
	}
	if n.EmGruposProdutos > 0 {
		partes = append(partes, texto.Plural(n.EmGruposProdutos, "grupo de produtos", "grupos de produtos"))
	}
	if n.EmRegrasNCM > 0 {
		partes = append(partes, texto.Plural(n.EmRegrasNCM, "regra por NCM", "regras por NCM"))
	}
	if len(partes) > 1 {
		return strings.Join(partes[:len(partes)-1], ", ") + " e " + partes[len(partes)-1]
	}
	return strings.Join(partes, "")
}

// renomearNaturezaNasRegras leva as regras fiscais do nome antigo para o novo, na mesma transação. As de produto excluído vão
// junto: se ele voltar, não cita um nome que sumiu. Uma regra antiga que já citava o nome novo (e por isso não valia em nenhuma
// natureza) vai para o fim da lista, para não passar na frente da que valia antes.
func renomearNaturezaNasRegras(ctx context.Context, tx pgx.Tx, antigo, novo string) error {
	antes, agora := regraCitaCondSQL("x.v", campoNatureza, "$1"), regraCitaCondSQL("x.v", campoNatureza, "$2")
	for _, t := range tabelasDeRegras {
		cita := regraCitaSQL("a."+t.coluna, campoNatureza, "$1")
		passos := []string{"true"}
		if t.tabela == "itens" { // produto antes das variações: veja itens.PaisPrimeiro
			p := itens.PaisPrimeiro("a.")
			passos = p[:]
		}
		// x:ok sql: tabela, coluna e condições são constantes deste arquivo e de itens.PaisPrimeiro; os nomes vão em $1 e $2
		if _, err := tx.Exec(ctx, `SELECT 1 FROM `+t.tabela+` a WHERE `+cita+` ORDER BY a.id FOR NO KEY UPDATE`, antigo); err != nil {
			return err
		}
		for _, passo := range passos {
			// x:ok sql: idem
			if _, err := tx.Exec(ctx, `UPDATE `+t.tabela+` a SET `+t.coluna+` = (SELECT jsonb_agg(CASE WHEN `+antes+` THEN jsonb_set(x.v, '{natureza}', to_jsonb($2::text)) ELSE x.v END
					ORDER BY coalesce(`+agora+` AND NOT `+antes+`, false), x.n)
					FROM jsonb_array_elements(a.`+t.coluna+`) WITH ORDINALITY x(v, n))
				WHERE `+cita+` AND `+passo, antigo, novo); err != nil {
				return err
			}
		}
	}
	return nil
}

// renomearRegrasDaNatureza decide o que acontece com as regras fiscais quando a natureza `antes` passa a se chamar `novo`, e
// devolve quantas regras acompanharam (a mesma conta que a tela mostra).
func renomearRegrasDaNatureza(ctx context.Context, tx pgx.Tx, antes NaturezaOperacao, novo string) (int, error) {
	if strings.EqualFold(antes.Nome, novo) {
		return 0, nil // só a caixa não desliga regra nenhuma
	}
	uso := []NaturezaOperacao{antes}
	if err := preencherUsoNasRegras(ctx, tx, uso); err != nil {
		return 0, err
	}
	// Com outra natureza de mesmo nome, as regras continuam valendo por ela: não mudam.
	if uso[0].NomeRepetido {
		return 0, nil
	}
	// Levar as regras para o nome de outra natureza mudaria as notas dela. Regra só de produto excluído não impede.
	if uso[0].EmRegras > 0 {
		var ocupado bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM fiscal_naturezas WHERE id <> $1 AND `+chaveNomeSQL("nome")+` = `+chaveNomeSQL("$2")+`)`, antes.ID, novo).Scan(&ocupado); err != nil {
			return 0, err
		}
		if ocupado {
			return 0, apperr.Invalid(map[string]string{"nome": "Já existe outra natureza com este nome (sem distinção de maiúsculas), e as regras fiscais desta passariam a valer também para ela. Use outro nome."})
		}
	}
	return uso[0].EmRegras, renomearNaturezaNasRegras(ctx, tx, antes.Nome, novo)
}
