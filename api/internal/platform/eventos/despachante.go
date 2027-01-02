package eventos

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"runtime/debug"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/espera"
	"nitrous/api/internal/platform/jobs"
	"nitrous/api/internal/platform/observ"
	"nitrous/api/internal/platform/registro"
	"nitrous/api/internal/platform/retencao"
	"nitrous/api/internal/platform/texto"
)

// Consumidor recebe os eventos. Cada canal (sino do ERP, webhooks, avisos por e-mail) implementa um.
// Tratar pode ser chamado mais de uma vez para o mesmo evento (entrega "pelo menos uma vez"): quem consome
// deduplica por e.ID. Devolver erro agenda nova tentativa com espera crescente; depois de Config.MaxTentativas a
// entrega fica "falhou" e deixa de travar os eventos seguintes do mesmo agregado.
type Consumidor interface {
	Nome() string
	Tratar(ctx context.Context, e EventoSistema) error
}

// Config do despachante. Os zeros viram os padrões de ConfigPadrao.
type Config struct {
	Lote          int                               // entregas reservadas por rodada
	Intervalo     time.Duration                     // espera entre rodadas sem trabalho
	Reserva       time.Duration                     // quanto tempo uma entrega fica reservada a um despachante (depois, outro a retoma)
	Limite        time.Duration                     // tempo máximo de um Tratar
	MaxTentativas int                               // tentativas até marcar "falhou"
	Espera        func(tentativa int) time.Duration // espera antes da próxima tentativa (tentativa já feita: 1, 2, …)
	Retencao      time.Duration                     // eventos já entregues são expurgados depois disto
	RetencaoFalha time.Duration                     // idem para eventos com entrega "falhou" (ficam mais tempo, para reenvio)
	TempoEmpresa  time.Duration                     // tempo máximo da varredura de uma empresa numa passagem (zero = tempoMaxEmpresa)
}

func ConfigPadrao() Config {
	return Config{
		Lote: 20, Intervalo: 2 * time.Second, Reserva: 2 * time.Minute, Limite: 30 * time.Second, MaxTentativas: 10,
		Espera:   EsperaCrescente,
		Retencao: 30 * 24 * time.Hour, RetencaoFalha: 90 * 24 * time.Hour,
	}
}

// EsperaCrescente: 30s, 1min, 2min… dobrando até 6 horas.
func EsperaCrescente(tentativa int) time.Duration {
	d := 30 * time.Second
	for i := 1; i < tentativa && d < 6*time.Hour; i++ {
		d *= 2
	}
	return min(d, 6*time.Hour)
}

// Despachante distribui os eventos gravados aos consumidores, em segundo plano e entre empresas (por isso usa o
// pool nitrous_sys). Podem rodar vários ao mesmo tempo (várias instâncias da API): FOR UPDATE SKIP LOCKED e a
// reserva de cada entrega impedem a entrega simultânea do mesmo evento.
//
// Escolha de projeto (PENDENCIAS): despachante próprio em vez de River. A fila aqui é só "linhas de evento no Postgres";
// River traria um esquema, um papel e migrations próprios para cumprir o mesmo papel, sem ganho enquanto os trabalhos
// são só entregas. Se aparecerem jobs agendados e pesados (relatórios, importações), River entra para eles.
type Despachante struct {
	db  *db.DB
	Cfg Config
	// Arquivos apaga do armazenamento o que a anonimização (CAD-02) deixou na fila de remoção. Sem ele, a fila só espera.
	Arquivos ApagadorDeArquivos

	mu           sync.RWMutex
	consumidores []Consumidor
	// varreduras diárias de outros pacotes (OE-32: reservas vencidas), que não podem ser importadas aqui (ciclo): rodam na transação da
	// empresa, uma vez por dia pendente, junto dos avisos de tempo
	varreduras []func(ctx context.Context, tx pgx.Tx, dia string) error
}

