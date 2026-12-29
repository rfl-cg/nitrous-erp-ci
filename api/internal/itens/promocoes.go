package itens

import (
	"context"
	"fmt"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/idempotencia"
	"nitrous/api/internal/platform/texto"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/anexo"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/edicao"
	"nitrous/api/internal/platform/httpapi"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
)

// OE-22 / LX-10: cadastro de promoções (preço aplicado no pedido). O cálculo está em promocoes_calculo.go; cupons, em cupons.go;
// a aplicação no pedido, em promocoes_pedido.go. Não confundir com as promoções de e-mail (marketing/campanhas).

const permPromoVer = "itens.promocoes.ver"

var tiposPromocao = map[string]bool{"percentual": true, "preco_fixo": true, "leve_n_pague_m": true, "combo": true}

type PromocaoAlvoInput struct {
	ItemID     *uuid.UUID `json:"item_id,omitempty" required:"false" doc:"Produto (a promoção vale também para as variações dele) ou a variação exata"`
	GrupoID    *uuid.UUID `json:"grupo_id,omitempty" required:"false" doc:"Grupo de produtos"`
	Quantidade string     `json:"quantidade,omitempty" required:"false" doc:"Combo: quantos deste componente entram em cada combo (padrão 1)"`
}

type PromocaoInput struct {
	edicao.Precondicao
	Nome        string              `json:"nome" minLength:"1" maxLength:"120"`
	Tipo        string              `json:"tipo" enum:"percentual,preco_fixo,leve_n_pague_m,combo" doc:"percentual: % de desconto; preco_fixo: preço unitário; leve_n_pague_m: leve N e pague M; combo: preço fechado para o conjunto de itens"`
	Escopo      string              `json:"escopo" enum:"item,grupo,pedido" doc:"item (os alvos são produtos), grupo (os alvos são grupos de produtos) ou pedido (todas as linhas; combine com valor mínimo)"`
	Valor       string              `json:"valor,omitempty" required:"false" doc:"percentual: 0–100; preco_fixo: preço unitário em R$; combo: preço do combo em R$"`
	LeveN       int                 `json:"leve_n,omitempty" required:"false" minimum:"0" maximum:"1000"`
	PagueM      int                 `json:"pague_m,omitempty" required:"false" minimum:"0" maximum:"1000"`
	QtdMinima   string              `json:"qtd_minima,omitempty" required:"false" doc:"Cada linha precisa ter pelo menos esta quantidade"`
	ValorMinimo string              `json:"valor_minimo,omitempty" required:"false" doc:"As linhas que a promoção alcança precisam somar pelo menos este valor"`
	Inicio      string              `json:"inicio,omitempty" required:"false" doc:"AAAA-MM-DD (horário de Brasília)"`
	Fim         string              `json:"fim,omitempty" required:"false" doc:"Último dia, inclusive"`
	Prioridade  int                 `json:"prioridade,omitempty" required:"false" minimum:"-1000" maximum:"1000" doc:"A maior vence; duas promoções que se encontram não podem ter a mesma"`
	Destaque    bool                `json:"destaque,omitempty" required:"false" doc:"Marca como «Ação da Semana»"`
	Ativo       *bool               `json:"ativo,omitempty" required:"false"`
	Alvos       []PromocaoAlvoInput `json:"alvos,omitempty" required:"false" maxItems:"200"`
	Lojas       []uuid.UUID         `json:"lojas,omitempty" maxItems:"200" required:"false" doc:"Vazio: todas as lojas"`
}

type PromocaoAlvo struct {
	ItemID     *uuid.UUID `json:"item_id,omitempty"`
	ItemNome   string     `json:"item_nome,omitempty"`
	GrupoID    *uuid.UUID `json:"grupo_id,omitempty"`
	GrupoNome  string     `json:"grupo_nome,omitempty"`
	Quantidade string     `json:"quantidade"`
	FotoID     *uuid.UUID `json:"foto_id,omitempty" doc:"Foto principal do produto da promoção (vazio em alvo de grupo)"`
}

