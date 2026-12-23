package relatorios

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/rotuloslog"
)

func logsSistema() *Def {
	return &Def{Perms: []string{"relatorios.logs.ver"}, AceitaLoja: true, PeriodoMes: true, Run: rodarLogs,
		Info: RelatorioInfo{ID: "logs", Grupo: GrupoLogs, Titulo: "Logs do sistema", Descricao: "Atividades dos últimos seis meses, com usuário, loja e IP. Registros anteriores à captura não possuem IP e loja.", OrdemPadrao: "data", OrdemDesc: true, AbreGerado: true,
			Filtros: filtrosDe([]filtroDef{{"de", "Período de", TipoData, nil}, {"ate", "Período até", TipoData, nil}, {"usuario_id", "Usuário", TipoEscolha, nil}, {"descricao", "Descrição", TipoTexto, nil}, {"acao", "Ação", TipoTexto, nil}}),
			Colunas: colunasDe([]colunaDef{{"loja", "Loja", TipoTexto, "loja", true, false}, {"usuario", "Usuário", TipoTexto, "usuario", true, false}, {"descricao", "Descrição", TipoTexto, "descricao", true, false}, {"modulo", "Módulo", TipoTexto, "modulo", true, false}, {"acao", "Ação", TipoTexto, "acao", true, false}, {"ip", "IP", TipoTexto, "ip", true, false}, {"data", "Data/Hora", TipoTexto, "instante", true, false}, {colunaChaveModulo, "Chave do módulo", TipoTexto, colunaChaveModulo, false, false}, {colunaChaveAcao, "Chave da ação", TipoTexto, colunaChaveAcao, false, false}})}}
}

// As chaves gravadas (entidade e ação) para quem processa o arquivo ou o MCP (LOGS-01): escondidas na tela, sempre no fim do arquivo.
const (
	colunaChaveModulo = "chave_modulo"
	colunaChaveAcao   = "chave_acao"
)

// comChavesDoLog acrescenta as chaves a «Logs do sistema» quando o pedido é um arquivo ou não escolheu colunas (MCP e API).
func comChavesDoLog(d *Def, cols []RelatorioColuna) []RelatorioColuna {
	for _, id := range []string{colunaChaveModulo, colunaChaveAcao} {
		if slices.ContainsFunc(cols, func(c RelatorioColuna) bool { return c.ID == id }) {
			continue
		}
		for _, c := range d.Info.Colunas {
			if c.ID == id {
				cols = append(cols, c)
			}
		}
	}
	return cols
}

// O texto da linha, em português (rotuloslog) e com as chaves gravadas, que o filtro «Descrição» também acha. Na exportação leva a
// identificação gravada na marca d'água do arquivo (PERM-18b), para achar quem o tirou a partir do papel.
func expressoesDoLog(entidades, acoes string) (modulo, acao, descricao, chaves string) {
	modulo = `coalesce(` + entidades + `::jsonb ->> a.entidade, a.entidade)`
	acao = `coalesce(` + acoes + `::jsonb ->> (a.entidade || ':' || a.acao), ` + acoes + `::jsonb ->> a.acao, a.acao)`
	sufixo := ` || CASE WHEN a.entidade = 'exportacao' THEN ' · ' || a.entidade_id::text ELSE '' END)`
	return modulo, acao, `(` + modulo + ` || ' · ' || ` + acao + sufixo, `(a.entidade || ' · ' || a.acao` + sufixo
}

func rodarLogs(ctx context.Context, tx pgx.Tx, c Consulta) (Saida, error) {
	var out Saida
	b := &db.Condicoes{}
	ent, aco := rotuloslog.JSON()
	modulo, acao, descricao, chaves := expressoesDoLog(b.Param(ent), b.Param(aco))
	// Limite obrigatório também para exportações; não altera a trilha histórica das fichas.
	b.Raw("a.created_at >= now() - interval '6 months'")
	if c.LojasFiltrar {
		b.Add("a.loja_id = ANY(?::uuid[])", c.Lojas)
	}
	if v := c.F["de"]; v != "" {
		b.Add("a.created_at >= (?::date::timestamp AT TIME ZONE 'America/Sao_Paulo')", v)
	}
	if v := c.F["ate"]; v != "" {
		b.Add("a.created_at < ((?::date+1)::timestamp AT TIME ZONE 'America/Sao_Paulo')", v)
	}
	if v := c.F["usuario_id"]; v != "" {
		if err := confereTexto(ctx, tx, v, "usuario_id"); err != nil {
			return out, err
		}
		b.Add("a.ator_id=?::uuid AND a.ator_tipo='usuario'", v)
	}
	// aceitam o nome em português e a chave gravada (quem já filtra por chave continua achando)
	if v := c.F["acao"]; v != "" {
		b.AddArgs("(a.acao = ?1 OR "+acao+" = ?1)", v)
	}
	if v := c.F["descricao"]; v != "" {
		b.AddArgs("("+descricao+" ILIKE ?1 OR "+chaves+" ILIKE ?1)", db.Contem(v))
	}
	// Nunca seleciona dados: pode conter detalhes que não pertencem ao relatório geral.
	base := ` WITH w AS (SELECT a.id,a.created_at instante,coalesce(l.nome,'') loja,coalesce(a.ator_nome,'') usuario,
 ` + descricao + ` descricao,` + modulo + ` modulo,` + acao + ` acao,a.entidade ` + colunaChaveModulo + `,a.acao ` + colunaChaveAcao + `,a.ip,
 to_char(a.created_at AT TIME ZONE 'America/Sao_Paulo','DD/MM/YYYY HH24:MI:SS') data
 FROM audit_log a LEFT JOIN lojas l ON l.id=a.loja_id WHERE ` + strings.Join(b.Onde, " AND ") + `) `
	if err := tx.QueryRow(ctx, base+"SELECT count(*) FROM w", b.Args...).Scan(&out.Total); err != nil {
		return out, err
	}
	if c.Exportar && out.Total > c.Limite {
		return out, nil
	}
	var err error
	// x:ok sql: c.OrdemSQL é a coluna declarada no Def do relatório (relatorios.ordemSQL recusa outra), direção só ASC/DESC e janela por inteiros
	out.Linhas, err = jsonLinhas(ctx, tx, base+fmt.Sprintf("SELECT row_to_json(w) FROM w ORDER BY %s %s,id%s", c.OrdemSQL, c.Direcao(), c.SQLJanela()), b.Args)
	return out, err
}
