package mensalidades

// SQL das tabelas da plataforma (papel sys). Quem grava trava antes a empresa (travarEmpresa): todas as mudanças de uma assinatura e das
// faturas dela passam em fila.

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"
)

// adicional é o item gravado em plataforma_assinaturas.adicionais (valor por ciclo).
type adicional struct {
	Servico string          `json:"servico"`
	Nome    string          `json:"nome"`
	Valor   decimal.Decimal `json:"valor"`
}

// mudanca é a alteração agendada (R15).
type mudanca struct {
	Ciclo      string          `json:"ciclo"`
	Plano      string          `json:"plano"`
	PlanoNome  string          `json:"plano_nome"`
	Valor      decimal.Decimal `json:"valor"`
	Adicionais []adicional     `json:"adicionais"`
	ValeEm     time.Time       `json:"vale_em"`
}

type assinatura struct {
	Empresa                    uuid.UUID
	Ciclo, Plano, Estado       string
	Valor                      decimal.Decimal
	Adicionais                 []adicional
	Cliente                    string
	InicioPeriodo, Proximo     *time.Time
	DiaCiclo                   int
	PagoAte, AtrasoDesde       *time.Time
	RestritaDesde, CanceladaEm *time.Time
	RestricaoMotivo            string
	CancelaNoFim               bool
	CancelamentoMotivo         string
	Mudanca                    *mudanca
	DescontoPct, DescontoValor decimal.NullDecimal
	DescontoAte                *time.Time
	TermosVersao               *int
	ContratadaPor              *uuid.UUID
	ContratadaEm               time.Time
}

// total é o preço cheio de um período, com os adicionais.
func total(valor decimal.Decimal, ad []adicional) decimal.Decimal {
	for _, a := range ad {
		valor = valor.Add(a.Valor)
	}
	return valor
}

