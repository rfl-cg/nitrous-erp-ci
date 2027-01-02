package mensageria

import (
	"context"
	"errors"
	"io/fs"
	"log/slog"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/espera"
	"nitrous/api/internal/platform/jobs"
	"nitrous/api/internal/platform/observ"
)

// CH: ciclo de vida das instâncias da Evolution. Cada empresa tem no máximo uma instância (um número). A plataforma limita quantas
// existem ao mesmo tempo (NITROUS_MENSAGERIA_MAX_INSTANCIAS), limita quantas vezes uma empresa pede «Conectar» e apaga a instância que
// ficou parada (canal desligado ou número desconectado) por mais de ParadaInstancia. Também apaga, depois de RetencaoPDF, o PDF dos
// pedidos enviados. A retenção dos arquivos recebidos fica no registro comum (midia.go, RotinaRetencao).

// MaxInstanciasPadrao é o teto de instâncias ativas quando a configuração não define outro.
const MaxInstanciasPadrao = 20

var (
	// ParadaInstancia é o tempo parado depois do qual a instância é apagada na Evolution (variável: os testes a encurtam).
	ParadaInstancia = 7 * 24 * time.Hour
	// RetencaoPDF é o tempo que o PDF de um pedido enviado fica guardado (o histórico da mensagem continua).
	RetencaoPDF = 90 * 24 * time.Hour
	// IntervaloLimpeza é de quanto em quanto tempo a rotina de limpeza roda.
	IntervaloLimpeza = time.Hour
)

const (
	conectarPorJanela = 5
	janelaConectar    = 10 * time.Minute
)

// limitadorConectar limita os pedidos de «Conectar» por empresa (cada um fala com a Evolution e pode criar uma instância).
type limitadorConectar struct {
	mu    sync.Mutex
	vezes map[uuid.UUID][]time.Time
}

func (l *limitadorConectar) permitir(tenant uuid.UUID, agora time.Time) (bool, time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.vezes == nil {
		l.vezes = map[uuid.UUID][]time.Time{}
	}
	ini := agora.Add(-janelaConectar)
	var vivas []time.Time
	for _, t := range l.vezes[tenant] {
		if t.After(ini) {
			vivas = append(vivas, t)
		}
	}
	if len(vivas) >= conectarPorJanela {
		l.vezes[tenant] = vivas
		return false, vivas[0].Add(janelaConectar).Sub(agora)
	}
	l.vezes[tenant] = append(vivas, agora)
	return true, 0
}

func (s *Service) teto() int {
	if s.MaxInstancias > 0 {
		return s.MaxInstancias
	}
	return MaxInstanciasPadrao
}

// reservarInstancia marca o canal como dono de uma instância, se o teto da plataforma permitir. Devolve se foi ele quem marcou agora
// (para desfazer se a Evolution falhar). O lock de aviso serializa as empresas que conectam ao mesmo tempo.
func (s *Service) reservarInstancia(ctx context.Context, canal uuid.UUID) (novo bool, err error) {
	err = s.db.SysTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('msg_instancias'))`); err != nil {
			return err
		}
		var ja bool
		if err := tx.QueryRow(ctx, `SELECT instancia_criada FROM msg_canais WHERE id = $1`, canal).Scan(&ja); err != nil {
			return err
		}
		if ja { // reconectando: o relógio de «desconectado há 7 dias» recomeça
			_, err := tx.Exec(ctx, `UPDATE msg_canais SET desconectado_em = NULL WHERE id = $1`, canal)
			return err
		}
		var n int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM msg_canais WHERE instancia_criada`).Scan(&n); err != nil {
			return err
		}
		if n >= s.teto() {
			return apperr.Conflict("A plataforma atingiu o limite de números de WhatsApp conectados. Tente novamente mais tarde ou fale com o suporte.")
		}
		novo = true
		_, err := tx.Exec(ctx, `UPDATE msg_canais SET instancia_criada = true, desconectado_em = NULL WHERE id = $1`, canal)
		return err
	})
	return novo, err
}

func (s *Service) desfazerReserva(ctx context.Context, canal uuid.UUID) {
	_ = s.db.SysTx(ctx, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `UPDATE msg_canais SET instancia_criada = false WHERE id = $1`, canal)
		return err
	})
}

