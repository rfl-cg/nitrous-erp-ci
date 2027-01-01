package eventos

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/estoque/custosql"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/observ"
)

const (
	travaTempo       = 614
	JanelaVencido    = 30
	limiteTempo      = 100 // por tipo, empresa e data a cada passagem
	loteEmpresas     = 16
	atrasoTempo      = time.Minute
	intervaloTempo   = 2 * time.Second
	limiteDiasTempo  = 8
	tempoMaxEmpresa  = 10 * time.Second
	esperaTravaTempo = "1s"
)

// ResultadoTempo conta o que uma rodada publicou.
type ResultadoTempo struct {
	Empresas       int // empresas que rodaram
	Vencendo       int
	Vencido        int
	Certificado    int
	Teste          int
	EstoqueMinimo  int
	Cobranca       int
	Ciclica        int
	Retomada       int
	CompraAtrasada int
	Cheques        int
	Vales          int
	Fidelidade     int
	Satisfacao     int
	Assinatura     int
	Flex           int
	PedidoParado   int
	MetaEmRisco    int
	LoteVencendo   int
	LoteVencido    int
	CustoSubiu     int
}

func (r *ResultadoTempo) soma(o ResultadoTempo) {
	r.Empresas += o.Empresas
	r.Vencendo += o.Vencendo
	r.Vencido += o.Vencido
	r.Certificado += o.Certificado
	r.Teste += o.Teste
	r.EstoqueMinimo += o.EstoqueMinimo
	r.Cobranca += o.Cobranca
	r.Ciclica += o.Ciclica
	r.Retomada += o.Retomada
	r.CompraAtrasada += o.CompraAtrasada
	r.Cheques += o.Cheques
	r.Vales += o.Vales
	r.Fidelidade += o.Fidelidade
	r.Satisfacao += o.Satisfacao
	r.Assinatura += o.Assinatura
	r.Flex += o.Flex
	r.PedidoParado += o.PedidoParado
	r.MetaEmRisco += o.MetaEmRisco
	r.LoteVencendo += o.LoteVencendo
	r.LoteVencido += o.LoteVencido
	r.CustoSubiu += o.CustoSubiu
}

// RodarTempo executa uma passagem da varredura diária com o hoje de Brasília.
func (x *Despachante) RodarTempo(ctx context.Context, agora time.Time) (ResultadoTempo, error) {
	cursor := uuid.Nil
	return x.rodarTempo(ctx, agora, &cursor)
}

