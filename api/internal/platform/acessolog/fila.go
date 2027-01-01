package acessolog

import (
	"context"
	"log/slog"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"

	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/jobs"
	"nitrous/api/internal/platform/metricas"
	"nitrous/api/internal/platform/texto"

	"github.com/jackc/pgx/v5"
)

// Limites da escrita assíncrona (§20.4): 10 mil eventos na fila por instância; lotes de até 200 linhas por empresa; a fila esvazia a cada
// segundo e, na parada da API, em até 5 s.
const (
	TamanhoFila     = 10_000
	TamanhoLote     = 200
	IntervaloFila   = time.Second
	PrazoParada     = 5 * time.Second
	janelaVer       = 10 * time.Minute
	janelaNegado    = time.Minute
	maxTentativas   = 3
	limiteAmostrada = 50_000
)

type pendente struct {
	l          Linha
	tentativas int
}

var fila = struct {
	mu       sync.Mutex
	banco    *db.DB
	itens    []pendente
	vistos   map[string]time.Time
	descart  atomic.Int64
	gravadas atomic.Int64
	falhas   atomic.Int64
}{vistos: map[string]time.Time{}}

// Enfileirar registra o evento sem esperar: é a escrita ASSÍNCRONA, para ver, listar e negado. Nunca falha e nunca bloqueia a requisição:
// o evento inválido ou sem empresa é ignorado, a fila cheia descarta (e conta), e os repetidos são agrupados (ver: um por registro e
// pessoa a cada 10 min; negado: um por pessoa e motivo por minuto). Sem banco ligado (UsarBanco), só conta como descarte.
func Enfileirar(ctx context.Context, e EventoAcesso) {
	l, err := linhaDe(ctx, e)
	if err != nil {
		slog.DebugContext(ctx, "acessolog: evento ignorado", "err", err)
		return
	}
	janela := time.Duration(0)
	switch e.Tipo {
	case EventoVer:
		janela = janelaVer
	case EventoNegado:
		janela = janelaNegado
	}
	chave := l.TenantID.String() + "|" + l.UsuarioID.String() + "|" + l.AtorID.String() + "|" + e.Tipo + "|" + e.Dominio + "|" + e.EntidadeID.String() + "|" + e.Motivo
	agoraT := relogio()
	fila.mu.Lock()
	defer fila.mu.Unlock()
	if fila.banco == nil {
		return
	}
	if janela > 0 {
		if ultima, ok := fila.vistos[chave]; ok && agoraT.Sub(ultima) < janela {
			return
		}
	}
	if len(fila.itens) >= TamanhoFila {
		fila.descart.Add(1)
		return
	}
	if janela > 0 {
		if len(fila.vistos) >= limiteAmostrada { // poda: a janela é curta, o que passou dela não faz falta
			for k, v := range fila.vistos {
				if agoraT.Sub(v) >= janelaVer {
					delete(fila.vistos, k)
				}
			}
		}
		if len(fila.vistos) < limiteAmostrada {
			fila.vistos[chave] = agoraT
		}
	}
	fila.itens = append(fila.itens, pendente{l: l})
}

// UsarBanco liga a gravação da fila neste banco (nil desliga e esvazia a fila). Iniciar chama; os testes usam direto com Descarregar.
func UsarBanco(d *db.DB) {
	fila.mu.Lock()
	defer fila.mu.Unlock()
	fila.banco = d
	fila.itens = nil
	fila.vistos = map[string]time.Time{}
}

// Descartes conta os eventos que não couberam na fila: nitrous_acesso_log_descartes_total (alerta operacional: mais de zero em 5 min).
func Descartes() int64 { return fila.descart.Load() }

// TamanhoDaFila é o medidor nitrous_acesso_log_fila.
func TamanhoDaFila() int {
	fila.mu.Lock()
	defer fila.mu.Unlock()
	return len(fila.itens)
}

// Gravadas e FalhasDeEscrita são contadores desde a subida (diagnóstico).
func Gravadas() int64        { return fila.gravadas.Load() }
func FalhasDeEscrita() int64 { return fila.falhas.Load() }

