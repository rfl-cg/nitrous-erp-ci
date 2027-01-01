package cadastros

import (
	"context"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/br"
)

// COM-02: situação do fornecedor para compras. «em_espera» só avisa (a compra grava depois de o usuário confirmar);
// «bloqueado» recusa criar, salvar e lançar compra. Com `compra_libera_em` vencida a leitura já devolve «liberado»,
// sem job: CompraSituacaoSQL é o único lugar que decide isso.
const (
	CompraLiberado  = "liberado"
	CompraEmEspera  = "em_espera"
	CompraBloqueado = "bloqueado"
)

// CompraSituacaoSQL é a situação efetiva do fornecedor `p` (a tabela pessoas com esse apelido): a gravada, ou «liberado»
// quando a data de liberação já passou.
const CompraSituacaoSQL = `CASE WHEN p.compra_situacao <> 'liberado' AND p.compra_libera_em IS NOT NULL
	AND p.compra_libera_em <= (now() AT TIME ZONE 'America/Sao_Paulo')::date THEN 'liberado' ELSE p.compra_situacao END`

// CompraDoFornecedor é o que as compras, as cotações e o XML precisam saber do fornecedor.
type CompraDoFornecedor struct {
	Situacao string `json:"situacao" enum:"liberado,em_espera,bloqueado"`
	Motivo   string `json:"motivo,omitempty" required:"false"`
	LiberaEm string `json:"libera_em,omitempty" required:"false" doc:"AAAA-MM-DD; vencida, o fornecedor volta a «liberado» automaticamente"`
}

// SituacaoCompra lê a situação efetiva do fornecedor (liberado se não existir ou já liberou).
func SituacaoCompra(ctx context.Context, tx pgx.Tx, id uuid.UUID) (CompraDoFornecedor, error) {
	var c CompraDoFornecedor
	var motivo *string
	var libera *time.Time
	err := tx.QueryRow(ctx, `SELECT `+CompraSituacaoSQL+`, p.compra_motivo, p.compra_libera_em FROM pessoas p WHERE p.id = $1`, id).Scan(&c.Situacao, &motivo, &libera)
	if err == pgx.ErrNoRows {
		return CompraDoFornecedor{Situacao: CompraLiberado}, nil
	}
	if err != nil {
		return c, err
	}
	if c.Situacao == CompraLiberado {
		return c, nil
	}
	if motivo != nil {
		c.Motivo = *motivo
	}
	if libera != nil {
		c.LiberaEm = libera.Format("2006-01-02")
	}
	return c, nil
}

func (c CompraDoFornecedor) texto(nome, situacao string) string {
	msg := "O fornecedor " + nome + " está " + situacao + " para compras"
	if c.Motivo != "" {
		msg += " (" + c.Motivo + ")"
	}
	if c.LiberaEm != "" {
		msg += ", até " + c.LiberaEm
	}
	return msg
}

// ConferirCompra aplica a regra a uma compra, cotação ou reposição de `fornecedorID`: bloqueado recusa; em espera pede a
// confirmação (`confirmou`); liberado passa. O erro é de campo (RFC 9457) em `campo`.
func ConferirCompra(ctx context.Context, tx pgx.Tx, campo string, fornecedorID uuid.UUID, nome string, confirmou bool) error {
	c, err := SituacaoCompra(ctx, tx, fornecedorID)
	if err != nil {
		return err
	}
	switch c.Situacao {
	case CompraBloqueado:
		return apperr.Invalid(map[string]string{campo: c.texto(nome, "bloqueado") + ". Libere o fornecedor no cadastro para comprar."})
	case CompraEmEspera:
		if !confirmou {
			return apperr.Invalid(map[string]string{campo: c.texto(nome, "em espera") + ". Confirme para continuar mesmo assim."})
		}
	}
	return nil
}

// validarCompraSituacao normaliza os três campos do cadastro de fornecedor; os outros papéis não os têm.
func validarCompraSituacao(papel Papel, in *PessoaInput, f apperr.Fields) {
	if papel != Fornecedor || in.CompraSituacao == nil {
		in.CompraSituacao, in.CompraMotivo, in.CompraLiberaEm = nil, nil, nil // sem situação na entrada, nada muda
		return
	}
	sit := strings.TrimSpace(*in.CompraSituacao)
	in.CompraSituacao = &sit
	motivo, libera := "", ""
	if in.CompraMotivo != nil {
		motivo = strings.TrimSpace(*in.CompraMotivo)
	}
	if in.CompraLiberaEm != nil {
		libera = strings.TrimSpace(*in.CompraLiberaEm)
	}
	switch sit {
	case CompraLiberado:
		motivo, libera = "", ""
	case CompraEmEspera, CompraBloqueado:
		if motivo == "" {
			f.Add("compra_motivo", "Informe o motivo.")
		} else if len([]rune(motivo)) > 300 {
			f.Add("compra_motivo", "O motivo aceita até 300 caracteres.")
		}
		if libera != "" {
			if _, ok := br.DataISO(libera); !ok {
				f.Add("compra_libera_em", br.MsgDataFormato)
			} else if libera <= br.Hoje() {
				f.Add("compra_libera_em", "A data de liberação precisa ser depois de hoje.")
			}
		}
	default:
		f.Add("compra_situacao", "Escolha liberado, em espera ou bloqueado.")
	}
	in.CompraMotivo, in.CompraLiberaEm = &motivo, &libera
}

// comandoCompraSituacao grava a situação de compra só quando a entrada a traz (omitido mantém a atual).
func comandoCompraSituacao(id uuid.UUID, in PessoaInput) []comando {
	if in.CompraSituacao == nil {
		return nil
	}
	var motivo, libera any
	if in.CompraMotivo != nil && *in.CompraMotivo != "" {
		motivo = *in.CompraMotivo
	}
	if in.CompraLiberaEm != nil && *in.CompraLiberaEm != "" {
		libera = *in.CompraLiberaEm
	}
	return []comando{{`UPDATE pessoas SET compra_situacao = $2, compra_motivo = $3, compra_libera_em = $4::date WHERE id = $1`, []any{id, *in.CompraSituacao, motivo, libera}}}
}
