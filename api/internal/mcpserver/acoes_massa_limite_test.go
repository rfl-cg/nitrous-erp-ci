package mcpserver

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/google/uuid"
)

// MCP-30: até 200 ids por chamada. validacaoExtra é o que o porteiro roda antes de abrir o pedido e a fila roda antes de executar o aprovado
// (mesmo «validar» da ferramenta). Vale em especial para agrupar_orcamentos, cuja chamada direta para antes, na trava da aprovação (MCP-57).
func TestLimiteDeIDsDasAcoesEmMassa(t *testing.T) {
	ids := make([]string, maxIDsAcaoEmMassa+1)
	for i := range ids {
		ids[i] = uuid.NewString()
	}
	for nome, args := range map[string]map[string]any{
		"acao_em_massa_produtos":  {"acao": "inativar"},
		"acao_em_massa_servicos":  {"acao": "inativar"},
		"acao_em_massa_cadastros": {"papel": "cliente", "acao": "inativar"},
		"agrupar_orcamentos":      {},
	} {
		valida := func(n int) error {
			args["ids"] = ids[:n]
			raw, err := json.Marshal(args)
			if err != nil {
				t.Fatal(err)
			}
			return validacaoExtra[nome](raw)
		}
		if err := valida(maxIDsAcaoEmMassa); err != nil {
			t.Errorf("%s: 200 ids devem passar: %v", nome, err)
		}
		if err := valida(maxIDsAcaoEmMassa + 1); err == nil || !strings.Contains(err.Error(), "200") {
			t.Errorf("%s: 201 ids devem ser recusados com o limite na mensagem: %v", nome, err)
		}
	}
}
