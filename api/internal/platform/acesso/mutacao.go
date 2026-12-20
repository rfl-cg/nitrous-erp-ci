package acesso

import (
	"context"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"
	"log/slog"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/authctx"
	"time"
)

// Medida usa a unidade do catálogo. A avaliação tardia permite evitar leituras
// auxiliares quando a empresa não configurou a chave.
type Medida struct {
	Chave    string
	Valor    decimal.Decimal
	Calcular func() (decimal.Decimal, error)
}

func Valor(chave string, v decimal.Decimal) Medida { return Medida{Chave: chave, Valor: v} }
func Horas(desde, agora time.Time) decimal.Decimal {
	return decimal.NewFromInt(int64(agora.Sub(desde))).Div(decimal.NewFromInt(int64(time.Hour)))
}
func Percentual(parte, base decimal.Decimal) decimal.Decimal {
	if !base.IsPositive() {
		return decimal.Zero
	}
	return parte.Mul(decimal.NewFromInt(100)).Div(base)
}

// AprovarExcessos é a integração da PERM-13. Sem prova, a operação permanece bloqueada.
var AprovarExcessos = func(ctx context.Context, tx pgx.Tx, loja, alvo uuid.UUID, excessos []Excesso) error {
	return apperr.ConflictCode("limite-aprovacao", excessos[0].Msg+" Solicite aprovação.")
}

func ConferirMedidas(ctx context.Context, tx pgx.Tx, loja, alvo uuid.UUID, medidas ...Medida) error {
	chaves := make([]string, len(medidas))
	for i, m := range medidas {
		chaves[i] = m.Chave
	}
	l, err := CarregarLimites(ctx, tx, authctx.Atual(ctx), loja, chaves, time.Now())
	if err != nil || l == nil {
		return err
	}
	return l.ConferirMedidas(ctx, tx, loja, alvo, medidas...)
}
func (l *LimitesDoDocumento) ConferirMedidas(ctx context.Context, tx pgx.Tx, loja, alvo uuid.UUID, medidas ...Medida) error {
	if l == nil {
		return nil
	}
	var pendentes []Excesso
	for _, m := range medidas {
		n, ok := l.num[m.Chave]
		if !ok {
			continue
		}
		if m.Calcular != nil {
			v, err := m.Calcular()
			if err != nil {
				return err
			}
			m.Valor = v
		}
		faixa := n.Classificar(m.Valor)
		if faixa == FaixaLivre {
			continue
		}
		if l.sombra[m.Chave] {
			slog.InfoContext(ctx, "limite em sombra", "chave", m.Chave, "faixa", faixa)
			continue
		}
		info, _ := InfoLimite(m.Chave)
		if faixa == FaixaNegado {
			return apperr.ConflictCode("limite-negado", info.Nome+": acima do teto permitido.")
		}
		pendentes = append(pendentes, Excesso{Chave: m.Chave, Valor: m.Valor, Faixa: faixa, Msg: info.Nome + ": limite excedido."})
	}
	if len(pendentes) > 0 {
		return AprovarExcessos(ctx, tx, loja, alvo, pendentes)
	}
	return nil
}