// Descarregar grava a fila, uma transação por empresa e por lote de até 200 linhas, e devolve quantas linhas gravou. A falha de uma
// empresa não perde as outras: o evento volta à fila até 3 vezes e depois é contado como descarte. O erro devolvido é o primeiro.
func Descarregar(ctx context.Context) (int, error) {
	fila.mu.Lock()
	d, itens := fila.banco, fila.itens
	fila.itens = nil
	fila.mu.Unlock()
	if d == nil || len(itens) == 0 {
		return 0, nil
	}
	porEmpresa := map[uuid.UUID][]pendente{}
	ordem := []uuid.UUID{}
	for _, it := range itens {
		if _, ok := porEmpresa[it.l.TenantID]; !ok {
			ordem = append(ordem, it.l.TenantID)
		}
		porEmpresa[it.l.TenantID] = append(porEmpresa[it.l.TenantID], it)
	}
	gravadas := 0
	var primeiro error
	var devolver []pendente
	for _, tenant := range ordem {
		todos := porEmpresa[tenant]
		tctx := authctx.With(ctx, authctx.Principal{TenantID: tenant, Tipo: "usuario", Nome: "Trilha de acesso"})
		for len(todos) > 0 {
			n := min(TamanhoLote, len(todos))
			lote := todos[:n]
			todos = todos[n:]
			linhas := make([]Linha, n)
			for i := range lote {
				linhas[i] = lote[i].l
			}
			if err := d.Tx(tctx, func(tx pgx.Tx) error { return anexar(tctx, tx, linhas) }); err != nil {
				fila.falhas.Add(1)
				slog.WarnContext(ctx, "acessolog: falha ao gravar a fila da trilha de acesso", "linhas", n, "err", err)
				if primeiro == nil {
					primeiro = err
				}
				for _, it := range lote {
					it.tentativas++
					if it.tentativas >= maxTentativas {
						fila.descart.Add(1)
						continue
					}
					devolver = append(devolver, it)
				}
				continue
			}
			gravadas += n
			fila.gravadas.Add(int64(n))
		}
	}
	if len(devolver) > 0 {
		fila.mu.Lock()
		n := min(len(devolver), TamanhoFila-len(fila.itens))
		fila.descart.Add(int64(len(devolver) - n))
		fila.itens = append(devolver[:n], fila.itens...)
		fila.mu.Unlock()
	}
	return gravadas, primeiro
}

// Iniciar liga a escrita assíncrona neste banco e esvazia a fila a cada segundo até o contexto acabar; na parada, esvazia o que restou em
// até 5 s. O canal fecha quando tudo terminou (grupo de desligamento, ROB-26).
func Iniciar(ctx context.Context, d *db.DB) <-chan struct{} {
	UsarBanco(d)
	laco := jobs.Periodica(ctx, jobs.Rotina{Rotulo: "acessolog: gravação da fila", AtrasoInicial: IntervaloFila, Intervalo: IntervaloFila, ErroJaRegistrado: true},
		func(ctx context.Context) error {
			_, err := Descarregar(ctx)
			return err
		})
	pronto := make(chan struct{})
	jobs.Go(ctx, "acessolog: esvaziar a fila na parada", func() {
		defer close(pronto)
		<-laco
		parada, cancel := context.WithTimeout(context.WithoutCancel(ctx), PrazoParada)
		defer cancel()
		for range 50 { // até o prazo ou até a fila esvaziar (a gravação de cada rodada já é em lotes)
			if parada.Err() != nil || TamanhoDaFila() == 0 {
				break
			}
			if _, err := Descarregar(parada); err != nil {
				break
			}
		}
	})
	return pronto
}

// Recusa anota na fila uma recusa de permissão, escopo, contexto ou limite (403) vinda de um erro de domínio; o HTTP e o MCP chamam do mesmo
// ponto em que convertem o erro. O motivo é o código do erro (nunca a frase, que pode citar o registro). Outro tipo de erro não faz nada.
func Recusa(ctx context.Context, e *apperr.Error) {
	// CD-17: a recusa no acesso de suporte não é tentativa de ninguém da empresa; não entra na trilha nem na detecção de anomalia
	if e == nil || e.Kind != apperr.KindForbidden || authctx.Atual(ctx).Suporte != nil {
		return
	}
	motivo := Codigo(e.Code, "permissao")
	Enfileirar(ctx, EventoAcesso{Tipo: EventoNegado, Dominio: Codigo(acesso.RotaDe(ctx), "permissao"), Motivo: motivo})
}

// Codigo reduz um texto técnico (código de erro, id de operação, caminho) a um código aceito pela trilha: minúsculas, números e . _ : -,
// começando por letra ou número e com no máximo 80 letras. Vazio ou sem nada aproveitável vale padrao.
func Codigo(s, padrao string) string {
	c := strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '_' || r == '.' || r == ':' || r == '-' {
			return r
		}
		return '_'
	}, strings.ToLower(s))
	if c == "" || c[0] == '_' || c[0] == '-' {
		return padrao
	}
	return texto.LimitarBytes(c, 80)
}

func init() {
	// PERM-41: a recusa de ferramenta de IA fora do perfil entra na trilha como «negado» (domínio ia.<ferramenta>); alimenta ia_sondagem.
	acesso.RegistrarRecusaIA(func(ctx context.Context, _ acesso.TipoIA, nome, motivo string) {
		Enfileirar(ctx, EventoAcesso{Tipo: EventoNegado, Dominio: Codigo("ia."+nome, "ia"), Motivo: motivo})
	})

	metricas.Registrar("acessolog", func(e *metricas.Escritor) {
		e.Contador("nitrous_acesso_log_descartes_total", "Eventos da trilha de acesso que não couberam na fila (alerta: mais de zero em 5 min)", float64(Descartes()))
		e.Medidor("nitrous_acesso_log_fila", "Eventos aguardando registro na trilha de acesso", float64(TamanhoDaFila()))
		e.Contador("nitrous_acesso_log_gravadas_total", "Linhas da fila gravadas na trilha de acesso", float64(Gravadas()))
		e.Contador("nitrous_acesso_log_falhas_total", "Lotes da fila da trilha de acesso que falharam ao gravar", float64(FalhasDeEscrita()))
	})
}
