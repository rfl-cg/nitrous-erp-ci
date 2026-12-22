package iagasto

import (
	"context"
	"fmt"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/perms"
	"time"
)

type UsoPessoalIA struct {
	Dia     int64  `json:"dia_microusd"`
	Mes     int64  `json:"mes_microusd"`
	TetoDia *int64 `json:"teto_dia,omitempty"`
	TetoMes *int64 `json:"teto_mes,omitempty"`
	// De onde vem cada teto (§23.13): «pessoa», «empresa», «loja» ou «grupo <nome>».
	OrigemTetoDia string `json:"origem_teto_dia,omitempty"`
	OrigemTetoMes string `json:"origem_teto_mes,omitempty"`
	// Conversas e propostas do período pedido (de/ate; padrão: do início do mês até hoje).
	// RetencaoDias é a retenção efetiva do histórico da pessoa: a mais curta das camadas do perfil (90 sem perfil ativo).
	RetencaoDias int            `json:"retencao_dias"`
	Conversas    int64          `json:"conversas"`
	Propostas    PropostasMeuIA `json:"propostas"`
}

// PropostasMeuIA conta as propostas da pessoa por desfecho: recusadas são só as que a confirmação barrou porque o perfil de IA mudou (erro «perfil_ia_mudou»); falha interna não conta.
type PropostasMeuIA struct {
	Confirmadas int64 `json:"confirmadas"`
	Canceladas  int64 `json:"canceladas"`
	Recusadas   int64 `json:"recusadas"`
}

// origemTeto diz quem definiu o teto que vale (o menor entre o valor e o teto que corta).
func origemTeto(l acesso.LimiteEfetivo) string {
	f := l.FonteLivre
	if l.Teto != nil && (l.Livre == nil || l.Teto.LessThan(*l.Livre)) {
		f = l.FonteTeto
	}
	switch f.Tipo {
	case "grupo":
		return "grupo " + f.Nome
	case "usuario":
		return "pessoa"
	case "nenhuma", "":
		return ""
	}
	return f.Tipo
}

// mensagemTeto monta a frase do primeiro teto que barrou (§23.13). periodo é «dia» ou «mes».
func mensagemTeto(grupo, periodo string, teto int64) string {
	quando, volta := "hoje", "Volta à meia-noite."
	if periodo == "mes" {
		quando, volta = "neste mês", "Volta no dia 1º do próximo mês."
	}
	if grupo != "" {
		return fmt.Sprintf("O limite de IA do grupo %s acabou %s. %s", grupo, quando, volta)
	}
	if periodo == "mes" {
		quando = "do mês"
	} else {
		quando = "de hoje"
	}
	return fmt.Sprintf("Você chegou ao seu limite de IA %s (US$ %s). %s", quando, FormatarUSD(teto), volta)
}

// bloqueio devolve o período («dia» ou «mes») e o teto que a estimativa estoura; vazio quando cabe.
func (u UsoPessoalIA) bloqueio(est int64) (string, int64) {
	if u.TetoDia != nil && est > *u.TetoDia-u.Dia {
		return "dia", *u.TetoDia
	}
	if u.TetoMes != nil && est > *u.TetoMes-u.Mes {
		return "mes", *u.TetoMes
	}
	return "", 0
}

