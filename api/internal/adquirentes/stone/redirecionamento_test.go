package stone

import (
	"context"
	"testing"
	"time"

	"nitrous/api/internal/integracoes"
	"nitrous/api/internal/platform/rede/redetest"
)

// SEG-31: a Stone responde 307 para o armazenamento no uso normal, então o cliente padrão segue; mas o Authorization (a chave da API)
// não chega ao endereço novo (outra porta, que o net/http sozinho trataria como o mesmo host).
func TestClientePadraoSegueRedirecionamentoSemAChave(t *testing.T) {
	r := redetest.Novo(t)
	c := Novo(Config{APIURL: r.Origem.URL}) // HTTP nil = cliente padrão
	_, err := c.Baixar(context.Background(), integracoes.Credenciais{"chave_api": "segredo-stone", "codigo_afiliacao": "123456789"}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	r.ConferirSeguiuSemCredencial(t, "Authorization")
}
