package migracao

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/itens"
	gc "nitrous/api/internal/migracao/gestaoclick"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/jobs"
	"nitrous/api/internal/platform/perms"
	pt "nitrous/api/internal/platform/texto"
	"nitrous/api/internal/platform/token"
)

// maxPaginasPorUnidade é uma trava de segurança: uma API que ignorasse «pagina» faria a execução rodar para sempre.
// prazoMigracao é o statement_timeout e o idle_in_transaction das transações da migração (ROB-23).
const prazoMigracao = 10 * time.Minute

const maxPaginasPorUnidade = 20000

// rodada é o estado de uma execução (ou de uma prévia) enquanto as páginas são processadas.
type rodada struct {
	s      *Service
	execID uuid.UUID
	opcoes OpcoesGC
	lojas  []uuid.UUID     // lojas do Nitrous do mapa (funcionários entram nelas)
	novos  map[string]bool // pessoas sem documento criadas nesta execução (nunca são «atualizadas» por outro registro)
	cache  *itens.CacheMigracao
	contas map[string]padraoConta
	// vale para o registro em andamento
	jaMapeado bool
	mapeadoID uuid.UUID
}

func (s *Service) novaRodada(execID uuid.UUID, o OpcoesGC, mapa map[string]uuid.UUID, lojaPadrao uuid.UUID) *rodada {
	vistos := map[uuid.UUID]bool{}
	lojas := []uuid.UUID{}
	for _, l := range mapa {
		if !vistos[l] {
			vistos[l] = true
			lojas = append(lojas, l)
		}
	}
	if len(lojas) == 0 && lojaPadrao != uuid.Nil {
		lojas = append(lojas, lojaPadrao)
	}
	sort.Slice(lojas, func(i, j int) bool { return lojas[i].String() < lojas[j].String() })
	return &rodada{s: s, execID: execID, opcoes: o, lojas: lojas, novos: map[string]bool{}, cache: itens.NovoCacheMigracao(), contas: map[string]padraoConta{}}
}

// idDe devolve o id do Nitrous de um registro do GestãoClick já migrado.
func (r *rodada) idDe(ctx context.Context, tx pgx.Tx, recurso, externo string) (uuid.UUID, bool, error) {
	var id uuid.UUID
	err := tx.QueryRow(ctx, `SELECT nitrous_id FROM migracao_gc_ids WHERE recurso = $1 AND externo_id = $2`, recurso, externo).Scan(&id)
	if err == pgx.ErrNoRows {
		return uuid.Nil, false, nil
	}
	return id, err == nil, err
}

type contagemGC struct{ lidos, criados, atualizados, ignorados, aguardam, erros int }

func hashDe(raw json.RawMessage) string {
	return token.HashHexDe(raw)[:32]
}

// erroDeRegistro traduz o erro do service numa linha do relatório (sem detalhes de infraestrutura).
func (r *rodada) erroDeRegistro(d defRecurso, u unidadeGC, externo, ref string, err error) []ErroGC {
	base := ErroGC{Recurso: d.Chave, LojaGC: u.lojaGC, ExternoID: externo, Ref: pt.Limitar(ref, 200)}
	var dep errDependencia
	if errors.As(err, &dep) {
		base.Mensagem = dep.msg
		return []ErroGC{base}
	}
	if ae, ok := apperr.As(err); ok {
		if len(ae.Fields) == 0 {
			base.Mensagem = ae.Msg
			return []ErroGC{base}
		}
		chaves := make([]string, 0, len(ae.Fields))
		for k := range ae.Fields {
			chaves = append(chaves, k)
		}
		sort.Strings(chaves)
		out := []ErroGC{}
		for _, k := range chaves {
			e := base
			e.Campo, e.Mensagem = k, ae.Fields[k]
			out = append(out, e)
		}
		return out
	}
	slog.Error("migração GC: erro inesperado em um registro", "execucao", r.execID, "recurso", d.Chave, "externo", externo, "err", err)
	base.Mensagem = "Não foi possível gravar este registro (erro inesperado). Tente de novo; se repetir, avise o suporte."
	return []ErroGC{base}
}