func (x *Despachante) rodarTempo(ctx context.Context, agora time.Time, cursor *uuid.UUID) (ResultadoTempo, error) {
	hoje := br.DataEm(agora)
	var empresas []uuid.UUID
	err := x.db.SysTx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT t.id FROM tenants t LEFT JOIN eventos_tempo e ON e.tenant_id = t.id
			WHERE t.id > $2 AND (e.ultima_rodada IS NULL OR e.ultima_rodada < $1::date
			  OR EXISTS (SELECT 1 FROM unnest(dias_pendentes) AS d WHERE d <= $1::date))
			ORDER BY t.id LIMIT $3`, hoje, *cursor, loteEmpresas)
		if err != nil {
			return err
		}
		empresas, err = pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
		return err
	})
	if err != nil {
		observ.Falha(ctx, "eventos.listar_empresas_varredura", err)
		slog.ErrorContext(ctx, "eventos: listar empresas para a varredura", "err", err)
		return ResultadoTempo{}, fmt.Errorf("listar empresas: %w", err)
	}
	var total ResultadoTempo
	var primeiro error
	for _, id := range empresas {
		if ctx.Err() != nil {
			return total, ctx.Err()
		}
		*cursor = id
		c := authctx.With(ctx, authctx.Principal{TenantID: id, Canal: "agendador"})
		limite := x.Cfg.TempoEmpresa
		if limite <= 0 {
			limite = tempoMaxEmpresa
		}
		c, cancelar := context.WithTimeout(c, limite)
		r, err := x.tempoEmpresa(c, hoje)
		x.varrerArquivosPendentes(c)
		cancelar()
		total.soma(r)
		if err != nil {
			if ctx.Err() != nil {
				return total, ctx.Err()
			}
			observ.Falha(c, "eventos.varredura_empresa", err)
			slog.ErrorContext(ctx, "eventos: tempo", "tenant", id, "err", err)
			if primeiro == nil {
				primeiro = err
			}
		}
	}
	if len(empresas) < loteEmpresas {
		*cursor = uuid.Nil
	}
	return total, primeiro
}

// Agenda os dias decorridos antes de processá-los. Datas pendentes voltam
// ao fim da fila para dar vez às outras, mesmo após reinício, e as datas que
// falham na passagem vão para o fim da fila (rebaixarDiasTempo).
func (x *Despachante) tempoEmpresa(ctx context.Context, hoje string) (res ResultadoTempo, err error) {
	var dias []string
	err = x.tempoTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO eventos_tempo (tenant_id) VALUES (app_tenant()) ON CONFLICT DO NOTHING`); err != nil {
			return err
		}
		return tx.QueryRow(ctx, `WITH agenda AS (
			SELECT dias_pendentes, coalesce(
				greatest(ultima_rodada, (SELECT max(d) FROM unnest(dias_pendentes) AS d)),
				$1::date - 1
			) AS ultimo_dia
			FROM eventos_tempo WHERE tenant_id = app_tenant()
		), fila AS (
			SELECT ARRAY(SELECT d FROM unnest(dias_pendentes) AS d WHERE d <= $1::date)
				|| ARRAY(SELECT ultimo_dia + n FROM generate_series(1, $1::date - ultimo_dia) AS n) AS prontas,
				ARRAY(SELECT d FROM unnest(dias_pendentes) AS d WHERE d > $1::date) AS futuras
			FROM agenda
		)
		UPDATE eventos_tempo SET dias_pendentes = fila.prontas[$2 + 1:] || fila.prontas[:$2] || fila.futuras
		FROM fila WHERE tenant_id = app_tenant()
		RETURNING fila.prontas[:$2]::text[]`, hoje, limiteDiasTempo).Scan(&dias)
	})
	if err != nil || len(dias) == 0 {
		return res, err
	}

	res.Empresas = 1
	var falhas error
	var falhados []string
	// Uma data que falha vai para o fim da fila, numa só transação ao fim da passagem: na próxima as outras vêm antes e ela
	// não esgota sozinha o tempo da empresa. Roda fora do prazo da empresa, que pode ter acabado por causa dela. Data só
	// incompleta (lote cheio, sem erro) não é rebaixada: está progredindo e mantém o lugar.
	defer func() {
		if len(falhados) > 0 {
			if e := x.rebaixarDiasTempo(ctx, falhados); e != nil {
				err = errors.Join(err, e)
			}
		}
	}()
	for _, dia := range dias {
		if ctx.Err() != nil {
			return res, ctx.Err()
		}
		if e := x.lotesTempo(ctx, dia, &res); e != nil {
			falhas = errors.Join(falhas, e)
			falhados = append(falhados, dia)
		}
	}
	return res, falhas
}

func (x *Despachante) rebaixarDiasTempo(ctx context.Context, dias []string) error {
	c, cancelar := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancelar()
	return x.tempoTx(c, func(tx pgx.Tx) error {
		_, err := tx.Exec(c, `UPDATE eventos_tempo SET dias_pendentes =
				ARRAY(SELECT d FROM unnest(dias_pendentes) AS d WHERE NOT d = ANY($1::date[]))
				|| ARRAY(SELECT d FROM unnest(dias_pendentes) AS d WHERE d = ANY($1::date[]))
			WHERE tenant_id = app_tenant()`, dias)
		return err
	})
}