// LimparInstancias apaga na Evolution as instâncias paradas há mais de ParadaInstancia (canal desligado, ou número desconectado) e
// confirma antes que elas não estão conectadas. Devolve quantas apagou.
func (s *Service) LimparInstancias(ctx context.Context) (int, error) {
	type cand struct {
		id        uuid.UUID
		instancia string
		provedor  string
	}
	var lista []cand
	corte := s.agora().Add(-ParadaInstancia)
	err := s.db.SysTx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT id, instancia, provedor FROM msg_canais
			WHERE instancia_criada AND instancia IS NOT NULL AND ((NOT ativo AND atualizado_em < $1) OR desconectado_em < $1) LIMIT 50`, corte)
		if err != nil {
			return err
		}
		lista, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (cand, error) {
			var c cand
			return c, r.Scan(&c.id, &c.instancia, &c.provedor)
		})
		return err
	})
	if err != nil {
		return 0, err
	}
	n := 0
	for _, c := range lista {
		s.mu.RLock()
		ctrl := s.controles[c.provedor]
		s.mu.RUnlock()
		if ctrl == nil {
			continue
		}
		est, err := ctrl.EstadoInstancia(ctx, c.instancia)
		if err != nil { // sem saber se está conectada não se apaga: tenta na próxima passada
			slog.WarnContext(ctx, "mensageria: não consegui conferir a instância parada", "err", Mascarar(err.Error()))
			continue
		}
		if est.Conectado {
			// o número voltou a funcionar: não apaga, só zera o relógio
			_ = s.db.SysTx(ctx, func(tx pgx.Tx) error {
				_, err := tx.Exec(ctx, `UPDATE msg_canais SET desconectado_em = NULL WHERE id = $1`, c.id)
				return err
			})
			continue
		}
		if err := ctrl.RemoverInstancia(ctx, c.instancia); err != nil {
			slog.WarnContext(ctx, "mensageria: não consegui excluir a instância parada", "err", Mascarar(err.Error()))
			continue
		}
		if err := s.db.SysTx(ctx, func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, `UPDATE msg_canais SET instancia_criada = false, desconectado_em = NULL WHERE id = $1`, c.id)
			return err
		}); err != nil {
			return n, err
		}
		n++
	}
	return n, nil
}

// RemoverInstanciaDaEmpresa apaga já a instância de uma empresa (quem remove a empresa chama isto antes de apagar os dados).
func (s *Service) RemoverInstanciaDaEmpresa(ctx context.Context, tenant uuid.UUID) error {
	var inst, prov string
	var criada bool
	err := s.db.SysTx(ctx, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `SELECT coalesce(instancia, ''), provedor, instancia_criada FROM msg_canais WHERE tenant_id = $1 AND tipo = 'whatsapp'`, tenant).Scan(&inst, &prov, &criada)
		if err == pgx.ErrNoRows {
			return nil
		}
		return err
	})
	if err != nil || !criada || inst == "" {
		return err
	}
	s.mu.RLock()
	ctrl := s.controles[prov]
	s.mu.RUnlock()
	if ctrl == nil {
		return nil
	}
	if err := ctrl.RemoverInstancia(ctx, inst); err != nil {
		return err
	}
	return s.db.SysTx(ctx, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `UPDATE msg_canais SET instancia_criada = false, desconectado_em = NULL WHERE tenant_id = $1 AND tipo = 'whatsapp'`, tenant)
		return err
	})
}

// LimparPDFs apaga do armazenamento os PDFs de pedidos e boletos enviados há mais de RetencaoPDF. A mensagem e o histórico ficam; só o arquivo sai.
// O papel entre empresas só descobre quais empresas têm PDF vencido; o caminho do arquivo é lido e marcado dentro de cada empresa.
func (s *Service) LimparPDFs(ctx context.Context) (int, error) {
	if s.ApagarArquivo == nil {
		return 0, nil
	}
	corte := s.agora().Add(-RetencaoPDF)
	var empresas []uuid.UUID
	err := s.db.SysTx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT DISTINCT tenant_id FROM msg_outbox
			WHERE origem IN ('pedido', 'boleto') AND tipo_mensagem = 'documento' AND arquivo_apagado_em IS NULL AND criado_em < $1
			AND estado IN ('enviada', 'entregue', 'lida', 'morta', 'bloqueada') LIMIT 50`, corte)
		if err != nil {
			return err
		}
		empresas, err = pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
		return err
	})
	if err != nil {
		return 0, err
	}
	n := 0
	for _, t := range empresas {
		tctx := s.contextoDe(ctx, t)
		type arq struct {
			id  uuid.UUID
			ref string
		}
		var lista []arq
		if err := s.db.Tx(tctx, func(tx pgx.Tx) error {
			rows, err := tx.Query(tctx, `SELECT id, arquivo_ref FROM msg_outbox
				WHERE origem IN ('pedido', 'boleto') AND arquivo_ref <> '' AND arquivo_apagado_em IS NULL AND criado_em < $1
				AND estado IN ('enviada', 'entregue', 'lida', 'morta', 'bloqueada') LIMIT 200`, corte)
			if err != nil {
				return err
			}
			lista, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (arq, error) {
				var a arq
				return a, r.Scan(&a.id, &a.ref)
			})
			return err
		}); err != nil {
			return n, err
		}
		for _, a := range lista {
			if err := s.ApagarArquivo(tctx, a.ref); err != nil && !errors.Is(err, fs.ErrNotExist) {
				slog.WarnContext(ctx, "mensageria: não consegui excluir o PDF antigo", "err", Mascarar(err.Error()))
				continue
			}
			if err := s.db.Tx(tctx, func(tx pgx.Tx) error {
				_, err := tx.Exec(tctx, `UPDATE msg_outbox SET arquivo_apagado_em = now() WHERE id = $1`, a.id)
				return err
			}); err != nil {
				return n, err
			}
			n++
		}
	}
	return n, nil
}

// iniciarLimpeza roda a limpeza (instâncias paradas e PDFs antigos) de tempos em tempos, até ctx terminar.
func (s *Service) iniciarLimpeza(ctx context.Context, wg *sync.WaitGroup) {
	wg.Add(1)
	jobs.Go(ctx, "mensageria: limpeza", func() {
		defer wg.Done()
		rotina := jobs.Rotina{Rotulo: "mensageria: limpeza", Intervalo: IntervaloLimpeza}
		jobs.Anunciar(ctx, rotina)
		for ctx.Err() == nil {
			_ = jobs.Acompanhada(ctx, rotina, func(ctx context.Context) error {
				err := s.limpar(ctx)
				if err != nil && ctx.Err() == nil {
					observ.Falha(ctx, "mensageria.limpeza", err)
				}
				return err
			})
			_ = espera.Dormir(ctx, IntervaloLimpeza) // cancelado: o laço confere o contexto e sai
		}
	})
}

// limpar é uma passada da limpeza; a falha de uma parte não impede as outras.
func (s *Service) limpar(ctx context.Context) error {
	_, inst := s.LimparInstancias(ctx)
	_, pdfs := s.LimparPDFs(ctx)
	return errors.Join(inst, pdfs)
}