// ComVarredura registra uma varredura diária feita dentro da transação da empresa (a mesma fila de dias dos avisos de tempo).
func (x *Despachante) ComVarredura(f func(ctx context.Context, tx pgx.Tx, dia string) error) {
	x.mu.Lock()
	defer x.mu.Unlock()
	x.varreduras = append(x.varreduras, f)
}

func NovoDespachante(d *db.DB, cfg Config) *Despachante {
	return &Despachante{db: d, Cfg: cfg.comPadroes()}
}

func (c Config) comPadroes() Config {
	p := ConfigPadrao()
	if c.Lote <= 0 {
		c.Lote = p.Lote
	}
	if c.Intervalo <= 0 {
		c.Intervalo = p.Intervalo
	}
	if c.Reserva <= 0 {
		c.Reserva = p.Reserva
	}
	if c.Limite <= 0 {
		c.Limite = p.Limite
	}
	if c.MaxTentativas <= 0 {
		c.MaxTentativas = p.MaxTentativas
	}
	if c.Espera == nil {
		c.Espera = p.Espera
	}
	if c.Retencao <= 0 {
		c.Retencao = p.Retencao
	}
	if c.RetencaoFalha <= 0 {
		c.RetencaoFalha = p.RetencaoFalha
	}
	return c
}

// Registrar liga um consumidor (outro com o mesmo nome é substituído). Só recebe eventos distribuídos depois do
// registro; registre na subida, antes de Iniciar.
func (x *Despachante) Registrar(c Consumidor) {
	x.mu.Lock()
	defer x.mu.Unlock()
	for i, outro := range x.consumidores {
		if outro.Nome() == c.Nome() {
			x.consumidores[i] = c
			return
		}
	}
	x.consumidores = append(x.consumidores, c)
}

// Expurgador é o consumidor que também limpa os próprios dados antigos (ex.: o sino expurga os avisos de 90 dias): ele
// entrega a própria rotina de retenção, que o registro único (platform/retencao) agenda junto das demais.
type Expurgador interface {
	RotinaRetencao() retencao.Rotina
}

// RotinasRetencao devolve as rotinas de retenção do despachante: a dos eventos já distribuídos (a cada hora, a primeira um
// minuto depois da subida) e a de cada consumidor que também limpa os próprios dados.
func (x *Despachante) RotinasRetencao() []retencao.Rotina {
	rotinas := []retencao.Rotina{{
		Nome: "eventos", Tabelas: []string{"eventos", "evento_entregas"}, Intervalo: time.Hour, Atraso: time.Minute,
		Regra: "eventos distribuídos e sem entrega pendente: entregues há mais de 30 dias e, com entrega que falhou, há mais de 90 dias",
		Executar: func(ctx context.Context) (int64, error) {
			return x.Expurgar(ctx, time.Now().Add(-x.Cfg.Retencao), time.Now().Add(-x.Cfg.RetencaoFalha))
		},
	}}
	nomes, por := x.nomes()
	for _, nome := range nomes {
		if e, ok := por[nome].(Expurgador); ok {
			rotinas = append(rotinas, e.RotinaRetencao())
		}
	}
	return rotinas
}

func (x *Despachante) nomes() ([]string, map[string]Consumidor) {
	x.mu.RLock()
	defer x.mu.RUnlock()
	nomes := make([]string, 0, len(x.consumidores))
	por := make(map[string]Consumidor, len(x.consumidores))
	for _, c := range x.consumidores {
		nomes = append(nomes, c.Nome())
		por[c.Nome()] = c
	}
	return nomes, por
}