func tetoIA(l acesso.LimiteEfetivo) *int64 {
	v := l.Livre
	if v == nil || l.Teto != nil && l.Teto.LessThan(*v) {
		v = l.Teto
	}
	if v == nil {
		return nil
	}
	n := v.IntPart()
	return &n
}
func (u UsoPessoalIA) excede(est int64) bool {
	p, _ := u.bloqueio(est)
	return p != ""
}
func usoPerfil(ctx context.Context, tx pgx.Tx, dia string, p authctx.Principal, est int64) (UsoPessoalIA, []uuid.UUID, error) {
	var u UsoPessoalIA
	ids := []uuid.UUID{}
	f := acesso.PerfilIADe(ctx)
	if f != nil {
		ls, err := acesso.ResolverLimitesDaPessoa(ctx, tx, p.TenantID, p.DonoID(), p.LojaID, []string{"ia.gasto_dia", "ia.gasto_mes"}, time.Now())
		if err != nil {
			return u, nil, err
		}
		u.TetoDia = tetoIA(ls["ia.gasto_dia"])
		u.TetoMes = tetoIA(ls["ia.gasto_mes"])
		u.OrigemTetoDia, u.OrigemTetoMes = origemTeto(ls["ia.gasto_dia"]), origemTeto(ls["ia.gasto_mes"])
		if est > 0 {
			if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('ia_gasto:' || app_tenant()::text || ':' || $1::text, 0))`, dia[:7]); err != nil {
				return u, nil, err
			}
		}
	}
	soma := func(g *uuid.UUID, v *UsoPessoalIA) error {
		return tx.QueryRow(ctx, `SELECT coalesce(sum(custo_microusd) FILTER(WHERE dia=$1::date),0)::bigint,coalesce(sum(custo_microusd),0)::bigint FROM ia_gastos WHERE dia>=date_trunc('month',$1::date)::date AND dia<(date_trunc('month',$1::date)+interval '1 month')::date AND (estado='liquidado' OR created_at>now()-make_interval(secs=>$2)) AND CASE WHEN $3::uuid IS NULL THEN usuario_id=$4 ELSE grupos @> ARRAY[$3::uuid] END`, dia, validadeReserva.Seconds(), g, p.DonoID()).Scan(&v.Dia, &v.Mes)
	}
	if f != nil && est > 0 {
		for _, g := range f.Grupos {
			ids = append(ids, g.ID)
			v := UsoPessoalIA{TetoDia: g.Dia, TetoMes: g.Mes}
			if err := soma(&g.ID, &v); err != nil {
				return u, nil, err
			}
			if per, teto := v.bloqueio(est); per != "" {
				var nome string
				if err := tx.QueryRow(ctx, `SELECT nome FROM grupos_acesso WHERE id=$1`, g.ID).Scan(&nome); err != nil {
					return u, nil, err
				}
				return u, nil, apperr.ConflictCode("teto_ia_grupo", mensagemTeto(nome, per, teto))
			}
		}
	}
	if err := soma(nil, &u); err != nil {
		return u, nil, err
	}
	if per, teto := u.bloqueio(est); est > 0 && per != "" {
		return u, nil, apperr.ConflictCode("teto_ia_pessoa", mensagemTeto("", per, teto))
	}
	return u, ids, nil
}
func (l *Ledger) MeuUso(ctx context.Context, de, ate string) (UsoPessoalIA, error) {
	var u UsoPessoalIA
	for _, d := range []string{de, ate} {
		if d != "" {
			if _, ok := br.DataISO(d); !ok {
				return u, apperr.InvalidMsg("Use datas no formato AAAA-MM-DD.")
			}
		}
	}
	if ate != "" && de > ate {
		return u, apperr.InvalidMsg("O início deve vir antes do fim.")
	}
	err := l.db.Tx(ctx, func(tx pgx.Tx) error {
		var dia string
		if err := tx.QueryRow(ctx, `SELECT `+sqlDia+`::text`).Scan(&dia); err != nil {
			return err
		}
		var err error
		pr := authctx.Atual(ctx)
		if u, _, err = usoPerfil(ctx, tx, dia, pr, 0); err != nil {
			return err
		}
		u.RetencaoDias = acesso.RetencaoPadraoDias
		if f := acesso.PerfilIADe(ctx); f != nil {
			u.RetencaoDias = f.Dias
		}
		ini, fim := "coalesce(nullif($2,'')::date,date_trunc('month',"+sqlDia+")::date)", "coalesce(nullif($3,'')::date,"+sqlDia+")"
		if err = tx.QueryRow(ctx, `SELECT count(*) FROM ia_conversas WHERE usuario_id=$1 AND (created_at AT TIME ZONE '`+fusoDia+`')::date BETWEEN `+ini+` AND `+fim, pr.DonoID(), de, ate).Scan(&u.Conversas); err != nil {
			return err
		}
		return tx.QueryRow(ctx, `SELECT count(*) FILTER(WHERE estado='confirmada'),count(*) FILTER(WHERE estado='cancelada'),count(*) FILTER(WHERE estado='falhou' AND erro='perfil_ia_mudou') FROM ia_acoes
			WHERE usuario_id=$1 AND (created_at AT TIME ZONE '`+fusoDia+`')::date BETWEEN `+ini+` AND `+fim, pr.DonoID(), de, ate).Scan(&u.Propostas.Confirmadas, &u.Propostas.Canceladas, &u.Propostas.Recusadas)
	})
	return u, err
}

type UsoGrupoIA struct {
	Rotulo   string `json:"rotulo" doc:"Origem, canal, nome do grupo ou da pessoa"`
	Chamadas int64  `json:"chamadas"`
	Custo    int64  `json:"custo_microusd"`
	Tokens   int64  `json:"tokens"`
}
type RelatorioUsoIA struct {
	Itens []UsoGrupoIA `json:"itens"`
	Total int64        `json:"total_microusd"`
}

func (l *Ledger) Relatorio(ctx context.Context, de, ate, agrupar string) (RelatorioUsoIA, error) {
	out := RelatorioUsoIA{Itens: []UsoGrupoIA{}}
	if err := perms.Require(ctx, "ia.ver|config.ia"); err != nil {
		return out, err
	}
	for _, d := range []string{de, ate} {
		if d != "" {
			if _, ok := br.DataISO(d); !ok {
				return out, apperr.InvalidMsg("Use datas no formato AAAA-MM-DD.")
			}
		}
	}
	if ate != "" && de > ate {
		return out, apperr.InvalidMsg("O início deve vir antes do fim.")
	}
	chave := map[string]string{"": "origem", "origem": "origem", "pessoa": "coalesce(u.nome,'Sistema')", "canal": "canal", "grupo": "coalesce(ga.nome,'Sem grupo')"}[agrupar]
	if chave == "" {
		return out, apperr.InvalidMsg("Agrupamento de IA inválido.")
	}
	join := ""
	switch agrupar {
	case "grupo":
		join = " LEFT JOIN LATERAL unnest(grupos) AS g ON true LEFT JOIN grupos_acesso ga ON ga.id=g "
	case "pessoa":
		join = " LEFT JOIN users u ON u.id=usuario_id "
	}
	err := l.db.Tx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `WITH gastos AS (SELECT *,sum(custo_microusd) OVER () AS total FROM ia_gastos WHERE estado='liquidado' AND dia BETWEEN coalesce(nullif($1,'')::date,date_trunc('month',`+sqlDia+`)::date) AND coalesce(nullif($2,'')::date,`+sqlDia+`))
 SELECT `+chave+`,count(*),sum(custo_microusd)::bigint,sum(tokens_entrada::bigint+tokens_saida)::bigint,max(total)::bigint FROM gastos `+join+` GROUP BY 1 ORDER BY 1`, de, ate)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var r UsoGrupoIA
			if err := rows.Scan(&r.Rotulo, &r.Chamadas, &r.Custo, &r.Tokens, &out.Total); err != nil {
				return err
			}
			out.Itens = append(out.Itens, r)
		}
		return rows.Err()
	})
	return out, err
}
