package concorrentes

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/anexo"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/busca"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/perms"
)

// precoNosso é o nosso preço de venda do item: o da tabela padrão, ou o preço base do cadastro, em centavos.
const precoNosso = `COALESCE(NULLIF((SELECT round(ip.valor * 100)::bigint FROM item_precos ip JOIN tabelas_preco tp ON tp.id = ip.tabela_id AND tp.padrao AND tp.ativo
	WHERE ip.item_id = i.id LIMIT 1), 0), NULLIF(round(COALESCE(i.valor_venda, 0) * 100)::bigint, 0))`

// MonitorPrecoConcorrente é o último preço de um concorrente para um item.
type MonitorPrecoConcorrente struct {
	EmpresaID     uuid.UUID `json:"empresa_id"`
	Empresa       string    `json:"empresa"`
	Produto       string    `json:"produto" doc:"Como o concorrente chama o produto"`
	PrecoCentavos int64     `json:"preco_centavos" doc:"Por unidade comparável (preço do combo dividido pela quantidade)"`
	Qtd           int       `json:"qtd"`
	Unidade       string    `json:"unidade"`
	ObservadoEm   string    `json:"observado_em" doc:"AAAA-MM-DD: início da validade do encarte ou o dia do lançamento"`
	ValidoAte     string    `json:"valido_ate,omitempty"`
	Vencido       bool      `json:"vencido" doc:"O encarte já venceu (o preço continua no histórico)"`
	Origem        string    `json:"origem" enum:"ia,manual"`
}

type MonitorHistoricoPreco struct {
	EmpresaID     uuid.UUID `json:"empresa_id"`
	Empresa       string    `json:"empresa"`
	PrecoCentavos int64     `json:"preco_centavos"`
	ObservadoEm   string    `json:"observado_em"`
}

// MonitorRanking é a visão de um item: o nosso preço, o último preço de cada concorrente e o top-3 (os três mais baratos).
type MonitorRanking struct {
	ItemID        uuid.UUID                 `json:"item_id"`
	Item          string                    `json:"item"`
	FotoID        *uuid.UUID                `json:"foto_id,omitempty" doc:"Foto principal do produto"`
	NossoCentavos *int64                    `json:"nosso_preco_centavos,omitempty"`
	CustoCentavos *int64                    `json:"custo_centavos,omitempty" doc:"Só com a permissão de ver custos"`
	MargemBP      *int                      `json:"margem_bp,omitempty" doc:"Margem em pontos-base (1% = 100); só com a permissão de ver custos"`
	DiferencaBP   *int                      `json:"diferenca_bp,omitempty" doc:"Nosso preço contra o menor lá fora, em pontos-base: positivo = estamos mais caros"`
	Top3          []MonitorPrecoConcorrente `json:"top3"`
	Ultimos       []MonitorPrecoConcorrente `json:"ultimos" doc:"O último preço de cada concorrente, do mais barato ao mais caro"`
	Historico     []MonitorHistoricoPreco   `json:"historico" doc:"Os últimos 12 preços gravados, do mais novo ao mais antigo"`
}

func diferenciaBP(nosso, fora int64) int { return int((nosso - fora) * 10000 / fora) }

// encarteVencido diz se a validade do encarte já passou em agora. O dia informado ainda vale (ROB-148). Compara dia com dia: a coluna
// date chega à meia-noite em UTC, o mesmo formato do dia de Brasília de br.DiaEmBrasilia.
func encarteVencido(validoAte *time.Time, agora time.Time) bool {
	return validoAte != nil && br.DiaCivil(*validoAte).Before(br.DiaEmBrasilia(agora))
}

const colunasUltimo = `pr.empresa_id, e.nome, p.nome, pr.preco_centavos, pr.qtd, pr.unidade, pr.observado_em, pr.valido_ate, pr.origem`

func varrerUltimos(rows pgx.Rows) ([]MonitorPrecoConcorrente, error) {
	defer rows.Close()
	out := []MonitorPrecoConcorrente{}
	agora := time.Now()
	for rows.Next() {
		var x MonitorPrecoConcorrente
		var obs time.Time
		var ate *time.Time
		if err := rows.Scan(&x.EmpresaID, &x.Empresa, &x.Produto, &x.PrecoCentavos, &x.Qtd, &x.Unidade, &obs, &ate, &x.Origem); err != nil {
			return nil, err
		}
		x.ObservadoEm, x.ValidoAte = obs.Format(time.DateOnly), dataTexto(ate)
		x.Vencido = encarteVencido(ate, agora)
		out = append(out, x)
	}
	return out, rows.Err()
}

