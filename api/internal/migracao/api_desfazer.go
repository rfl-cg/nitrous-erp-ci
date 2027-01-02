package migracao

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/estoque/movimento"
	"nitrous/api/internal/fechamento"
	"nitrous/api/internal/platform/anexo"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/eventos"
	"nitrous/api/internal/platform/jobs"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
	pt "nitrous/api/internal/platform/texto"
)

// «Desfazer a importação» (TROCA-78, lacuna L3 do roteiro da troca): estoque e contas em aberto entram uma única vez e não são
// atualizados. Para um recurso e uma loja, o que ainda está como entrou é desfeito (o saldo por um movimento de estorno, a conta
// pela exclusão do financeiro) e sai do mapa de ids, de modo que uma nova importação volte a trazer o que a origem tem hoje. O
// que foi mexido no Nitrous fica, com o motivo. Histórico, cadastros e fotos nunca são tocados. Roda na mesma fila das
// importações (uma por vez na empresa), em blocos, e pode ser retomado ou repetido sem desfazer nada duas vezes.

const (
	tipoDesfazer    = "desfazer"
	blocoDesfazer   = 100
	maxBloqueadosUI = 200
)

// permsDeDesfazer: as da importação de cada recurso mais a de retirar o que ela lançou. A prévia, que não grava nada, pede a da
// importação (a primeira de cada lista) e, nas contas, a de ver; desfazer e retomar pedem as duas.
var permsDeDesfazer = map[string][]string{
	"estoque":        {"estoque.ajustes.criar", "estoque.ajustes.zerar"},
	"contas_receber": {"financeiro.receber.criar", "financeiro.receber.excluir"},
	"contas_pagar":   {"financeiro.pagar.criar", "financeiro.pagar.excluir"},
}

// DesfazerAlvo é o recurso e a loja cuja importação será desfeita.
type DesfazerAlvo struct {
	Recurso string    `json:"recurso" enum:"estoque,contas_receber,contas_pagar"`
	LojaID  uuid.UUID `json:"loja_id" format:"uuid" doc:"Loja do Nitrous"`
}

// DesfazerInput é o pedido de desfazer: exige o nome da loja digitado e o motivo.
type DesfazerInput struct {
	DesfazerAlvo
	Confirmacao string `json:"confirmacao" maxLength:"200" doc:"Nome da loja, digitado para confirmar"`
	Motivo      string `json:"motivo" maxLength:"300" doc:"Por que a importação está sendo desfeita"`
}

// DesfazerItem é um registro que não será desfeito.
type DesfazerItem struct {
	ID         uuid.UUID  `json:"id" doc:"Produto (estoque) ou lançamento (contas)"`
	Ref        string     `json:"ref" doc:"Nome do produto, ou número e descrição da conta"`
	Codigo     string     `json:"codigo,omitempty" required:"false"`
	FotoID     *uuid.UUID `json:"foto_id,omitempty" required:"false"`
	Quantidade string     `json:"quantidade,omitempty" required:"false" doc:"Estoque: saldo importado"`
	Valor      string     `json:"valor,omitempty" required:"false" doc:"Contas: valor"`
	Vencimento string     `json:"vencimento,omitempty" required:"false"`
	Motivo     string     `json:"motivo"`
}

// DesfazerMotivo soma os registros que não serão desfeitos pelo mesmo motivo.
type DesfazerMotivo struct {
	Motivo     string `json:"motivo"`
	Quantidade int    `json:"quantidade"`
}

// DesfazerPrevia é o que o desfazer faria agora, sem gravar nada.
type DesfazerPrevia struct {
	Recurso     string           `json:"recurso" enum:"estoque,contas_receber,contas_pagar"`
	Titulo      string           `json:"titulo"`
	LojaID      uuid.UUID        `json:"loja_id"`
	LojaNome    string           `json:"loja_nome"`
	Total       int              `json:"total" doc:"Registros importados nesta loja que ainda estão no mapa"`
	Desfazer    int              `json:"desfazer"`
	NaoDesfazer int              `json:"nao_desfazer"`
	Quantidade  string           `json:"quantidade" doc:"Estoque: soma das quantidades que serão estornadas"`
	Valor       string           `json:"valor" doc:"Contas: soma dos valores que serão retirados"`
	Motivos     []DesfazerMotivo `json:"motivos"`
	Bloqueados  []DesfazerItem   `json:"bloqueados" doc:"Os primeiros que não serão desfeitos; o relatório da execução lista todos"`
}

