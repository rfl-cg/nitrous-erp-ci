package cadastros

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"nitrous/api/internal/platform/db/dbtest"
)

// ROB-51: a prévia da importação de cadastro não engole o erro da leitura da configuração. Sem linha de configuração segue
// bloqueando documento repetido (padrão, sem erro); contexto cancelado volta como erro, em vez de uma prévia calculada com o padrão.
func TestConferirImportacaoPropagaErroDeBanco(t *testing.T) {
	ctx := context.Background()
	s := &Service{}
	imp := Importacao{Colunas: []string{"Nome"}, Mapeamento: map[string]string{"Nome": "nome"}}
	if p, _, err := s.conferir(ctx, dbtest.SemLinha(), Papel("cliente"), imp, nil); err != nil || p.Total != 0 {
		t.Fatalf("sem linha: p=%+v err=%v", p, err)
	}
	if _, _, err := s.conferir(ctx, dbtest.Falhando(context.Canceled), Papel("cliente"), imp, nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("contexto cancelado deveria voltar como erro, veio %v", err)
	}
}

func TestUFPrincipalPropagaErroDeBanco(t *testing.T) {
	ctx := context.Background()
	if uf, err := UFPrincipal(ctx, dbtest.SemLinha(), uuid.Nil); err != nil || uf != "" {
		t.Fatalf("sem endereço: uf=%q err=%v", uf, err)
	}
	if _, err := UFPrincipal(ctx, dbtest.Falhando(context.Canceled), uuid.Nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("contexto cancelado deveria voltar como erro, veio %v", err)
	}
}