func (s *Service) Ranking(ctx context.Context, itemID uuid.UUID) (MonitorRanking, error) {
	if err := perms.Require(ctx, PermVer); err != nil {
		return MonitorRanking{}, err
	}
	r := MonitorRanking{ItemID: itemID, Top3: []MonitorPrecoConcorrente{}, Ultimos: []MonitorPrecoConcorrente{}, Historico: []MonitorHistoricoPreco{}}
	custos := perms.PodeVerCustos(ctx)
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var nosso, custo *int64
		err := tx.QueryRow(ctx, `SELECT i.nome, `+anexo.FotoItem("i.id", "i.pai_id")+`, `+precoNosso+`, NULLIF(round((i.custo + i.despesas_acessorias + i.outras_despesas) * 100)::bigint, 0)
			FROM itens i WHERE i.id = $1 AND i.deleted_at IS NULL`, itemID).Scan(&r.Item, &r.FotoID, &nosso, &custo)
		if err == pgx.ErrNoRows {
			return apperr.NotFound("Item")
		}
		if err != nil {
			return err
		}
		r.NossoCentavos = nosso
		if custos && custo != nil {
			r.CustoCentavos = custo
			if nosso != nil {
				m := int((*nosso - *custo) * 10000 / *nosso)
				r.MargemBP = &m
			}
		}
		rows, err := tx.Query(ctx, `SELECT `+colunasUltimo+` FROM (
				SELECT DISTINCT ON (x.empresa_id) x.* FROM monitor_precos x JOIN monitor_produtos px ON px.id = x.produto_id
				WHERE px.item_id = $1 AND x.comparavel ORDER BY x.empresa_id, x.observado_em DESC, x.created_at DESC) pr
			JOIN monitor_empresas e ON e.id = pr.empresa_id AND e.ativo JOIN monitor_produtos p ON p.id = pr.produto_id
			ORDER BY pr.preco_centavos, pr.observado_em DESC, e.nome`, itemID)
		if err != nil {
			return err
		}
		if r.Ultimos, err = varrerUltimos(rows); err != nil {
			return err
		}
		r.Top3 = r.Ultimos[:min(3, len(r.Ultimos))]
		if nosso != nil && len(r.Ultimos) > 0 && r.Ultimos[0].PrecoCentavos > 0 {
			d := diferenciaBP(*nosso, r.Ultimos[0].PrecoCentavos)
			r.DiferencaBP = &d
		}
		hist, err := tx.Query(ctx, `SELECT pr.empresa_id, e.nome, pr.preco_centavos, pr.observado_em FROM monitor_precos pr
			JOIN monitor_produtos p ON p.id = pr.produto_id JOIN monitor_empresas e ON e.id = pr.empresa_id
			WHERE p.item_id = $1 AND pr.comparavel ORDER BY pr.observado_em DESC, pr.created_at DESC LIMIT 12`, itemID)
		if err != nil {
			return err
		}
		defer hist.Close()
		for hist.Next() {
			var h MonitorHistoricoPreco
			var d time.Time
			if err := hist.Scan(&h.EmpresaID, &h.Empresa, &h.PrecoCentavos, &d); err != nil {
				return err
			}
			h.ObservadoEm = d.Format(time.DateOnly)
			r.Historico = append(r.Historico, h)
		}
		return hist.Err()
	})
	return r, err
}

// MonitorItemComparado é uma linha da tela do gestor: o nosso preço contra o menor lá fora.
type MonitorItemComparado struct {
	ItemID        uuid.UUID  `json:"item_id"`
	Item          string     `json:"item"`
	FotoID        *uuid.UUID `json:"foto_id,omitempty" doc:"Foto principal do produto"`
	NossoCentavos *int64     `json:"nosso_preco_centavos,omitempty"`
	MenorCentavos int64      `json:"menor_centavos"`
	Onde          string     `json:"onde" doc:"Concorrente com o menor preço"`
	Quando        string     `json:"quando" doc:"AAAA-MM-DD"`
	Vencido       bool       `json:"vencido"`
	Concorrentes  int        `json:"concorrentes" doc:"Quantos concorrentes têm preço deste item"`
	DiferencaBP   *int       `json:"diferenca_bp,omitempty"`
}

