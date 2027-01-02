package liberacao

import (
	"context"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/jobs"
	"nitrous/api/internal/platform/registro"
)

// A observação não toca o banco na requisição: perms.Require só soma um contador em memória (limitado; cheio, descarta) e a rotina de
// fundo decide, por empresa, o que seria bloqueado e grava a contagem do dia.
const (
	// TetoFila limita as combinações empresa, serviço, canal e dia esperando gravação.
	TetoFila       = 20_000
	intervaloFila  = 30 * time.Second
	prazoDaParada  = 5 * time.Second
	canalHTTP      = "http"
	canalMCP       = "mcp"
	canalRotina    = "job"
	tipoSistema    = "sistema"
	canalAgendador = "agendador"
)

type chave struct {
	empresa uuid.UUID
	servico string
	canal   string
	dia     string
}

type contagem struct {
	n                int64
	primeiro, ultimo time.Time
}

type fila struct {
	mu    sync.Mutex
	itens map[chave]contagem
	// vistas são as operações já contadas desde a última descarga (ver contar)
	vistas      map[uso]struct{}
	descartadas int64
	// gravando deixa só uma descarga por vez
	gravando sync.Mutex
}

// uso é um serviço usado por uma operação (pedido ou rodada de fundo). O minuto entra na chave porque o código da operação pode
// vir de quem chama (X-Request-Id): uma integração que repete o mesmo código conta ao menos uma vez por minuto.
type uso struct {
	minuto   int64
	operacao string
	empresa  uuid.UUID
	servico  string
}

// contar soma um uso por operação: as várias conferências de permissão de um mesmo pedido são um uso só. Sem código de
// operação, cada conferência conta. O conjunto tem o teto da fila e recomeça quando enche.
func (f *fila) contar(operacao string, k chave, agora time.Time) {
	if operacao != "" {
		u := uso{agora.Unix() / 60, operacao, k.empresa, k.servico}
		f.mu.Lock()
		_, ja := f.vistas[u]
		if !ja {
			if f.vistas == nil || len(f.vistas) >= TetoFila {
				f.vistas = map[uso]struct{}{}
			}
			f.vistas[u] = struct{}{}
		}
		f.mu.Unlock()
		if ja {
			return
		}
	}
	f.somar(k, contagem{n: 1, primeiro: agora, ultimo: agora})
}

// somar junta a contagem na fila; chave nova com a fila cheia é descartada.
func (f *fila) somar(k chave, c contagem) {
	f.mu.Lock()
	defer f.mu.Unlock()
	atual, ok := f.itens[k]
	if !ok {
		if len(f.itens) >= TetoFila {
			f.descartadas += c.n
			return
		}
		if f.itens == nil {
			f.itens = map[chave]contagem{}
		}
		f.itens[k] = c
		return
	}
	atual.n += c.n
	if c.primeiro.Before(atual.primeiro) {
		atual.primeiro = c.primeiro
	}
	if c.ultimo.After(atual.ultimo) {
		atual.ultimo = c.ultimo
	}
	f.itens[k] = atual
}

func canalDe(p authctx.Principal) string {
	switch {
	case p.Canal == canalMCP:
		return canalMCP
	case p.Tipo == tipoSistema || p.Canal == canalAgendador:
		return canalRotina
	}
	return canalHTTP
}

// Observar é o gancho do perms.Require: anota que a permissão concedida usa um serviço. Não devolve nada e não consulta o banco.
// O acesso de suporte (CD-17) não conta: é o dono olhando, não a empresa usando.
func (s *Service) Observar(ctx context.Context, perm string) {
	servico := ServicoDaPermissao(perm)
	if servico == "" {
		return
	}
	p, ok := authctx.From(ctx)
	if !ok || p.TenantID == uuid.Nil || p.Suporte != nil {
		return
	}
	agora := s.Agora()
	s.fila.contar(registro.IDOperacao(ctx), chave{empresa: p.TenantID, servico: servico, canal: canalDe(p), dia: br.DiaEmBrasilia(agora).Format(time.DateOnly)}, agora)
}