// processarPagina grava os registros de uma página na transação aberta, cada um no próprio savepoint: um registro com
// problema vai para os erros e não derruba os outros. O mapa de ids é gravado junto com o registro.
func (r *rodada) processarPagina(ctx context.Context, tx pgx.Tx, d defRecurso, u unidadeGC, itensGC []json.RawMessage) (contagemGC, []ErroGC, error) {
	// ROB-23: uma página grande de produtos/pessoas pode passar de 60 s numa consulta; e a prévia espera a API de fora entre páginas.
	if err := db.Prazo(ctx, tx, prazoMigracao, prazoMigracao); err != nil {
		return contagemGC{}, nil, err
	}
	c := contagemGC{}
	erros := []ErroGC{}
	for _, raw := range itensGC {
		c.lidos++
		ext := d.externo(raw, u)
		if ext == "" {
			c.erros++
			erros = append(erros, ErroGC{Recurso: d.Chave, LojaGC: u.lojaGC, Mensagem: "Registro sem id no GestãoClick."})
			continue
		}
		var nid uuid.UUID
		var hashAntes string
		achou := true
		if err := tx.QueryRow(ctx, `SELECT nitrous_id, hash FROM migracao_gc_ids WHERE recurso = $1 AND externo_id = $2`, d.Chave, ext).Scan(&nid, &hashAntes); err == pgx.ErrNoRows {
			achou = false
		} else if err != nil {
			return c, erros, err
		}
		h := hashDe(raw)
		if achou && (d.unico || hashAntes == h) {
			c.ignorados++ // já migrado (e, no cadastro, sem mudança no GestãoClick)
			continue
		}
		r.jaMapeado, r.mapeadoID = achou, nid
		sp, err := tx.Begin(ctx)
		if err != nil {
			return c, erros, err
		}
		res, perr := d.proc(ctx, sp, r, u, raw)
		if perr == nil && res.id != uuid.Nil {
			_, perr = sp.Exec(ctx, `INSERT INTO migracao_gc_ids (tenant_id, recurso, externo_id, nitrous_id, hash, execucao_id) VALUES (app_tenant(), $1, $2, $3, $4, $5)
				ON CONFLICT (tenant_id, recurso, externo_id) DO UPDATE SET nitrous_id = EXCLUDED.nitrous_id, hash = EXCLUDED.hash, execucao_id = EXCLUDED.execucao_id, updated_at = now()`,
				d.Chave, ext, res.id, h, nilSeZero(r.execID))
		}
		if perr != nil {
			if err := sp.Rollback(ctx); err != nil {
				return c, erros, err
			}
			r.cache = itens.NovoCacheMigracao() // o que o savepoint criou (grupo, unidade) foi desfeito
			var dep errDependencia
			if errors.As(perr, &dep) {
				c.aguardam++
			}
			c.erros++
			erros = append(erros, r.erroDeRegistro(d, u, ext, res.ref, perr)...)
			continue
		}
		if err := sp.Commit(ctx); err != nil {
			return c, erros, err
		}
		switch res.acao {
		case "criar":
			c.criados++
		case "atualizar":
			c.atualizados++
		default:
			c.ignorados++
		}
	}
	return c, erros, nil
}

// lerPaginas percorre todas as páginas de uma unidade do recurso (a mesma consulta da execução e da prévia), chamando fn com cada
// uma. semAcesso diz que os tokens não alcançam o recurso (ou a loja): quem lê decide o que fazer, em vez de falhar.
func lerPaginas(ctx context.Context, cli *gc.Cliente, d defRecurso, u unidadeGC, fn func(pg gc.Pagina) error) (semAcesso bool, err error) {
	for pag := 1; pag <= maxPaginasPorUnidade; pag++ {
		pg, err := cli.Listar(ctx, d.caminho, u.q, pag, gc.LimitePagina)
		if err != nil {
			if errors.Is(err, gc.ErrPermissao) || errors.Is(err, gc.ErrNaoEncontrado) {
				return true, nil
			}
			return false, err
		}
		if err := fn(pg); err != nil {
			return false, err
		}
		if !pg.Proxima {
			break
		}
	}
	return false, nil
}

