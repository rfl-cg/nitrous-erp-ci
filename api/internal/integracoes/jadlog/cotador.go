package jadlog

import (
	"context"
	"fmt"
	"strings"
	"time"

	"nitrous/api/internal/frete"
)

// Cotador adapta o conector ao frete.Cotador: o service de frete fala só os tipos neutros e não importa este pacote.
type Cotador struct {
	C *Conector
	// Cache evita consultar a Jadlog de novo para a mesma conta, os mesmos CEPs, peso e valor. Nil = sem cache.
	Cache *frete.Cache
}

var _ frete.Cotador = Cotador{}

func (Cotador) Provedor() string { return Provedor }
func (Cotador) Nome() string     { return "Jadlog" }
func (Cotador) Artigo() string   { return "a" }

// Prazo da cotação: até 4 chamadas em sequência (3 modalidades por chamada).
func (Cotador) Prazo() time.Duration { return 15 * time.Second }

func (a Cotador) Cotar(ctx context.Context, conta frete.Conta, p frete.Pedido) ([]frete.Opcao, error) {
	mods := ModalidadesDe(conta.Config)
	chave := a.C.hash(conta.Credenciais) + "|" + fmt.Sprint(mods) + "|" + frete.ChavePedido(p)
	return frete.CotarComCache(a.Cache, chave, func() ([]frete.Opcao, error) {
		return a.C.Cotar(ctx, conta.Credenciais, mods, p)
	}, func(e *ErroAPI) bool { return strings.Contains(strings.ToLower(e.Msg), "cep") })
}