func (x *Despachante) lotesTempo(ctx context.Context, dia string, res *ResultadoTempo) error {
	tipos := []string{LancamentoVencendo, LancamentoVencido, CobrancaPasso, CertificadoVencendo, EstoqueAbaixoDoMinimo, ContagemCiclicaSugerida, OrcamentoParado, CompraAtrasada, ChequeBomPara, TesteTerminando, ValeVencendo, FidelidadePontosVencendo, SatisfacaoDevida, AssinaturaLembrete, FlexMesFechado, PedidoParado, MetaEmRisco, LoteVencendo, LoteVencido, CustoSubiu}
	publicados := []*int{&res.Vencendo, &res.Vencido, &res.Cobranca, &res.Certificado, &res.EstoqueMinimo, &res.Ciclica, &res.Retomada, &res.CompraAtrasada, &res.Cheques, &res.Teste, &res.Vales, &res.Fidelidade, &res.Satisfacao, &res.Assinatura, &res.Flex, &res.PedidoParado, &res.MetaEmRisco, &res.LoteVencendo, &res.LoteVencido, &res.CustoSubiu}
	completo := true
	var falhas error
	for i, tipo := range tipos {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		var lote loteTempo
		err := x.tempoTx(ctx, func(tx pgx.Tx) error {
			var antecedencia int
			var ativo, pendente bool
			err := tx.QueryRow(ctx, `SELECT antecedencia_dias, ativo, $1::date = ANY(dias_pendentes)
				FROM eventos_tempo WHERE tenant_id = app_tenant() FOR UPDATE`, dia).Scan(&antecedencia, &ativo, &pendente)
			if err != nil {
				return err
			}
			if !ativo || !pendente {
				return nil
			}
			switch tipo {
			case LancamentoVencendo, LancamentoVencido:
				lote, err = lancamentosTempo(ctx, tx, tipo, dia, antecedencia)
			case CobrancaPasso:
				lote, err = cobrancaTempo(ctx, tx, dia)
			case SatisfacaoDevida:
				lote, err = satisfacaoTempo(ctx, tx, dia)
			case CertificadoVencendo:
				lote, err = certificadosTempo(ctx, tx, dia)
			case EstoqueAbaixoDoMinimo:
				lote, err = estoqueTempo(ctx, tx)
			case ContagemCiclicaSugerida:
				lote, err = ciclicaTempo(ctx, tx, dia)
			case OrcamentoParado:
				lote, err = retomadaTempo(ctx, tx, dia)
			case CompraAtrasada:
				lote, err = comprasAtrasadasTempo(ctx, tx, dia)
			case ChequeBomPara:
				lote, err = chequesTempo(ctx, tx, dia)
			case TesteTerminando:
				lote, err = testeTempo(ctx, tx, dia)
			case ValeVencendo:
				lote, err = valesTempo(ctx, tx, dia)
			case FidelidadePontosVencendo:
				lote, err = fidelidadeTempo(ctx, tx, dia)
			case AssinaturaLembrete:
				lote, err = assinaturaTempo(ctx, tx, dia)
			case FlexMesFechado:
				lote, err = flexTempo(ctx, tx, dia)
			case PedidoParado:
				lote, err = pedidoParadoTempo(ctx, tx, dia)
			case MetaEmRisco:
				lote, err = metaEmRiscoTempo(ctx, tx, dia)
			case LoteVencendo:
				lote, err = loteVencendoTempo(ctx, tx, dia)
			case LoteVencido:
				lote, err = loteVencidoTempo(ctx, tx, dia)
			case CustoSubiu:
				lote, err = custoSubiuTempo(ctx, tx, dia)
			}
			return err
		})
		if err != nil {
			falhas = errors.Join(falhas, fmt.Errorf("%s em %s: %w", tipo, dia, err))
			continue
		}
		*publicados[i] += lote.publicados
		completo = completo && lote.selecionados < limiteTempo
	}
	x.mu.RLock()
	varreduras := slices.Clone(x.varreduras)
	x.mu.RUnlock()
	for _, v := range varreduras {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		err := x.tempoTx(ctx, func(tx pgx.Tx) error {
			var ativo, pendente bool
			if err := tx.QueryRow(ctx, `SELECT ativo, $1::date = ANY(dias_pendentes) FROM eventos_tempo WHERE tenant_id = app_tenant() FOR UPDATE`, dia).Scan(&ativo, &pendente); err != nil {
				return err
			}
			if !ativo || !pendente {
				return nil
			}
			return v(ctx, tx, dia)
		})
		if err != nil {
			falhas = errors.Join(falhas, fmt.Errorf("varredura em %s: %w", dia, err))
		}
	}
	if falhas != nil || !completo {
		return falhas
	}
	return x.concluirDiaTempo(ctx, dia)
}