// Iniciar roda o despachante até ctx terminar: rodadas seguidas enquanto há trabalho, Intervalo entre elas quando não
// há e lotes da varredura por tempo entre rodadas de entrega.
func (x *Despachante) Iniciar(ctx context.Context) <-chan struct{} {
	pronto := make(chan struct{})
	var rotinas sync.WaitGroup
	rotinas.Add(2)
	jobs.Go(ctx, "eventos: rodada do despachante", func() {
		defer rotinas.Done()
		const intervaloMonitor = 5 * time.Minute
		//jobs:ok a rodada repete sem esperar enquanto há trabalho; o check-in sai só a cada 5 min
		monitor := observ.MonitorIntervalo("eventos-despachante", intervaloMonitor, 2, 5)
		rotina := jobs.Rotina{Rotulo: "eventos: despacho", Intervalo: x.Cfg.Intervalo, ErroJaRegistrado: true}
		jobs.Anunciar(ctx, rotina)
		var proximoCheckIn time.Time
		for ctx.Err() == nil {
			var n int
			rodada := rotina
			if agora := time.Now(); !agora.Before(proximoCheckIn) {
				proximoCheckIn = agora.Add(intervaloMonitor)
				rodada.Monitor = monitor
			}
			err := jobs.Acompanhada(ctx, rodada, func(ctx context.Context) (e error) { n, e = x.Rodada(ctx); return e })
			if err != nil && ctx.Err() == nil {
				observ.Falha(ctx, "eventos.rodada", err)
				slog.ErrorContext(ctx, "eventos: rodada", "err", err)
			}
			if n > 0 && err == nil {
				continue
			}
			_ = espera.Dormir(ctx, x.Cfg.Intervalo) // cancelado: o laço confere o contexto e sai
		}
	})
	jobs.Go(ctx, "eventos: varredura por tempo", func() {
		defer rotinas.Done()
		timer := time.NewTimer(atrasoTempo)
		defer timer.Stop()
		var cursor uuid.UUID
		rotina := jobs.Rotina{Rotulo: "eventos: varredura por tempo", AtrasoInicial: atrasoTempo, Intervalo: intervaloTempo, ErroJaRegistrado: true}
		jobs.Anunciar(ctx, rotina)
		for {
			select {
			case <-ctx.Done():
				return
			case <-timer.C:
				// rodarTempo registra falhas com a empresa, o tipo e a data.
				_ = jobs.Acompanhada(ctx, rotina, func(ctx context.Context) error { _, err := x.rodarTempo(ctx, time.Now(), &cursor); return err })
				timer.Reset(intervaloTempo)
			}
		}
	})
	jobs.Go(ctx, "eventos: fechamento", func() {
		rotinas.Wait()
		close(pronto)
	})
	return pronto
}

type entrega struct {
	EventoSistema
	consumidor string
}

// Rodada distribui os eventos novos aos consumidores registrados e entrega, em paralelo, um lote de entregas
// vencidas. Devolve quantas entregas tentou. As entregas de um lote são de agregados diferentes (a ordem por
// agregado impede duas do mesmo agregado juntas), então rodar em paralelo não embaralha nada.
func (x *Despachante) Rodada(ctx context.Context) (int, error) {
	nomes, por := x.nomes()
	// Sem consumidor registrado os eventos só são marcados como distribuídos (não há para quem entregar) e saem pela retenção.
	if err := x.distribuir(ctx, nomes); err != nil {
		return 0, fmt.Errorf("distribuir: %w", err)
	}
	lote, err := x.reservar(ctx, nomes)
	if err != nil {
		return 0, fmt.Errorf("reservar: %w", err)
	}
	var wg sync.WaitGroup
	for _, e := range lote {
		wg.Add(1)
		jobs.Go(ctx, "eventos: entrega", func() {
			defer wg.Done()
			x.entregar(ctx, e, por[e.consumidor])
		})
	}
	wg.Wait()
	return len(lote), nil
}

