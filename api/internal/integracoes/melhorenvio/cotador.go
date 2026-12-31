package melhorenvio

import (
	"context"
	"time"

	"nitrous/api/internal/frete"
)

// Cotador adapta o conector ao frete.Cotador: o service de frete fala só os tipos neutros e não importa este pacote.
type Cotador struct{ C *Conector }

var _ frete.Cotador = Cotador{}

func (Cotador) Provedor() string { return Provedor }
func (Cotador) Nome() string     { return "Melhor Envio" }
func (Cotador) Artigo() string   { return "o" }

// Prazo é o do cliente HTTP do conector (25 s): a cotação do Melhor Envio não é cortada antes disso.
func (Cotador) Prazo() time.Duration { return 25 * time.Second }

func (a Cotador) Cotar(ctx context.Context, conta frete.Conta, p frete.Pedido) ([]frete.Opcao, error) {
	ped := PedidoCotacao{CEPOrigem: p.CEPOrigem, CEPDestino: p.CEPDestino}
	for _, v := range p.Volumes {
		ped.Volumes = append(ped.Volumes, Volume{Peso: v.PesoKg, Largura: v.LarguraCm, Altura: v.AlturaCm, Comprimento: v.ComprimentoCm, Quantidade: v.Quantidade, Seguro: v.Seguro})
	}
	ops, err := a.C.Cotar(ctx, conta.Credenciais["access_token"], conta.Ambiente, ped)
	if err != nil {
		return nil, frete.ClassificarErro(err, func(e *ErroAPI) bool { return e.Status == 422 })
	}
	out := make([]frete.Opcao, 0, len(ops))
	for _, o := range ops {
		out = append(out, frete.Opcao{ServicoID: o.ServicoID, Servico: o.Servico, Transportadora: o.Transportadora, Preco: o.Preco, PrazoMin: o.PrazoMin, PrazoMax: o.PrazoMax, Erro: o.Erro})
	}
	return out, nil
}