func (x *Despachante) tempoTx(ctx context.Context, fn func(pgx.Tx) error) error {
	return x.db.Tx(ctx, func(tx pgx.Tx) error {
		// Limita a espera pelas travas da empresa, da fila e das marcas.
		// A próxima passagem retoma as datas pendentes.
		if _, err := tx.Exec(ctx, `SELECT set_config('lock_timeout', $1, true)`, esperaTravaTempo); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended(app_tenant()::text, $1))`, travaTempo); err != nil {
			return err
		}
		return fn(tx)
	})
}

func (x *Despachante) concluirDiaTempo(ctx context.Context, dia string) error {
	return x.tempoTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SET LOCAL TIME ZONE 'America/Sao_Paulo'`); err != nil {
			return err
		}
		// Reconfere todos os tipos no mesmo snapshot do UPDATE. Inclui
		// candidatos sem marca que o SKIP LOCKED pulou.
		// Uma data anterior pendente ainda pode precisar de marcas já expiradas hoje.
		_, err := tx.Exec(ctx, `WITH rodada AS (
			UPDATE eventos_tempo SET ultima_rodada = greatest(ultima_rodada, @dia::date),
				dias_pendentes = array_remove(dias_pendentes, @dia::date)
			WHERE tenant_id = app_tenant() AND @dia::date = ANY(dias_pendentes)
			  AND (NOT ativo OR NOT EXISTS (
				SELECT 1 FROM (
					SELECT chave FROM (`+janelaLancamentosTempo(LancamentoVencendo, "eventos_tempo.antecedencia_dias")+`) vencendo
					UNION ALL SELECT chave FROM (`+janelaLancamentosTempo(LancamentoVencido, "")+`) vencido
					UNION ALL SELECT chave FROM (`+janelaCobrancaTempo+`) cobranca
					UNION ALL SELECT chave FROM (`+janelaSatisfacaoTempo+`) satisfacao
					UNION ALL SELECT chave FROM (`+janelaCertificadosTempo+`) certificados
					UNION ALL SELECT chave FROM (`+janelaEstoqueTempo+`) estoque
					UNION ALL SELECT chave FROM (`+janelaCiclicaTempo+`) ciclica
					UNION ALL SELECT chave FROM (`+janelaRetomadaTempo()+`) retomada
					UNION ALL SELECT chave FROM (`+janelaCompraAtrasadaTempo+`) compras_atrasadas
					UNION ALL SELECT chave FROM (`+janelaChequesTempo+`) cheques
					UNION ALL SELECT chave FROM (`+janelaTesteTempo+`) teste
					UNION ALL SELECT chave FROM (`+janelaValesTempo+`) vales
					UNION ALL SELECT chave FROM (`+janelaFidelidadeTempo+`) fidelidade
					UNION ALL SELECT chave FROM (`+janelaAssinaturaTempo+`) assinatura
					UNION ALL SELECT chave FROM (`+janelaFlexTempo+`) flex
					UNION ALL SELECT chave FROM (`+janelaPedidoParadoTempo+`) pedido_parado
					UNION ALL SELECT chave FROM (`+janelaMetaEmRiscoTempo+`) meta_em_risco
					UNION ALL SELECT chave FROM (`+janelaLoteVencendoTempo+`) lote_vencendo
					UNION ALL SELECT chave FROM (`+janelaLoteVencidoTempo+`) lote_vencido
					UNION ALL SELECT chave FROM (`+janelaCustoSubiuTempo+`) custo_subiu
				) j WHERE `+semMarcaTempo+`
			  ))
			RETURNING tenant_id, least(ultima_rodada, (SELECT min(d) FROM unnest(dias_pendentes) AS d)) AS corte
		)
		DELETE FROM evento_marcas WHERE tenant_id = app_tenant() AND chave IN (
			SELECT m.chave FROM evento_marcas m JOIN rodada r ON m.tenant_id = r.tenant_id
			WHERE m.expira_em < r.corte ORDER BY m.expira_em LIMIT @expurgo
		)`, pgx.NamedArgs{"dia": dia, "janela_vencido": JanelaVencido, "janela_satisfacao": JanelaSatisfacao, "expurgo": 4 * limiteTempo, "dias_vale": DiasAvisoVale, "alta": custosql.AltaPadraoPct})
		return err
	})
}