type Promocao struct {
	ID           uuid.UUID      `json:"id"`
	Nome         string         `json:"nome"`
	Tipo         string         `json:"tipo" enum:"percentual,preco_fixo,leve_n_pague_m,combo"`
	Escopo       string         `json:"escopo" enum:"item,grupo,pedido"`
	Valor        string         `json:"valor"`
	LeveN        int            `json:"leve_n,omitempty"`
	PagueM       int            `json:"pague_m,omitempty"`
	QtdMinima    string         `json:"qtd_minima"`
	ValorMinimo  string         `json:"valor_minimo"`
	Inicio       string         `json:"inicio,omitempty"`
	Fim          string         `json:"fim,omitempty"`
	Prioridade   int            `json:"prioridade"`
	Destaque     bool           `json:"destaque"`
	Ativo        bool           `json:"ativo"`
	Situacao     string         `json:"situacao" enum:"vigente,agendada,encerrada,inativa" doc:"Hoje (Brasília): vigente, agendada (começa depois), encerrada ou inativa"`
	Resumo       string         `json:"resumo" doc:"Texto curto do que a promoção faz (ex.: «20% de desconto», «leve 3 pague 2»)"`
	Alvos        []PromocaoAlvo `json:"alvos"`
	Lojas        []uuid.UUID    `json:"lojas"`
	PodeAlterar  bool           `json:"pode_alterar" doc:"O usuário tem acesso a todas as lojas da promoção (sem isso, salvar e excluir retornam 403)"`
	AtualizadoEm time.Time      `json:"atualizado_em"`
}

type FiltroPromocoes struct {
	httpapi.ListParams
	Situacao string `query:"situacao" enum:"vigente,agendada,encerrada,inativa," doc:"Apenas as promoções nesta situação (hoje, horário de Brasília)"`
	Tipo     string `query:"tipo" enum:"percentual,preco_fixo,leve_n_pague_m,combo," doc:"Apenas deste tipo"`
	LojaID   string `query:"loja_id" doc:"Apenas as válidas nesta loja (sem lojas cadastradas = válidas em todas)"`
}

const promoCols = `p.id, p.nome, p.tipo, p.escopo, p.valor, coalesce(p.leve_n,0), coalesce(p.pague_m,0), p.qtd_minima, p.valor_minimo, p.inicio, p.fim, p.prioridade, p.destaque, p.ativo, p.updated_at`

func situacaoVigencia(ativo bool, ini, fim *time.Time, hoje string) string {
	switch {
	case !ativo:
		return "inativa"
	case ini != nil && ini.Format("2006-01-02") > hoje:
		return "agendada"
	case fim != nil && fim.Format("2006-01-02") < hoje:
		return "encerrada"
	}
	return "vigente"
}

func resumoPromocao(p Promocao) string {
	v := num.DecOuZero(p.Valor)
	switch p.Tipo {
	case "percentual":
		return v.String() + "% de desconto"
	case "preco_fixo":
		return "Preço de R$ " + brl(v)
	case "leve_n_pague_m":
		return fmt.Sprintf("Leve %d pague %d", p.LeveN, p.PagueM)
	}
	return "Combo por R$ " + brl(v)
}

