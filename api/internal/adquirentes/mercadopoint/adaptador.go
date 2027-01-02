// Package mercadopoint registra a maquininha Point do Mercado Pago (MP-04) como adquirente da conciliação de cartões (CON-01).
// Não há arquivo: as vendas entram pela API, quando a cobrança enviada pelo Nitrous é aprovada.
package mercadopoint

import (
	"errors"

	"nitrous/api/internal/adquirentes"
)

// ID é o identificador da adquirente.
const ID = "mercadopago_point"

type Adaptador struct{}

func (Adaptador) ID() string   { return ID }
func (Adaptador) Nome() string { return "Mercado Pago Point" }

func (Adaptador) Ler(string, []byte) (*adquirentes.Arquivo, error) {
	return nil, errors.New("a maquininha Point não usa arquivo: as vendas são registradas automaticamente quando a cobrança é aprovada")
}
