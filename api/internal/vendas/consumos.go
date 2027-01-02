package vendas

import (
	"context"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"
	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/acesso/consumo"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/jobs"
	"nitrous/api/internal/platform/num"
	"time"
)

func (s *Service) IniciarReconciliacaoLimites(ctx context.Context) <-chan struct{} {
	return jobs.Iniciar(ctx, 24*time.Hour, "reconciliar limites", func(ctx context.Context) error {
		return jobs.PorEmpresa(ctx, s.db.Sys, "SELECT tenant_id FROM app_empresas_consumos($1)", time.Now(), "reconciliar limites", "Limites", func(ctx context.Context) error {
			return s.db.Tx(ctx, func(tx pgx.Tx) error { return consumo.ReconciliarConsumos(ctx, tx) })
		})
	})
}

func consumosPedido(ctx context.Context, tx pgx.Tx, p Pedido, l *acesso.LimitesDoDocumento, estorno bool) ([]acesso.Excesso, error) {
	return avaliarConsumos(ctx, tx, p, l, estorno, func(n acesso.LimiteEfetivo, valor decimal.Decimal) (*acesso.Excesso, error) {
		return consumo.Consumir(ctx, tx, p.ID, n, valor)
	})
}

func avaliarConsumos(ctx context.Context, tx pgx.Tx, p Pedido, l *acesso.LimitesDoDocumento, estorno bool, avaliar func(acesso.LimiteEfetivo, decimal.Decimal) (*acesso.Excesso, error)) ([]acesso.Excesso, error) {
	// O estorno devolve a reserva sempre que houver lançamento, mesmo que o modo tenha saído de «ativo».
	if foraDosLimites(ctx, p.Importado) || (!estorno && acesso.ModoDaChave(authctx.Atual(ctx).AcessoModos, acesso.VendaDiaria) != acesso.ModoAtivo) {
		return nil, nil
	}
	_, desc := descontoValores(p)
	var excessos []acesso.Excesso
	for _, k := range []string{acesso.DescontoMensal, acesso.VendaDiaria} {
		n, ok := l.Numero(k)
		if !ok && !estorno {
			continue
		}
		n.Chave = k
		valor := num.DecOuZero(p.Total)
		if k == acesso.DescontoMensal {
			valor = decimal.Max(decimal.Zero, desc)
		}
		if estorno {
			valor = decimal.Zero
		}
		e, err := avaliar(n, valor)
		if err != nil {
			return nil, err
		}
		if e != nil {
			excessos = append(excessos, *e)
		}
	}
	return excessos, nil
}

// cred é o crédito pré-autorizado da gravação (nil fora dela: vale o que o pedido já tem reservado).
func sincronizarConsumo(ctx context.Context, tx pgx.Tx, p Pedido, excluir bool, cred *sessaoCredito) error {
	if foraDosLimites(ctx, p.Importado) {
		return nil
	}
	l, err := carregarLimitesDoPedido(ctx, tx, p.LojaID)
	if err != nil {
		return err
	}
	excessos, err := consumosPedido(ctx, tx, p, l, excluir || situacaoCancela(p.Situacao))
	if err != nil {
		return err
	}
	gerente, _ := ctx.Value(chaveGerente{}).(codigoConferido)
	for _, e := range excessos {
		if e.Faixa == acesso.FaixaNegado {
			return apperr.Conflict(e.Msg + " A aprovação não autoriza este valor.")
		}
	}
	if cred == nil && !gerente.ok && len(excessos) > 0 {
		if excessos, err = semOsPagosPeloCredito(ctx, tx, p, excessos); err != nil {
			return err
		}
	}
	for _, e := range excessos {
		if !gerente.ok {
			coberto, err := cred.cobreMes(ctx, tx, p, e)
			if err != nil {
				return err
			}
			if coberto {
				continue
			}
		}
		if !gerente.ok {
			return apperr.InvalidCode(apperr.CodigoGerenteExigido, map[string]string{"codigo_gerente": e.Msg + " Solicite a liberação do gerente." + complementoDoMes(cred, e)})
		}
		registrarLiberacao(ctx, LibLimite, e.Chave)
	}
	return nil
}

// complementoDoMes diz por que o crédito não pagou o excesso do teto mensal de desconto.
func complementoDoMes(cred *sessaoCredito, e acesso.Excesso) string {
	if e.Chave != acesso.DescontoMensal {
		return ""
	}
	return cred.complemento()
}
