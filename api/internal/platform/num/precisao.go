package num

import (
	"context"
	"errors"
	"fmt"
	"regexp"

	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/apperr"
)

type Precisao struct {
	// nil mantém a precisão histórica de cada fluxo até a empresa escolher.
	Quantidades *int32 `json:"casas_quantidades,omitempty" required:"false" enum:"0,2,3,4,5,6,7,8,9,10"`
	Valores     *int32 `json:"casas_valores,omitempty" required:"false" minimum:"2" maximum:"10"`
}

func LerPrecisao(ctx context.Context, tx pgx.Tx) (p Precisao, err error) {
	err = tx.QueryRow(ctx, `SELECT casas_quantidades, casas_valores FROM tenant_config`).Scan(&p.Quantidades, &p.Valores)
	if errors.Is(err, pgx.ErrNoRows) {
		err = nil
	}
	return
}

var rePrecisao = regexp.MustCompile(`^-?\d{1,12}(\.\d{1,10})?$`)

func decimalConfigurado(f apperr.Fields, campo, s string, casas *int32) decimal.Decimal {
	if casas == nil {
		return Dec(f, campo, s)
	}
	d := DecimalOperacional(f, campo, s)
	if !d.Equal(d.Truncate(*casas)) {
		f.Add(campo, fmt.Sprintf("Informe um número com no máximo %d casas decimais.", *casas))
	}
	return d
}

func (p Precisao) Quantidade(f apperr.Fields, campo, s string) decimal.Decimal {
	return decimalConfigurado(f, campo, s, p.Quantidades)
}

func (p Precisao) Unitario(f apperr.Fields, campo, s string) decimal.Decimal {
	return decimalConfigurado(f, campo, s, p.Valores)
}

func Casas(casas *int32, padrao int32) int32 {
	if casas != nil {
		return *casas
	}
	return padrao
}

// TextoComCasas mantém a apresentação histórica e preserva as casas adicionais já gravadas.
func TextoComCasas(d decimal.Decimal, casas int32) string {
	if d.Equal(d.Truncate(casas)) {
		return d.StringFixed(casas)
	}
	return d.String()
}

// UnitarioTexto mostra um preço ou custo unitário em centavos, ou nas casas que a empresa escolheu.
func (p Precisao) UnitarioTexto(d decimal.Decimal) string {
	return TextoComCasas(d.Round(Casas(p.Valores, 2)), 2)
}

// DecimalOperacional lê dados operacionais cuja escala já foi validada.
func DecimalOperacional(f apperr.Fields, campo, s string) decimal.Decimal {
	return lerDecimal(f, campo, s, rePrecisao)
}