// DesfazimentoGC é uma execução de «Desfazer a importação»: «criados» do andamento são os desfeitos, «ignorados» os que ficaram.
type DesfazimentoGC struct {
	ExecucaoGC
	LojaID   uuid.UUID `json:"loja_id"`
	LojaNome string    `json:"loja_nome"`
	Motivo   string    `json:"motivo"`
}

type dadosDesfazer struct {
	LojaID uuid.UUID `json:"loja_id"`
	Loja   string    `json:"loja"`
	Motivo string    `json:"motivo"`
}

// alvoDesfazer é um registro candidato: item do estoque ou lançamento.
type alvoDesfazer struct {
	id         uuid.UUID
	ref        string
	codigo     string
	qtd        decimal.Decimal
	custo      decimal.Decimal
	valor      decimal.Decimal
	vencimento string
	motivo     string // vazio = pode ser desfeito
	// estoque
	pai  uuid.UUID
	orig uuid.UUID // execução que lançou o saldo (lotes voltam por ela)
}

func (s *Service) exigirDesfazer(ctx context.Context, a DesfazerAlvo, soPrevia bool) error {
	if err := perms.Require(ctx, "migracao.executar"); err != nil {
		return err
	}
	ps, ok := permsDeDesfazer[a.Recurso]
	if !ok {
		return apperr.Invalid(map[string]string{"recurso": "Só é possível desfazer a importação de estoque, contas a receber ou contas a pagar."})
	}
	if soPrevia {
		ps = []string{ps[0]}
		if a.Recurso != "estoque" { // a prévia mostra número, vencimento e valor das contas
			ps = append(ps, "financeiro."+strings.TrimPrefix(a.Recurso, "contas_")+".ver")
		}
	}
	for _, p := range ps {
		if err := perms.Require(ctx, p); err != nil {
			return err
		}
	}
	return nil
}

// candidatos lista, em ordem de id e depois de «depois», os registros importados do recurso na loja, cada um já com o motivo que
// impede desfazer. É a mesma leitura da prévia e da execução. limite 0 = todos.
func (s *Service) candidatos(ctx context.Context, tx pgx.Tx, a DesfazerAlvo, depois uuid.UUID, limite int) ([]alvoDesfazer, error) {
	if err := perms.RequireLoja(ctx, tx, a.LojaID); err != nil {
		return nil, err
	}
	var lim any
	if limite > 0 {
		lim = limite
	}
	if a.Recurso == "estoque" {
		return candidatosDoEstoque(ctx, tx, a.LojaID, depois, lim)
	}
	tipo := strings.TrimPrefix(a.Recurso, "contas_")
	rows, err := tx.Query(ctx, `SELECT l.id, 'nº ' || l.numero, coalesce(l.descricao, ''), l.valor, l.vencimento::text
		FROM lancamentos l
		WHERE l.id IN (SELECT nitrous_id FROM migracao_gc_ids WHERE recurso = $1) AND l.loja_id = $2 AND l.tipo = $3 AND l.id > $4
		ORDER BY l.id LIMIT $5`, a.Recurso, a.LojaID, tipo, depois, lim)
	if err != nil {
		return nil, err
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (alvoDesfazer, error) {
		var x alvoDesfazer
		var desc string
		err := r.Scan(&x.id, &x.ref, &desc, &x.valor, &x.vencimento)
		if desc != "" {
			x.ref += " · " + desc
		}
		return x, err
	})
	if err != nil {
		return nil, err
	}
	ids := make([]uuid.UUID, len(out))
	for i, x := range out {
		ids[i] = x.id
	}
	motivos, err := s.fin.ImpedimentosDeDesfazerTx(ctx, tx, ids)
	if err != nil {
		return nil, err
	}
	// depois da conferência: ligar a rede do escopo antes esconderia dela as linhas de fora, que pareceriam livres
	fora, err := s.fin.ForaDoAcessoTx(ctx, tx, tipo, ids)
	if err != nil {
		return nil, err
	}
	for i := range out {
		out[i].motivo = motivos[out[i].id]
		if fora[out[i].id] {
			out[i] = alvoDesfazer{id: out[i].id, ref: "Conta fora do seu acesso", motivo: motivoForaDoAcesso}
		}
	}
	return out, nil
}

const motivoForaDoAcesso = "Fora do seu acesso."