func travarEmpresa(ctx context.Context, tx pgx.Tx, empresa uuid.UUID) error {
	_, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('mensalidade:' || $1::text, 0))`, empresa)
	return err
}

const colunasAssinatura = `empresa_id, ciclo, plano, estado, valor, adicionais, coalesce(cliente_externo, ''), inicio_periodo, proximo_vencimento, dia_ciclo,
	pago_ate, atraso_desde, restrita_desde, cancelada_em, coalesce(restricao_motivo, ''), cancela_no_fim, cancelamento_motivo, mudanca,
	desconto_percentual, desconto_valor, desconto_ate, termos_versao, contratada_por, contratada_em`

// lerAssinatura devolve nil quando a empresa não tem assinatura.
func lerAssinatura(ctx context.Context, tx pgx.Tx, empresa uuid.UUID) (*assinatura, error) {
	var a assinatura
	var ad, mu []byte
	err := tx.QueryRow(ctx, `SELECT `+colunasAssinatura+` FROM plataforma_assinaturas WHERE empresa_id = $1`, empresa).Scan(
		&a.Empresa, &a.Ciclo, &a.Plano, &a.Estado, &a.Valor, &ad, &a.Cliente, &a.InicioPeriodo, &a.Proximo, &a.DiaCiclo,
		&a.PagoAte, &a.AtrasoDesde, &a.RestritaDesde, &a.CanceladaEm, &a.RestricaoMotivo, &a.CancelaNoFim, &a.CancelamentoMotivo, &mu,
		&a.DescontoPct, &a.DescontoValor, &a.DescontoAte, &a.TermosVersao, &a.ContratadaPor, &a.ContratadaEm)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(ad, &a.Adicionais); err != nil {
		return nil, err
	}
	if len(mu) > 0 {
		if err := json.Unmarshal(mu, &a.Mudanca); err != nil {
			return nil, err
		}
	}
	return &a, nil
}

func gravarAssinatura(ctx context.Context, tx pgx.Tx, a *assinatura) error {
	if a.Adicionais == nil {
		a.Adicionais = []adicional{}
	}
	ad, err := json.Marshal(a.Adicionais)
	if err != nil {
		return err
	}
	var mu *string
	if a.Mudanca != nil {
		b, err := json.Marshal(a.Mudanca)
		if err != nil {
			return err
		}
		s := string(b)
		mu = &s
	}
	var motivo, cliente *string
	if a.RestricaoMotivo != "" {
		motivo = &a.RestricaoMotivo
	}
	if a.Cliente != "" {
		cliente = &a.Cliente
	}
	_, err = tx.Exec(ctx, `INSERT INTO plataforma_assinaturas (empresa_id, ciclo, plano, estado, valor, adicionais, cliente_externo, inicio_periodo,
			proximo_vencimento, dia_ciclo, pago_ate, atraso_desde, restrita_desde, cancelada_em, restricao_motivo, cancela_no_fim, cancelamento_motivo,
			mudanca, desconto_percentual, desconto_valor, desconto_ate, termos_versao, contratada_por, contratada_em)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21,$22,$23,$24)
		ON CONFLICT (empresa_id) DO UPDATE SET ciclo = $2, plano = $3, estado = $4, valor = $5, adicionais = $6, cliente_externo = $7,
			inicio_periodo = $8, proximo_vencimento = $9, dia_ciclo = $10, pago_ate = $11, atraso_desde = $12, restrita_desde = $13, cancelada_em = $14,
			restricao_motivo = $15, cancela_no_fim = $16, cancelamento_motivo = $17, mudanca = $18, desconto_percentual = $19, desconto_valor = $20,
			desconto_ate = $21, termos_versao = $22, contratada_por = $23, contratada_em = $24,
			versao = plataforma_assinaturas.versao + 1, atualizada_em = now()`,
		a.Empresa, a.Ciclo, a.Plano, a.Estado, a.Valor, string(ad), cliente, a.InicioPeriodo, a.Proximo, max(a.DiaCiclo, 1), a.PagoAte, a.AtrasoDesde,
		a.RestritaDesde, a.CanceladaEm, motivo, a.CancelaNoFim, a.CancelamentoMotivo, mu, a.DescontoPct, a.DescontoValor, a.DescontoAte,
		a.TermosVersao, a.ContratadaPor, a.ContratadaEm)
	return err
}

type fatura struct {
	ID, Empresa                      uuid.UUID
	Tipo, Descricao, Estado          string
	Competencia, Vencimento          time.Time
	PeriodoFim, PagoEm               *time.Time
	ValorCheio, Desconto, Valor      decimal.Decimal
	Externo, Link, LinkBoleto, Forma string
	Estornado, EstornoPendente       decimal.Decimal
	EstornoURL                       string
	Cupom, Nota                      *uuid.UUID
	Avisos                           map[string]string
	Divergencia, NotaSituacao        string
	Criada                           time.Time
}

// aberta: ainda se espera o pagamento.
func (f *fatura) aberta() bool {
	return f.Estado == FaturaAEnviar || f.Estado == FaturaAberta || f.Estado == FaturaVencida
}

const colunasFatura = `id, empresa_id, tipo, descricao, estado, competencia, vencimento, periodo_fim, pago_em, valor_cheio, desconto, valor,
	coalesce(pagamento_externo, ''), link, link_boleto, forma, estornado, estorno_pendente, estorno_url, cupom_id, nota_id, avisos, divergencia,
	nota_situacao, criada_em`

func lerFatura(r pgx.CollectableRow) (*fatura, error) {
	var f fatura
	var av []byte
	if err := r.Scan(&f.ID, &f.Empresa, &f.Tipo, &f.Descricao, &f.Estado, &f.Competencia, &f.Vencimento, &f.PeriodoFim, &f.PagoEm, &f.ValorCheio,
		&f.Desconto, &f.Valor, &f.Externo, &f.Link, &f.LinkBoleto, &f.Forma, &f.Estornado, &f.EstornoPendente, &f.EstornoURL, &f.Cupom, &f.Nota,
		&av, &f.Divergencia, &f.NotaSituacao, &f.Criada); err != nil {
		return nil, err
	}
	f.Avisos = map[string]string{}
	return &f, json.Unmarshal(av, &f.Avisos)
}

// faturas lista pelo filtro (SQL constante do chamador), da mais antiga para a mais nova.
func faturas(ctx context.Context, tx pgx.Tx, onde string, args ...any) ([]*fatura, error) {
	rows, err := tx.Query(ctx, `SELECT `+colunasFatura+` FROM plataforma_faturas WHERE `+onde+` ORDER BY vencimento, criada_em, id`, args...) // x:ok sql: filtro constante
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, lerFatura)
}

const abertas = `estado IN ('a_enviar', 'aberta', 'vencida')`

// umaFatura devolve nil quando não existe.
func umaFatura(ctx context.Context, tx pgx.Tx, id uuid.UUID) (*fatura, error) {
	l, err := faturas(ctx, tx, `id = $1`, id)
	if err != nil || len(l) == 0 {
		return nil, err
	}
	return l[0], nil
}

// inserirFatura devolve falso quando a competência já tem mensalidade (R23).
func inserirFatura(ctx context.Context, tx pgx.Tx, f *fatura) (bool, error) {
	t, err := tx.Exec(ctx, `INSERT INTO plataforma_faturas (id, empresa_id, tipo, descricao, estado, competencia, vencimento, periodo_fim, valor_cheio,
			desconto, valor, cupom_id)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12)
		ON CONFLICT (empresa_id, competencia, tipo) WHERE estado <> 'cancelada' AND tipo = 'mensalidade' DO NOTHING`,
		f.ID, f.Empresa, f.Tipo, f.Descricao, f.Estado, f.Competencia, f.Vencimento, f.PeriodoFim, f.ValorCheio, f.Desconto, f.Valor, f.Cupom)
	return err == nil && t.RowsAffected() == 1, err
}

func gravarFatura(ctx context.Context, tx pgx.Tx, f *fatura) error {
	av, err := json.Marshal(f.Avisos)
	if err != nil {
		return err
	}
	var externo *string
	if f.Externo != "" {
		externo = &f.Externo
	}
	_, err = tx.Exec(ctx, `UPDATE plataforma_faturas SET estado = $2, vencimento = $3, pago_em = $4, pagamento_externo = $5, link = $6, link_boleto = $7,
			forma = $8, estornado = $9, estorno_pendente = $10, estorno_url = $11, avisos = $12, divergencia = $13,
			divergencia_em = CASE WHEN $13 = '' THEN NULL ELSE coalesce(divergencia_em, now()) END, versao = versao + 1, atualizada_em = now()
		WHERE id = $1`,
		f.ID, f.Estado, f.Vencimento, f.PagoEm, externo, f.Link, f.LinkBoleto, f.Forma, f.Estornado, f.EstornoPendente, f.EstornoURL, string(av), f.Divergencia)
	return err
}

// publica converte para a resposta.
func (f *fatura) publica() FaturaMensalidade {
	o := FaturaMensalidade{ID: f.ID.String(), Tipo: f.Tipo, Competencia: data(f.Competencia), PeriodoFim: dataOpc(f.PeriodoFim), Descricao: f.Descricao,
		ValorCheio: f.ValorCheio.StringFixed(2), Desconto: f.Desconto.StringFixed(2), Valor: f.Valor.StringFixed(2), Vencimento: data(f.Vencimento),
		Estado: f.Estado, Link: f.Link, LinkBoleto: f.LinkBoleto, Forma: f.Forma, PagoEm: f.PagoEm, Estornado: f.Estornado.StringFixed(2),
		EstornoURL: f.EstornoURL, NotaSituacao: f.NotaSituacao}
	if f.Nota != nil {
		o.NotaID = f.Nota.String()
	}
	return o
}