type loteTempo struct {
	selecionados int
	publicados   int
}

const semMarcaTempo = `NOT EXISTS (
	SELECT 1 FROM evento_marcas m WHERE m.tenant_id = app_tenant() AND m.chave = j.chave
)`

// As marcas são o critério de progresso. A ordem limita e torna previsível
// cada passagem, sem excluir registros que mudaram de posição entre lotes.
// A seleção trava e limita no mesmo SELECT: linhas puladas não ocupam o lote.
func publicarTempo(ctx context.Context, tx pgx.Tx, tipo, janela, trava, candidatos string, args pgx.NamedArgs) (loteTempo, error) {
	return publicarTempoCom(ctx, tx, tipo, janela, trava, candidatos, "", args)
}

// extras são CTEs a mais (com vírgula na frente) que rodam no mesmo comando das marcas, como as marcas dos passos pulados.
func publicarTempoCom(ctx context.Context, tx pgx.Tx, tipo, janela, trava, candidatos, extras string, args pgx.NamedArgs) (loteTempo, error) {
	args["limite"] = limiteTempo
	// x:ok sql: janela/trava/candidatos/extras são literais dos publicadores do pacote (cobrança etc.); valores em NamedArgs
	rows, err := tx.Query(ctx, `WITH selecionadas AS MATERIALIZED (
		`+janela+`
		AND `+semMarcaTempo+`
		ORDER BY k1, k2 LIMIT @limite `+trava+` SKIP LOCKED
	), candidatos AS MATERIALIZED (`+candidatos+`), novas AS (
		INSERT INTO evento_marcas (tenant_id, chave, expira_em)
		SELECT app_tenant(), chave, expira_em FROM candidatos
		ON CONFLICT DO NOTHING RETURNING chave
	)`+extras+`
	SELECT id, loja_id, carga, avisar AND novas.chave IS NOT NULL
	FROM candidatos LEFT JOIN novas USING (chave) ORDER BY candidatos.k1, candidatos.k2`, args)
	if err != nil {
		return loteTempo{}, err
	}
	defer rows.Close()
	var lote pgx.Batch
	var resultado loteTempo
	for rows.Next() {
		var id uuid.UUID
		var loja *uuid.UUID // o vale-compra não tem loja (VALE-03): o evento vai sem loja
		var carga json.RawMessage
		var publicar bool
		if err := rows.Scan(&id, &loja, &carga, &publicar); err != nil {
			return loteTempo{}, err
		}
		resultado.selecionados++
		if !publicar {
			continue
		}
		sql, comandoArgs, err := comando(ctx, tipo, id, carga, func(*uuid.UUID) *uuid.UUID { return loja })
		if err != nil {
			return loteTempo{}, err
		}
		lote.Queue(sql, comandoArgs...)
	}
	if err := rows.Err(); err != nil {
		return loteTempo{}, err
	}
	resultado.publicados = lote.Len()
	if resultado.publicados == 0 {
		return resultado, nil
	}
	return resultado, tx.SendBatch(ctx, &lote).Close()
}

