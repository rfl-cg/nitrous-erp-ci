package fiscal

import (
	"context"
	"fmt"
)

// Simulado nunca se comunica com a SEFAZ e identifica explicitamente seus retornos.
// Não gera documento fiscal válido. Deve ser injetado apenas em testes.
type Simulado struct{}

var _ Emissor = Simulado{}

func sim(ctx context.Context, c int, chave string) (Retorno, error) {
	if err := ctx.Err(); err != nil {
		return Retorno{}, err
	}
	return Retorno{CStat: c, XMotivo: "SIMULAÇÃO — sem valor fiscal", Chave: chave, Protocolo: "SIMULADO-0000001", Simulado: true}, nil
}
func (Simulado) Autorizar(c context.Context, n Nota) (Retorno, error) {
	if err := ValidarTributacaoModelo(n); err != nil {
		return Retorno{}, err
	}
	if err := ValidarContingencia(n); err != nil {
		return Retorno{}, err
	}
	return sim(c, 100, "")
}
func (Simulado) Consultar(c context.Context, k string) (Retorno, error) { return sim(c, 100, k) }
func (Simulado) Cancelar(c context.Context, e Evento) (Retorno, error)  { return sim(c, 135, e.Chave) }
func (Simulado) CartaCorrecao(c context.Context, e Evento) (Retorno, error) {
	return sim(c, 135, e.Chave)
}

var _ EmissorVinculo = Simulado{}

func (Simulado) VincularPagamento(c context.Context, e Evento) (Retorno, error) {
	return sim(c, 135, e.Chave)
}
func (Simulado) CancelarVinculo(c context.Context, e Evento) (Retorno, error) {
	return sim(c, 135, e.Chave)
}
func (Simulado) Inutilizar(c context.Context, i Inutilizacao) (Retorno, error) {
	return sim(c, 102, "")
}
func (Simulado) StatusServico(c context.Context) (Retorno, error) { return sim(c, 107, "") }

var _ EmissorContingencia = Simulado{}

func (Simulado) PrepararOffline(ctx context.Context, n Nota) (DocumentoContingencia, error) {
	if err := ctx.Err(); err != nil {
		return DocumentoContingencia{}, err
	}
	if n.Modelo != 65 || n.TipoEmissao != 9 {
		return DocumentoContingencia{}, fmt.Errorf("preparação offline exige NFC-e tpEmis 9")
	}
	if err := ValidarContingencia(n); err != nil {
		return DocumentoContingencia{}, err
	}
	return DocumentoContingencia{Simulado: true}, nil
}