// candidatosDoEstoque: itens com saldo importado pela API ainda lançado na loja (o lançado por planilha não entra).
func candidatosDoEstoque(ctx context.Context, tx pgx.Tx, loja, depois uuid.UUID, lim any) ([]alvoDesfazer, error) {
	rows, err := tx.Query(ctx, `WITH mv AS (
			SELECT m.item_id,
				sum(CASE m.origem WHEN 'migracao' THEN m.quantidade ELSE -m.quantidade END) saldo,
				(array_agg(m.custo_unit ORDER BY m.created_at DESC, m.id DESC) FILTER (WHERE m.origem = 'migracao'))[1] custo,
				(array_agg(x.id ORDER BY m.created_at DESC, m.id DESC) FILTER (WHERE m.origem = 'migracao'))[1] orig,
				max(m.created_at) FILTER (WHERE m.origem = 'migracao') importado_em
			FROM estoque_movimentos m LEFT JOIN migracao_gc_execucoes x ON x.id = m.origem_id AND x.tipo = 'migracao'
			WHERE m.loja_id = $1 AND m.origem IN ('migracao', 'estorno_migracao') AND m.item_id > $2
			GROUP BY m.item_id)
		SELECT mv.item_id, i.nome || coalesce(' - ' || nullif(i.variacao, ''), ''), coalesce(i.codigo, ''), coalesce(i.pai_id, i.id), mv.saldo, coalesce(mv.custo, 0), mv.orig,
			CASE
				WHEN i.deleted_at IS NOT NULL THEN 'Produto excluído no Nitrous.'
				WHEN i.tipo <> 'produto' OR i.possui_variacoes THEN 'Produto deixou de ter estoque próprio (serviço ou produto com variações).'
				WHEN EXISTS (SELECT 1 FROM contagem_leituras l JOIN contagens c ON c.id = l.contagem_id WHERE c.loja_id = $1 AND c.status = 'aberta' AND l.item_id = mv.item_id)
					OR EXISTS (SELECT 1 FROM contagem_itens ci JOIN contagens c ON c.id = ci.contagem_id
						WHERE c.loja_id = $1 AND c.status = 'fechada' AND c.fechada_em > mv.importado_em AND ci.item_id = mv.item_id AND ci.contado IS NOT NULL)
					THEN 'Contado no Nitrous nesta loja: faça a contagem e ajuste o estoque.'
				WHEN EXISTS (SELECT 1 FROM custo_historico h WHERE h.loja_id = $1 AND h.item_id = mv.item_id AND h.origem = 'reavaliacao' AND h.created_at > mv.importado_em
						AND h.motivo IS DISTINCT FROM $5)
					THEN 'Custo reavaliado no Nitrous depois da importação.'
				WHEN EXISTS (SELECT 1 FROM estoque_movimentos o WHERE o.item_id = mv.item_id AND o.loja_id = $1 AND o.origem NOT IN ('migracao', 'estorno_migracao'))
					THEN 'Já teve movimento no Nitrous nesta loja: faça a contagem e ajuste o estoque.'
				WHEN coalesce((SELECT atual FROM item_lojas WHERE item_id = mv.item_id AND loja_id = $1), 0) <> mv.saldo
					THEN 'Saldo da loja diferente do importado: faça a contagem e ajuste o estoque.'
				WHEN i.controla_lote AND coalesce((SELECT sum(ll.atual) FROM item_lote_lojas ll JOIN item_lotes il ON il.id = ll.lote_id WHERE il.item_id = mv.item_id AND ll.loja_id = $1), 0) < mv.saldo
					THEN 'Saldo por lote menor que o importado: faça a contagem e ajuste o estoque.'
				WHEN $4::date <= (SELECT bloqueado_ate FROM periodo_bloqueios WHERE area = 'estoque') THEN 'Período de estoque fechado.'
				ELSE ''
			END
		FROM mv JOIN itens i ON i.id = mv.item_id
		WHERE mv.saldo > 0 AND mv.orig IS NOT NULL
		ORDER BY mv.item_id LIMIT $3`, loja, depois, lim, br.Hoje(), movimento.MotivoImportadoNovamente)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (alvoDesfazer, error) {
		var x alvoDesfazer
		err := r.Scan(&x.id, &x.ref, &x.codigo, &x.pai, &x.qtd, &x.custo, &x.orig, &x.motivo)
		return x, err
	})
}

