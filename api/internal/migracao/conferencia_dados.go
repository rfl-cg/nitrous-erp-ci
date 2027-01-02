package migracao

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/itens"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/httpapi"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/storage"
)

// valoresContas compara as contas em aberto: quantidade e valor na origem (as que ainda estão abertas no GestãoClick) com as que
// o Nitrous tem em aberto entre as migradas. Conta baixada no Nitrous depois de migrar aparece como divergência de valor
// (informativa: não entra no «Reprocessar»).
func (c *contexto) valoresContas(chave string, fonte []regFonte, m map[string]uuid.UUID) {
	cs := c.contas[chave]
	if cs == nil {
		return
	}
	var qOrigem, qDest int
	vOrigem, vDest := decimal.Zero, decimal.Zero
	div := []DivergenciaConf{}
	for _, r := range fonte {
		if !r.migravel {
			continue
		}
		qOrigem++
		vOrigem = vOrigem.Add(r.valor)
		nid, ok := m[r.ext]
		if !ok {
			continue
		}
		cf, existe := cs[nid]
		if !existe {
			continue
		}
		if !cf.Aberta {
			div = append(div, DivergenciaConf{ExternoID: r.ext, Ref: r.ref, Motivo: "Já baixada no Nitrous após a migração."})
			continue
		}
		qDest++
		vDest = vDest.Add(cf.Saldo)
		if !cf.Saldo.Equal(r.valor) {
			div = append(div, DivergenciaConf{ExternoID: r.ext, Ref: r.ref, Motivo: "Valor em aberto diferente: GestãoClick " + r.valor.StringFixed(2) + ", Nitrous " + cf.Saldo.StringFixed(2) + " (baixa parcial?)."})
		}
	}
	nome := map[string]string{"contas_receber": "Contas a receber em aberto", "contas_pagar": "Contas a pagar em aberto"}[chave]
	obs := "Só as contas migradas; baixa feita no Nitrous depois da migração reduz o destino."
	c.linhaValor(chave+"_aberto_qtd", nome+": quantidade", decimal.NewFromInt(int64(qOrigem)), decimal.NewFromInt(int64(qDest)), obs, div)
	c.linhaValor(chave+"_aberto_valor", nome+": valor", vOrigem, vDest, obs, nil)
	c.contasPorLoja(chave, nome, fonte, m)
}

// contasPorLoja repete a quantidade e o valor loja a loja (a loja do Nitrous do mapa): o total das duas pode fechar com o que
// falta numa sobrando na outra. Conta lançada na loja errada aparece como diferença nas duas.
func (c *contexto) contasPorLoja(chave, nome string, fonte []regFonte, m map[string]uuid.UUID) {
	cs := c.contas[chave]
	lojasGC := slices.Sorted(maps.Keys(c.x.MapaLojas))
	vistas := map[uuid.UUID]bool{}
	for _, lg := range lojasGC {
		loja := c.x.MapaLojas[lg]
		if vistas[loja] {
			continue
		}
		vistas[loja] = true
		rotulo := c.lojas[lg]
		if rotulo == "" {
			rotulo = "loja " + lg
		}
		qOrigem, qDest := 0, 0
		vOrigem, vDest := decimal.Zero, decimal.Zero
		for _, r := range fonte {
			if !r.migravel {
				continue
			}
			if c.x.MapaLojas[r.loja] == loja {
				qOrigem++
				vOrigem = vOrigem.Add(r.valor)
			}
			if cf, ok := cs[m[r.ext]]; ok && cf.Aberta && cf.LojaID == loja {
				qDest++
				vDest = vDest.Add(cf.Saldo)
			}
		}
		c.linhaValor(chave+"_aberto_qtd:"+lg, nome+" de "+rotulo+": quantidade", decimal.NewFromInt(int64(qOrigem)), decimal.NewFromInt(int64(qDest)), "", nil)
		c.linhaValor(chave+"_aberto_valor:"+lg, nome+" de "+rotulo+": valor", vOrigem, vDest, "", nil)
	}
}