// lerPromocoes monta as promoções com alvos e lojas (duas consultas para a lista inteira, não uma por promoção).
func lerPromocoes(ctx context.Context, tx pgx.Tx, rows pgx.Rows) ([]Promocao, error) {
	hoje := br.Hoje()
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Promocao, error) {
		var p Promocao
		var valor, qtd, vmin decimal.Decimal
		var ini, fim *time.Time
		err := r.Scan(&p.ID, &p.Nome, &p.Tipo, &p.Escopo, &valor, &p.LeveN, &p.PagueM, &qtd, &vmin, &ini, &fim, &p.Prioridade, &p.Destaque, &p.Ativo, &p.AtualizadoEm)
		p.Valor, p.QtdMinima, p.ValorMinimo = valor.String(), qtd.String(), vmin.StringFixed(2)
		if ini != nil {
			p.Inicio = ini.Format("2006-01-02")
		}
		if fim != nil {
			p.Fim = fim.Format("2006-01-02")
		}
		p.Situacao = situacaoVigencia(p.Ativo, ini, fim, hoje)
		p.Alvos, p.Lojas = []PromocaoAlvo{}, []uuid.UUID{}
		p.Resumo = resumoPromocao(p)
		return p, err
	})
	if err != nil || len(out) == 0 {
		return out, err
	}
	pos := map[uuid.UUID]int{}
	ids := make([]uuid.UUID, len(out))
	for i, p := range out {
		pos[p.ID], ids[i] = i, p.ID
	}
	rows, err = tx.Query(ctx, `SELECT a.promocao_id, a.item_id, coalesce(i.nome,''), a.grupo_id, coalesce(g.nome,''), a.qtd, `+anexo.FotoItem("a.item_id", "i.pai_id")+` FROM promocao_itens a
		LEFT JOIN itens i ON i.id = a.item_id LEFT JOIN grupos_produtos g ON g.id = a.grupo_id WHERE a.promocao_id = ANY($1) ORDER BY a.id`, ids)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var pid uuid.UUID
		var a PromocaoAlvo
		var q decimal.Decimal
		if err := rows.Scan(&pid, &a.ItemID, &a.ItemNome, &a.GrupoID, &a.GrupoNome, &q, &a.FotoID); err != nil {
			rows.Close()
			return nil, err
		}
		a.Quantidade = q.String()
		out[pos[pid]].Alvos = append(out[pos[pid]].Alvos, a)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows, err = tx.Query(ctx, `SELECT promocao_id, loja_id FROM promocao_lojas WHERE promocao_id = ANY($1) ORDER BY loja_id`, ids)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var pid, loja uuid.UUID
		if err := rows.Scan(&pid, &loja); err != nil {
			rows.Close()
			return nil, err
		}
		out[pos[pid]].Lojas = append(out[pos[pid]].Lojas, loja)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	permitidas, todas, err := perms.Lojas(ctx, tx)
	if err != nil {
		return nil, err
	}
	for i := range out {
		out[i].PodeAlterar = perms.TodasNaLista(permitidas, todas, out[i].Lojas)
	}
	return out, nil
}

