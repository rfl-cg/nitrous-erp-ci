package financeiro

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/financeiro/cnab"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/perms"
)

// FIN-03: ler o código de barras ou a linha digitável de um boleto (banco ou convênio) para preencher a conta a pagar.
// A leitura é do pacote cnab (os mesmos dígitos verificadores e o mesmo fator de vencimento que geram o boleto).

type CodigoBarrasInput struct {
	Codigo       string     `json:"codigo" minLength:"1" maxLength:"120" doc:"Código de barras (44 dígitos) ou linha digitável (47 de banco, 48 de convênio), com ou sem pontos e espaços"`
	LancamentoID *uuid.UUID `json:"lancamento_id,omitempty" required:"false" doc:"Na edição, o lançamento aberto: ele mesmo não conta como repetido"`
}

// CodigoBarrasLido é o resultado da leitura: os dados prontos para o formulário e o código normalizado para guardar.
type CodigoBarrasLido struct {
	Tipo           string `json:"tipo" enum:"banco,convenio" doc:"banco = boleto bancário; convenio = arrecadação (água, luz, telefone, tributos)"`
	CodigoBarras   string `json:"codigo_barras" doc:"44 dígitos, dígitos verificadores conferidos"`
	LinhaDigitavel string `json:"linha_digitavel" doc:"Com a máscara de leitura"`
	Banco          string `json:"banco" doc:"Código do banco (3 dígitos); vazio no convênio"`
	BancoNome      string `json:"banco_nome" doc:"Nome do banco quando conhecido; no convênio, o segmento (ex.: Energia elétrica e gás)"`
	Vencimento     string `json:"vencimento" doc:"AAAA-MM-DD; vazio quando o código não traz data (convênio ou fator 0000)"`
	Valor          string `json:"valor" doc:"Valor em reais com 2 casas; vazio quando o valor é livre"`
	JaCadastrado   string `json:"ja_cadastrado" doc:"Aviso quando já existe conta a pagar em aberto com o mesmo código de barras (ex.: nº 123 - Aluguel); vazio se não"`
}

// LerCodigoBarras confere os dígitos verificadores e devolve vencimento, valor e banco. Não grava nada.
func (s *Service) LerCodigoBarras(ctx context.Context, in CodigoBarrasInput) (CodigoBarrasLido, error) {
	if err := perms.Require(ctx, "financeiro.pagar.ver|financeiro.pagar.criar|financeiro.pagar.editar"); err != nil {
		return CodigoBarrasLido{}, err
	}
	l, err := cnab.LerCodigo(in.Codigo, br.HojeData())
	if err != nil {
		f := apperr.Fields{}
		f.Add("codigo", err.Error())
		return CodigoBarrasLido{}, f.Err()
	}
	r := paraLido(l)
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		var numero int64
		var desc string
		e := tx.QueryRow(ctx, `SELECT numero, descricao FROM lancamentos
			WHERE tipo = 'pagar' AND codigo_barras = $1 AND deleted_at IS NULL AND cancelado_em IS NULL
			  AND valor_pago < valor + juros - desconto AND ($2::uuid IS NULL OR id <> $2)
			ORDER BY numero LIMIT 1`, l.CodigoBarras, in.LancamentoID).Scan(&numero, &desc)
		if e == pgx.ErrNoRows {
			return nil
		}
		if e == nil {
			r.JaCadastrado = fmt.Sprintf("nº %d - %s", numero, desc)
		}
		return e
	})
	return r, err
}

func paraLido(l cnab.Leitura) CodigoBarrasLido {
	r := CodigoBarrasLido{Tipo: l.Tipo, CodigoBarras: l.CodigoBarras, LinhaDigitavel: l.Linha, Banco: l.Banco}
	if l.Tipo == "banco" {
		r.BancoNome = nomeBanco(l.Banco)
	} else {
		r.BancoNome = cnab.SegmentoNome(l.Segmento)
	}
	if l.Vencimento != nil {
		r.Vencimento = l.Vencimento.Format("2006-01-02")
	}
	if l.Valor != nil {
		r.Valor = l.Valor.StringFixed(2)
	}
	return r
}

// validarCodigoBarras confere o código informado no lançamento e devolve os 44 dígitos a guardar (nil se vazio).
func validarCodigoBarras(tipo, codigo string, f apperr.Fields) *string {
	if len(br.Digits(codigo)) == 0 {
		return nil
	}
	if tipo != Pagar {
		f.Add("codigo_barras", "O código de barras só vale para conta a pagar.")
		return nil
	}
	l, err := cnab.LerCodigo(codigo, br.HojeData())
	if err != nil {
		f.Add("codigo_barras", err.Error())
		return nil
	}
	return &l.CodigoBarras
}
