package notas

import (
	"context"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/espera"
	"nitrous/api/internal/platform/jobs"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/texto"
)

// Emissão em lote a partir das vendas selecionadas (YT-07). O lote e o resultado de cada venda ficam gravados
// (notas_lotes e notas_lote_itens); a fila roda no servidor, uma venda por vez, e sobrevive ao fechamento da aba.
// Cada venda passa pelos mesmos caminhos da nota avulsa: GerarDeVenda (validações, natureza, numeração) e Emitir
// (reserva, contingência, CSC e QR Code, eventos). O lote não repete regra nenhuma: só ordena, isola o erro de cada
// venda e registra o resultado. Uma venda que já tem nota ativa não gera outra (idempotência).

const (
	maxVendasLote = 200
	// Falhas de comunicação seguidas com a SEFAZ que pausam a fila (a venda não vira rejeitada: continua na fila).
	falhasSeguidasPausam = 3
	// A sondagem do status do serviço vale por este tempo dentro do lote (por loja e modelo).
	validadeStatusLote = 60 * time.Second
	// Um lote «em andamento» sem batimento há mais que isto perdeu o processo que o rodava (reinício, queda).
	lotePerdidoApos = 5 * time.Minute
)

type LoteNotasInput struct {
	Modelo    int         `json:"modelo" enum:"55,65" doc:"55 = NF-e, 65 = NFC-e"`
	PedidoIDs []uuid.UUID `json:"pedido_ids" minItems:"1" maxItems:"200" doc:"Vendas selecionadas (repetidas contam uma vez)"`
	Emitir    *bool       `json:"emitir,omitempty" required:"false" doc:"Padrão verdadeiro: gera a nota e envia à SEFAZ. Falso: apenas gera os rascunhos"`
}

type LoteNotasItem struct {
	ID          uuid.UUID  `json:"id"`
	PedidoID    uuid.UUID  `json:"pedido_id"`
	LojaID      uuid.UUID  `json:"loja_id"`
	LojaNome    string     `json:"loja_nome"`
	NumeroVenda *int64     `json:"numero_venda"`
	ClienteNome string     `json:"cliente_nome"`
	Status      string     `json:"status" enum:"pendente,processando,autorizada,gerada,rejeitada,pulada,cancelada" doc:"autorizada: nota emitida; gerada: rascunho criado (sem emitir) ou NFC-e em contingência; rejeitada: não emitida (veja o motivo; é possível tentar novamente); pulada: a venda não precisava de nota; cancelada: o lote foi cancelado antes de processá-la"`
	NotaID      *uuid.UUID `json:"nota_id"`
	NotaNumero  *int64     `json:"nota_numero"`
	Motivo      string     `json:"motivo" doc:"Por que foi rejeitada ou pulada, ou o retorno da SEFAZ"`
	Tentativas  int        `json:"tentativas"`
}

type LoteNotasContagem struct {
	Total       int `json:"total"`
	Pendentes   int `json:"pendentes" doc:"Na fila ou sendo processadas agora"`
	Autorizadas int `json:"autorizadas"`
	Geradas     int `json:"geradas"`
	Rejeitadas  int `json:"rejeitadas"`
	Puladas     int `json:"puladas"`
	Canceladas  int `json:"canceladas"`
}

type LoteNotas struct {
	ID            uuid.UUID         `json:"id"`
	Modelo        int               `json:"modelo"`
	Emitir        bool              `json:"emitir"`
	Status        string            `json:"status" enum:"pendente,executando,concluido,cancelado,interrompido,pausado" doc:"interrompido: o servidor reiniciou durante o processamento; pausado: a fila parou por problema com a SEFAZ (veja pausa_motivo); nos dois casos, «tentar novamente» continua do ponto de parada"`
	PausaMotivo   string            `json:"pausa_motivo" doc:"Por que a fila parou (lote pausado)"`
	Cancelando    bool              `json:"cancelando" doc:"O cancelamento das pendentes foi solicitado; a venda em processamento ainda será concluída"`
	CriadoPorNome string            `json:"criado_por_nome"`
	CriadoEm      time.Time         `json:"criado_em"`
	ConcluidoEm   *time.Time        `json:"concluido_em"`
	PodeCancelar  bool              `json:"pode_cancelar" doc:"Há itens a cancelar e o usuário pode cancelá-los: permissão de criar notas e acesso às lojas de todas as vendas do lote"`
	Contagem      LoteNotasContagem `json:"contagem"`
	Itens         []LoteNotasItem   `json:"itens" doc:"Vazio na lista de lotes; consulte o lote"`
}

func (c *LoteNotasContagem) conta(status string) {
	c.Total++
	switch status {
	case "pendente", "processando":
		c.Pendentes++
	case "autorizada":
		c.Autorizadas++
	case "gerada":
		c.Geradas++
	case "rejeitada":
		c.Rejeitadas++
	case "pulada":
		c.Puladas++
	case "cancelada":
		c.Canceladas++
	}
}

// ---------- fila em memória (a trava de numeração de verdade está no banco: numeroPara e a reserva da emissão) ----------

