package audit

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/retencao"
)

// Expurgo do audit_log (R-13): aos seis meses o IP é apagado de todos os registros e os registros que nenhuma tela lê
// são excluídos. O histórico das fichas e a numeração fiscal ficam (ver entidadesMantidas). Roda sem empresa, como nitrous_sys
// (migration 0067), em lotes pequenos para não segurar trava.
const (
	tamanhoLoteExpurgo   = retencao.LotePadrao
	atrasoInicialExpurgo = 5 * time.Minute
)

// entidadesMantidas são as lidas de volta: a aba "Eventos" das fichas (audit.List), a divergência de chave e a numeração consumida
// (nota_fiscal). Qualquer outra entidade (conversa da IA, configuração, acessos, auxiliares, estoque) é apagada depois de seis meses.
var entidadesMantidas = []string{"funcionario", "cliente", "fornecedor", "transportadora", "produto", "servico", "pedido", "compra", "lancamento", "boleto", "nota_fiscal", "nota_servico"}

// ResultadoExpurgo conta o que uma rodada fez.
type ResultadoExpurgo struct {
	IPsApagados int64
	Excluidos   int64
}

// RotinaRetencao é a rotina do audit_log no registro único (platform/retencao): a primeira rodada sai pouco depois da subida e
// as seguintes a cada intervalo (NITROUS_AUDIT_EXPURGO_HORAS; zero desliga). Conta IPs apagados e registros excluídos.
func RotinaRetencao(d *db.DB, intervalo time.Duration) retencao.Rotina {
	return retencao.Rotina{
		Nome: "audit-log", Tabelas: []string{"audit_log"}, Intervalo: intervalo, Atraso: min(atrasoInicialExpurgo, max(intervalo, 0)),
		Regra:   "aos 6 meses remove o IP de todos os registros e exclui os de entidades não exibidas em nenhuma tela (fichas e numeração fiscal ficam)",
		Excecao: retencao.Excecoes["audit_log"],
		Executar: func(ctx context.Context) (int64, error) {
			r, err := Expurgar(ctx, d)
			return r.IPsApagados + r.Excluidos, err
		},
	}
}

// Expurgar faz uma rodada completa, em lotes, em todas as empresas.
func Expurgar(ctx context.Context, d *db.DB) (ResultadoExpurgo, error) {
	var r ResultadoExpurgo
	for _, passo := range []struct {
		sql string
		n   *int64
		arg []any
	}{
		{`UPDATE audit_log SET ip = '' WHERE id IN (SELECT id FROM audit_log WHERE created_at < now() - interval '6 months' AND ip <> '' LIMIT $1)`, &r.IPsApagados, nil},
		{`DELETE FROM audit_log WHERE id IN (SELECT id FROM audit_log WHERE created_at < now() - interval '6 months' AND entidade <> ALL($2) LIMIT $1)`, &r.Excluidos, []any{entidadesMantidas}},
	} {
		for ctx.Err() == nil {
			var n int64
			err := d.SysTx(ctx, func(tx pgx.Tx) error {
				tag, err := tx.Exec(ctx, passo.sql, append([]any{tamanhoLoteExpurgo}, passo.arg...)...)
				n = tag.RowsAffected()
				return err
			})
			if err != nil {
				return r, err
			}
			*passo.n += n
			if n < tamanhoLoteExpurgo {
				break
			}
		}
	}
	return r, ctx.Err()
}