// PreviaDesfazer diz quantos registros seriam desfeitos e quantos não, com o motivo. Não grava nada.
func (s *Service) PreviaDesfazer(ctx context.Context, a DesfazerAlvo) (DesfazerPrevia, error) {
	out := DesfazerPrevia{Recurso: a.Recurso, Titulo: tituloDe(a.Recurso), LojaID: a.LojaID, Motivos: []DesfazerMotivo{}, Bloqueados: []DesfazerItem{}}
	if err := s.exigirDesfazer(ctx, a, true); err != nil {
		return out, err
	}
	ctx = ctxLoja(ctx, a.LojaID)
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		nome, achou, err := db.NomeDe(ctx, tx, "lojas", a.LojaID)
		if err != nil {
			return err
		}
		if !achou {
			return apperr.Invalid(map[string]string{"loja_id": "Loja não encontrada."})
		}
		out.LojaNome = nome
		todos, err := s.candidatos(ctx, tx, a, uuid.Nil, 0)
		if err != nil {
			return err
		}
		qtd, valor := decimal.Zero, decimal.Zero
		porMotivo := map[string]int{}
		for _, x := range todos {
			if x.motivo == "" {
				out.Desfazer++
				qtd, valor = qtd.Add(x.qtd), valor.Add(x.valor)
				continue
			}
			out.NaoDesfazer++
			porMotivo[x.motivo]++
			if x.motivo != motivoForaDoAcesso && len(out.Bloqueados) < maxBloqueadosUI {
				it := DesfazerItem{ID: x.id, Ref: x.ref, Codigo: x.codigo, Motivo: x.motivo, Vencimento: x.vencimento}
				if a.Recurso == "estoque" {
					it.Quantidade = x.qtd.String()
				} else {
					it.Valor = x.valor.StringFixed(2)
				}
				out.Bloqueados = append(out.Bloqueados, it)
			}
		}
		out.Total, out.Quantidade, out.Valor = len(todos), qtd.String(), valor.StringFixed(2)
		for _, m := range slices.Sorted(maps.Keys(porMotivo)) {
			out.Motivos = append(out.Motivos, DesfazerMotivo{Motivo: m, Quantidade: porMotivo[m]})
		}
		if a.Recurso == "estoque" {
			return anexo.PreencherFotos(ctx, tx, out.Bloqueados, func(i *DesfazerItem) (uuid.UUID, **uuid.UUID) { return i.ID, &i.FotoID })
		}
		return nil
	})
	return out, err
}

// IniciarDesfazer confere a confirmação, guarda a execução e a começa em segundo plano (uma por vez, junto das importações).
func (s *Service) IniciarDesfazer(ctx context.Context, in DesfazerInput) (DesfazimentoGC, error) {
	if err := s.exigirDesfazer(ctx, in.DesfazerAlvo, false); err != nil {
		return DesfazimentoGC{}, err
	}
	motivo := strings.TrimSpace(in.Motivo)
	if motivo == "" {
		return DesfazimentoGC{}, apperr.Invalid(map[string]string{"motivo": "Informe o motivo."})
	}
	pr := authctx.Atual(ctx)
	id := uuid.Must(uuid.NewV7())
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		nome, achou, err := db.NomeDe(ctx, tx, "lojas", in.LojaID)
		if err != nil {
			return err
		}
		if !achou {
			return apperr.Invalid(map[string]string{"loja_id": "Loja não encontrada."})
		}
		if br.Normalize(strings.TrimSpace(in.Confirmacao)) != br.Normalize(nome) {
			return apperr.Invalid(map[string]string{"confirmacao": "Digite o nome da loja exatamente como aparece."})
		}
		if err := perms.RequireLoja(ctx, tx, in.LojaID); err != nil {
			return err
		}
		if err := s.recuperarExecucoes(ctx, tx); err != nil {
			return err
		}
		if err := semExecucaoAtiva(ctx, tx); err != nil {
			return err
		}
		var pela bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM migracao_gc_execucoes WHERE tipo = 'migracao' AND status = 'interrompida' AND $1 = ANY(recursos))`, in.Recurso).Scan(&pela); err != nil {
			return err
		}
		if pela {
			return apperr.Conflict("Há uma migração interrompida com este recurso. Retome-a ou cancele-a antes de desfazer a importação.")
		}
		dados, _ := json.Marshal(dadosDesfazer{LojaID: in.LojaID, Loja: nome, Motivo: motivo})
		// a prévia guardada é de antes: deixa de valer
		if _, err := tx.Exec(ctx, `DELETE FROM migracao_gc_execucoes WHERE tipo = 'previa'`); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO migracao_gc_execucoes (id, tenant_id, tipo, recursos, resultado, criado_por, criado_por_nome)
			VALUES ($1, app_tenant(), $2, $3, $4, $5, $6)`, id, tipoDesfazer, []string{in.Recurso}, dados, num.UUIDOuNil(pr.AtorID()), pr.Nome)
		if err = db.UnicaEmConflito(err, msgOperacaoAtiva); err != nil {
			return err
		}
		return audit.Log(ctx, tx, "migracao_gestaoclick", id, "desfazer_iniciado", map[string]any{"recurso": in.Recurso, "loja_id": in.LojaID, "motivo": motivo})
	})
	if err != nil {
		return DesfazimentoGC{}, err
	}
	s.iniciarDesfazer(ctx, id)
	return s.ObterDesfazimento(ctx, id)
}