type filaLote struct {
	rodando jobs.Registro // lotes que ESTE processo está rodando
	// locks só ordena os números dentro deste processo (um envio por vez por loja e modelo, mesmo com lotes diferentes).
	// Não é a garantia de segurança: com mais de uma instância da API, a numeração e a unicidade da nota vêm das travas do
	// banco (FOR UPDATE em fiscal_lojas na numeração e na reserva da emissão, índices únicos e a reserva de envio da nota).
	locks sync.Map     // "loja:modelo" → *sync.Mutex
	pausa atomic.Int64 // pausa entre vendas que foram à SEFAZ, em nanossegundos
	// fim é o contexto do processo (acaba no desligamento): os lotes em segundo plano páram com ele, mesmo sem a requisição.
	fim atomic.Pointer[context.Context]
}

// PararLotesCom faz os lotes em segundo plano pararem quando ctx acabar (desligamento do servidor): o lote que estava dormindo
// entre duas vendas acorda e fica «interrompido», e «tentar de novo» continua dali. Sem chamar isto, o lote só acaba sozinho.
func (s *Service) PararLotesCom(ctx context.Context) { s.lotes.fim.Store(&ctx) }

// ConfigurarPausaLote define a pausa entre duas vendas enviadas à SEFAZ dentro de um lote (padrão 1 s; zero desliga).
func (s *Service) ConfigurarPausaLote(d time.Duration) { s.lotes.pausa.Store(int64(d)) }

type chaveStatusLote struct{}

// statusLote guarda, durante um lote, o último resultado da sondagem do serviço da SEFAZ por loja e modelo.
type statusLote struct {
	mu sync.Mutex
	m  map[string]struct {
		fora bool
		em   time.Time
	}
}

