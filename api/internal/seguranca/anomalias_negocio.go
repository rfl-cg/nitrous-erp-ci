package seguranca

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
)

// Os limites já consideram empresa, loja, grupos, restrições, pessoa e vigência.
func limiteDaPessoa(ctx context.Context, tx pgx.Tx, u, loja uuid.UUID, chave string, agora time.Time) (acesso.LimiteEfetivo, error) {
	m, err := acesso.ResolverLimitesDaPessoa(ctx, tx, authctx.Atual(ctx).TenantID, u, loja, []string{chave}, agora)
	return m[chave], err
}

func regraFatiamento(ctx context.Context, tx pgx.Tx, l LimitesAnomalia) ([]AchadoAnomalia, error) {
	// A data de conversão/criação é do servidor, não a data editável da venda.
	rows, err := tx.Query(ctx, `SELECT p.created_by,p.loja_id,p.cliente_id,p.total FROM pedidos p
 JOIN situacoes_pedido s ON s.id=p.situacao_venda_id
 WHERE p.etapa='venda' AND NOT s.cancela AND p.deleted_at IS NULL AND p.created_by IS NOT NULL AND p.cliente_id IS NOT NULL
 AND coalesce(p.convertido_em,p.created_at)>=`+sqlDiaDeHoje+` ORDER BY 1,2,3`)
	if err != nil {
		return nil, err
	}
	type venda struct {
		Pessoa, Loja, Cliente uuid.UUID
		Total                 decimal.Decimal
	}
	vendas, err := pgx.CollectRows(rows, pgx.RowToStructByPos[venda])
	if err != nil {
		return nil, err
	}
	agora := time.Now()
	var out []AchadoAnomalia
	var anterior venda
	var livre, soma decimal.Decimal
	n := 0
	for _, v := range vendas {
		if anterior.Pessoa != v.Pessoa || anterior.Loja != v.Loja {
			lim, err := limiteDaPessoa(ctx, tx, v.Pessoa, v.Loja, acesso.LimiteValorMaxPedido, agora)
			if err != nil {
				return nil, err
			}
			livre = decimal.Zero
			if lim.Livre != nil {
				livre = *lim.Livre
			}
		}
		if anterior.Pessoa != v.Pessoa || anterior.Loja != v.Loja || anterior.Cliente != v.Cliente {
			soma = decimal.Zero
			n = 0
		}
		anterior = v
		if !livre.IsPositive() || v.Total.GreaterThan(livre) || !v.Total.GreaterThan(livre.Mul(decimal.New(int64(l.FatiamentoPct), -2))) {
			continue
		}
		n++
		soma = soma.Add(v.Total)
		if n == 3 && soma.GreaterThan(livre) {
			out = append(out, AchadoAnomalia{UsuarioID: v.Pessoa, Chave: fmt.Sprintf("fat:%s:%s:%s:%s", v.Pessoa, v.Loja, v.Cliente, br.DataEm(agora)), Texto: "%s registrou três vendas próximas do limite livre para o mesmo cliente no dia.", Detalhe: map[string]any{"cliente_id": v.Cliente, "loja_id": v.Loja}})
		}
	}
	return out, nil
}

func regraTeto(ctx context.Context, tx pgx.Tx, l LimitesAnomalia) ([]AchadoAnomalia, error) {
	return tetoNoDia(ctx, tx, l, time.Now())
}

// AchadosTeto avalia a regra do teto mensal com o relógio injetado (a regra só vale antes do dia 10).
func AchadosTeto(ctx context.Context, tx pgx.Tx, l LimitesAnomalia, agora time.Time) ([]AchadoAnomalia, error) {
	return tetoNoDia(ctx, tx, l, agora)
}

