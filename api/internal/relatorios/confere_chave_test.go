package relatorios

import (
	"context"
	"sort"
	"strings"
	"testing"

	"github.com/google/uuid"
)

// chavesConferidas são os filtros que os relatórios passam a confere/confereTexto (DUP-184: a chave é
// obrigatória, sem padrão). Entrada nova em consultasFiltro entra aqui junto com o primeiro chamador.
var chavesConferidas = []string{
	"usuario_id", "vendedor_id", "cliente_id", "transportadora_id", "situacao_id", "canal_id", "motivo_perda_id",
	"motivo_perda_estoque_id", "centro_custo_id", "forma_id", "grupo_id", "plano_conta_id", "conta_bancaria_id",
	"tag_id", "fornecedor_id", "item_id", "servico_id",
}

// O mapa e a lista fixa andam juntos: chave nova no mapa obriga a registrar aqui quem a passa.
func TestConsultasFiltroSemChaveMorta(t *testing.T) {
	var doMapa []string
	for k := range consultasFiltro {
		doMapa = append(doMapa, k)
	}
	sort.Strings(doMapa)
	esperado := append([]string(nil), chavesConferidas...)
	sort.Strings(esperado)
	if strings.Join(doMapa, ",") != strings.Join(esperado, ",") {
		t.Fatalf("consultasFiltro %v difere das chaves conferidas %v", doMapa, esperado)
	}
}

// Chave desconhecida é recusada antes de qualquer consulta (a tx nem é usada).
func TestConfereChaveDesconhecida(t *testing.T) {
	for _, chave := range []string{"", "nao_existe", "VENDEDOR_ID"} {
		err := confere(context.Background(), nil, uuid.New(), chave)
		if err == nil || !strings.Contains(err.Error(), "Filtro de registro desconhecido.") {
			t.Errorf("confere(%q) = %v, queria «Filtro de registro desconhecido.»", chave, err)
		}
		err = confereTexto(context.Background(), nil, uuid.NewString(), chave)
		if err == nil || !strings.Contains(err.Error(), "Filtro de registro desconhecido.") {
			t.Errorf("confereTexto(%q) = %v, queria «Filtro de registro desconhecido.»", chave, err)
		}
	}
	// Texto que não é id continua 422 no campo, antes de consultar.
	err := confereTexto(context.Background(), nil, "xx", "vendedor_id")
	if mensagemDoCampo(err, "vendedor_id") != "Id inválido." {
		t.Errorf("confereTexto(\"xx\") = %v", err)
	}
}