func statusDoLote(ctx context.Context, loja uuid.UUID, modelo int) (fora, ok bool) {
	c, _ := ctx.Value(chaveStatusLote{}).(*statusLote)
	if c == nil {
		return false, false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	e, achou := c.m[fmt.Sprintf("%s:%d", loja, modelo)]
	if !achou || time.Since(e.em) > validadeStatusLote {
		return false, false
	}
	return e.fora, true
}

func guardarStatusDoLote(ctx context.Context, loja uuid.UUID, modelo int, fora bool) {
	c, _ := ctx.Value(chaveStatusLote{}).(*statusLote)
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.m[fmt.Sprintf("%s:%d", loja, modelo)] = struct {
		fora bool
		em   time.Time
	}{fora, time.Now()}
}

func (f *filaLote) trava(loja uuid.UUID, modelo int) *sync.Mutex {
	m, _ := f.locks.LoadOrStore(fmt.Sprintf("%s:%d", loja, modelo), &sync.Mutex{})
	return m.(*sync.Mutex)
}

// vendasEmOutroLote devolve as vendas que já esperam ou estão sendo processadas em outro lote do mesmo modelo
// (em andamento, pausado ou interrompido). O lote `exceto` não conta.
func vendasEmOutroLote(ctx context.Context, tx pgx.Tx, modelo int, ids []uuid.UUID, exceto uuid.UUID) (map[uuid.UUID]bool, error) {
	rows, err := tx.Query(ctx, `SELECT DISTINCT i.pedido_id FROM notas_lote_itens i JOIN notas_lotes l ON l.id = i.lote_id
		WHERE l.modelo = $1 AND l.id <> $3 AND l.status IN ('pendente','executando','pausado','interrompido') AND i.status IN ('pendente','processando') AND i.pedido_id = ANY($2)`, modelo, ids, exceto)
	if err != nil {
		return nil, err
	}
	usadas, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	if err != nil {
		return nil, err
	}
	out := map[uuid.UUID]bool{}
	for _, u := range usadas {
		out[u] = true
	}
	return out, nil
}

// ---------- criar ----------

func ExigirPermissoesLote(ctx context.Context, emitir bool) error {
	if err := perms.Require(ctx, "fiscal.notas.criar"); err != nil {
		return err
	}
	if err := perms.Require(ctx, "vendas.vendas.ver"); err != nil {
		return err
	}
	if emitir {
		return perms.Require(ctx, "fiscal.notas.emitir")
	}
	return nil
}

// CriarLoteNotas registra o lote e começa a processá-lo em segundo plano; devolve o lote como ficou (a fila anda sozinha).
func (s *Service) CriarLoteNotas(ctx context.Context, in LoteNotasInput) (LoteNotas, error) {
	if err := modeloValido(in.Modelo); err != nil {
		return LoteNotas{}, err
	}
	emitir := in.Emitir == nil || *in.Emitir
	if err := ExigirPermissoesLote(ctx, emitir); err != nil {
		return LoteNotas{}, err
	}
	ids := slices.Compact(slices.SortedFunc(slices.Values(in.PedidoIDs), func(a, b uuid.UUID) int { return strings.Compare(a.String(), b.String()) }))
	if len(ids) == 0 {
		return LoteNotas{}, apperr.Invalid(map[string]string{"pedido_ids": "Selecione ao menos uma venda."})
	}
	if len(ids) > maxVendasLote {
		return LoteNotas{}, apperr.Invalid(map[string]string{"pedido_ids": fmt.Sprintf("Um lote pode conter até %d vendas.", maxVendasLote)})
	}
	p := authctx.Atual(ctx)
	var id uuid.UUID
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		// Dois lotes criados juntos não podem pegar a mesma venda: a checagem abaixo roda uma empresa por vez.
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('notas_lote:' || app_tenant()::text, 0))`); err != nil {
			return err
		}
		if err := s.recuperarLotes(ctx, tx); err != nil {
			return err
		}
		type venda struct {
			id, loja uuid.UUID
			numero   *int64
			cliente  string
		}
		rows, err := tx.Query(ctx, `SELECT p.id, p.loja_id, p.numero_venda, coalesce(c.nome, '')
			FROM pedidos p LEFT JOIN pessoas c ON c.id = p.cliente_id
			WHERE p.id = ANY($1) AND p.deleted_at IS NULL ORDER BY p.loja_id, p.numero_venda NULLS LAST, p.created_at, p.id`, ids)
		if err != nil {
			return err
		}
		vendas, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (venda, error) {
			var v venda
			return v, r.Scan(&v.id, &v.loja, &v.numero, &v.cliente)
		})
		if err != nil {
			return err
		}
		if len(vendas) != len(ids) {
			return apperr.Invalid(map[string]string{"pedido_ids": "Alguma venda selecionada não existe ou foi excluída."})
		}
		var importadas bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM pedidos WHERE id = ANY($1) AND importado)`, ids).Scan(&importadas); err != nil {
			return err
		}
		if importadas {
			return apperr.Invalid(map[string]string{"pedido_ids": msgImportadoSemNota})
		}
		for _, v := range vendas {
			if err := perms.RequireLoja(ctx, tx, v.loja); err != nil {
				return err // uma venda de loja sem acesso recusa o lote inteiro (a lista só mostra as lojas do usuário)
			}
		}
		emUso, err := vendasEmOutroLote(ctx, tx, in.Modelo, ids, uuid.Nil)
		if err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `INSERT INTO notas_lotes (modelo, emitir, criado_por, criado_por_nome) VALUES ($1, $2, $3, $4) RETURNING id`,
			in.Modelo, emitir, num.UUIDOuNil(p.AtorID()), limpa(p.Nome, 120)).Scan(&id); err != nil {
			return err
		}
		pendentes := 0
		for i, v := range vendas {
			status, motivo := "pendente", ""
			if emUso[v.id] {
				status, motivo = "pulada", "Esta venda já está em outro lote em andamento."
			}
			if status == "pendente" {
				pendentes++
			}
			if _, err := tx.Exec(ctx, `INSERT INTO notas_lote_itens (lote_id, pedido_id, loja_id, ordem, numero_venda, cliente_nome, status, motivo) VALUES ($1,$2,$3,$4,$5,$6,$7,$8)`,
				id, v.id, v.loja, i+1, v.numero, limpa(v.cliente, 200), status, motivo); err != nil {
				return err
			}
		}
		if pendentes == 0 {
			if _, err := tx.Exec(ctx, `UPDATE notas_lotes SET status = 'concluido', concluido_em = now(), atualizado_em = now() WHERE id = $1`, id); err != nil {
				return err
			}
		}
		return audit.Log(ctx, tx, "nota_lote", id, "criado", map[string]any{"modelo": in.Modelo, "emitir": emitir, "vendas": len(vendas), "pendentes": pendentes})
	})
	if err != nil {
		return LoteNotas{}, err
	}
	s.iniciarLote(ctx, id)
	return s.lerLoteNotas(ctx, id) // quem pode criar vê o que criou, mesmo sem «fiscal.notas.ver»
}

// iniciarLote roda o lote em segundo plano com a identidade de quem o pediu (o contexto não é cancelado com a requisição).
func (s *Service) iniciarLote(ctx context.Context, id uuid.UUID) {
	bg := context.WithoutCancel(ctx)
	liberar, ok := s.lotes.rodando.Iniciar(id)
	if !ok {
		return
	}
	jobs.Go(ctx, "notas: lote de vendas", func() {
		defer liberar()
		defer jobs.Proteger(bg, "notas: lote parou por pânico", nil, "lote", id)
		if fim := s.lotes.fim.Load(); fim != nil {
			var cancelar context.CancelFunc
			bg, cancelar = context.WithCancel(bg)
			defer cancelar()
			defer context.AfterFunc(*fim, cancelar)()
		}
		s.rodarLote(bg, id)
	})
}

// ---------- rodar ----------