// conferirEstoque compara, loja a loja, a quantidade e o custo do estoque: origem = soma do relatório de estoque do GestãoClick
// (saldos positivos); Nitrous = o estoque da loja pelos services de itens e de estoque. O estoque do Nitrous é o da loja inteira,
// então a conferência vale logo após a migração, com a loja vazia antes dela.
func (s *Service) conferirEstoque(ctx context.Context, c *contexto, fonte []regFonte, produtos map[string]uuid.UUID) error {
	if s.est == nil {
		return nil
	}
	porLoja := map[string][]regFonte{}
	for _, r := range fonte {
		if r.migravel {
			porLoja[r.loja] = append(porLoja[r.loja], r)
		}
	}
	lojasGC := make([]string, 0, len(c.x.MapaLojas))
	for k := range c.x.MapaLojas {
		lojasGC = append(lojasGC, k)
	}
	sort.Strings(lojasGC)
	for _, lg := range lojasGC {
		loja := c.x.MapaLojas[lg]
		nome := c.lojas[lg]
		if nome == "" {
			nome = "loja " + lg
		}
		qOrigem, custoOrigem := decimal.Zero, decimal.Zero
		porProduto := map[string]decimal.Decimal{}
		refs := map[string]string{}
		semCusto := 0
		for _, r := range porLoja[lg] {
			if r.custo.IsZero() {
				semCusto++
			}
			qOrigem = qOrigem.Add(r.qtd)
			custoOrigem = custoOrigem.Add(r.qtd.Mul(r.custo))
			porProduto[r.produto] = porProduto[r.produto].Add(r.qtd)
			if refs[r.produto] == "" {
				refs[r.produto] = strings.SplitN(r.ref, " - ", 2)[0]
			}
		}
		lctx := ctxLoja(ctx, loja)
		porItem := map[uuid.UUID]decimal.Decimal{}
		qDest := decimal.Zero
		for pag := 1; ; pag++ {
			lista, total, err := s.it.Listar(lctx, itens.Produto, itens.Filtro{LojaID: loja.String(), Page: pag, PerPage: loteIDs})
			if err != nil {
				if semPermissao(err) {
					c.naoConferido("estoque_qtd:"+lg, "Estoque de "+nome+": quantidade", "Sem permissão para ver os produtos: não foi possível conferir.")
					return nil
				}
				return err
			}
			for _, p := range lista {
				q := num.DecOuZero(p.Estoque)
				porItem[p.ID] = q
				qDest = qDest.Add(q)
			}
			if pag*loteIDs >= total || len(lista) == 0 {
				break
			}
		}
		div := []DivergenciaConf{}
		ext := make([]string, 0, len(porProduto))
		for e := range porProduto {
			ext = append(ext, e)
		}
		sort.Strings(ext)
		for _, e := range ext {
			nid, mapeado := produtos[e]
			got := decimal.Zero
			if mapeado {
				got = porItem[nid]
			}
			if got.Equal(porProduto[e]) {
				continue
			}
			motivo := fmt.Sprintf("Saldo diferente: GestãoClick %s, Nitrous %s.", porProduto[e].String(), got.String())
			if !mapeado {
				motivo = "Produto não migrado: sem saldo no Nitrous."
			}
			div = append(div, DivergenciaConf{ExternoID: e, Ref: refs[e], Motivo: motivo})
		}
		c.linhaValor("estoque_qtd:"+lg, "Estoque de "+nome+": quantidade", qOrigem, qDest, "", div)
		v, err := s.est.ValorEstoque(lctx, []uuid.UUID{loja}, true)
		if err != nil {
			if semPermissao(err) {
				c.naoConferido("estoque_custo:"+lg, "Estoque de "+nome+": custo (saldo × custo)", "Sem permissão para ver custos: não foi possível conferir.")
				continue
			}
			return err
		}
		obs := ""
		if v.CustoCadastro > 0 {
			obs = fmt.Sprintf("%d item(ns) sem custo próprio na loja usam o custo do cadastro.", v.CustoCadastro)
		}
		c.linhaValor("estoque_custo:"+lg, "Estoque de "+nome+": custo (saldo × custo)", custoOrigem, v.Valor, obs, nil)
		// itens sem custo no GestãoClick entram no Nitrous com o custo do cadastro: o total não é comparável com a origem
		if semCusto > 0 {
			ult := &c.linhas[len(c.linhas)-1]
			ult.Estado = "nao_conferido"
			ult.Observacao = fmt.Sprintf("%d item(ns) sem custo no GestãoClick entram com o custo do cadastro: o total não é comparável com a origem.", semCusto)
		}
	}
	return nil
}

func (c *contexto) naoConferido(chave, titulo, obs string) {
	c.add(LinhaConferencia{Recurso: chave, Titulo: titulo, Tipo: "valor", Estado: "nao_conferido", Origem: "0", Destino: "0", Diferenca: "0", Observacao: obs})
}

// ---------- Guardar, ler e baixar ----------

// permVerConferencia: ler a conferência guardada vale para quem executa a migração e para a chave de leitura do agente (migracao.ver,
// que o escopo mcp:read leva); rodar a conferência e baixar o relatório seguem exigindo migracao.executar.
const permVerConferencia = "migracao.ver|migracao.executar"