type MonitorComparadosPagina struct {
	Items    []MonitorItemComparado `json:"items"`
	Total    int                    `json:"total"`
	Page     int                    `json:"page"`
	PerPage  int                    `json:"per_page"`
	Empresas int                    `json:"empresas" doc:"Concorrentes ativos"`
	Precos   int                    `json:"precos_mes" doc:"Preços gravados neste mês"`
}

type FiltroComparados struct {
	Busca         string
	MaisCaros     bool
	Page, PerPage int
}

// Comparados lista os itens que têm preço de concorrente, com o menor preço lá fora.
func (s *Service) Comparados(ctx context.Context, f FiltroComparados) (MonitorComparadosPagina, error) {
	if err := perms.Require(ctx, PermVer); err != nil {
		return MonitorComparadosPagina{}, err
	}
	jan := db.NovaJanela(f.Page, f.PerPage, 25, 200)
	f.Page, f.PerPage = jan.Page, jan.Per
	out := MonitorComparadosPagina{Items: []MonitorItemComparado{}, Page: f.Page, PerPage: f.PerPage}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		cd := db.NovasCondicoes()
		onde := ``
		if termos := busca.Termos(f.Busca); len(termos) > 0 {
			parecidos, err := busca.Sonda(ctx, tx, "itens", "busca", termos)
			if err != nil {
				return err
			}
			var som busca.Outra
			if busca.TemSom(termos) {
				som = busca.SomDoItem("i.id")
			}
			var cond string
			cond, cd.Args = busca.TodasCom("i.busca", termos, parecidos && !busca.ComNumero(termos...), false, som, cd.Args)
			onde += ` AND ` + cond
		}
		if f.MaisCaros {
			onde += ` AND m.nosso IS NOT NULL AND m.nosso > m.preco_centavos`
		}
		base := `WITH ult AS (
				SELECT DISTINCT ON (p.item_id, pr.empresa_id) p.item_id, pr.empresa_id, e.nome AS empresa, pr.preco_centavos, pr.observado_em, pr.valido_ate
				FROM monitor_precos pr JOIN monitor_produtos p ON p.id = pr.produto_id JOIN monitor_empresas e ON e.id = pr.empresa_id AND e.ativo
				WHERE p.item_id IS NOT NULL AND pr.comparavel ORDER BY p.item_id, pr.empresa_id, pr.observado_em DESC, pr.created_at DESC),
			menor AS (SELECT DISTINCT ON (item_id) item_id, empresa, preco_centavos, observado_em, valido_ate, count(*) OVER (PARTITION BY item_id) AS n
				FROM ult ORDER BY item_id, preco_centavos, observado_em DESC),
			m AS (SELECT menor.*, i.id AS iid, i.nome, i.busca, ` + precoNosso + ` AS nosso FROM menor JOIN itens i ON i.id = menor.item_id AND i.deleted_at IS NULL)
			SELECT m.iid, m.nome, m.nosso, m.preco_centavos, m.empresa, m.observado_em, m.valido_ate, m.n FROM m JOIN itens i ON i.id = m.iid WHERE true` + onde
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM (`+base+`) t`, cd.Args...).Scan(&out.Total); err != nil {
			return err
		}
		limite, argsJ := jan.SQLParam(cd.Proximo())
		rows, err := tx.Query(ctx, base+` ORDER BY CASE WHEN m.nosso IS NULL THEN 0 ELSE (m.nosso - m.preco_centavos)::numeric / m.preco_centavos END DESC, m.nome`+limite, append(cd.Args, argsJ...)...)
		if err != nil {
			return err
		}
		defer rows.Close()
		d := hoje()
		for rows.Next() {
			var x MonitorItemComparado
			var q time.Time
			var ate *time.Time
			if err := rows.Scan(&x.ItemID, &x.Item, &x.NossoCentavos, &x.MenorCentavos, &x.Onde, &q, &ate, &x.Concorrentes); err != nil {
				return err
			}
			x.Quando, x.Vencido = q.Format(time.DateOnly), encarteVencido(ate, time.Now())
			if x.NossoCentavos != nil {
				v := diferenciaBP(*x.NossoCentavos, x.MenorCentavos)
				x.DiferencaBP = &v
			}
			out.Items = append(out.Items, x)
		}
		if err := rows.Err(); err != nil {
			return err
		}
		rows.Close()
		if err := anexo.PreencherFotos(ctx, tx, out.Items, func(x *MonitorItemComparado) (uuid.UUID, **uuid.UUID) { return x.ItemID, &x.FotoID }); err != nil {
			return err
		}
		mes := br.InicioMesEm(d, br.Fuso)
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM monitor_empresas WHERE ativo`).Scan(&out.Empresas); err != nil {
			return err
		}
		return tx.QueryRow(ctx, `SELECT count(*) FROM monitor_precos WHERE created_at >= $1`, mes).Scan(&out.Precos)
	})
	return out, err
}

