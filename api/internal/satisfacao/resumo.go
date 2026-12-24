package satisfacao

import (
	"context"
	"fmt"
	"math"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/perms"
)

// AmostraMinima: abaixo disto o NPS balança com uma única resposta (1 detrator = -100); o relatório e o Painel avisam.
const AmostraMinima = 10

// Filtro recorta os resultados. O período vale para a data da resposta (Brasília); as enviadas contam pela data do envio.
type Filtro struct {
	De, Ate      string      // AAAA-MM-DD; vazio = sem limite
	Lojas        []uuid.UUID // só estas lojas, quando FiltrarLojas
	FiltrarLojas bool
	Vendedor     string // id do funcionário; vazio = todos
}

// TotaisSatisfacao é o resultado de um recorte: o NPS é %promotores (9 e 10) menos %detratores (0 a 6); 7 e 8 são neutros.
type TotaisSatisfacao struct {
	Enviadas     int    `json:"enviadas" doc:"Pesquisas enviadas no período"`
	Respostas    int    `json:"respostas"`
	Promotores   int    `json:"promotores" doc:"Notas 9 e 10"`
	Neutros      int    `json:"neutros" doc:"Notas 7 e 8"`
	Detratores   int    `json:"detratores" doc:"Notas 0 a 6"`
	Media        string `json:"media" doc:"Nota média (0 a 10), uma casa. Vazio sem respostas"`
	NPS          string `json:"nps" doc:"-100 a 100, inteiro. Vazio sem respostas"`
	TaxaResposta string `json:"taxa_resposta" doc:"Respostas ÷ enviadas, em %. Vazio sem envios"`
}

// GrupoSatisfacao é um recorte por mês, loja ou vendedor.
type GrupoSatisfacao struct {
	Rotulo string `json:"rotulo"`
	TotaisSatisfacao
}

const periodo = `(%s AT TIME ZONE 'America/Sao_Paulo')::date BETWEEN coalesce(nullif($1, '')::date, '-infinity') AND coalesce(nullif($2, '')::date, 'infinity')`

func (f Filtro) onde() (string, []any) {
	c := db.NovasCondicoes("p.estado IN ('enviada', 'respondida')").ComArgs(f.De, f.Ate) // $1 e $2 são o período (const periodo)
	if f.FiltrarLojas {
		c.Add("p.loja_id = ANY(?::uuid[])", f.Lojas)
	}
	if f.Vendedor != "" {
		c.Add("p.vendedor_id = ?::uuid", f.Vendedor)
	}
	return strings.Join(c.Onde, " AND "), c.Args
}

const colunasTotais = `count(*) FILTER (WHERE ` + "%[1]s" + `)::int AS enviadas,
	count(*) FILTER (WHERE ` + "%[2]s" + `)::int AS respostas,
	count(*) FILTER (WHERE ` + "%[2]s" + ` AND p.nota >= 9)::int AS promotores,
	count(*) FILTER (WHERE ` + "%[2]s" + ` AND p.nota BETWEEN 7 AND 8)::int AS neutros,
	count(*) FILTER (WHERE ` + "%[2]s" + ` AND p.nota <= 6)::int AS detratores,
	coalesce(sum(p.nota) FILTER (WHERE ` + "%[2]s" + `), 0)::int AS soma`

// colunasTotaisSQL: enviada = enviada ou respondida com enviada_em no período; resposta = respondida com respondida_em no período.
func colunasTotaisSQL() string {
	env := fmt.Sprintf(periodo, "p.enviada_em")
	resp := "p.estado = 'respondida' AND " + fmt.Sprintf(periodo, "p.respondida_em")
	return fmt.Sprintf(colunasTotais, "p.enviada_em IS NOT NULL AND "+env, resp)
}

type bruto struct{ enviadas, respostas, prom, neutros, detr, soma int }

func (b *bruto) campos() []any {
	return []any{&b.enviadas, &b.respostas, &b.prom, &b.neutros, &b.detr, &b.soma}
}

func (b bruto) totais() TotaisSatisfacao {
	t := TotaisSatisfacao{Enviadas: b.enviadas, Respostas: b.respostas, Promotores: b.prom, Neutros: b.neutros, Detratores: b.detr}
	if b.respostas > 0 {
		n := float64(b.respostas)
		t.Media = br.Virgula(fmt.Sprintf("%.1f", float64(b.soma)/n))
		t.NPS = fmt.Sprint(int(math.Round(float64(b.prom-b.detr) / n * 100)))
	}
	if b.enviadas > 0 {
		t.TaxaResposta = fmt.Sprintf("%d", min(100, int(math.Round(float64(b.respostas)/float64(b.enviadas)*100))))
	}
	return t
}