const msgOperacaoAtiva = "Há uma migração ou uma importação sendo desfeita nesta empresa. Acompanhe-a ou cancele-a antes."

// semExecucaoAtiva trava a fila: só uma migração ou um desfazer por vez.
func semExecucaoAtiva(ctx context.Context, tx pgx.Tx) error {
	var tipo string
	err := tx.QueryRow(ctx, `SELECT tipo FROM migracao_gc_execucoes WHERE tipo <> 'previa' AND status IN ('pendente','executando') LIMIT 1 FOR UPDATE`).Scan(&tipo)
	if err == pgx.ErrNoRows {
		return nil
	}
	if err != nil {
		return err
	}
	if tipo == tipoDesfazer {
		return apperr.Conflict("Há uma importação sendo desfeita nesta empresa. Aguarde a conclusão ou cancele-a antes.")
	}
	return apperr.Conflict("Já há uma migração do GestãoClick em andamento nesta empresa. Acompanhe-a ou cancele-a antes.")
}

func (s *Service) iniciarDesfazer(ctx context.Context, id uuid.UUID) {
	bg := eventos.SemEventos(context.WithoutCancel(ctx))
	fim, ok := s.gc.rodando.Iniciar(id)
	if !ok {
		return
	}
	jobs.Go(ctx, "migração GC: desfazer", func() {
		defer fim()
		defer jobs.Proteger(bg, "migração GC: o desfazer parou por pânico", func(any) {
			s.interromper(bg, id, "A operação parou por um erro inesperado. Use «Retomar» para continuar de onde parou.")
		}, "execucao", id)
		s.rodarDesfazer(bg, id)
	})
}

type cursorDesfazer struct {
	Ultimo uuid.UUID `json:"ultimo"`
}