func (s *Service) rodarLote(ctx context.Context, id uuid.UUID) {
	var modelo int
	var emitir bool
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `UPDATE notas_lotes SET status = 'executando', pausa_motivo = '', atualizado_em = now() WHERE id = $1 RETURNING modelo, emitir`, id).Scan(&modelo, &emitir)
	})
	if err != nil {
		slog.ErrorContext(ctx, "notas: não foi possível iniciar o lote", "lote", id, "erro", err)
		return
	}
	ctx = context.WithValue(ctx, chaveStatusLote{}, &statusLote{m: map[string]struct {
		fora bool
		em   time.Time
	}{}})
	seguidas := 0            // falhas de comunicação em seguida
	adiadas := []uuid.UUID{} // vendas que não tiveram resposta nesta rodada: voltam à fila na próxima
	// fora: a venda em andamento sempre termina e grava o resultado dela, mesmo com o desligamento no meio; só a pausa e a
	// volta do laço olham ctx (interromper).
	fora := context.WithoutCancel(ctx)
	pausar := func(motivo string) { // a fila para; nada do que sobrou é marcado como rejeitado
		if err := s.db.Tx(fora, func(tx pgx.Tx) error {
			_, e := tx.Exec(fora, `UPDATE notas_lotes SET status = 'pausado', pausa_motivo = $2, atualizado_em = now() WHERE id = $1`, id, limpa(motivo, 300))
			return e
		}); err != nil {
			slog.ErrorContext(ctx, "notas: não foi possível pausar o lote", "lote", id, "erro", err)
		}
	}
	interromper := func() { // o contexto acabou (desligamento): o lote NÃO vira concluído; as vendas que faltam seguem pendentes
		if err := s.db.Tx(fora, func(tx pgx.Tx) error {
			_, e := tx.Exec(fora, `UPDATE notas_lotes SET status = 'interrompido', atualizado_em = now() WHERE id = $1 AND status = 'executando'`, id)
			return e
		}); err != nil {
			slog.ErrorContext(ctx, "notas: não foi possível marcar o lote como interrompido", "lote", id, "erro", err)
		}
	}
	for {
		if ctx.Err() != nil {
			interromper()
			return
		}
		var cancelar bool
		var item struct {
			id, pedido, loja uuid.UUID
		}
		var tem bool
		var sobraram bool
		err := s.db.Tx(ctx, func(tx pgx.Tx) error {
			if err := tx.QueryRow(ctx, `SELECT cancelar FROM notas_lotes WHERE id = $1 FOR UPDATE`, id).Scan(&cancelar); err != nil {
				return err
			}
			if cancelar {
				return s.finalizarCancelado(ctx, tx, id)
			}
			e := tx.QueryRow(ctx, `UPDATE notas_lote_itens SET status = 'processando', tentativas = tentativas + 1, updated_at = now()
				WHERE id = (SELECT id FROM notas_lote_itens WHERE lote_id = $1 AND status = 'pendente' AND NOT (id = ANY($2)) ORDER BY ordem LIMIT 1 FOR UPDATE SKIP LOCKED)
				RETURNING id, pedido_id, loja_id`, id, adiadas).Scan(&item.id, &item.pedido, &item.loja)
			if e == pgx.ErrNoRows {
				sobraram = len(adiadas) > 0
				if !sobraram {
					_, e = tx.Exec(ctx, `UPDATE notas_lotes SET status = 'concluido', concluido_em = now(), atualizado_em = now() WHERE id = $1`, id)
				}
				return e
			}
			tem = e == nil
			if tem {
				_, e = tx.Exec(ctx, `UPDATE notas_lotes SET atualizado_em = now() WHERE id = $1`, id)
			}
			return e
		})
		if err != nil {
			slog.ErrorContext(ctx, "notas: falha ao andar o lote", "lote", id, "erro", err)
			return
		}
		if !tem {
			if sobraram {
				pausar("Sem resposta da SEFAZ em " + texto.Plural(len(adiadas), "venda: ela continua", "vendas: elas continuam") + " na fila. Confira a conexão e use «Tentar novamente».")
			}
			return
		}
		r := s.processarVendaDoLote(fora, modelo, emitir, item.pedido, item.loja)
		if r.pausa != "" || r.semResposta {
			// Não é resultado da venda: ela volta para a fila, sem motivo de rejeição gravado.
			if err := s.db.Tx(fora, func(tx pgx.Tx) error {
				_, e := tx.Exec(fora, `UPDATE notas_lote_itens SET status = 'pendente', nota_id = $2, nota_numero = $3, motivo = '', updated_at = now() WHERE id = $1`, item.id, r.notaID, r.numero)
				return e
			}); err != nil {
				slog.ErrorContext(ctx, "notas: não foi possível devolver a venda à fila", "lote", id, "item", item.id, "erro", err)
				return
			}
			if r.pausa != "" {
				pausar(r.pausa)
				return
			}
			adiadas = append(adiadas, item.id)
			if seguidas++; seguidas >= falhasSeguidasPausam {
				pausar(fmt.Sprintf("Sem resposta da SEFAZ em %d vendas seguidas: a fila parou e nada foi marcado como rejeitado. Confira a conexão e use «Tentar novamente».", seguidas))
				return
			}
		} else {
			seguidas = 0
			if err := s.db.Tx(fora, func(tx pgx.Tx) error {
				_, e := tx.Exec(fora, `UPDATE notas_lote_itens SET status = $2, nota_id = $3, nota_numero = $4, motivo = $5, updated_at = now() WHERE id = $1`,
					item.id, r.status, r.notaID, r.numero, limpa(r.motivo, 500))
				if e == nil {
					_, e = tx.Exec(fora, `UPDATE notas_lotes SET atualizado_em = now() WHERE id = $1`, id)
				}
				return e
			}); err != nil {
				slog.ErrorContext(ctx, "notas: não foi possível gravar o resultado da venda do lote", "lote", id, "item", item.id, "erro", err)
				return
			}
		}
		if r.enviou {
			// Ritmo: uma pausa curta entre as vendas que foram à SEFAZ, para não disparar o limite de consumo dela (656).
			if err := espera.Dormir(ctx, time.Duration(s.lotes.pausa.Load())); err != nil {
				interromper() // desligamento no meio da pausa: o lote para aqui e continua com «tentar de novo»
				return
			}
		}
	}
}