func (s *Service) guardarConferencia(ctx context.Context, c *contexto, automatica bool) (Conferencia, error) {
	pr := authctx.Atual(ctx)
	out := Conferencia{ID: uuid.Must(uuid.NewV7()), ExecucaoID: c.x.ID, Versao: VersaoConferencia, Automatica: automatica, Leve: c.leve, Linhas: c.linhas, Estado: "ok", CriadoEm: time.Now(), CriadoPorNome: pr.Nome}
	if automatica {
		out.CriadoPorNome = "Automática (fim da execução)"
	}
	for _, l := range out.Linhas {
		if l.Estado == "diferenca" {
			out.Diferencas++
		}
	}
	if out.Diferencas > 0 {
		out.Estado = "diferenca"
	}
	pdf, csvb, err := relatorioConferencia(out, c.x)
	if err != nil {
		return out, err
	}
	var pdfKey, csvKey string
	if s.st != nil {
		base := fmt.Sprintf("migracao/conferencias/%s/%s", pr.TenantID, out.ID)
		pdfKey, csvKey = base+".pdf", base+".csv"
		if err := s.st.Put(ctx, pdfKey, pdf); err != nil {
			return out, err
		}
		if err := s.st.Put(ctx, csvKey, csvb); err != nil {
			storage.Remover(ctx, s.st, pdfKey, "migracao: conferência sem CSV")
			return out, err
		}
		out.TemRelatorio = true
	}
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO migracao_conferencia_rodadas (id, tenant_id, execucao_id, versao, automatica, leve, diferencas, estado, pdf_key, csv_key, criado_por, criado_por_nome, created_at)
			VALUES ($1, app_tenant(), $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)`, out.ID, out.ExecucaoID, out.Versao, automatica, out.Leve, out.Diferencas, out.Estado, pdfKey, csvKey, num.UUIDOuNil(pr.AtorID()), out.CriadoPorNome, out.CriadoEm); err != nil {
			return err
		}
		for i, l := range out.Linhas {
			dv, _ := json.Marshal(l.Divergencias)
			if _, err := tx.Exec(ctx, `INSERT INTO migracao_conferencias (tenant_id, rodada_id, execucao_id, ordem, recurso, tipo, rotulo, origem, destino, diferenca, erros, ignorados, estado, observacao, divergencias)
				VALUES (app_tenant(), $1, $2, $3, $4, $5, $6, $7::numeric, $8::numeric, $9::numeric, $10, $11, $12, $13, $14)`,
				out.ID, out.ExecucaoID, i, l.Recurso, l.Tipo, l.Titulo, l.Origem, l.Destino, l.Diferenca, l.Erros, l.Ignorados, l.Estado, l.Observacao, dv); err != nil {
				return err
			}
		}
		return audit.Log(ctx, tx, "migracao_gestaoclick", out.ID, "conferida", map[string]any{"execucao_id": out.ExecucaoID, "diferencas": out.Diferencas, "automatica": automatica})
	})
	if err != nil && s.st != nil { // não deixa relatório órfão
		storage.Remover(ctx, s.st, pdfKey, "migracao: conferência não gravada")
		storage.Remover(ctx, s.st, csvKey, "migracao: conferência não gravada")
		out.TemRelatorio = false
	}
	return out, err
}

const colsRodada = `id, execucao_id, versao, automatica, leve, estado, diferencas, pdf_key <> '', criado_por_nome, created_at`

func lerRodada(r pgx.Row) (Conferencia, error) {
	var x Conferencia
	err := r.Scan(&x.ID, &x.ExecucaoID, &x.Versao, &x.Automatica, &x.Leve, &x.Estado, &x.Diferencas, &x.TemRelatorio, &x.CriadoPorNome, &x.CriadoEm)
	x.Linhas = []LinhaConferencia{}
	return x, err
}

// ObterConferencia devolve uma conferência com todas as linhas.
func (s *Service) ObterConferencia(ctx context.Context, id uuid.UUID) (Conferencia, error) {
	if err := perms.Require(ctx, permVerConferencia); err != nil {
		return Conferencia{}, err
	}
	var out Conferencia
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var err error
		out, err = lerRodada(tx.QueryRow(ctx, `SELECT `+colsRodada+` FROM migracao_conferencia_rodadas WHERE id = $1`, id))
		if err == pgx.ErrNoRows {
			return apperr.NotFound("Conferência")
		}
		if err != nil {
			return err
		}
		out.Linhas, err = linhasDe(ctx, tx, id)
		return err
	})
	return out, err
}

func linhasDe(ctx context.Context, tx pgx.Tx, rodada uuid.UUID) ([]LinhaConferencia, error) {
	rows, err := tx.Query(ctx, `SELECT recurso, tipo, rotulo, origem, destino, diferenca, erros, ignorados, estado, observacao, divergencias FROM migracao_conferencias WHERE rodada_id = $1 ORDER BY ordem`, rodada)
	if err != nil {
		return nil, err
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (LinhaConferencia, error) {
		var l LinhaConferencia
		var o, d, df decimal.Decimal
		var dv []byte
		err := r.Scan(&l.Recurso, &l.Tipo, &l.Titulo, &o, &d, &df, &l.Erros, &l.Ignorados, &l.Estado, &l.Observacao, &dv)
		l.Origem, l.Destino, l.Diferenca = fmtNum(l.Recurso, o), fmtNum(l.Recurso, d), fmtNum(l.Recurso, df)
		if err == nil {
			err = db.DecodificarJSON(dv, &l.Divergencias, "migracao_conferencias.divergencias")
		}
		if l.Divergencias == nil {
			l.Divergencias = []DivergenciaConf{}
		}
		return l, err
	})
	if out == nil {
		out = []LinhaConferencia{}
	}
	return out, err
}

// ListarConferencias é o histórico (lista padrão: página, ordenação e filtros), sem as linhas.
func (s *Service) ListarConferencias(ctx context.Context, f FiltroConferencias) (httpapi.Page[Conferencia], error) {
	out := httpapi.Page[Conferencia]{Items: []Conferencia{}}
	if err := perms.Require(ctx, permVerConferencia); err != nil {
		return out, err
	}
	jan := s.db.Janela(ctx, f.Page, f.PerPage, 200)
	out.Page, out.PerPage = jan.Page, jan.Per
	c := db.NovasCondicoes()
	campos := apperr.Fields{}
	if id, ok := db.IDFiltro(campos, "execucao_id", f.ExecucaoID); ok {
		c.Add("execucao_id = ?", id)
	}
	db.OpcaoFiltro(campos, "estado", f.Estado, "ok", "diferenca")
	if err := campos.Err(); err != nil {
		return out, err
	}
	if f.Estado == "ok" || f.Estado == "diferenca" {
		c.Add("estado = ?", f.Estado)
	}
	if q := strings.TrimSpace(f.Q); q != "" {
		c.Add("criado_por_nome ILIKE ?", db.Contem(q))
	}
	ordem := "created_at DESC, id"
	dir := db.DirecaoDe(f.Order)
	switch f.Sort {
	case "criado_em":
		ordem = "created_at " + dir + ", id"
	case "diferencas":
		ordem = "diferencas " + dir + ", created_at DESC, id"
	}
	// o total e a página saem do mesmo snapshot: a conferência automática grava no fim da execução e uma gravação entre as duas
	// consultas deixava a lista com mais linhas que o total
	err := s.db.LeituraConsistente(ctx, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM migracao_conferencia_rodadas `+c.Clausula(), c.Args...).Scan(&out.Total); err != nil {
			return err
		}
		// x:ok sql: a ordem vem de lista fechada acima e a direção só ASC/DESC; filtros em $n
		rows, err := tx.Query(ctx, `SELECT `+colsRodada+` FROM migracao_conferencia_rodadas `+c.Clausula()+` ORDER BY `+ordem+jan.SQL(), c.Args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			x, err := lerRodada(rows)
			if err != nil {
				return err
			}
			out.Items = append(out.Items, x)
		}
		return rows.Err()
	})
	return out, err
}