// totalGC é o total de registros de uma unidade: o total da paginação, lendo uma página de 1 registro. Sem total na resposta,
// conta lendo tudo.
func totalGC(ctx context.Context, cli *gc.Cliente, d defRecurso, u unidadeGC) (total int, semAcesso bool, err error) {
	pg, err := cli.Listar(ctx, d.caminho, u.q, 1, 1)
	if err != nil {
		if errors.Is(err, gc.ErrPermissao) || errors.Is(err, gc.ErrNaoEncontrado) {
			return 0, true, nil
		}
		return 0, false, err
	}
	if t := int(pg.Meta.TotalRegistros); t > 0 {
		return t, false, nil
	}
	if len(pg.Itens) == 0 {
		return 0, false, nil
	}
	semAcesso, err = lerPaginas(ctx, cli, d, u, func(p gc.Pagina) error { total += len(p.Itens); return nil })
	return total, semAcesso, err
}

func nilSeZero(id uuid.UUID) *uuid.UUID {
	if id == uuid.Nil {
		return nil
	}
	return &id
}

// ---------- Iniciar e retomar ----------

func (s *Service) validarExecucao(ctx context.Context, in *ExecucaoGCInput) error {
	if err := s.exigirGC(ctx); err != nil {
		return err
	}
	if f := (apperr.Fields{}); !pt.CabeLista(f, "recursos", len(in.Recursos), pt.MaxOpcoes, "A lista de recursos") {
		return f.Err()
	}
	vistos := map[string]bool{}
	limpos := []string{}
	for _, c := range in.Recursos {
		c = strings.TrimSpace(c)
		if c == "" || vistos[c] {
			continue
		}
		d, ok := defDe(c)
		if !ok {
			return apperr.Invalid(map[string]string{"recursos": "Recurso desconhecido: " + c + "."})
		}
		for _, p := range d.perms {
			if err := perms.Require(ctx, p); err != nil {
				return err
			}
		}
		vistos[c] = true
		limpos = append(limpos, c)
	}
	if len(limpos) == 0 {
		return apperr.Invalid(map[string]string{"recursos": "Escolha o que migrar."})
	}
	in.Recursos = limpos
	if d := strings.TrimSpace(in.Opcoes.HistoricoDesde); d != "" {
		if _, ok := br.DataISO(d); !ok {
			return apperr.Invalid(map[string]string{"opcoes.historico_desde": br.MsgDataNoFormato})
		}
		in.Opcoes.HistoricoDesde = d
	}
	return s.db.Tx(ctx, func(tx pgx.Tx) error {
		con, err := lerConexao(ctx, tx)
		if err != nil {
			return err
		}
		if !con.Configurada {
			return apperr.InvalidMsg("Cole os tokens do GestãoClick antes (Conectar pela API).")
		}
		if con.TesteOK == nil || !*con.TesteOK {
			return apperr.InvalidMsg("Teste a conexão com o GestãoClick antes de migrar.")
		}
		if len(in.MapaLojas) == 0 {
			in.MapaLojas = con.MapaLojas
		}
		in.MapaLojas = limparMapa(in.MapaLojas)
		precisaLoja := false
		for _, d := range recursosEmOrdem(in.Recursos) {
			precisaLoja = precisaLoja || d.PorLoja
		}
		if precisaLoja && len(in.MapaLojas) == 0 {
			return apperr.Invalid(map[string]string{"mapa_lojas": "Ligue cada loja do GestãoClick a uma loja do Nitrous."})
		}
		return conferirMapa(ctx, tx, in.MapaLojas)
	})
}