func (s *Service) finalizarCancelado(ctx context.Context, tx pgx.Tx, id uuid.UUID) error {
	if _, err := tx.Exec(ctx, `UPDATE notas_lote_itens SET status = 'cancelada', motivo = 'O lote foi cancelado antes de chegar nesta venda.', updated_at = now() WHERE lote_id = $1 AND status = 'pendente'`, id); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `UPDATE notas_lotes SET status = 'cancelado', concluido_em = now(), atualizado_em = now() WHERE id = $1`, id)
	return err
}

type resultadoVenda struct {
	status, motivo string
	notaID         *uuid.UUID
	numero         *int64
	enviou         bool   // a venda chegou a falar com a SEFAZ (vale a pausa de ritmo)
	semResposta    bool   // falha de comunicação: a venda não ganha resultado e fica na fila
	pausa          string // a SEFAZ pediu para parar (656, 108, 109): pausa o lote com este motivo
}

func pulou(motivo string) resultadoVenda { return resultadoVenda{status: "pulada", motivo: motivo} }

// processarVendaDoLote gera (se preciso) e emite a nota de uma venda. Nunca devolve erro: tudo vira o resultado da venda.
func (s *Service) processarVendaDoLote(ctx context.Context, modelo int, emitir bool, pedido, loja uuid.UUID) (r resultadoVenda) {
	defer jobs.Proteger(ctx, "notas: pânico ao processar venda do lote", func(any) {
		r = resultadoVenda{status: "rejeitada", motivo: "Falha inesperada ao processar esta venda."}
	}, "pedido", pedido)
	// Uma venda por vez por loja e modelo: a numeração sai na ordem em que as vendas são processadas.
	lk := s.lotes.trava(loja, modelo)
	lk.Lock()
	defer lk.Unlock()
	nome := nomeModelo(modelo)

	var etapa, situacao string
	var excluida bool
	var existente *uuid.UUID
	var exNumero *int64
	var exStatus string
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := perms.RequireLoja(ctx, tx, loja); err != nil {
			return err
		}
		err := tx.QueryRow(ctx, `SELECT p.etapa, p.deleted_at IS NOT NULL, coalesce(s.nome, '') FROM pedidos p LEFT JOIN situacoes_pedido s ON s.id = p.situacao_venda_id WHERE p.id = $1`, pedido).Scan(&etapa, &excluida, &situacao)
		if err != nil {
			return err
		}
		var id uuid.UUID
		var num int64
		err = tx.QueryRow(ctx, `SELECT n.id, n.numero, n.status FROM notas_fiscais n WHERE n.pedido_id = $1 AND n.modelo = $2 AND `+notaAtivaVendaSQL+` ORDER BY (n.modelo = 55 AND n.status = 'autorizada') DESC, n.created_at DESC LIMIT 1`, pedido, modelo).Scan(&id, &num, &exStatus)
		if err == nil {
			existente, exNumero = &id, &num
		} else if err != pgx.ErrNoRows {
			return err
		}
		return nil
	})
	if err != nil {
		return resultadoVenda{status: "rejeitada", motivo: mensagemDe(err)}
	}
	switch {
	case excluida:
		return pulou("A venda foi excluída.")
	case etapa != "venda":
		return pulou("Só uma venda gera nota fiscal.")
	case strings.EqualFold(situacao, "Cancelada") || strings.EqualFold(situacao, "Cancelado"):
		return pulou("A situação «" + situacao + "» da venda não permite gerar nota fiscal.")
	}

	notaID, numero := existente, exNumero
	if existente != nil {
		switch exStatus {
		case "rascunho", "rejeitada":
			// A nota existe e ainda não saiu: o lote a emite (como a automação da situação da venda faz).
		case "autorizada":
			return resultadoVenda{status: "pulada", motivo: fmt.Sprintf("Esta venda já tem a %s nº %d autorizada.", nome, *numero), notaID: notaID, numero: numero}
		default:
			return resultadoVenda{status: "pulada", motivo: fmt.Sprintf("Esta venda já tem a %s nº %d (%s).", nome, *numero, nomeStatus(exStatus)), notaID: notaID, numero: numero}
		}
	} else {
		n, err := s.GerarDeVenda(ctx, modelo, pedido)
		if err != nil {
			if e, ok := apperr.As(err); ok && e.Kind == apperr.KindConflict {
				return pulou(e.Msg)
			}
			return resultadoVenda{status: "rejeitada", motivo: "A nota não foi gerada: " + mensagemDe(err)}
		}
		notaID, numero = &n.ID, &n.Numero
	}
	if !emitir {
		return resultadoVenda{status: "gerada", motivo: "Rascunho criado; falta emitir.", notaID: notaID, numero: numero}
	}
	n, err := s.Emitir(ctx, modelo, *notaID)
	if err != nil {
		if e, ok := apperr.As(err); ok && strings.HasPrefix(e.Msg, msgFalhaEnvio) {
			// Falha de comunicação: a nota guarda o envio incerto (a próxima emissão consulta antes de reenviar).
			return resultadoVenda{notaID: notaID, numero: numero, enviou: true, semResposta: true}
		}
		msg := mensagemDe(err)
		s.rejeitarPorFalha(ctx, *notaID, msg, "lote_de_vendas")
		return resultadoVenda{status: "rejeitada", motivo: msg, notaID: notaID, numero: numero}
	}
	numero = &n.Numero
	if n.CStat != nil {
		switch *n.CStat {
		case 656:
			return resultadoVenda{notaID: notaID, numero: numero, enviou: true, pausa: "A SEFAZ recusou por consumo indevido (656): aguarde cerca de uma hora e use «Tentar novamente»."}
		case 108, 109:
			return resultadoVenda{notaID: notaID, numero: numero, enviou: true, pausa: fmt.Sprintf("O serviço da SEFAZ está paralisado (%d): use «Tentar novamente» quando o serviço for restabelecido.", *n.CStat)}
		}
	}
	switch {
	case n.Status == "autorizada":
		return resultadoVenda{status: "autorizada", motivo: n.Motivo, notaID: notaID, numero: numero, enviou: true}
	case n.Status == "denegada":
		return resultadoVenda{status: "rejeitada", motivo: "Denegada pela SEFAZ: " + n.Motivo, notaID: notaID, numero: numero, enviou: true}
	case n.Status == "rascunho" && n.FormaEmissao == 9:
		return resultadoVenda{status: "gerada", motivo: "Emitida em contingência offline: transmita em até 24 horas.", notaID: notaID, numero: numero, enviou: true}
	default:
		return resultadoVenda{status: "rejeitada", motivo: n.Motivo, notaID: notaID, numero: numero, enviou: true}
	}
}