// rodarDesfazer anda em blocos de id crescente: o bloco, o mapa de ids, o andamento e o cursor gravam na mesma transação.
func (s *Service) rodarDesfazer(ctx context.Context, id uuid.UUID) {
	var dados dadosDesfazer
	var recurso string
	var p ProgressoGC
	var cur cursorDesfazer
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		x, prog, err := lerExecucao(tx.QueryRow(ctx, `UPDATE migracao_gc_execucoes SET status = 'executando', atualizado_em = now() WHERE id = $1 AND tipo = $2 RETURNING `+colsExecucao, id, tipoDesfazer))
		if err != nil {
			return err
		}
		recurso = x.Recursos[0]
		if v := prog[recurso]; v != nil {
			p = *v
		}
		var d, c []byte
		if err := tx.QueryRow(ctx, `SELECT resultado, cursor FROM migracao_gc_execucoes WHERE id = $1`, id).Scan(&d, &c); err != nil {
			return err
		}
		if err := db.DecodificarJSON(d, &dados, "migracao_gc_execucoes.resultado"); err != nil {
			return err
		}
		return db.DecodificarJSON(c, &cur, "migracao_gc_execucoes.cursor")
	})
	if err != nil {
		slog.ErrorContext(ctx, "migração GC: não foi possível começar a desfazer", "execucao", id, "err", err)
		return
	}
	alvo := DesfazerAlvo{Recurso: recurso, LojaID: dados.LojaID}
	ctx = ctxLoja(ctx, dados.LojaID)
	p.Recurso, p.Titulo, p.Status = recurso, tituloDe(recurso), "executando"
	// o que já passou mais o que falta
	if err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		resto, err := s.candidatos(ctx, tx, alvo, cur.Ultimo, 0)
		p.Total = p.Lidos + len(resto)
		return err
	}); err != nil {
		s.interromper(ctx, id, mensagemDaFalha(err))
		return
	}
	r := s.novaRodada(id, OpcoesGC{}, nil, dados.LojaID)
	for {
		var cancelar, acabou bool
		novo, antes := cur, p
		err := s.db.Tx(ctx, func(tx pgx.Tx) error {
			if err := db.Prazo(ctx, tx, prazoMigracao, prazoMigracao); err != nil {
				return err
			}
			if err := tx.QueryRow(ctx, `SELECT cancelar FROM migracao_gc_execucoes WHERE id = $1`, id).Scan(&cancelar); err != nil || cancelar {
				return err
			}
			bloco, err := s.blocoTravado(ctx, tx, alvo, cur.Ultimo)
			if err != nil {
				return err
			}
			if acabou = len(bloco) == 0; acabou {
				p.Status = "concluido"
			}
			erros := []ErroGC{}
			for _, x := range bloco {
				motivo := x.motivo
				if motivo == "" {
					perr := db.ComSavepoint(ctx, tx, func(sp pgx.Tx) error { return s.desfazerUm(ctx, sp, r, alvo, dados, x) })
					if db.FalhaDoSavepoint(perr) {
						return perr
					}
					if ae, ok := apperr.As(perr); ok {
						motivo = ae.Msg
						if motivo == "" {
							motivo = "Não foi possível desfazer este registro."
						}
					} else if perr != nil {
						return perr
					}
				}
				p.Lidos++
				if motivo == "" {
					p.Criados++
				} else {
					p.Ignorados++
					erros = append(erros, ErroGC{Recurso: recurso, ExternoID: x.codigo, Ref: pt.Limitar(x.ref, 200), Mensagem: motivo})
				}
				novo.Ultimo = x.id
			}
			if err := gravarErros(ctx, tx, id, erros); err != nil {
				return err
			}
			pb, _ := json.Marshal(map[string]*ProgressoGC{recurso: &p})
			cb, _ := json.Marshal(novo)
			_, err = tx.Exec(ctx, `UPDATE migracao_gc_execucoes SET progresso = $2, cursor = $3, qtd_erros = qtd_erros + $4, atualizado_em = now() WHERE id = $1`, id, pb, cb, len(erros))
			return err
		})
		if err != nil {
			p = antes
			slog.ErrorContext(ctx, "migração GC: falha ao desfazer um bloco", "execucao", id, "err", err)
			s.interromper(ctx, id, mensagemDaFalha(err))
			return
		}
		cur = novo
		if cancelar {
			s.finalizar(ctx, id, "cancelada", "Cancelada a pedido. O que já foi desfeito permanece desfeito; o restante continua como estava.")
			return
		}
		if acabou {
			break
		}
	}
	msg := fmt.Sprintf("Importação desfeita: %s.", pt.Plural(p.Criados, "registro", "registros"))
	if p.Ignorados > 0 {
		msg += " " + pt.Plural(p.Ignorados, "registro não foi desfeito", "registros não foram desfeitos") + ": consulte o relatório."
	}
	s.finalizar(ctx, id, "concluida", msg)
}

// blocoTravado lê o próximo bloco, trava o que mexeria nele e confere de novo: vale a segunda leitura. Quem mudou a conta, o saldo
// ou a contagem entre as duas é visto; quem chega depois espera o fim do bloco.
func (s *Service) blocoTravado(ctx context.Context, tx pgx.Tx, a DesfazerAlvo, depois uuid.UUID) ([]alvoDesfazer, error) {
	bloco, err := s.candidatos(ctx, tx, a, depois, blocoDesfazer)
	if err != nil || len(bloco) == 0 {
		return bloco, err
	}
	ids := make([]uuid.UUID, len(bloco))
	for i, x := range bloco {
		ids[i] = x.id
	}
	if a.Recurso == "estoque" {
		// a contagem aberta primeiro, na mesma ordem de quem a fecha (contagem, depois saldo)
		if _, err := tx.Exec(ctx, `SELECT 1 FROM contagens WHERE loja_id = $1 AND status = 'aberta' ORDER BY id FOR UPDATE`, a.LojaID); err != nil {
			return nil, err
		}
		err = movimento.TravarSaldos(ctx, tx, a.LojaID, ids)
	} else {
		err = s.fin.TravarImportadasTx(ctx, tx, ids)
	}
	if err != nil {
		return nil, err
	}
	agora, err := s.candidatos(ctx, tx, a, depois, blocoDesfazer)
	if err != nil {
		return nil, err
	}
	conferidos := make(map[uuid.UUID]alvoDesfazer, len(agora))
	for _, x := range agora {
		conferidos[x.id] = x
	}
	for i, x := range bloco {
		if novo, ok := conferidos[x.id]; ok {
			bloco[i] = novo
		} else {
			bloco[i].motivo = "Alterado no Nitrous durante a operação."
		}
	}
	return bloco, nil
}