// IniciarExecucaoGC guarda a execução e a começa em segundo plano (uma por vez na empresa).
func (s *Service) IniciarExecucaoGC(ctx context.Context, in ExecucaoGCInput) (ExecucaoGC, error) {
	return s.iniciarExecucaoGC(ctx, in, nil)
}

// iniciarExecucaoGC é o IniciarExecucaoGC com um passo que roda na mesma transação do registro da execução, antes dele: se a
// execução não puder começar (já há uma ativa), o passo desfaz junto (reprocessar da conferência apaga ids do mapa aí).
func (s *Service) iniciarExecucaoGC(ctx context.Context, in ExecucaoGCInput, antes func(tx pgx.Tx) error) (ExecucaoGC, error) {
	if err := s.validarExecucao(ctx, &in); err != nil {
		return ExecucaoGC{}, err
	}
	pr := authctx.Atual(ctx)
	id := uuid.Must(uuid.NewV7())
	mapa, _ := json.Marshal(in.MapaLojas)
	opc, _ := json.Marshal(in.Opcoes)
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := s.recuperarExecucoes(ctx, tx); err != nil {
			return err
		}
		// só uma execução ativa por empresa: a trava da fila vale antes de qualquer passo que mexa no mapa
		var ativa bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM migracao_gc_execucoes WHERE status IN ('pendente','executando') FOR UPDATE)`).Scan(&ativa); err != nil {
			return err
		}
		if ativa {
			return apperr.Conflict("Já há uma migração do GestãoClick em andamento nesta empresa. Acompanhe-a ou cancele-a antes.")
		}
		if antes != nil {
			if err := antes(tx); err != nil {
				return err
			}
		}
		_, err := tx.Exec(ctx, `INSERT INTO migracao_gc_execucoes (id, tenant_id, recursos, mapa_lojas, opcoes, criado_por, criado_por_nome) VALUES ($1, app_tenant(), $2, $3, $4, $5, $6)`,
			id, in.Recursos, mapa, opc, nilSeZero(pr.AtorID()), pr.Nome)
		if err = db.UnicaEmConflito(err, "Já há uma migração do GestãoClick em andamento nesta empresa. Acompanhe-a ou cancele-a antes."); err != nil {
			return err
		}
		return audit.Log(ctx, tx, "migracao_gestaoclick", id, "iniciada", map[string]any{"recursos": in.Recursos})
	})
	if err != nil {
		return ExecucaoGC{}, err
	}
	s.iniciarExecucao(ctx, id)
	return s.ObterExecucaoGC(ctx, id)
}

// RetomarExecucaoGC continua uma execução interrompida da página em que parou.
func (s *Service) RetomarExecucaoGC(ctx context.Context, id uuid.UUID) (ExecucaoGC, error) {
	if err := s.exigirGC(ctx); err != nil {
		return ExecucaoGC{}, err
	}
	var recursos []string
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := s.recuperarExecucoes(ctx, tx); err != nil {
			return err
		}
		var status string
		if err := tx.QueryRow(ctx, `SELECT status, recursos FROM migracao_gc_execucoes WHERE id = $1 FOR UPDATE`, id).Scan(&status, &recursos); err != nil {
			if err == pgx.ErrNoRows {
				return apperr.NotFound("Migração")
			}
			return err
		}
		if status != "interrompida" {
			return apperr.Conflict("Só uma migração interrompida pode ser retomada.")
		}
		for _, d := range recursosEmOrdem(recursos) {
			for _, p := range d.perms {
				if err := perms.Require(ctx, p); err != nil {
					return err
				}
			}
		}
		_, err := tx.Exec(ctx, `UPDATE migracao_gc_execucoes SET status = 'pendente', cancelar = false, mensagem = '', atualizado_em = now() WHERE id = $1`, id)
		if err = db.UnicaEmConflito(err, "Já há outra migração do GestãoClick em andamento nesta empresa."); err != nil {
			return err
		}
		return audit.Log(ctx, tx, "migracao_gestaoclick", id, "retomada", nil)
	})
	if err != nil {
		return ExecucaoGC{}, err
	}
	s.iniciarExecucao(ctx, id)
	return s.ObterExecucaoGC(ctx, id)
}

// iniciarExecucao roda em segundo plano com a identidade de quem pediu (o contexto não morre com a requisição).
func (s *Service) iniciarExecucao(ctx context.Context, id uuid.UUID) {
	bg := context.WithoutCancel(ctx)
	fim, ok := s.gc.rodando.Iniciar(id)
	if !ok {
		return
	}
	jobs.Go(ctx, "migração GC: execução", func() {
		func() {
			defer fim()
			defer jobs.Proteger(bg, "migração GC: a execução parou por pânico", func(any) {
				s.interromper(bg, id, "A migração parou por um erro inesperado. Use «Retomar» para continuar de onde parou.")
			}, "execucao", id)
			s.rodarExecucao(bg, id)
		}()
		// MIG-02: com a execução já fora de «rodando», a conferência leve do fim (só se concluiu)
		defer jobs.Proteger(bg, "migração GC: a conferência automática parou por pânico", nil, "execucao", id)
		s.conferirAoFinal(bg, id)
	})
}

func (s *Service) interromper(ctx context.Context, id uuid.UUID, msg string) {
	if err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `UPDATE migracao_gc_execucoes SET status = 'interrompida', mensagem = $2, atualizado_em = now() WHERE id = $1 AND status IN ('pendente','executando')`, id, pt.Limitar(msg, 400))
		return err
	}); err != nil {
		slog.Error("migração GC: não foi possível marcar a execução como interrompida", "execucao", id, "err", err)
	}
}

func gravarErros(ctx context.Context, tx pgx.Tx, id uuid.UUID, erros []ErroGC) error {
	for _, e := range erros {
		if _, err := tx.Exec(ctx, `INSERT INTO migracao_gc_erros (tenant_id, execucao_id, recurso, loja_gc, externo_id, ref, campo, mensagem) VALUES (app_tenant(), $1, $2, $3, $4, $5, $6, $7)`,
			id, e.Recurso, e.LojaGC, e.ExternoID, e.Ref, e.Campo, pt.Limitar(e.Mensagem, 500)); err != nil {
			return err
		}
	}
	return nil
}

// rodarExecucao anda recurso por recurso, unidade por unidade (loja, variação, janela de datas) e página por página.
func (s *Service) rodarExecucao(ctx context.Context, id uuid.UUID) {
	var x ExecucaoGC
	var prog map[string]*ProgressoGC
	var cur cursorGC
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var err error
		x, prog, err = lerExecucao(tx.QueryRow(ctx, `UPDATE migracao_gc_execucoes SET status = 'executando', atualizado_em = now() WHERE id = $1 RETURNING `+colsExecucao, id))
		if err != nil {
			return err
		}
		var cb []byte
		if err := tx.QueryRow(ctx, `SELECT cursor FROM migracao_gc_execucoes WHERE id = $1`, id).Scan(&cb); err != nil {
			return err
		}
		return db.DecodificarJSON(cb, &cur, "migracao_gc_execucoes.cursor")
	})
	if err != nil {
		slog.Error("migração GC: não foi possível começar a execução", "execucao", id, "err", err)
		return
	}
	cli, err := s.cliente(ctx, 0)
	if err != nil {
		s.interromper(ctx, id, mensagemGC(err))
		return
	}
	pr := authctx.Atual(ctx)
	r := s.novaRodada(id, x.Opcoes, x.MapaLojas, pr.LojaID)
	defs := recursosEmOrdem(x.Recursos)
	for _, d := range defs {
		if d.Chave == "clientes" || d.Chave == "fornecedores" || d.Chave == "transportadoras" {
			if err := s.cad.GarantirConfig(ctx); err != nil {
				s.interromper(ctx, id, "Não foi possível preparar os cadastros. Use «Retomar».")
				return
			}
			break
		}
	}
	hoje := time.Now()
	salvar := func(tx pgx.Tx, novo cursorGC, erros []ErroGC) error {
		if err := gravarErros(ctx, tx, id, erros); err != nil {
			return err
		}
		pb, _ := json.Marshal(prog)
		cb, _ := json.Marshal(novo)
		_, err := tx.Exec(ctx, `UPDATE migracao_gc_execucoes SET progresso = $2, cursor = $3, qtd_erros = qtd_erros + $4, atualizado_em = now() WHERE id = $1`, id, pb, cb, len(erros))
		return err
	}
	for i, d := range defs {
		p := prog[d.Chave]
		if p.Status == "concluido" {
			continue
		}
		p.Status = "executando"
		us := d.unidades(x.Opcoes, x.MapaLojas, hoje)
		ui, pag := 0, 1
		if cur.Recurso == d.Chave {
			ui, pag = cur.Unidade, max(cur.Pagina, 1)
		}
		for ; ui < len(us); ui, pag = ui+1, 1 {
			u := us[ui]
			uctx := ctxLoja(ctx, u.loja)
			for ; pag <= maxPaginasPorUnidade; pag++ {
				var cancelar bool
				if err := s.db.Tx(ctx, func(tx pgx.Tx) error {
					return tx.QueryRow(ctx, `SELECT cancelar FROM migracao_gc_execucoes WHERE id = $1`, id).Scan(&cancelar)
				}); err != nil {
					s.interromper(ctx, id, "Falha ao ler o andamento da migração. Use «Retomar».")
					return
				}
				if cancelar {
					s.finalizar(ctx, id, "cancelada", "Cancelada a pedido. O que já tinha entrado fica; os registros já migrados não entram em dobro numa nova execução.")
					return
				}
				pg, err := cli.Listar(ctx, d.caminho, u.q, pag, gc.LimitePagina)
				if err != nil {
					if errors.Is(err, gc.ErrPermissao) || errors.Is(err, gc.ErrNaoEncontrado) {
						// o recurso (ou a loja) não está liberado para os tokens: registra e segue para o próximo
						e := []ErroGC{{Recurso: d.Chave, LojaGC: u.lojaGC, Mensagem: mensagemGC(err)}}
						p.Erros++
						if err := s.db.Tx(ctx, func(tx pgx.Tx) error { return salvar(tx, cursorGC{Recurso: d.Chave, Unidade: ui + 1, Pagina: 1}, e) }); err != nil {
							s.interromper(ctx, id, "Falha ao gravar o andamento. Use «Retomar».")
							return
						}
						break
					}
					slog.Info("migração GC: execução interrompida", "execucao", id, "recurso", d.Chave, "pagina", pag, "erro", err)
					s.interromper(ctx, id, mensagemGC(err))
					return
				}
				if pag == 1 {
					if t := int(pg.Meta.TotalRegistros); t > 0 {
						p.Total += t
					} else {
						p.Total += len(pg.Itens)
					}
				}
				next := cursorGC{Recurso: d.Chave, Unidade: ui, Pagina: pag + 1}
				if !pg.Proxima {
					next = cursorGC{Recurso: d.Chave, Unidade: ui + 1, Pagina: 1}
				}
				err = s.db.Tx(uctx, func(tx pgx.Tx) error {
					c, erros, err := r.processarPagina(uctx, tx, d, u, pg.Itens)
					if err != nil {
						return err
					}
					p.Lidos += c.lidos
					p.Criados += c.criados
					p.Atualizados += c.atualizados
					p.Ignorados += c.ignorados
					p.Erros += c.erros
					return salvar(tx, next, erros)
				})
				if err != nil {
					slog.Error("migração GC: falha ao gravar uma página", "execucao", id, "recurso", d.Chave, "pagina", pag, "err", err)
					r.cache = itens.NovoCacheMigracao()
					s.interromper(ctx, id, "Falha ao gravar uma página da migração. Use «Retomar» para continuar dela.")
					return
				}
				if !pg.Proxima {
					break
				}
			}
		}
		p.Status = "concluido"
		proximo := cursorGC{}
		if i+1 < len(defs) {
			proximo = cursorGC{Recurso: defs[i+1].Chave, Pagina: 1}
		}
		if err := s.db.Tx(ctx, func(tx pgx.Tx) error { return salvar(tx, proximo, nil) }); err != nil {
			s.interromper(ctx, id, "Falha ao gravar o andamento. Use «Retomar».")
			return
		}
		cur = cursorGC{}
	}
	s.finalizar(ctx, id, "concluida", "")
}

func (s *Service) finalizar(ctx context.Context, id uuid.UUID, status, msg string) {
	if err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var erros int
		if err := tx.QueryRow(ctx, `SELECT qtd_erros FROM migracao_gc_execucoes WHERE id = $1`, id).Scan(&erros); err != nil {
			return err
		}
		if msg == "" {
			msg = "Migração concluída."
			if erros > 0 {
				msg = fmt.Sprintf("Migração concluída com %s: baixe o relatório, corrija no GestãoClick ou no Nitrous e rode de novo (o que já entrou não duplica).", pt.Plural(erros, "erro", "erros"))
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE migracao_gc_execucoes SET status = $2, mensagem = $3, concluido_em = now(), atualizado_em = now() WHERE id = $1`, id, status, msg); err != nil {
			return err
		}
		return audit.Log(ctx, tx, "migracao_gestaoclick", id, status, map[string]any{"erros": erros})
	}); err != nil {
		slog.Error("migração GC: não foi possível finalizar a execução", "execucao", id, "err", err)
	}
}