// ---------- ler, cancelar, repetir ----------

// recuperarLotes marca como interrompido o lote «em andamento» que nenhum processo roda mais (reinício da API no meio).
func (s *Service) recuperarLotes(ctx context.Context, tx pgx.Tx) error {
	rodando := s.lotes.rodando.IDs()
	rows, err := tx.Query(ctx, `UPDATE notas_lotes SET status = 'interrompido', atualizado_em = now()
		WHERE status IN ('pendente','executando') AND atualizado_em < now() - $1::interval AND NOT (id = ANY($2)) RETURNING id`, fmt.Sprintf("%d seconds", int(lotePerdidoApos.Seconds())), rodando)
	if err != nil {
		return err
	}
	perdidos, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	if err != nil || len(perdidos) == 0 {
		return err
	}
	_, err = tx.Exec(ctx, `UPDATE notas_lote_itens SET status = 'pendente', updated_at = now() WHERE lote_id = ANY($1) AND status = 'processando'`, perdidos)
	return err
}

func lerLotes(ctx context.Context, tx pgx.Tx, where string, args ...any) ([]LoteNotas, error) {
	// x:ok sql: where é literal passado pelos chamadores do pacote (todos constantes)
	rows, err := tx.Query(ctx, `SELECT id, modelo, emitir, status, cancelar, pausa_motivo, criado_por_nome, created_at, concluido_em FROM notas_lotes `+where, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (LoteNotas, error) {
		var l LoteNotas
		var cancelar bool
		err := r.Scan(&l.ID, &l.Modelo, &l.Emitir, &l.Status, &cancelar, &l.PausaMotivo, &l.CriadoPorNome, &l.CriadoEm, &l.ConcluidoEm)
		l.Cancelando = cancelar && (l.Status == "pendente" || l.Status == "executando")
		l.Itens = []LoteNotasItem{}
		return l, err
	})
}

