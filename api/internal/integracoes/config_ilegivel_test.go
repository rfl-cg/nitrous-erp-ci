package integracoes

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"

	"nitrous/api/internal/platform/db/dbtest"
)

// ROB-72: configuração da conexão ilegível devolve o erro com a coluna e NÃO é regravada por cima; a válida segue como sempre.

func TestSalvarConfigIlegivelNaoRegrava(t *testing.T) {
	tx := &dbtest.TxLinha{Resposta: dbtest.ComJSON(`"formato antigo"`)}
	err := salvarConfigTx(context.Background(), tx, uuid.New(), map[string]any{"ambiente": "producao"})
	if err == nil || !strings.Contains(err.Error(), "integracoes_conexoes.config") {
		t.Fatalf("esperava o erro com a coluna, veio %v", err)
	}
	if tx.Gravacoes() != 0 {
		t.Fatalf("a configuração quebrada foi regravada %d vez(es)", tx.Gravacoes())
	}
}

func TestSalvarConfigValidaMesclaEGrava(t *testing.T) {
	for _, cfg := range []string{`{"a":"1"}`, `{}`, ``} { // coluna vazia também é «sem configuração»
		tx := &dbtest.TxLinha{Resposta: dbtest.ComJSON(cfg)}
		if err := salvarConfigTx(context.Background(), tx, uuid.New(), map[string]any{"b": "2"}); err != nil || tx.Gravacoes() != 1 {
			t.Fatalf("config %q: erro %v, gravações %d (queria nenhum erro e 1 gravação)", cfg, err, tx.Gravacoes())
		}
	}
}

func TestLerConexaoConfig(t *testing.T) {
	c, err := lerConexao(dbtest.ComJSON(`{"loja":"Centro"}`))
	if err != nil || c.Config["loja"] != "Centro" {
		t.Fatalf("válida: %v %v", c.Config, err)
	}
	c, err = lerConexao(dbtest.ComJSON(``))
	if err != nil || c.Config == nil || len(c.Config) != 0 {
		t.Fatalf("vazia: %#v %v", c.Config, err)
	}
	if _, err = lerConexao(dbtest.ComJSON(`[1,2]`)); err == nil || !strings.Contains(err.Error(), "integracoes_conexoes.config") {
		t.Fatalf("quebrada: esperava o erro com a coluna, veio %v", err)
	}
}

// ConexoesAtivas: a conexão de configuração ilegível sai da lista (as outras seguem); a leitura por id continua propagando.
func TestLerConexoesAtivasPulaConfigIlegivel(t *testing.T) {
	rows := &dbtest.Linhas{Itens: []dbtest.Linha{dbtest.ComJSON(`{"a":"1"}`), dbtest.ComJSON(`"formato antigo"`), dbtest.ComJSON(`{}`)}}
	cs, err := lerConexoesAtivas(context.Background(), rows)
	if err != nil || len(cs) != 2 || cs[0].Config["a"] != "1" {
		t.Fatalf("esperava as 2 conexões legíveis, veio %d %v", len(cs), err)
	}
	// erro de leitura do banco não é «configuração ilegível»: propaga
	falha := errors.New("conexão caiu")
	if _, err := lerConexoesAtivas(context.Background(), &dbtest.Linhas{Itens: []dbtest.Linha{{Erro: falha}}}); !errors.Is(err, falha) {
		t.Fatalf("erro de leitura devia propagar, veio %v", err)
	}
	if _, err := lerConexao(dbtest.ComJSON(`[1]`)); !errors.Is(err, errConfigIlegivel) {
		t.Fatalf("a leitura por id devolve o erro, veio %v", err)
	}
}