func (s *Service) ListarPromocoes(ctx context.Context, fl FiltroPromocoes) (httpapi.Page[Promocao], error) {
	out := httpapi.Page[Promocao]{Items: []Promocao{}}
	if err := perms.Require(ctx, permPromoVer); err != nil {
		return out, err
	}
	page, per := fl.Page, fl.PerPage
	jan := s.db.Janela(ctx, page, per, 500)
	page, per = jan.Page, jan.Per
	out.Page, out.PerPage = page, per
	f := apperr.Fields{}
	loja, temLoja := db.IDFiltro(f, "loja_id", fl.LojaID, db.TodasAsLojas)
	db.OpcaoFiltro(f, "situacao", fl.Situacao, "vigente", "agendada", "encerrada", "inativa")
	if err := f.Err(); err != nil {
		return out, err
	}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		hoje := br.Hoje()
		c := db.NovasCondicoes("p.nome ILIKE $1").ComArgs(db.Contem(strings.TrimSpace(fl.Q)))
		if fl.Tipo != "" {
			c.Add("p.tipo = ?", fl.Tipo)
		}
		if temLoja {
			if err := perms.RequireLoja(ctx, tx, loja); err != nil { // loja pedida sem acesso: 403 (S-04)
				return err
			}
			c.Add("(NOT EXISTS (SELECT 1 FROM promocao_lojas l WHERE l.promocao_id = p.id) OR EXISTS (SELECT 1 FROM promocao_lojas l WHERE l.promocao_id = p.id AND l.loja_id = ?))", loja)
		}
		switch fl.Situacao {
		case "inativa":
			c.Raw("NOT p.ativo")
		case "vigente":
			c.Add("p.ativo AND (p.inicio IS NULL OR p.inicio <= ?::date)", hoje)
			c.Add("(p.fim IS NULL OR p.fim >= ?::date)", hoje)
		case "agendada":
			c.Add("p.ativo AND p.inicio > ?::date", hoje)
		case "encerrada":
			c.Add("p.ativo AND p.fim < ?::date", hoje)
		}
		w := strings.Join(c.Onde, " AND ")
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM promocoes p WHERE `+w, c.Args...).Scan(&out.Total); err != nil {
			return err
		}
		ord := map[string]string{"nome": "p.nome", "prioridade": "p.prioridade", "inicio": "p.inicio", "fim": "p.fim", "tipo": "p.tipo"}[fl.Sort]
		if ord == "" {
			ord, fl.Order = "p.prioridade", "desc"
		}
		ord += " " + db.DirecaoDe(fl.Order)
		limite, argsJ := jan.SQLParam(c.Proximo())
		c.Args = append(c.Args, argsJ...)
		// x:ok sql: ordem vem de mapa fechado do arquivo (chave desconhecida cai no padrão) e a direção só ASC/DESC; w com $n; limite/janela por inteiros (db.Janela/SQLJanela), nunca texto
		rows, err := tx.Query(ctx, fmt.Sprintf(`SELECT `+promoCols+` FROM promocoes p WHERE %s ORDER BY %s NULLS LAST, p.created_at, p.id`, w, ord)+limite, c.Args...)
		if err != nil {
			return err
		}
		out.Items, err = lerPromocoes(ctx, tx, rows)
		return err
	})
	if out.Items == nil {
		out.Items = []Promocao{}
	}
	return out, err
}

func (s *Service) ObterPromocao(ctx context.Context, id uuid.UUID) (Promocao, error) {
	if err := perms.Require(ctx, permPromoVer); err != nil {
		return Promocao{}, err
	}
	var out Promocao
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var err error
		out, err = obterPromocao(ctx, tx, id)
		return err
	})
	return out, err
}

func obterPromocao(ctx context.Context, tx pgx.Tx, id uuid.UUID) (Promocao, error) {
	rows, err := tx.Query(ctx, `SELECT `+promoCols+` FROM promocoes p WHERE p.id = $1`, id)
	if err != nil {
		return Promocao{}, err
	}
	l, err := lerPromocoes(ctx, tx, rows)
	if err != nil {
		return Promocao{}, err
	}
	if len(l) == 0 {
		return Promocao{}, apperr.NotFound("Promoção")
	}
	return l[0], nil
}

func acaoPromo(id uuid.UUID) string {
	if id == uuid.Nil {
		return "itens.promocoes.criar"
	}
	return "itens.promocoes.editar"
}

func (s *Service) SalvarPromocao(ctx context.Context, id uuid.UUID, in PromocaoInput) (Promocao, error) {
	if err := perms.Require(ctx, acaoPromo(id)); err != nil {
		return Promocao{}, err
	}
	f := apperr.Fields{}
	if !texto.CabeLista(f, "lojas", len(in.Lojas), texto.MaxLojas, "A lista de lojas") {
		return Promocao{}, f.Err()
	}
	in.Nome = strings.TrimSpace(in.Nome)
	if in.Nome == "" {
		f.Add("nome", "Informe o nome da promoção.")
	}
	if !tiposPromocao[in.Tipo] {
		f.Add("tipo", "Escolha o tipo da promoção.")
	}
	if rankEsco[in.Escopo] == 0 {
		f.Add("escopo", "Escolha onde a promoção vale.")
	}
	valor, qtdMin, valMin := decimal.Zero, decimal.Zero, decimal.Zero
	if strings.TrimSpace(in.Valor) != "" {
		valor = num.DecimalOperacional(f, "valor", in.Valor)
	}
	if strings.TrimSpace(in.QtdMinima) != "" {
		qtdMin = num.DecimalOperacional(f, "qtd_minima", in.QtdMinima)
	}
	if strings.TrimSpace(in.ValorMinimo) != "" {
		valMin = num.Moeda(f, "valor_minimo", in.ValorMinimo)
	}
	if valor.IsNegative() {
		f.Add("valor", "O valor não pode ser negativo.")
	}
	if qtdMin.IsNegative() {
		f.Add("qtd_minima", "A quantidade mínima não pode ser negativa.")
	}
	if valMin.IsNegative() {
		f.Add("valor_minimo", "O valor mínimo não pode ser negativo.")
	}
	var leveN, pagueM *int
	switch in.Tipo {
	case "percentual":
		if !valor.IsPositive() || valor.GreaterThan(cem) {
			f.Add("valor", "O desconto deve ficar entre 0,01% e 100%.")
		}
	case "preco_fixo":
		if in.Escopo == "pedido" {
			f.Add("escopo", "Preço fixo vale para itens ou grupos, não para o pedido todo.")
		}
	case "leve_n_pague_m":
		if in.LeveN < 2 {
			f.Add("leve_n", "Leve pelo menos 2.")
		}
		if in.PagueM >= in.LeveN {
			f.Add("pague_m", "A quantidade paga deve ser menor que a quantidade levada.")
		}
		valor = decimal.Zero
		leveN, pagueM = &in.LeveN, &in.PagueM
	case "combo":
		in.Escopo = "item"
		qtdMin, valMin = decimal.Zero, decimal.Zero
	}
	ini, fim := num.Data(f, "inicio", in.Inicio, false), num.Data(f, "fim", in.Fim, false)
	if ini != nil && fim != nil && fim.Before(*ini) {
		f.Add("fim", "O fim da vigência não pode ser antes do início.")
	}
	// alvos
	type alvo struct {
		item, grupo *uuid.UUID
		qtd         decimal.Decimal
	}
	var alvos []alvo
	vistos := map[uuid.UUID]bool{}
	for i, a := range in.Alvos {
		campo := fmt.Sprintf("alvos.%d.", i)
		// Regra própria: texto vazio vale 1 (não é erro), por isso não usa num.LerQuantidadePositiva.
		q := decimal.NewFromInt(1)
		if strings.TrimSpace(a.Quantidade) != "" {
			q = num.DecimalOperacional(f, campo+"quantidade", a.Quantidade)
		}
		num.QuantidadePositiva(f, campo+"quantidade", q)
		switch {
		case in.Escopo == "pedido":
			f.Add(campo+"item_id", "Promoção para o pedido todo não tem itens nem grupos.")
		case (a.ItemID == nil) == (a.GrupoID == nil):
			f.Add(campo+"item_id", "Escolha um produto ou um grupo.")
		case in.Escopo == "item" && a.ItemID == nil, in.Escopo == "grupo" && a.GrupoID == nil:
			f.Add(campo+"item_id", map[string]string{"item": "Escolha produtos.", "grupo": "Escolha grupos de produtos."}[in.Escopo])
		default:
			chave := num.Val(a.ItemID)
			if a.GrupoID != nil {
				chave = *a.GrupoID
			}
			if vistos[chave] {
				f.Add(campo+"item_id", "Este alvo já está na lista.")
			}
			vistos[chave] = true
			alvos = append(alvos, alvo{a.ItemID, a.GrupoID, q})
		}
	}
	if in.Escopo != "pedido" && len(in.Alvos) == 0 {
		f.Add("alvos", map[string]string{"item": "Escolha ao menos um produto.", "grupo": "Escolha ao menos um grupo de produtos."}[in.Escopo])
	}
	if in.Tipo == "combo" && len(in.Alvos) < 2 {
		f.Add("alvos", "O combo precisa de pelo menos 2 produtos.")
	}
	if err := f.Err(); err != nil {
		return Promocao{}, err
	}
	var out Promocao
	// a leitura fica na mesma transação: é a resposta que a repetição da Idempotency-Key devolve
	err := idempotencia.Tx(ctx, s.db, &out, func(tx pgx.Tx) error {
		var itensIDs, grupoIDs []uuid.UUID
		for _, a := range alvos {
			if a.item != nil {
				itensIDs = append(itensIDs, *a.item)
			} else {
				grupoIDs = append(grupoIDs, *a.grupo)
			}
		}
		for _, c := range []struct {
			campo string
			e     db.Entidade
			ids   []uuid.UUID
		}{{"alvos", itensComPai, itensIDs}, {"grupos", db.GruposProdutos, grupoIDs}, {"lojas", db.Lojas, in.Lojas}} { // ordem fixa: o erro do banco é sempre o do primeiro que falhar (ROB-78)
			if err := db.ConferirIds(ctx, tx, f, c.campo, c.e, msgItemInexistente, c.ids...); err != nil {
				return err
			}
		}
		if err := f.Err(); err != nil {
			return err
		}
		if err := exigirLojasDe(ctx, tx, lojasDaPromocao, id, in.Lojas); err != nil {
			return err
		}
		ativo := boolOr(in.Ativo, true)
		if id == uuid.Nil {
			id = uuid.New()
			if _, err := tx.Exec(ctx, `INSERT INTO promocoes (id, nome, tipo, escopo, valor, leve_n, pague_m, qtd_minima, valor_minimo, inicio, fim, prioridade, destaque, ativo)
				VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14)`,
				id, in.Nome, in.Tipo, in.Escopo, valor, leveN, pagueM, qtdMin, valMin, ini, fim, in.Prioridade, in.Destaque, ativo); err != nil {
				return err
			}
		} else {
			if err := edicao.ConferirLinha(ctx, tx, in.Versao, "Promoção", `SELECT updated_at FROM promocoes WHERE id = $1 FOR UPDATE`, id); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE promocoes SET nome=$2, tipo=$3, escopo=$4, valor=$5, leve_n=$6, pague_m=$7, qtd_minima=$8, valor_minimo=$9, inicio=$10, fim=$11,
				prioridade=$12, destaque=$13, ativo=$14, updated_at=now() WHERE id = $1`,
				id, in.Nome, in.Tipo, in.Escopo, valor, leveN, pagueM, qtdMin, valMin, ini, fim, in.Prioridade, in.Destaque, ativo); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `DELETE FROM promocao_itens WHERE promocao_id = $1`, id); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `DELETE FROM promocao_lojas WHERE promocao_id = $1`, id); err != nil {
				return err
			}
		}
		for _, a := range alvos {
			if _, err := tx.Exec(ctx, `INSERT INTO promocao_itens (promocao_id, item_id, grupo_id, qtd) VALUES ($1,$2,$3,$4)`, id, a.item, a.grupo, a.qtd); err != nil {
				return err
			}
		}
		for _, l := range num.Unicos(in.Lojas) {
			if _, err := tx.Exec(ctx, `INSERT INTO promocao_lojas (promocao_id, loja_id) VALUES ($1,$2)`, id, l); err != nil {
				return err
			}
		}
		if ativo {
			if msg, err := conflitoDePromocao(ctx, tx, id); err != nil {
				return err
			} else if msg != "" {
				return apperr.Invalid(map[string]string{"prioridade": msg})
			}
		}
		if err := audit.Log(ctx, tx, "promocao", id, "salva", map[string]any{"nome": in.Nome, "tipo": in.Tipo, "escopo": in.Escopo}); err != nil {
			return err
		}
		var err error
		out, err = obterPromocao(ctx, tx, id)
		return err
	})
	if err != nil {
		return Promocao{}, err
	}
	return out, nil
}