// itensDosLotes lê as vendas dos lotes (só das lojas a que o usuário tem acesso) e preenche as contagens.
func itensDosLotes(ctx context.Context, tx pgx.Tx, lotes []LoteNotas, comItens bool) error {
	if len(lotes) == 0 {
		return nil
	}
	ids := make([]uuid.UUID, len(lotes))
	pos := map[uuid.UUID]int{}
	for i, l := range lotes {
		ids[i], pos[l.ID] = l.ID, i
	}
	lojas, restrito, err := perms.Restrito(ctx, tx)
	if err != nil {
		return err
	}
	criar := perms.Has(ctx, "fiscal.notas.criar")
	for i := range lotes {
		lotes[i].PodeCancelar = criar && loteCancelavel(lotes[i].Status)
	}
	if restrito { // cancelar alcança o lote inteiro: venda de loja sem acesso tira o botão (a mesma regra de exigirLojasDoLote)
		alheios, err := tx.Query(ctx, `SELECT DISTINCT lote_id FROM notas_lote_itens WHERE lote_id = ANY($1) AND NOT (loja_id = ANY($2))`, ids, lojas)
		if err != nil {
			return err
		}
		fora, err := pgx.CollectRows(alheios, pgx.RowTo[uuid.UUID])
		if err != nil {
			return err
		}
		for _, id := range fora {
			lotes[pos[id]].PodeCancelar = false
		}
	}
	rows, err := tx.Query(ctx, `SELECT i.lote_id, i.id, i.pedido_id, i.loja_id, l.nome, i.numero_venda, i.cliente_nome, i.status, i.nota_id, i.nota_numero, i.motivo, i.tentativas
		FROM notas_lote_itens i JOIN lojas l ON l.id = i.loja_id
		WHERE i.lote_id = ANY($1) AND (NOT $2 OR i.loja_id = ANY($3)) ORDER BY i.lote_id, i.ordem`, ids, restrito, lojas)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var lote uuid.UUID
		var it LoteNotasItem
		if err := rows.Scan(&lote, &it.ID, &it.PedidoID, &it.LojaID, &it.LojaNome, &it.NumeroVenda, &it.ClienteNome, &it.Status, &it.NotaID, &it.NotaNumero, &it.Motivo, &it.Tentativas); err != nil {
			return err
		}
		l := &lotes[pos[lote]]
		l.Contagem.conta(it.Status)
		if comItens {
			l.Itens = append(l.Itens, it)
		}
	}
	return rows.Err()
}

// exigirLojasDoLote recusa quem não tem nenhuma loja das vendas do lote; com todas=true (ação que alcança o lote inteiro), exige
// todas as lojas das vendas.
func exigirLojasDoLote(ctx context.Context, tx pgx.Tx, id uuid.UUID, todas bool) error {
	lojas, restrito, err := perms.Restrito(ctx, tx)
	if err != nil || !restrito {
		return err
	}
	var minhas, total int
	if err := tx.QueryRow(ctx, `SELECT count(*) FILTER (WHERE loja_id = ANY($2)), count(*) FROM notas_lote_itens WHERE lote_id = $1`, id, lojas).Scan(&minhas, &total); err != nil {
		return err
	}
	if total > 0 && (minhas == 0 || (todas && minhas < total)) {
		return apperr.SemAcessoLoja()
	}
	return nil
}

// ObterLoteNotas devolve o lote com o resultado de cada venda (as das lojas a que o usuário tem acesso).
func (s *Service) ObterLoteNotas(ctx context.Context, id uuid.UUID) (LoteNotas, error) {
	if err := perms.Require(ctx, "fiscal.notas.ver"); err != nil {
		return LoteNotas{}, err
	}
	return s.lerLoteNotas(ctx, id)
}

// lerLoteNotas lê o lote sem exigir «fiscal.notas.ver»: criar, cancelar e repetir devolvem o lote a quem agiu nele.
// As vendas continuam limitadas às lojas a que a pessoa tem acesso.
func (s *Service) lerLoteNotas(ctx context.Context, id uuid.UUID) (LoteNotas, error) {
	var out LoteNotas
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := s.recuperarLotes(ctx, tx); err != nil {
			return err
		}
		// A NFC-e em contingência (gerada) pode ter sido transmitida depois, pela fila de contingência: o lote acompanha a nota.
		if _, err := tx.Exec(ctx, `UPDATE notas_lote_itens i SET status = 'autorizada', motivo = coalesce(n.motivo, ''), updated_at = now()
			FROM notas_fiscais n WHERE i.lote_id = $1 AND i.status = 'gerada' AND n.id = i.nota_id AND n.status = 'autorizada'`, id); err != nil {
			return err
		}
		ls, err := lerLotes(ctx, tx, `WHERE id = $1`, id)
		if err != nil {
			return err
		}
		if len(ls) == 0 {
			return apperr.NotFound("Lote de notas")
		}
		if err := exigirLojasDoLote(ctx, tx, id, false); err != nil {
			return err
		}
		if err := itensDosLotes(ctx, tx, ls, true); err != nil {
			return err
		}
		out = ls[0]
		return nil
	})
	return out, err
}

