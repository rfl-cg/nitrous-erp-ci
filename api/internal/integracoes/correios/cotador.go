package correios

import (
	"context"
	"fmt"
	"time"

	"nitrous/api/internal/frete"
)

// Cotador adapta o conector ao frete.Cotador: o service de frete fala só os tipos neutros e não importa este pacote.
type Cotador struct {
	C *Conector
	// Cache evita consultar os Correios de novo para a mesma conta, os mesmos CEPs, peso e medidas (a API limita as chamadas). Nil = sem cache.
	Cache *frete.Cache
}

var _ frete.Cotador = Cotador{}

func (Cotador) Provedor() string { return Provedor }
func (Cotador) Nome() string     { return "Correios" }
func (Cotador) Artigo() string   { return "os" }

// Prazo da cotação (token, preço e prazo em sequência).
func (Cotador) Prazo() time.Duration { return 12 * time.Second }

func (a Cotador) Cotar(ctx context.Context, conta frete.Conta, p frete.Pedido) ([]frete.Opcao, error) {
	servicos := ServicosDe(conta.Config)
	chave := a.C.hash(conta.Credenciais, conta.Ambiente) + "|" + fmt.Sprint(servicos) + "|" + frete.ChavePedido(p)
	return frete.CotarComCache(a.Cache, chave, func() ([]frete.Opcao, error) {
		return a.C.Cotar(ctx, conta.Credenciais, conta.Ambiente, servicos, p)
	}, func(e *ErroAPI) bool { return e.Status == 400 })
}