func janelaLancamentosTempo(tipo, antecedencia string) string {
	faixa := "@dia::date AND @dia::date + " + antecedencia
	if tipo == LancamentoVencido {
		faixa = "@dia::date - @janela_vencido::int AND @dia::date - 1"
	}
	return `
		SELECT l.vencimento AS k1, l.id AS k2, l.loja_id, j.chave,
			l.numero, l.tipo, l.valor, l.pessoa_id
		FROM lancamentos l
		CROSS JOIN LATERAL (SELECT '` + tipo + `:' || l.id || ':' || l.vencimento AS chave) j
		WHERE l.tenant_id = app_tenant() AND l.deleted_at IS NULL AND l.cancelado_em IS NULL
		  AND l.valor_pago < l.valor + l.juros - l.desconto
		  AND l.vencimento BETWEEN ` + faixa
}

func lancamentosTempo(ctx context.Context, tx pgx.Tx, tipo, dia string, antecedencia int) (loteTempo, error) {
	return publicarTempo(ctx, tx, tipo, janelaLancamentosTempo(tipo, "@antecedencia::int"), "FOR SHARE OF l", `
		SELECT j.*, j.k2 AS id, j.k1 + @janela_vencido::int AS expira_em, true AS avisar,
			jsonb_build_object('id', j.k2, 'loja_id', j.loja_id, 'numero', j.numero, 'tipo', j.tipo, 'valor', j.valor::text,
				'vencimento', j.k1, 'pessoa_id', j.pessoa_id, 'dias', j.k1 - @dia::date) AS carga
		FROM selecionadas j`, pgx.NamedArgs{"dia": dia, "antecedencia": antecedencia, "janela_vencido": JanelaVencido})
}

const janelaCertificadosTempo = `
		SELECT c.valido_ate AS k1, c.loja_id AS k2, c.loja_id, d.validade, j.chave
		FROM fiscal_certificados c JOIN lojas l ON l.id = c.loja_id
		CROSS JOIN LATERAL (SELECT c.valido_ate::date AS validade) d
		CROSS JOIN LATERAL (
			SELECT 'certificado.vencendo:' || c.loja_id || ':' || c.impressao || ':' || d.validade || ':' ||
				CASE WHEN d.validade <= @dia::date + 1 THEN 1 WHEN d.validade <= @dia::date + 7 THEN 7
				     WHEN d.validade <= @dia::date + 15 THEN 15 ELSE 30 END AS chave
		) j
		WHERE c.tenant_id = app_tenant() AND l.ativo
		  AND c.valido_ate >= @dia::date::timestamptz
		  AND c.valido_ate < (@dia::date + 31)::timestamptz`

func certificadosTempo(ctx context.Context, tx pgx.Tx, dia string) (loteTempo, error) {
	if _, err := tx.Exec(ctx, `SET LOCAL TIME ZONE 'America/Sao_Paulo'`); err != nil {
		return loteTempo{}, err
	}
	return publicarTempo(ctx, tx, CertificadoVencendo, janelaCertificadosTempo, "FOR SHARE OF c, l", `
		SELECT j.*, j.loja_id AS id, j.validade AS expira_em, true AS avisar,
			jsonb_build_object('id', j.loja_id, 'loja_id', j.loja_id,
				'valido_ate', date_trunc('second', j.k1), 'dias', j.validade - @dia::date) AS carga
		FROM selecionadas j`, pgx.NamedArgs{"dia": dia})
}