func tetoNoDia(ctx context.Context, tx pgx.Tx, l LimitesAnomalia, agora time.Time) ([]AchadoAnomalia, error) {
	hoje := br.DiaEmBrasilia(agora)
	if hoje.Day() >= 10 {
		return nil, nil
	}
	mes := br.InicioMes(hoje)
	rows, err := tx.Query(ctx, `SELECT usuario_id,chave,consumido,aprovado_extra FROM limite_consumos WHERE periodo=$1 AND consumido>0`, mes)
	if err != nil {
		return nil, err
	}
	type saldo struct {
		Pessoa       uuid.UUID
		Chave        string
		Usado, Extra decimal.Decimal
	}
	saldos, err := pgx.CollectRows(rows, pgx.RowToStructByPos[saldo])
	if err != nil {
		return nil, err
	}
	var out []AchadoAnomalia
	for _, v := range saldos {
		info, ok := acesso.InfoLimite(v.Chave)
		if !ok || info.Acumula != acesso.AcumulaMes {
			continue
		}
		lim, err := limiteDaPessoa(ctx, tx, v.Pessoa, uuid.Nil, v.Chave, agora)
		if err != nil {
			return nil, err
		}
		teto := lim.Teto
		if teto == nil && lim.Livre != nil {
			t := lim.Livre.Add(v.Extra)
			teto = &t
		}
		if teto != nil && teto.IsPositive() && v.Usado.GreaterThan(teto.Mul(decimal.New(int64(l.TetoPct), -2))) {
			out = append(out, AchadoAnomalia{UsuarioID: v.Pessoa, Chave: fmt.Sprintf("teto:%s:%s:%s", v.Pessoa, v.Chave, mes.Format(time.DateOnly)), Texto: fmt.Sprintf("%%s já usou mais de %d%% do teto mensal antes do dia 10.", l.TetoPct), Detalhe: map[string]any{"chave": v.Chave}})
		}
	}
	return out, nil
}

func regraComissao(ctx context.Context, tx pgx.Tx, l LimitesAnomalia) ([]AchadoAnomalia, error) {
	rows, err := tx.Query(ctx, `SELECT a.ator_id,count(DISTINCT a.entidade_id)::int FROM audit_log a
 JOIN comissao_fechamento_itens i ON i.pedido_id=a.entidade_id AND i.estorno_de_devolucao_id IS NULL AND i.desfeito_em IS NULL
 JOIN comissao_fechamentos f ON f.id=i.fechamento_id AND f.desfeito_em IS NULL AND f.fechado_em<a.created_at
 WHERE a.entidade='pedido' AND a.ator_tipo='usuario' AND a.ator_id IS NOT NULL AND a.created_at>now()-interval '24 hours'
 AND (a.acao IN ('devolucao_registrada','venda_excluida','excluido') OR (a.acao='situacao_alterada' AND a.dados->>'cancelada'='true'))
 GROUP BY a.ator_id HAVING count(DISTINCT a.entidade_id)>=$1`, l.Cancelamentos)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (AchadoAnomalia, error) {
		var u uuid.UUID
		var n int
		err := r.Scan(&u, &n)
		return AchadoAnomalia{UsuarioID: u, Chave: "com:" + u.String(), Texto: fmt.Sprintf("%%s cancelou ou devolveu %d vendas já comissionadas em 24 horas.", n)}, err
	})
}

func regraPermissaoJanela(ctx context.Context, tx pgx.Tx, l LimitesAnomalia) ([]AchadoAnomalia, error) {
	rows, err := tx.Query(ctx, `SELECT DISTINCT fim.entidade_id,fim.id FROM audit_log fim
 JOIN audit_log inicio ON inicio.entidade='usuario_acesso' AND inicio.acao='ajustes_alterados' AND inicio.entidade_id=fim.entidade_id
 AND inicio.created_at<fim.created_at AND inicio.created_at>fim.created_at-make_interval(hours=>$1)
 JOIN acesso_log a ON a.usuario_id=fim.entidade_id AND a.criado_em BETWEEN inicio.created_at AND fim.created_at
 WHERE fim.entidade='usuario_acesso' AND fim.acao='ajustes_alterados' AND fim.created_at>now()-interval '30 minutes'
 AND a.evento IN ('ver','listar','revelar','exportar','imprimir','enviar')
 AND EXISTS (SELECT 1 FROM jsonb_array_elements_text(inicio.dados->'concedidas') k WHERE fim.dados->'retiradas' ? k)`, l.JanelaHoras)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (AchadoAnomalia, error) {
		var u, id uuid.UUID
		err := r.Scan(&u, &id)
		return AchadoAnomalia{UsuarioID: u, Chave: "per:" + id.String(), Texto: "%s realizou uma ação sensível entre a concessão e a retirada de uma permissão."}, err
	})
}
