package vendas

import (
	"testing"

	"github.com/google/uuid"
)

// A chave dos documentos tem de ser a mesma em duas montagens iguais (ponteiros diferentes, mesmo valor) e mudar quando o valor muda.
func TestChavesDosDocumentosNaoDependeDeEndereco(t *testing.T) {
	cli, item, emb := uuid.New(), uuid.New(), uuid.New()
	monta := func(c uuid.UUID, n int64) []*docImportado {
		cc, nn, ee := c, n, emb
		return []*docImportado{{linhas: []int{0}, in: PedidoInput{Data: "2024-01-02", ClienteID: &cc, Numero: &nn, Itens: []PedidoItemInput{{ItemID: item, EmbalagemID: &ee, Quantidade: "1", ValorUnit: "2"}}}}}
	}
	a, b := chavesDosDocumentos(monta(cli, 7)), chavesDosDocumentos(monta(cli, 7))
	if a != b {
		t.Fatalf("mesmo conteúdo deu chaves diferentes: %s != %s", a, b)
	}
	if a == chavesDosDocumentos(monta(uuid.New(), 7)) || a == chavesDosDocumentos(monta(cli, 8)) {
		t.Fatal("conteúdo diferente deu a mesma chave")
	}
}
