// Package sincronia reúne o protocolo de delta dos caches do Modo vendedor (catálogo e clientes): corte fixo (`ate`), cursor
// estável por (atualizado_em, id) e um «sincronizado_em» que não pula quem confirma depois da leitura.
package sincronia

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/db"
)

// Folga é a margem do cursor em relação ao agora (relógio e transações que começam neste instante).
const Folga = 10 * time.Second

// FolgaCega é a folga usada quando o servidor não consegue ver as transações das outras sessões: bem maior, para que uma
// transação demorada não faça o delta perder a mudança dela (o custo é reenviar mais).
const FolgaCega = 10 * time.Minute

// Cursor é a posição da sincronização por páginas: o corte `ate` (tirado na primeira página e repetido nas seguintes) e a última
// linha entregue.
type Cursor struct {
	Ate      *time.Time
	AposTs   time.Time
	AposID   uuid.UUID
	Primeira bool
}

// LerCursor lê e valida `ate` e `apos` do modo sincronização; erros de formato entram em campos.
func LerCursor(sincronizar bool, ate, apos string, campos apperr.Fields) Cursor {
	c := Cursor{Primeira: apos == ""}
	if !sincronizar {
		return c
	}
	if ate != "" {
		t, err := time.Parse(time.RFC3339Nano, ate)
		if err != nil {
			campos["ate"] = "Use o valor «ate» retornado na primeira página."
		}
		c.Ate = &t
	}
	if apos != "" {
		ts, id, ok := strings.Cut(apos, "|")
		var e1, e2 error
		c.AposTs, e1 = time.Parse(time.RFC3339Nano, ts)
		c.AposID, e2 = uuid.Parse(id)
		if !ok || e1 != nil || e2 != nil || c.Ate == nil {
			campos["apos"] = "Use o valor «proximo» retornado na página anterior, junto com o mesmo «ate»."
		}
	}
	return c
}

// FixarCorte tira o corte (agora) na primeira página; nas seguintes mantém o que veio. Devolve o texto para a resposta.
func (c *Cursor) FixarCorte(ctx context.Context, tx pgx.Tx) (string, error) {
	if c.Ate == nil {
		var agora time.Time
		if err := tx.QueryRow(ctx, `SELECT now()`).Scan(&agora); err != nil {
			return "", err
		}
		c.Ate = &agora
	}
	return c.Ate.UTC().Format(time.RFC3339Nano), nil
}

// Proximo é o texto do cursor depois da linha dada (para `apos` da página seguinte).
func Proximo(ts time.Time, id uuid.UUID) string {
	return ts.UTC().Format(time.RFC3339Nano) + "|" + id.String()
}

// InstanteSeguro é o `sincronizado_em` da resposta: o menor entre agora e o início da transação aberta mais antiga do banco, menos
// a folga. O `updated_at` é o início da transação que gravou e ela pode confirmar depois da leitura; com o cursor assim a mudança
// ainda cai no próximo delta. Se o servidor não enxerga as outras sessões (veja Verificar), usa a folga grande, nunca um valor sem folga.
func InstanteSeguro(ctx context.Context, d *db.DB, tx pgx.Tx) (time.Time, error) {
	var t time.Time
	if !leituraConfiavel(ctx, d) {
		err := tx.QueryRow(ctx, `SELECT now() - $1::interval`, segundos(FolgaCega)).Scan(&t)
		return t, err
	}
	err := tx.QueryRow(ctx, `SELECT least(now(), coalesce(app_xact_mais_antiga(), now())) - $1::interval`, segundos(Folga)).Scan(&t)
	return t, err
}

func segundos(d time.Duration) string { return fmt.Sprintf("%d seconds", int64(d.Seconds())) }

// ---------- conferência de que app_xact_mais_antiga() enxerga as outras sessões ----------

var (
	mu        sync.Mutex
	conferido bool
	confiavel bool
)

func leituraConfiavel(ctx context.Context, d *db.DB) bool {
	mu.Lock()
	defer mu.Unlock()
	if !conferido {
		confiavel = conferir(ctx, d, "app_xact_mais_antiga")
		conferido = true
	}
	return confiavel
}

// Verificar confere (e registra no log) se app_xact_mais_antiga() enxerga as transações de outras sessões. O Postgres devolve NULL
// para quem não tem pg_read_all_stats, e NULL aqui significaria «nenhuma transação aberta»: o cursor perderia mudanças sem avisar.
// Chamada na subida; se ainda não rodou, a primeira sincronização roda.
func Verificar(ctx context.Context, d *db.DB) bool {
	mu.Lock()
	defer mu.Unlock()
	confiavel = conferir(ctx, d, "app_xact_mais_antiga")
	conferido = true
	return confiavel
}

// ConferirLeitura roda a mesma conferência com outra função (para o teste de que um dono sem permissão é percebido).
func ConferirLeitura(ctx context.Context, d *db.DB, funcao string) (bool, error) {
	if !db.EhIdentificador(funcao) {
		return false, fmt.Errorf("sincronia: nome de função inválido %q", funcao)
	}
	return lerTransacaoAlheia(ctx, d, funcao)
}

func conferir(ctx context.Context, d *db.DB, funcao string) bool {
	ok, err := lerTransacaoAlheia(ctx, d, funcao)
	if err != nil {
		slog.ErrorContext(ctx, "sincronia: não consegui conferir a leitura das transações abertas; usando a folga grande no cursor do delta", "err", err, "folga", FolgaCega)
		return false
	}
	if !ok {
		slog.ErrorContext(ctx, "sincronia: "+funcao+"() não enxerga as transações de outras sessões (o dono da função precisa de pg_read_all_stats); usando a folga grande no cursor do delta", "folga", FolgaCega)
	}
	return ok
}

// lerTransacaoAlheia abre uma transação numa sessão e pergunta, de outra, se a função a enxerga.
func lerTransacaoAlheia(ctx context.Context, d *db.DB, funcao string) (bool, error) {
	alheia, err := d.Sys.Begin(ctx) //savepoint:ok transação de verdade numa conexão do pool (não é savepoint), só para ser vista de outra sessão
	if err != nil {
		return false, err
	}
	defer func() { _ = alheia.Rollback(ctx) }()
	var inicio time.Time
	if err := alheia.QueryRow(ctx, `SELECT now()`).Scan(&inicio); err != nil {
		return false, err
	}
	var visto *time.Time
	// x:ok sql: funcao é um dos dois nomes de função do Postgres passados por sincronia.go (constantes)
	if err := d.App.QueryRow(ctx, `SELECT `+funcao+`()`).Scan(&visto); err != nil {
		return false, err
	}
	return visto != nil && !visto.After(inicio), nil
}