// Resumo calcula os totais do recorte. Rode numa transação da empresa (RLS).
func Resumo(ctx context.Context, tx pgx.Tx, f Filtro) (TotaisSatisfacao, error) {
	onde, args := f.onde()
	var b bruto
	err := tx.QueryRow(ctx, `SELECT `+colunasTotaisSQL()+` FROM pesquisas_satisfacao p WHERE `+onde, args...).Scan(b.campos()...)
	return b.totais(), err
}

// Agrupar divide o recorte por «mes» (AAAA-MM), «loja» ou «vendedor». Só entram grupos com resposta.
func Agrupar(ctx context.Context, tx pgx.Tx, f Filtro, por string) ([]GrupoSatisfacao, error) {
	var chave, juncao, ordem string
	switch por {
	case "mes":
		chave, ordem = `to_char(p.respondida_em AT TIME ZONE 'America/Sao_Paulo', 'YYYY-MM')`, "1 DESC"
	case "loja":
		chave, juncao, ordem = `l.nome`, ` JOIN lojas l ON l.id = p.loja_id`, "respostas DESC, 1"
	case "vendedor":
		chave, juncao, ordem = `coalesce(fu.nome, 'Sem vendedor')`, ` LEFT JOIN funcionarios fu ON fu.id = p.vendedor_id`, "respostas DESC, 1"
	default:
		return nil, fmt.Errorf("satisfacao: agrupamento %q desconhecido", por)
	}
	onde, args := f.onde()
	// x:ok sql: chave, juncao e ordem saem do switch acima (lista fechada); os valores do filtro vão por parâmetro
	rows, err := tx.Query(ctx, `SELECT `+chave+` AS rotulo, `+colunasTotaisSQL()+` FROM pesquisas_satisfacao p`+juncao+
		` WHERE `+onde+` GROUP BY 1 HAVING count(*) FILTER (WHERE p.estado = 'respondida' AND `+fmt.Sprintf(periodo, "p.respondida_em")+`) > 0 ORDER BY `+ordem, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []GrupoSatisfacao{}
	for rows.Next() {
		var g GrupoSatisfacao
		var b bruto
		if err := rows.Scan(append([]any{&g.Rotulo}, b.campos()...)...); err != nil {
			return nil, err
		}
		g.TotaisSatisfacao = b.totais()
		out = append(out, g)
	}
	return out, rows.Err()
}

// ResultadoSatisfacao é o resumo por período, com as quebras por loja e por vendedor (o mesmo número do relatório e do Painel).
type ResultadoSatisfacao struct {
	De          string            `json:"de"`
	Ate         string            `json:"ate"`
	Totais      TotaisSatisfacao  `json:"totais"`
	PorMes      []GrupoSatisfacao `json:"por_mes"`
	PorLoja     []GrupoSatisfacao `json:"por_loja"`
	PorVendedor []GrupoSatisfacao `json:"por_vendedor"`
}

// PermVer: quem vê o resultado (as mesmas permissões, todas exigidas, do relatório de vendas).
var PermVer = []string{"relatorios.vendas.ver", "vendas.vendas.ver"}

// Resultado devolve o resumo do período (padrão: o mês atual), limitado às lojas do usuário.
func (s *Service) Resultado(ctx context.Context, de, ate string) (ResultadoSatisfacao, error) {
	for _, p := range PermVer { // todas são exigidas, como no relatório
		if err := perms.Require(ctx, p); err != nil {
			return ResultadoSatisfacao{}, err
		}
	}
	hoje := br.Hoje()
	if de == "" && ate == "" {
		de, ate = hoje[:8]+"01", hoje
	}
	out := ResultadoSatisfacao{De: de, Ate: ate}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		lojas, restrito, err := perms.Restrito(ctx, tx)
		if err != nil {
			return err
		}
		vend, err := EscopoVendedor(ctx, tx)
		if err != nil {
			return err
		}
		f := Filtro{De: de, Ate: ate, Lojas: lojas, FiltrarLojas: restrito, Vendedor: vend}
		if out.Totais, err = Resumo(ctx, tx, f); err != nil {
			return err
		}
		if out.PorMes, err = Agrupar(ctx, tx, f, "mes"); err != nil {
			return err
		}
		if out.PorLoja, err = Agrupar(ctx, tx, f, "loja"); err != nil {
			return err
		}
		out.PorVendedor, err = Agrupar(ctx, tx, f, "vendedor")
		return err
	})
	return out, err
}