func compararChaves(a, b chave) int {
	if c := strings.Compare(a.empresa.String(), b.empresa.String()); c != 0 {
		return c
	}
	if c := strings.Compare(a.servico, b.servico); c != 0 {
		return c
	}
	if c := strings.Compare(a.canal, b.canal); c != 0 {
		return c
	}
	return strings.Compare(a.dia, b.dia)
}

// Descarregar decide o que está na fila e grava o que seria bloqueado. Empresa cuja situação não pôde ser lida, e gravação que falhou,
// voltam para a fila; serviço liberado é esquecido. Devolve quantas linhas gravou.
func (s *Service) Descarregar(ctx context.Context) (int, error) {
	s.fila.gravando.Lock()
	defer s.fila.gravando.Unlock()
	s.fila.mu.Lock()
	itens, descartadas := s.fila.itens, s.fila.descartadas
	s.fila.itens, s.fila.vistas, s.fila.descartadas = nil, nil, 0
	s.fila.mu.Unlock()
	if descartadas > 0 {
		slog.WarnContext(ctx, "liberacao: fila cheia, observações descartadas", "falhas", descartadas)
	}
	if len(itens) == 0 {
		return 0, nil
	}
	var primeiro error
	var bloqueadas []chave
	for _, k := range slices.SortedFunc(maps.Keys(itens), compararChaves) {
		ectx := authctx.With(ctx, authctx.Principal{TenantID: k.empresa, Nome: "Liberação de serviços", Tipo: tipoSistema, Canal: canalAgendador})
		e, err := s.estado(ectx)
		if err != nil {
			if primeiro == nil {
				primeiro = err
			}
			s.fila.somar(k, itens[k])
			continue
		}
		if ok, _ := s.decidir(ectx, e, k.servico); !ok {
			bloqueadas = append(bloqueadas, k)
		}
	}
	if len(bloqueadas) == 0 {
		return 0, primeiro
	}
	err := s.db.SysTx(ctx, func(tx pgx.Tx) error {
		lote := &pgx.Batch{}
		for _, k := range bloqueadas {
			c := itens[k]
			lote.Queue(`INSERT INTO plataforma_liberacao_observacoes AS o (empresa_id, servico, canal, dia, contagem, primeiro_em, ultimo_em)
				VALUES ($1, $2, $3, $4::date, $5, $6, $7)
				ON CONFLICT (empresa_id, servico, canal, dia) DO UPDATE SET contagem = o.contagem + EXCLUDED.contagem,
					primeiro_em = least(o.primeiro_em, EXCLUDED.primeiro_em), ultimo_em = greatest(o.ultimo_em, EXCLUDED.ultimo_em)`,
				k.empresa, k.servico, k.canal, k.dia, c.n, c.primeiro, c.ultimo)
		}
		return tx.SendBatch(ctx, lote).Close()
	})
	if err != nil {
		for _, k := range bloqueadas {
			s.fila.somar(k, itens[k])
		}
		return 0, err
	}
	return len(bloqueadas), primeiro
}

// Iniciar grava a fila a cada 30 s até o contexto acabar e, na parada, grava o que restou. O canal fecha quando terminou.
func (s *Service) Iniciar(ctx context.Context) <-chan struct{} {
	rodada := func(ctx context.Context) error {
		_, err := s.Descarregar(ctx)
		return err
	}
	laco := jobs.Periodica(ctx, jobs.Rotina{Rotulo: "liberacao: gravação das observações", AtrasoInicial: intervaloFila, Intervalo: intervaloFila}, rodada)
	pronto := make(chan struct{})
	jobs.Go(ctx, "liberacao: esvaziar a fila na parada", func() {
		defer close(pronto)
		<-laco
		parada, cancel := context.WithTimeout(context.WithoutCancel(ctx), prazoDaParada)
		defer cancel()
		if err := rodada(parada); err != nil {
			slog.WarnContext(parada, "liberacao: falha ao gravar as observações na parada", "err", err)
		}
	})
	return pronto
}