// distribuir cria uma entrega por consumidor para cada evento novo. Só enxerga eventos já confirmados (commit),
// e SKIP LOCKED deixa dois despachantes dividirem o trabalho sem repetir.
func (x *Despachante) distribuir(ctx context.Context, nomes []string) error {
	return x.db.SysTx(ctx, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `
			WITH lote AS (
				SELECT id, tenant_id, seq, agregado, agregado_id FROM eventos
				WHERE distribuido_em IS NULL ORDER BY seq LIMIT $1 FOR UPDATE SKIP LOCKED
			), nova AS (
				INSERT INTO evento_entregas (tenant_id, evento_id, consumidor, seq, agregado, agregado_id)
				SELECT l.tenant_id, l.id, c, l.seq, l.agregado, l.agregado_id FROM lote l CROSS JOIN unnest($2::text[]) c
				ON CONFLICT DO NOTHING
			)
			UPDATE eventos e SET distribuido_em = now() FROM lote WHERE e.id = lote.id`, x.Cfg.Lote*5, nomes)
		return err
	})
}

// SQLReservar é a consulta de reservar ($1 consumidores, $2 lote, $3 prazo da reserva), exportada para o teste do plano.
const SQLReservar = `
	WITH escolhidas AS (
		SELECT d.evento_id, d.consumidor FROM evento_entregas d
		WHERE d.consumidor = ANY($1)
		  AND ((d.estado = 'pendente' AND d.proxima_em <= now()) OR (d.estado = 'em_andamento' AND d.reservado_ate < now()))
		  AND NOT EXISTS (SELECT 1 FROM evento_entregas o
		      WHERE o.consumidor = d.consumidor AND o.tenant_id = d.tenant_id AND o.agregado = d.agregado AND o.agregado_id = d.agregado_id
		        AND o.seq < d.seq AND o.estado IN ('pendente', 'em_andamento'))
		  AND NOT EXISTS (SELECT 1 FROM eventos v
		      WHERE v.tenant_id = d.tenant_id AND v.agregado = d.agregado AND v.agregado_id = d.agregado_id
		        AND v.seq < d.seq AND v.distribuido_em IS NULL)
		-- pela hora em que a entrega venceu: a adiada ou em nova tentativa não passa na frente de evento novo
		ORDER BY d.proxima_em, d.seq LIMIT $2 FOR UPDATE OF d SKIP LOCKED
	), marcadas AS (
		UPDATE evento_entregas d SET estado = 'em_andamento', tentativas = d.tentativas + 1, reservado_ate = now() + $3::interval
		FROM escolhidas e WHERE d.evento_id = e.evento_id AND d.consumidor = e.consumidor
		RETURNING d.evento_id, d.consumidor, d.tentativas
	)
	SELECT v.id, v.tenant_id, v.seq, v.tipo, v.versao, v.agregado, v.agregado_id, v.loja_id, coalesce(v.ator_tipo, ''), coalesce(v.ator_nome, ''),
	       v.canal, v.carga, v.ocorrido_em, m.consumidor, m.tentativas, coalesce(v.operacao_id, '')
	FROM marcadas m JOIN eventos v ON v.id = m.evento_id ORDER BY v.seq`

// reservar escolhe as entregas vencidas (ou com reserva expirada, de um despachante que caiu) e as marca em andamento.
// Uma entrega só sai se não houver, para o mesmo consumidor e agregado, outra anterior ainda pendente ou em andamento,
// nem um evento anterior do agregado ainda sem distribuir (que outro despachante pode estar distribuindo agora).
func (x *Despachante) reservar(ctx context.Context, nomes []string) ([]entrega, error) {
	var out []entrega
	err := x.db.SysTx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, SQLReservar,
			nomes, x.Cfg.Lote, fmt.Sprintf("%d milliseconds", x.Cfg.Reserva.Milliseconds()))
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (entrega, error) {
			var e entrega
			err := r.Scan(&e.ID, &e.TenantID, &e.Seq, &e.Tipo, &e.Versao, &e.Agregado, &e.AgregadoID, &e.LojaID, &e.AtorTipo, &e.AtorNome,
				&e.Canal, &e.Carga, &e.OcorridoEm, &e.consumidor, &e.Tentativa, &e.OperacaoID)
			return e, err
		})
		return err
	})
	return out, err
}