func mensagemDaFalha(err error) string {
	if ae, ok := apperr.As(err); ok && ae.Msg != "" {
		return ae.Msg + " Use «Retomar» para continuar."
	}
	return "Falha ao desfazer a importação. Use «Retomar» para continuar de onde parou."
}

// desfazerUm desfaz um registro e o libera no mapa de ids.
func (s *Service) desfazerUm(ctx context.Context, tx pgx.Tx, r *rodada, a DesfazerAlvo, d dadosDesfazer, x alvoDesfazer) error {
	if a.Recurso != "estoque" {
		if err := s.fin.ExcluirImportadoTx(ctx, tx, strings.TrimPrefix(a.Recurso, "contas_"), x.id); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `DELETE FROM migracao_gc_ids WHERE recurso = $1 AND nitrous_id = $2`, a.Recurso, x.id)
		return err
	}
	if err := fechamento.ConferirDia(ctx, tx, fechamento.Estoque, br.Hoje()); err != nil {
		return err
	}
	editado, err := r.editado(ctx, tx, x.pai)
	if err != nil {
		return err
	}
	// os lotes voltam por onde a importação entrou
	if _, err := movimento.Aplicar(ctx, tx, movimento.Mov{LojaID: a.LojaID, ItemID: x.id, Tipo: movimento.Saida, Qtd: x.qtd, Custo: x.custo, Origem: "estorno_migracao", OrigemID: &r.execID,
		DocID: &x.orig, DeDoc: true, Desc: pt.Limitar("Importação do GestãoClick desfeita: "+d.Motivo, 200)}); err != nil {
		return err
	}
	// o mapa do estoque é por produto, variação e loja do GestãoClick: libera as chaves das lojas que levavam a esta
	if _, err := tx.Exec(ctx, `DELETE FROM migracao_gc_ids WHERE recurso = 'estoque' AND nitrous_id = $1 AND split_part(externo_id, '@', 2) IN (
			SELECT m.key FROM migracao_gc_execucoes e, jsonb_each_text(e.mapa_lojas) m WHERE e.tipo = 'migracao' AND m.value = $2::text)`, x.id, a.LojaID); err != nil {
		return err
	}
	if !editado {
		return r.marcar(ctx, tx, x.pai) // o estorno não é uma edição da pessoa
	}
	return nil
}

// ---------- Acompanhar ----------

const colsDesfazimento = colsExecucao + `, resultado`

func lerDesfazimento(r pgx.Row) (DesfazimentoGC, error) {
	var out DesfazimentoGC
	var dados []byte
	x, _, err := lerExecucao(linhaComExtra{r, &dados})
	if err != nil {
		return out, err
	}
	var d dadosDesfazer
	if err := db.DecodificarJSON(dados, &d, "migracao_gc_execucoes.resultado"); err != nil {
		return out, err
	}
	return DesfazimentoGC{ExecucaoGC: x, LojaID: d.LojaID, LojaNome: d.Loja, Motivo: d.Motivo}, nil
}

// linhaComExtra lê as colunas da execução e mais uma no fim, sem repetir a leitura de lerExecucao.
type linhaComExtra struct {
	r     pgx.Row
	extra *[]byte
}

func (l linhaComExtra) Scan(dest ...any) error { return l.r.Scan(append(dest, l.extra)...) }

