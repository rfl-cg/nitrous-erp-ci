package frete

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"nitrous/api/internal/platform/httpapi"
)

// Register expõe a cotação de frete. É POST porque leva a lista de produtos, mas só lê e consulta o provedor: não grava nada.
func (s *Service) Register(api huma.API) {
	s.registrarRegras(api)
	huma.Register(api, huma.Operation{OperationID: "cotar-frete", Method: http.MethodPost, Path: "/vendas/frete/cotar", Summary: "Cotar o frete de uma venda ou orçamento",
		Description: "Com o CEP da loja de origem, o CEP de destino e o peso e as medidas dos produtos (ou da caixa informada), devolve os serviços dos provedores conectados (Melhor Envio, Correios, Jadlog) e a entrega própria da loja, quando a empresa tem regras de frete (Vendas › Configurações de vendas › Frete próprio), com preço e prazo, do mais barato ao mais caro, cada um com o provedor que cotou; provedores com falha geram um aviso. Não salva nada nem compra etiqueta: a tela preenche o valor do frete com o serviço escolhido. Exige vendas.vendas.ver ou vendas.orcamentos.ver e ao menos um provedor conectado na Central de integrações.",
		Tags:        []string{"Vendas: Frete"}, Security: httpapi.Bearer},
		func(ctx context.Context, in *struct{ Body FreteCotarIn }) (*struct{ Body FreteCotacao }, error) {
			out, err := s.Cotar(ctx, in.Body)
			if err != nil {
				return nil, httpapi.Err(ctx, err)
			}
			return &struct{ Body FreteCotacao }{out}, nil
		})
}