// entregar chama o consumidor e grava o resultado. Se o processo cair no meio, a reserva expira e outra rodada retoma.
func (x *Despachante) entregar(ctx context.Context, e entrega, c Consumidor) {
	ids := authctx.Principal{TenantID: e.TenantID}
	if e.LojaID != nil {
		ids.LojaID = *e.LojaID
	}
	ctx = registro.Entrega(ctx, e.consumidor, e.OperacaoID)
	relato := authctx.With(ctx, ids)
	var err error
	if c == nil {
		err = fmt.Errorf("consumidor %q não registrado", e.consumidor)
		if e.Tentativa >= x.Cfg.MaxTentativas {
			observ.Falha(relato, "eventos.entrega", err)
		}
	} else {
		ev := e.EventoSistema
		ev.UltimaTentativa = ev.Tentativa >= x.Cfg.MaxTentativas
		ev.ProximaEspera = x.Cfg.Espera(ev.Tentativa)
		err = x.tratar(ctx, relato, c, ev)
	}
	// Gravar o resultado não pode depender de ctx (o desligamento da API não deve perder o resultado de uma entrega que acabou).
	gravar, cancel := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Second)
	defer cancel()
	if err == nil {
		err = x.db.SysTx(gravar, func(tx pgx.Tx) error {
			_, e2 := tx.Exec(gravar, `UPDATE evento_entregas SET estado = 'entregue', entregue_em = now(), reservado_ate = NULL, ultimo_erro = NULL, operacao_id = NULLIF($3, '')
				WHERE evento_id = $1 AND consumidor = $2 AND estado = 'em_andamento'`, e.ID, e.consumidor, registro.IDOperacao(relato))
			return e2
		})
		if err != nil {
			observ.Falha(relato, "eventos.marcar_entregue", err)
			slog.ErrorContext(relato, "eventos: marcar entregue", "evento", e.ID, "consumidor", e.consumidor, "err", err)
			return
		}
		// liga a tela (operacao_origem) ao que o consumidor gravou (operacao)
		slog.InfoContext(relato, "eventos: entrega concluída", "evento", e.ID, "consumidor", e.consumidor)
		return
	}
	msg := texto.Limitar(err.Error(), 500)
	estado, quando, gasta := "pendente", time.Now().Add(x.Cfg.Espera(e.Tentativa)), 0
	var adiada Adiamento
	if errors.As(err, &adiada) { // não é falha: volta na hora pedida e a tentativa é devolvida
		quando, gasta = adiada.Ate, 1
	} else if e.Tentativa >= x.Cfg.MaxTentativas {
		estado = "falhou"
		slog.WarnContext(relato, "eventos: entrega desistida", "evento", e.ID, "tipo_detalhe", e.Tipo, "consumidor", e.consumidor, "tentativas", e.Tentativa, "erro", msg)
	}
	if err := x.db.SysTx(gravar, func(tx pgx.Tx) error {
		_, e2 := tx.Exec(gravar, `UPDATE evento_entregas SET estado = $3, proxima_em = $4, reservado_ate = NULL, ultimo_erro = $5, tentativas = greatest(tentativas - $6, 0), operacao_id = NULLIF($7, '')
			WHERE evento_id = $1 AND consumidor = $2 AND estado = 'em_andamento'`, e.ID, e.consumidor, estado, quando, msg, gasta, registro.IDOperacao(relato))
		return e2
	}); err != nil {
		observ.Falha(relato, "eventos.marcar_falha", err)
		slog.ErrorContext(relato, "eventos: marcar falha", "evento", e.ID, "consumidor", e.consumidor, "err", err)
	}
}