// RelatorioConferencia devolve o PDF ou o CSV guardado da conferência: conteúdo, tipo e nome do arquivo.
func (s *Service) RelatorioConferencia(ctx context.Context, id uuid.UUID, formato string) ([]byte, string, string, error) {
	if err := perms.Require(ctx, "migracao.executar"); err != nil {
		return nil, "", "", err
	}
	if formato != "pdf" && formato != "csv" {
		return nil, "", "", apperr.Invalid(map[string]string{"formato": "Use pdf ou csv."})
	}
	var key string
	var criado time.Time
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		col := map[string]string{"pdf": "pdf_key", "csv": "csv_key"}[formato]
		err := tx.QueryRow(ctx, `SELECT `+col+`, created_at FROM migracao_conferencia_rodadas WHERE id = $1`, id).Scan(&key, &criado)
		if err == pgx.ErrNoRows {
			return apperr.NotFound("Conferência")
		}
		return err
	})
	if err != nil {
		return nil, "", "", err
	}
	if key == "" || s.st == nil {
		return nil, "", "", apperr.NotFound("Relatório")
	}
	b, err := s.st.Get(ctx, key)
	if err != nil {
		return nil, "", "", apperr.NotFound("Relatório")
	}
	tipo := map[string]string{"pdf": "application/pdf", "csv": "text/csv; charset=utf-8"}[formato]
	return b, tipo, "conferencia-migracao-gestaoclick-" + criado.Format("2006-01-02-1504") + "." + formato, nil
}