// ---------- Prévia ----------

type PreviaRecursoGC struct {
	Recurso    string   `json:"recurso"`
	Titulo     string   `json:"titulo"`
	Total      int      `json:"total" doc:"Registros no GestãoClick (soma das lojas ligadas)"`
	JaMigrados int      `json:"ja_migrados" doc:"Já trazidos numa execução anterior (não entram de novo)"`
	Amostra    int      `json:"amostra" doc:"Registros conferidos na prévia (a primeira página)"`
	Criar      int      `json:"criar"`
	Atualizar  int      `json:"atualizar"`
	Ignorar    int      `json:"ignorar"`
	Aguardam   int      `json:"aguardam" doc:"Dependem de um cadastro que ainda não foi migrado (entram se ele rodar antes)"`
	ComErro    int      `json:"com_erro"`
	Erros      []ErroGC `json:"erros"`
}

type PreviaGC struct {
	Recursos     []PreviaRecursoGC `json:"recursos"`
	LojasSemMapa []LojaGC          `json:"lojas_sem_mapa" doc:"Lojas do GestãoClick que não estão ligadas a uma loja do Nitrous (não são migradas)"`
	Avisos       []string          `json:"avisos"`
}

// PreviaGC conta o que há no GestãoClick e roda a primeira página de cada recurso numa transação desfeita no fim: mostra o que
// entraria, o que atualizaria e o que tem erro, sem gravar nada (a numeração é simulada, como na prévia da planilha).
func (s *Service) PreviaGC(ctx context.Context, in ExecucaoGCInput) (PreviaGC, error) {
	if err := s.validarExecucao(ctx, &in); err != nil {
		return PreviaGC{}, err
	}
	cli, err := s.cliente(ctx, 0)
	if err != nil {
		return PreviaGC{}, err
	}
	out := PreviaGC{Recursos: []PreviaRecursoGC{}, LojasSemMapa: []LojaGC{}, Avisos: []string{}}
	lojas, err := cli.Lojas(ctx)
	if err != nil {
		return out, apperr.Conflict(mensagemGC(err))
	}
	for _, l := range lojas {
		if _, ok := in.MapaLojas[l.ID.S()]; !ok {
			out.LojasSemMapa = append(out.LojasSemMapa, LojaGC{ID: l.ID.S(), Nome: l.Nome.S()})
		}
	}
	defs := recursosEmOrdem(in.Recursos)
	for _, d := range defs {
		if d.Chave == "clientes" || d.Chave == "fornecedores" || d.Chave == "transportadoras" {
			if err := s.cad.GarantirConfig(ctx); err != nil {
				return out, err
			}
			break
		}
	}
	for _, d := range defs {
		if d.Grupo == "historico" {
			out.Avisos = append(out.Avisos, "O histórico (vendas, compras, notas e financeiro quitado) entra só para consulta: não mexe no estoque, não lança no financeiro e não emite nota.")
			break
		}
	}
	for _, d := range defs {
		if d.Chave == "nfe" || d.Chave == "nfce" || d.Chave == "notas_entrada" {
			out.Avisos = append(out.Avisos, "A API do GestãoClick não entrega o XML das notas. Exporte os XMLs pelo GestãoClick e importe em Fiscal › Importar XML: eles se ligam ao histórico pela chave de acesso.")
			break
		}
	}
	pr := authctx.Atual(ctx)
	r := s.novaRodada(uuid.Nil, in.Opcoes, in.MapaLojas, pr.LojaID)
	sctx := db.ComSimulacao(ctx)
	hoje := time.Now()
	err = s.db.Tx(sctx, func(tx pgx.Tx) error {
		if err := db.Prazo(sctx, tx, prazoMigracao, prazoMigracao); err != nil { // a prévia busca cada página na API de fora com a transação aberta
			return err
		}
		for _, d := range defs {
			pv := PreviaRecursoGC{Recurso: d.Chave, Titulo: d.Titulo, Erros: []ErroGC{}}
			if err := tx.QueryRow(sctx, `SELECT count(*) FROM migracao_gc_ids WHERE recurso = $1`, d.Chave).Scan(&pv.JaMigrados); err != nil {
				return err
			}
			for i, u := range d.unidades(in.Opcoes, in.MapaLojas, hoje) {
				limite := 1
				if i == 0 {
					limite = gc.LimitePagina
				}
				pg, err := cli.Listar(sctx, d.caminho, u.q, 1, limite)
				if err != nil {
					if errors.Is(err, gc.ErrPermissao) || errors.Is(err, gc.ErrNaoEncontrado) {
						pv.ComErro++
						pv.Erros = append(pv.Erros, ErroGC{Recurso: d.Chave, LojaGC: u.lojaGC, Mensagem: mensagemGC(err)})
						continue
					}
					return apperr.Conflict(mensagemGC(err))
				}
				if t := int(pg.Meta.TotalRegistros); t > 0 {
					pv.Total += t
				} else {
					pv.Total += len(pg.Itens)
				}
				if i > 0 {
					continue
				}
				uctx := ctxLoja(sctx, u.loja)
				c, erros, err := r.processarPagina(uctx, tx, d, u, pg.Itens)
				if err != nil {
					return err
				}
				pv.Amostra += c.lidos
				pv.Criar += c.criados
				pv.Atualizar += c.atualizados
				pv.Ignorar += c.ignorados
				pv.Aguardam += c.aguardam
				pv.ComErro += c.erros - c.aguardam
				for _, e := range erros {
					if len(pv.Erros) < 50 && !strings.Contains(e.Mensagem, "ainda não migrado") {
						pv.Erros = append(pv.Erros, e)
					}
				}
			}
			out.Recursos = append(out.Recursos, pv)
		}
		return errDesfazer
	})
	if err != nil && !errors.Is(err, errDesfazer) {
		return out, err
	}
	return out, nil
}
