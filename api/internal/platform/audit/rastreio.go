package audit

import (
	"encoding/json"
	"fmt"
	"strings"
)

// Rastreio de campos sensíveis (OE-07): a lista DECLARADA, por entidade, dos campos que guardam de/para no histórico.
// Quem grava "atualizado" monta um mapa chave→valor do antes e do depois e chama Mudancas; acrescentar um campo
// rastreado é editar só esta tabela. Entrada que termina em "*" casa por prefixo (um preço por tabela de preço, por exemplo).
// Clientes e fornecedores já guardam o de/para de todos os campos (cadastros.diff); aqui entram os demais.
var rastreados = map[string][]string{
	"produto":     {"valor_venda", "custo", "despesas_acessorias", "outras_despesas", "comissao_pct", "ativo", "preco:*"},
	"servico":     {"valor_venda", "custo", "despesas_acessorias", "outras_despesas", "comissao_pct", "ativo", "preco:*"},
	"funcionario": {"desconto_max_pct", "comissao_pct", "comissao_liberacao", "pedido_minimo", "preco_travado", "max_parcelas", "regra_formas", "regra_tabelas"},
	"lancamento":  {"valor", "desconto", "juros", "vencimento", "situacao"},
	"loja":        {"nome", "ativo"},
}

// Rastreado diz se o campo da entidade guarda de/para.
func Rastreado(entidade, campo string) bool {
	for _, r := range rastreados[entidade] {
		if r == campo || (strings.HasSuffix(r, "*") && strings.HasPrefix(campo, strings.TrimSuffix(r, "*"))) {
			return true
		}
	}
	return false
}

// Mudanca é o de/para de um campo.
type Mudanca struct {
	De   any `json:"de"`
	Para any `json:"para"`
	// Rotulo é o nome para exibir quando a chave é um id (o preço de cada tabela é rastreado por "preco:<id da tabela>").
	Rotulo string `json:"rotulo,omitempty"`
}

// Mudancas compara os campos rastreados da entidade e devolve só os que mudaram (nil quando nada mudou).
// O valor "não informado" (ausente ou vazio) e o campo ausente em um dos lados contam como diferença apenas se o texto difere.
func Mudancas(entidade string, antes, depois map[string]any) map[string]Mudanca {
	var out map[string]Mudanca
	vistos := map[string]bool{}
	for _, m := range []map[string]any{depois, antes} {
		for k := range m {
			if vistos[k] || !Rastreado(entidade, k) {
				continue
			}
			vistos[k] = true
			a, d := texto(antes[k]), texto(depois[k])
			if a == d {
				continue
			}
			if out == nil {
				out = map[string]Mudanca{}
			}
			out[k] = Mudanca{De: antes[k], Para: depois[k]}
		}
	}
	return out
}

// ParaMapa converte um struct (ou qualquer valor com tags json) em mapa chave→valor, para alimentar Mudancas.
func ParaMapa(v any) map[string]any {
	raw, err := json.Marshal(v)
	if err != nil {
		return nil
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil
	}
	return m
}

func texto(v any) string {
	if v == nil {
		return ""
	}
	return fmt.Sprint(v)
}