func (x *Despachante) tratar(ctx, relato context.Context, c Consumidor, e EventoSistema) (err error) {
	defer func() {
		if r := recover(); r != nil {
			if e.UltimaTentativa {
				observ.Panico(observ.ComConsumidor(relato, c.Nome()), "eventos.entrega", r)
			}
			err = fmt.Errorf("pânico no consumidor: %v", r)
			slog.ErrorContext(relato, "eventos: pânico no consumidor", "consumidor", c.Nome(), "evento", e.ID, "stack", string(debug.Stack()))
		}
	}()
	ctx, cancel := context.WithTimeout(ctx, x.Cfg.Limite)
	defer cancel()
	err = c.Tratar(ctx, e)
	var adiada Adiamento
	if e.UltimaTentativa && err != nil && !errors.As(err, &adiada) {
		observ.Falha(observ.ComConsumidor(relato, c.Nome()), "eventos.entrega", err)
	}
	return err
}

// Reenviar volta uma entrega "falhou", já entregue ou ainda esperando nova tentativa para a fila, agora e com as tentativas zeradas. Serve ao "reenviar" do W-03.
func (x *Despachante) Reenviar(ctx context.Context, eventoID uuid.UUID, consumidor string) (bool, error) {
	ids, err := x.ReenviarLote(ctx, []uuid.UUID{eventoID}, consumidor)
	return len(ids) > 0, err
}

// EsperaTravaReenvio é o lock_timeout curto das transações de reenvio. Quem reenvia pode estar com outra transação aberta
// esperando por esta (webhooks), e o Postgres não enxerga esse ciclo: em vez dos 15 s padrão, o pedido desiste logo (503,
// «tente de novo») e solta as duas conexões.
const EsperaTravaReenvio = "3s"

// ReenviarLote é o Reenviar de vários eventos de uma vez. Devolve os que voltaram à fila: ficam de fora os que estão sendo
// processados agora.
func (x *Despachante) ReenviarLote(ctx context.Context, eventoIDs []uuid.UUID, consumidor string) ([]uuid.UUID, error) {
	var ids []uuid.UUID
	err := x.db.SysTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT set_config('lock_timeout', $1, true)`, EsperaTravaReenvio); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `UPDATE evento_entregas SET estado = 'pendente', tentativas = 0, proxima_em = now(), reservado_ate = NULL, entregue_em = NULL
			WHERE evento_id = ANY($1) AND consumidor = $2 AND estado IN ('falhou', 'entregue', 'pendente') RETURNING evento_id`, eventoIDs, consumidor)
		if err != nil {
			return err
		}
		ids, err = pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
		return err
	})
	return ids, err
}

// Expurgar apaga, em lotes, os eventos distribuídos e sem entrega pendente: os entregues com mais de "entregues" e os
// com entrega que falhou com mais de "falhas" (as entregas vão junto, por cascata). Devolve quantos eventos apagou.
func (x *Despachante) Expurgar(ctx context.Context, entregues, falhas time.Time) (int64, error) {
	var total int64
	for {
		var n int64
		err := x.db.SysTx(ctx, func(tx pgx.Tx) error {
			tag, err := tx.Exec(ctx, `
				DELETE FROM eventos WHERE id IN (
					SELECT e.id FROM eventos e
					WHERE e.distribuido_em IS NOT NULL AND e.ocorrido_em < $1
					  AND NOT EXISTS (SELECT 1 FROM evento_entregas d WHERE d.evento_id = e.id AND d.estado IN ('pendente', 'em_andamento'))
					  AND (e.ocorrido_em < $2 OR NOT EXISTS (SELECT 1 FROM evento_entregas d WHERE d.evento_id = e.id AND d.estado = 'falhou'))
					ORDER BY e.ocorrido_em LIMIT 1000)`, entregues, falhas)
			n = tag.RowsAffected()
			return err
		})
		total += n
		if err != nil || n < 1000 {
			return total, err
		}
	}
}

// Nomes são os consumidores registrados (a guarda dos nomes em português da central de registros confere cada um).
func (x *Despachante) Nomes() []string {
	x.mu.RLock()
	defer x.mu.RUnlock()
	out := make([]string, 0, len(x.consumidores))
	for _, c := range x.consumidores {
		out = append(out, c.Nome())
	}
	return out
}