// ReprocessarConferencia roda a execução de novo só para os recursos com diferença: antes, tira do mapa de ids os registros
// que o Nitrous perdeu (para voltarem a ser criados); os que nunca vieram ou deram erro entram pela própria execução.
func (s *Service) ReprocessarConferencia(ctx context.Context, id uuid.UUID) (ExecucaoGC, error) {
	if err := s.exigirGC(ctx); err != nil {
		return ExecucaoGC{}, err
	}
	var c Conferencia
	var x ExecucaoGC
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var err error
		if c, err = lerRodada(tx.QueryRow(ctx, `SELECT `+colsRodada+` FROM migracao_conferencia_rodadas WHERE id = $1`, id)); err == pgx.ErrNoRows {
			return apperr.NotFound("Conferência")
		} else if err != nil {
			return err
		}
		if c.Linhas, err = linhasDe(ctx, tx, id); err != nil {
			return err
		}
		x, _, err = lerExecucao(tx.QueryRow(ctx, `SELECT `+colsExecucao+` FROM migracao_gc_execucoes WHERE id = $1`, c.ExecucaoID))
		return err
	})
	if err != nil {
		return ExecucaoGC{}, err
	}
	recursos := []string{}
	obsoletos := map[string][]string{}
	for _, l := range c.Linhas {
		if l.Tipo != "contagem" || l.Estado != "diferenca" {
			continue
		}
		if _, ok := defDe(l.Recurso); !ok {
			continue
		}
		recursos = append(recursos, l.Recurso)
		for _, d := range l.Divergencias {
			if d.Obsoleto {
				obsoletos[l.Recurso] = append(obsoletos[l.Recurso], d.ExternoID)
			}
		}
	}
	if len(recursos) == 0 {
		return ExecucaoGC{}, apperr.Conflict("Esta conferência não tem diferença de registros para reprocessar.")
	}
	// os que a conferência marcou como perdidos são conferidos de novo agora, pelos services: só sai do mapa o que ainda falta
	ausentes := map[string][]string{}
	for _, r := range slices.Sorted(maps.Keys(obsoletos)) {
		exts := obsoletos[r]
		m, err := s.mapaDe(ctx, r)
		if err != nil {
			return ExecucaoGC{}, err
		}
		ids := []uuid.UUID{}
		for _, e := range exts {
			if nid, ok := m[e]; ok {
				ids = append(ids, nid)
			}
		}
		dest, err := s.destinoDe(ctx, r, ids)
		if err != nil {
			return ExecucaoGC{}, err
		}
		for _, e := range exts {
			if nid, ok := m[e]; ok && !dest.existe[nid] {
				ausentes[r] = append(ausentes[r], e)
			}
		}
	}
	// a limpeza do mapa e o registro da execução vão na mesma transação: se já há uma execução ativa (409), nada é apagado
	return s.iniciarExecucaoGC(ctx, ExecucaoGCInput{Recursos: recursos, MapaLojas: x.MapaLojas, Opcoes: x.Opcoes}, func(tx pgx.Tx) error {
		for _, r := range slices.Sorted(maps.Keys(ausentes)) {
			ids := ausentes[r]
			if _, err := tx.Exec(ctx, `DELETE FROM migracao_gc_ids WHERE recurso = $1 AND externo_id = ANY($2)`, r, ids); err != nil {
				return err
			}
			// o hash guardado por loja sai junto
			if _, err := tx.Exec(ctx, `DELETE FROM migracao_gc_ids WHERE recurso = $1 AND split_part(externo_id, '@', 1) = ANY($2)`, recursoPorLoja(r), ids); err != nil {
				return err
			}
		}
		return audit.Log(ctx, tx, "migracao_gestaoclick", id, "reprocessada", map[string]any{"recursos": recursos})
	})
}

// conferirAoFinal roda a conferência leve (só contagens) sozinha depois que uma execução concluída deixa de rodar, com a identidade
// de quem a iniciou.
func (s *Service) conferirAoFinal(ctx context.Context, id uuid.UUID) {
	if _, err := s.conferir(ctx, &id, true); err != nil {
		slog.WarnContext(ctx, "migração GC: a conferência automática não rodou", "execucao", id, "err", err)
	}
}