// MonitorProduto é um produto visto num concorrente, com o último preço.
type MonitorProduto struct {
	ID            uuid.UUID  `json:"id"`
	EmpresaID     uuid.UUID  `json:"empresa_id"`
	Empresa       string     `json:"empresa"`
	Nome          string     `json:"nome"`
	ItemID        *uuid.UUID `json:"item_id,omitempty"`
	ItemNome      string     `json:"item_nome,omitempty"`
	PrecoCentavos int64      `json:"preco_centavos"`
	ObservadoEm   string     `json:"observado_em"`
}

type MonitorSemLigacaoPagina struct {
	Items   []MonitorProduto `json:"items"`
	Total   int              `json:"total"`
	Page    int              `json:"page"`
	PerPage int              `json:"per_page"`
}

// SemLigacao lista os produtos de concorrentes que ainda não foram ligados a um item do cadastro (com o último preço).
func (s *Service) SemLigacao(ctx context.Context, texto string, page, perPage int) (MonitorSemLigacaoPagina, error) {
	var out MonitorSemLigacaoPagina
	if err := perms.Require(ctx, PermVer); err != nil {
		return out, err
	}
	jan := db.NovaJanela(page, perPage, 25, 200)
	page, perPage = jan.Page, jan.Per
	out.Items, out.Page, out.PerPage = []MonitorProduto{}, page, perPage
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		args := []any{}
		onde := ``
		if termos := busca.Termos(texto); len(termos) > 0 {
			parecidos, err := busca.Sonda(ctx, tx, "monitor_produtos", "nome_norm", termos)
			if err != nil {
				return err
			}
			var cond string
			cond, args = busca.Todas("p.nome_norm", termos, parecidos && !busca.ComNumero(termos...), false, args)
			onde = ` AND ` + cond
		}
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM monitor_produtos p JOIN monitor_empresas e ON e.id = p.empresa_id AND e.ativo WHERE p.item_id IS NULL`+onde, args...).Scan(&out.Total); err != nil {
			return err
		}
		limite, argsJ := jan.SQLParam(len(args) + 1)
		rows, err := tx.Query(ctx, `SELECT p.id, p.empresa_id, e.nome, p.nome, u.preco_centavos, u.observado_em
			FROM monitor_produtos p JOIN monitor_empresas e ON e.id = p.empresa_id AND e.ativo
			JOIN LATERAL (SELECT preco_centavos, observado_em FROM monitor_precos x WHERE x.produto_id = p.id ORDER BY observado_em DESC, created_at DESC LIMIT 1) u ON true
			WHERE p.item_id IS NULL`+onde+` ORDER BY u.observado_em DESC, p.nome`+limite, append(args, argsJ...)...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var x MonitorProduto
			var d time.Time
			if err := rows.Scan(&x.ID, &x.EmpresaID, &x.Empresa, &x.Nome, &x.PrecoCentavos, &d); err != nil {
				return err
			}
			x.ObservadoEm = d.Format(time.DateOnly)
			out.Items = append(out.Items, x)
		}
		return rows.Err()
	})
	return out, err
}

// LigarProduto liga (ou desliga, com item nulo) um produto de concorrente a um item do cadastro.
func (s *Service) LigarProduto(ctx context.Context, produtoID uuid.UUID, itemID *uuid.UUID) error {
	if err := perms.Require(ctx, PermEditar); err != nil {
		return err
	}
	return s.db.Tx(ctx, func(tx pgx.Tx) error {
		if itemID != nil {
			f := apperr.Fields{}
			if err := confere(ctx, tx, f, "item_id", "itens", *itemID); err != nil {
				return err
			}
			if err := f.Err(); err != nil {
				return err
			}
		}
		tag, err := tx.Exec(ctx, `UPDATE monitor_produtos SET item_id = $2 WHERE id = $1`, produtoID, itemID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return apperr.NotFound("Produto")
		}
		return audit.Log(ctx, tx, "monitor_produto", produtoID, "ligar", map[string]any{"item_id": itemID})
	})
}
