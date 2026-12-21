package canais

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"

	"nitrous/api/internal/canais/conector"
	"nitrous/api/internal/platform/db/dbtest"
)

// ROB-72: coluna jsonb quebrada em pedido, publicação, configuração ou job do canal devolve o erro com a coluna (ou falha o job com a
// causa) em vez de seguir com «vazio» e gravar ou enviar em cima. A coluna válida segue igual.

func querErroDe(t *testing.T, err error, coluna string) {
	t.Helper()
	if err == nil || !strings.Contains(err.Error(), coluna) {
		t.Fatalf("esperava erro citando %q, veio %v", coluna, err)
	}
}

func TestLerPedidoCanalItens(t *testing.T) {
	p, err := lerPedidoCanal(dbtest.ComJSON(`[{"sku":"A1","quantidade":2}]`))
	if err != nil || len(p.Itens) != 1 || p.Itens[0].SKU != "A1" {
		t.Fatalf("válida: %+v %v", p.Itens, err)
	}
	p, err = lerPedidoCanal(dbtest.ComJSON(``))
	if err != nil || p.Itens == nil || len(p.Itens) != 0 {
		t.Fatalf("vazia: %#v %v", p.Itens, err)
	}
	// quebrado: o erro é o marcador que a lista pula, e o pedido volta inteiro, só com Itens vazio
	p, err = lerPedidoCanal(dbtest.ComJSON(`"formato antigo"`))
	querErroDe(t, err, "mkt_pedidos.itens")
	if !errors.Is(err, errItensIlegiveis) || p.Itens == nil || len(p.Itens) != 0 || p.NFe != "sem_nota" {
		t.Fatalf("quebrada: %v %#v %q", err, p.Itens, p.NFe)
	}
}

func TestLerLinhaPubPedidoEFotos(t *testing.T) {
	s := &Service{}
	l, err := s.lerLinhaPub(context.Background(), &dbtest.TxLinha{Resposta: dbtest.ComJSON(`{}`, `{"a":"http://x/1.jpg"}`)}, uuid.New(), uuid.New())
	if err != nil || l.Fotos["a"] != "http://x/1.jpg" {
		t.Fatalf("válida: %+v %v", l.Fotos, err)
	}
	_, err = s.lerLinhaPub(context.Background(), &dbtest.TxLinha{Resposta: dbtest.ComJSON(`"formato antigo"`, `{}`)}, uuid.New(), uuid.New())
	querErroDe(t, err, "mkt_publicacoes.pedido")
	_, err = s.lerLinhaPub(context.Background(), &dbtest.TxLinha{Resposta: dbtest.ComJSON(`{}`, `[1]`)}, uuid.New(), uuid.New())
	querErroDe(t, err, "mkt_publicacoes.fotos_canal")
}

// A configuração válida segue para o mapa de status (um Query que a transação falsa não tem): coberta pelo teste do app.
func TestLerConfigPedidosQuebradaPropagaErro(t *testing.T) {
	_, err := lerConfigPedidos(context.Background(), &dbtest.TxLinha{Resposta: dbtest.ComJSON(`"formato antigo"`)}, uuid.New())
	querErroDe(t, err, "mkt_contas.config")
}

func TestJobsComPayloadQuebradoFalhamComACausa(t *testing.T) {
	s := &Service{}
	for nome, rodar := range map[string]func(j job) error{
		"sync": func(j job) error { return s.jobSync(context.Background(), uuid.New(), j) },
		"nfe":  func(j job) error { return s.jobNFe(context.Background(), uuid.New(), j) },
	} {
		err := rodar(job{Alvo: uuid.NewString(), Payload: []byte(`"formato antigo"`)})
		var regra *conector.ErrRegra
		if !errors.As(err, &regra) || regra.Codigo != "payload" || !strings.Contains(regra.Msg, "ilegível") {
			t.Errorf("%s: esperava ErrRegra «payload» dizendo que está ilegível, veio %v", nome, err)
		}
	}
}