// ObterDesfazimento é uma execução de desfazer, com os primeiros registros que ficaram.
func (s *Service) ObterDesfazimento(ctx context.Context, id uuid.UUID) (DesfazimentoGC, error) {
	if err := perms.Require(ctx, "migracao.executar"); err != nil {
		return DesfazimentoGC{}, err
	}
	var out DesfazimentoGC
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := s.recuperarExecucoes(ctx, tx); err != nil {
			return err
		}
		x, err := lerDesfazimento(tx.QueryRow(ctx, `SELECT `+colsDesfazimento+` FROM migracao_gc_execucoes WHERE id = $1 AND tipo = 'desfazer'`, id))
		if err == pgx.ErrNoRows {
			return apperr.NotFound("Operação")
		}
		if err != nil {
			return err
		}
		x.Erros, err = errosDaExecucao(ctx, tx, id, maxTela)
		out = x
		return err
	})
	return out, err
}

// ListarDesfazimentos são as últimas execuções de desfazer.
func (s *Service) ListarDesfazimentos(ctx context.Context) ([]DesfazimentoGC, error) {
	if err := perms.Require(ctx, "migracao.executar"); err != nil {
		return nil, err
	}
	out := []DesfazimentoGC{}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := s.recuperarExecucoes(ctx, tx); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT `+colsDesfazimento+` FROM migracao_gc_execucoes WHERE tipo = 'desfazer' ORDER BY created_at DESC LIMIT 10`)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			x, err := lerDesfazimento(rows)
			if err != nil {
				return err
			}
			out = append(out, x)
		}
		return rows.Err()
	})
	return out, err
}

// CancelarDesfazimento para depois do bloco em andamento.
func (s *Service) CancelarDesfazimento(ctx context.Context, id uuid.UUID) (DesfazimentoGC, error) {
	if err := s.cancelarExecucao(ctx, id, tipoDesfazer); err != nil {
		return DesfazimentoGC{}, err
	}
	return s.ObterDesfazimento(ctx, id)
}

// RetomarDesfazimento continua de onde parou. Recusado se houve importação depois: o que ela trouxe não pode ser desfeito junto.
func (s *Service) RetomarDesfazimento(ctx context.Context, id uuid.UUID) (DesfazimentoGC, error) {
	if err := perms.Require(ctx, "migracao.executar"); err != nil {
		return DesfazimentoGC{}, err
	}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := s.recuperarExecucoes(ctx, tx); err != nil {
			return err
		}
		x, err := lerDesfazimento(tx.QueryRow(ctx, `SELECT `+colsDesfazimento+` FROM migracao_gc_execucoes WHERE id = $1 AND tipo = 'desfazer' FOR UPDATE`, id))
		if err == pgx.ErrNoRows {
			return apperr.NotFound("Operação")
		}
		if err != nil {
			return err
		}
		if x.Status != "interrompida" {
			return apperr.Conflict("Só uma operação interrompida pode ser retomada.")
		}
		if err := s.exigirDesfazer(ctx, DesfazerAlvo{Recurso: x.Recursos[0], LojaID: x.LojaID}, false); err != nil {
			return err
		}
		if err := semExecucaoAtiva(ctx, tx); err != nil {
			return err
		}
		var depois bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM migracao_gc_execucoes WHERE tipo = 'migracao' AND created_at > $1 AND $2 = ANY(recursos))`, x.CriadoEm, x.Recursos[0]).Scan(&depois); err != nil {
			return err
		}
		if depois {
			return apperr.Conflict("Houve uma nova importação deste recurso depois desta operação. Gere uma nova prévia de «Desfazer a importação».")
		}
		_, err = tx.Exec(ctx, `UPDATE migracao_gc_execucoes SET status = 'pendente', cancelar = false, mensagem = '', atualizado_em = now() WHERE id = $1`, id)
		if err = db.UnicaEmConflito(err, msgOperacaoAtiva); err != nil {
			return err
		}
		return audit.Log(ctx, tx, "migracao_gestaoclick", id, "desfazer_retomado", nil)
	})
	if err != nil {
		return DesfazimentoGC{}, err
	}
	s.iniciarDesfazer(ctx, id)
	return s.ObterDesfazimento(ctx, id)
}

// MascararDesfazer tira da prévia entregue a um agente a descrição das contas, que pode trazer nomes de pessoas.
func MascararDesfazer(p DesfazerPrevia) DesfazerPrevia {
	if p.Recurso == "estoque" {
		return p
	}
	p.Bloqueados = slices.Clone(p.Bloqueados)
	for i := range p.Bloqueados {
		p.Bloqueados[i].Ref, _, _ = strings.Cut(p.Bloqueados[i].Ref, " · ")
	}
	return p
}