func (s *Service) ExcluirPromocao(ctx context.Context, id uuid.UUID) error {
	if err := perms.Require(ctx, "itens.promocoes.excluir"); err != nil {
		return err
	}
	return s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := exigirLojasDe(ctx, tx, lojasDaPromocao, id, nil); err != nil {
			return err
		}
		ct, err := tx.Exec(ctx, `DELETE FROM promocoes WHERE id = $1`, id)
		if err != nil {
			return err
		}
		if ct.RowsAffected() == 0 {
			return apperr.NotFound("Promoção")
		}
		return audit.Log(ctx, tx, "promocao", id, "excluida", map[string]any{})
	})
}

// ---------- Conflito ----------

type alcancePromo struct {
	todos           bool
	itens, grupos   []uuid.UUID
	id              uuid.UUID
	nome            string
	inicio, fim     *time.Time
	lojas           []uuid.UUID
	prioridadeIgual bool
}

// conflitoDePromocao diz, em texto, se a promoção salva se encontra com outra ativa de MESMA prioridade (mesmas datas, lojas e
// itens). A prioridade diferente é justamente o desempate; a igual deixaria o preço depender de quem foi criada primeiro.
func conflitoDePromocao(ctx context.Context, tx pgx.Tx, id uuid.UUID) (string, error) {
	rows, err := tx.Query(ctx, `SELECT p.id, p.nome, p.escopo, p.inicio, p.fim,
			coalesce((SELECT array_agg(a.item_id) FILTER (WHERE a.item_id IS NOT NULL) FROM promocao_itens a WHERE a.promocao_id = p.id), '{}'),
			coalesce((SELECT array_agg(a.grupo_id) FILTER (WHERE a.grupo_id IS NOT NULL) FROM promocao_itens a WHERE a.promocao_id = p.id), '{}'),
			coalesce((SELECT array_agg(l.loja_id) FROM promocao_lojas l WHERE l.promocao_id = p.id), '{}'),
			p.prioridade = (SELECT prioridade FROM promocoes WHERE id = $1)
		FROM promocoes p WHERE p.ativo AND (p.id = $1 OR p.prioridade = (SELECT prioridade FROM promocoes WHERE id = $1))`, id)
	if err != nil {
		return "", err
	}
	var eu *alcancePromo
	var outras []alcancePromo
	for rows.Next() {
		var a alcancePromo
		var escopo string
		if err := rows.Scan(&a.id, &a.nome, &escopo, &a.inicio, &a.fim, &a.itens, &a.grupos, &a.lojas, &a.prioridadeIgual); err != nil {
			rows.Close()
			return "", err
		}
		a.todos = escopo == "pedido"
		if a.id == id {
			c := a
			eu = &c
		} else {
			outras = append(outras, a)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil || eu == nil || len(outras) == 0 {
		return "", err
	}
	// dados dos itens (pai e grupo) para comparar produto × variação × grupo
	var todosItens []uuid.UUID
	todosItens = append(todosItens, eu.itens...)
	for _, o := range outras {
		todosItens = append(todosItens, o.itens...)
	}
	type info struct{ pai, grupo *uuid.UUID }
	infos := map[uuid.UUID]info{}
	if len(todosItens) > 0 {
		r2, err := tx.Query(ctx, `SELECT i.id, i.pai_id, coalesce(i.grupo_id, p.grupo_id) FROM itens i LEFT JOIN itens p ON p.id = i.pai_id WHERE i.id = ANY($1)`, todosItens)
		if err != nil {
			return "", err
		}
		for r2.Next() {
			var x uuid.UUID
			var n info
			if err := r2.Scan(&x, &n.pai, &n.grupo); err != nil {
				r2.Close()
				return "", err
			}
			infos[x] = n
		}
		r2.Close()
		if err := r2.Err(); err != nil {
			return "", err
		}
	}
	mesmoItem := func(a, b uuid.UUID) bool {
		return a == b || (infos[a].pai != nil && *infos[a].pai == b) || (infos[b].pai != nil && *infos[b].pai == a)
	}
	itemNoGrupo := func(it, g uuid.UUID) bool { return infos[it].grupo != nil && *infos[it].grupo == g }
	cruzam := func(a, b alcancePromo) bool {
		if a.todos || b.todos {
			return true
		}
		for _, x := range a.itens {
			for _, y := range b.itens {
				if mesmoItem(x, y) {
					return true
				}
			}
			for _, g := range b.grupos {
				if itemNoGrupo(x, g) {
					return true
				}
			}
		}
		for _, y := range b.itens {
			for _, g := range a.grupos {
				if itemNoGrupo(y, g) {
					return true
				}
			}
		}
		for _, g := range a.grupos {
			if slices.Contains(b.grupos, g) {
				return true
			}
		}
		return false
	}
	datas := func(a, b alcancePromo) bool {
		return (a.fim == nil || b.inicio == nil || !a.fim.Before(*b.inicio)) && (b.fim == nil || a.inicio == nil || !b.fim.Before(*a.inicio))
	}
	lojas := func(a, b alcancePromo) bool {
		if len(a.lojas) == 0 || len(b.lojas) == 0 {
			return true
		}
		for _, l := range a.lojas {
			if slices.Contains(b.lojas, l) {
				return true
			}
		}
		return false
	}
	for _, o := range outras {
		if datas(*eu, o) && lojas(*eu, o) && cruzam(*eu, o) {
			return fmt.Sprintf("A promoção «%s» vale para os mesmos itens, lojas e dias com a mesma prioridade. Altere a prioridade de uma delas: prevalece a maior.", o.nome), nil
		}
	}
	return "", nil
}

// ---------- Carga das promoções vigentes ----------

// TemPromocoes diz se a empresa tem alguma promoção ativa; sem nenhuma (e sem cupom), o pedido segue o caminho de sempre.
func TemPromocoes(ctx context.Context, tx pgx.Tx) (bool, error) {
	var tem bool
	err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM promocoes WHERE ativo)`).Scan(&tem)
	return tem, err
}

// promocoesVigentes lê as promoções ativas, dentro da vigência na data e válidas na loja.
func promocoesVigentes(ctx context.Context, tx pgx.Tx, loja uuid.UUID, data string) ([]PromocaoAtiva, error) {
	return promocoesDaLoja(ctx, tx, loja, data, false)
}

// promocoesDaLoja é a leitura única das promoções ativas de uma loja. `futuras` traz também as que ainda não começaram (o aparelho do
// vendedor as guarda e aplica pela data do documento); as vencidas antes de `data` nunca vêm.
func promocoesDaLoja(ctx context.Context, tx pgx.Tx, loja uuid.UUID, data string, futuras bool) ([]PromocaoAtiva, error) {
	rows, err := tx.Query(ctx, `SELECT p.id, p.nome, p.tipo, p.escopo, p.valor, coalesce(p.leve_n,0), coalesce(p.pague_m,0), p.qtd_minima, p.valor_minimo, p.prioridade, p.created_at,
			coalesce(to_char(p.inicio, 'YYYY-MM-DD'), ''), coalesce(to_char(p.fim, 'YYYY-MM-DD'), '')
		FROM promocoes p WHERE p.ativo AND ($3::boolean OR p.inicio IS NULL OR p.inicio <= $1::date) AND (p.fim IS NULL OR p.fim >= $1::date)
		  AND (NOT EXISTS (SELECT 1 FROM promocao_lojas l WHERE l.promocao_id = p.id) OR EXISTS (SELECT 1 FROM promocao_lojas l WHERE l.promocao_id = p.id AND l.loja_id = $2))
		ORDER BY p.created_at, p.id`, data, loja, futuras)
	if err != nil {
		return nil, err
	}
	ps, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (PromocaoAtiva, error) {
		var p PromocaoAtiva
		err := r.Scan(&p.ID, &p.Nome, &p.Tipo, &p.Escopo, &p.Valor, &p.LeveN, &p.PagueM, &p.QtdMinima, &p.ValorMinimo, &p.Prioridade, &p.Criada, &p.Inicio, &p.Fim)
		return p, err
	})
	if err != nil || len(ps) == 0 {
		return ps, err
	}
	pos := map[uuid.UUID]int{}
	ids := make([]uuid.UUID, len(ps))
	for i, p := range ps {
		pos[p.ID], ids[i] = i, p.ID
	}
	rows, err = tx.Query(ctx, `SELECT promocao_id, item_id, grupo_id, qtd FROM promocao_itens WHERE promocao_id = ANY($1) ORDER BY id`, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var pid uuid.UUID
		var a AlvoPromocao
		if err := rows.Scan(&pid, &a.ItemID, &a.GrupoID, &a.Qtd); err != nil {
			return nil, err
		}
		ps[pos[pid]].Alvos = append(ps[pos[pid]].Alvos, a)
	}
	return ps, rows.Err()
}