const janelaEstoqueTempo = `
		SELECT i.tenant_id, i.item_id AS k1, i.loja_id AS k2, i.loja_id, j.chave,
			i.atual, i.minimo, i.minimo_recuperado_em
		FROM item_lojas i JOIN itens p ON p.id = i.item_id JOIN lojas l ON l.id = i.loja_id
		CROSS JOIN LATERAL (SELECT evento_chave_minimo(i.item_id, i.loja_id) AS chave) j
		WHERE i.tenant_id = app_tenant() AND l.ativo AND p.deleted_at IS NULL AND p.ativo AND p.movimenta_estoque
		  AND i.minimo > 0 AND i.atual < i.minimo`

func estoqueTempo(ctx context.Context, tx pgx.Tx) (loteTempo, error) {
	// A auditoria antiga não guarda o mínimo por loja a cada movimento.
	// Só o gatilho confirma uma recuperação; sem ele, importa a marca do alerta legado.
	return publicarTempo(ctx, tx, EstoqueAbaixoDoMinimo, janelaEstoqueTempo, "FOR NO KEY UPDATE OF i", `
		SELECT j.*, j.k1 AS id, NULL::date AS expira_em,
			NOT EXISTS (
				SELECT 1 FROM eventos e
				WHERE e.tenant_id = j.tenant_id AND e.agregado_id = j.k1 AND e.loja_id = j.loja_id
				  AND e.tipo = 'estoque.abaixo_do_minimo' AND e.canal <> 'agendador'
				  AND e.ocorrido_em > coalesce(j.minimo_recuperado_em, '-infinity')
			) AS avisar,
			jsonb_build_object('id', j.k1, 'loja_id', j.loja_id, 'saldo', j.atual::text, 'minimo', j.minimo::text) AS carga
		FROM selecionadas j`, pgx.NamedArgs{})
}

// EST-01: uma vez por semana ISO e por loja com a contagem cíclica ligada (e sem contagem aberta), o sino avisa que há uma
// rodada sugerida. A lista não vai no evento: ela é calculada na hora, quando a gerência abre a sugestão.
const janelaCiclicaTempo = `
		SELECT cc.loja_id AS k1, cc.loja_id AS k2, cc.loja_id, j.chave
		FROM contagem_ciclica_config cc JOIN lojas l ON l.id = cc.loja_id
		CROSS JOIN LATERAL (SELECT 'contagem_ciclica:' || cc.loja_id || ':' || to_char(@dia::date, 'IYYY-"W"IW') AS chave) j
		WHERE cc.tenant_id = app_tenant() AND cc.ligado AND l.ativo
		  AND extract(isodow FROM @dia::date)::int >= cc.dia_semana
		  AND NOT EXISTS (SELECT 1 FROM contagens c WHERE c.loja_id = cc.loja_id AND c.status = 'aberta')
		  AND EXISTS (
			SELECT 1 FROM item_lojas il JOIN itens i ON i.id = il.item_id
			WHERE il.loja_id = cc.loja_id AND ` + db.SQLFolhaContavel + `
			  AND (il.atual < 0 OR NOT EXISTS (
				SELECT 1 FROM contagem_itens ci JOIN contagens k ON k.id = ci.contagem_id
				WHERE ci.item_id = il.item_id AND k.loja_id = cc.loja_id AND k.status = 'fechada' AND ci.contado IS NOT NULL
				  AND k.fechada_em > now() - make_interval(days => least(cc.freq_a_dias, cc.freq_b_dias, cc.freq_c_dias, cc.divergencia_dias)))))`

func ciclicaTempo(ctx context.Context, tx pgx.Tx, dia string) (loteTempo, error) {
	return publicarTempo(ctx, tx, ContagemCiclicaSugerida, janelaCiclicaTempo, "FOR SHARE OF cc, l", `
		SELECT j.*, j.loja_id AS id, @dia::date + 14 AS expira_em, true AS avisar,
			jsonb_build_object('id', j.loja_id, 'loja_id', j.loja_id) AS carga
		FROM selecionadas j`, pgx.NamedArgs{"dia": dia})
}