// ListarLotesNotas devolve os 20 lotes mais recentes da empresa, sem as vendas (só as contagens).
func (s *Service) ListarLotesNotas(ctx context.Context) ([]LoteNotas, error) {
	if err := perms.Require(ctx, "fiscal.notas.ver"); err != nil {
		return nil, err
	}
	var out []LoteNotas
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := s.recuperarLotes(ctx, tx); err != nil {
			return err
		}
		lojas, restrito, err := perms.Restrito(ctx, tx)
		if err != nil {
			return err
		}
		ls, err := lerLotes(ctx, tx, `WHERE NOT $1::boolean OR EXISTS (SELECT 1 FROM notas_lote_itens i WHERE i.lote_id = notas_lotes.id AND i.loja_id = ANY($2))
			ORDER BY created_at DESC LIMIT 20`, restrito, lojas)
		if err != nil {
			return err
		}
		out = ls
		return itensDosLotes(ctx, tx, out, false)
	})
	if out == nil {
		out = []LoteNotas{}
	}
	return out, err
}

// loteCancelavel diz se ainda há o que cancelar no lote.
func loteCancelavel(status string) bool {
	return status == "pendente" || status == "executando" || status == "interrompido" || status == "pausado"
}

// CancelarLoteNotas cancela o que ainda não foi processado. A venda que está no ar termina (não se interrompe um envio à SEFAZ).
func (s *Service) CancelarLoteNotas(ctx context.Context, id uuid.UUID) (LoteNotas, error) {
	if err := perms.Require(perms.SemPlano(ctx), "fiscal.notas.criar"); err != nil {
		return LoteNotas{}, err
	}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var status string
		if err := tx.QueryRow(ctx, `SELECT status FROM notas_lotes WHERE id = $1 FOR UPDATE`, id).Scan(&status); err != nil {
			return apperr.NotFound("Lote de notas")
		}
		if err := exigirLojasDoLote(ctx, tx, id, true); err != nil {
			return err
		}
		if !loteCancelavel(status) {
			return apperr.Conflict("Este lote já terminou: não há vendas a cancelar.")
		}
		if s.lotes.rodando.Rodando(id) {
			_, err := tx.Exec(ctx, `UPDATE notas_lotes SET cancelar = true WHERE id = $1`, id)
			if err != nil {
				return err
			}
		} else if err := s.finalizarCancelado(ctx, tx, id); err != nil { // ninguém roda: cancela na hora
			return err
		}
		return audit.Log(ctx, tx, "nota_lote", id, "cancelado", nil)
	})
	if err != nil {
		return LoteNotas{}, err
	}
	return s.lerLoteNotas(ctx, id)
}

// RepetirLoteNotas põe de volta na fila as vendas rejeitadas (e as que o reinício deixou pendentes) e continua o lote.
func (s *Service) RepetirLoteNotas(ctx context.Context, id uuid.UUID) (LoteNotas, error) {
	if err := ExigirPermissoesLote(ctx, false); err != nil {
		return LoteNotas{}, err
	}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var status string
		var emitir bool
		var modelo int
		if err := tx.QueryRow(ctx, `SELECT status, emitir, modelo FROM notas_lotes WHERE id = $1 FOR UPDATE`, id).Scan(&status, &emitir, &modelo); err != nil {
			return apperr.NotFound("Lote de notas")
		}
		if err := exigirLojasDoLote(ctx, tx, id, false); err != nil {
			return err
		}
		if err := ExigirPermissoesLote(ctx, emitir); err != nil {
			return err
		}
		if s.lotes.rodando.Rodando(id) || status == "pendente" || status == "executando" {
			return apperr.Conflict("Este lote ainda está em andamento.")
		}
		lojas, restrito, err := perms.Restrito(ctx, tx)
		if err != nil {
			return err
		}
		// Venda que entrou em outro lote ativo nesse meio-tempo não volta para a fila daqui (não há duas filas na mesma venda).
		rows, err := tx.Query(ctx, `SELECT pedido_id FROM notas_lote_itens WHERE lote_id = $1 AND status = 'rejeitada'`, id)
		if err != nil {
			return err
		}
		candidatas, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
		if err != nil {
			return err
		}
		emUso, err := vendasEmOutroLote(ctx, tx, modelo, candidatas, id)
		if err != nil {
			return err
		}
		for p := range emUso {
			if _, err := tx.Exec(ctx, `UPDATE notas_lote_itens SET status = 'pulada', motivo = 'Esta venda já está em outro lote em andamento.', updated_at = now() WHERE lote_id = $1 AND pedido_id = $2`, id, p); err != nil {
				return err
			}
		}
		tag, err := tx.Exec(ctx, `UPDATE notas_lote_itens SET status = 'pendente', motivo = '', updated_at = now()
			WHERE lote_id = $1 AND status IN ('rejeitada','pendente') AND (NOT $2 OR loja_id = ANY($3))`, id, restrito, lojas)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return apperr.Conflict("Não há vendas rejeitadas para tentar novamente.")
		}
		if _, err := tx.Exec(ctx, `UPDATE notas_lotes SET status = 'pendente', cancelar = false, concluido_em = NULL, atualizado_em = now() WHERE id = $1`, id); err != nil {
			return err
		}
		return audit.Log(ctx, tx, "nota_lote", id, "repetido", map[string]any{"vendas": tag.RowsAffected()})
	})
	if err != nil {
		return LoteNotas{}, err
	}
	s.iniciarLote(ctx, id)
	return s.lerLoteNotas(ctx, id)
}
