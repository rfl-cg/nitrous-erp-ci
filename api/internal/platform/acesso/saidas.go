package acesso

import (
	"bytes"
	"encoding/json"
	"slices"
	"strings"
)

// FiltrarJSON omite também os campos a revelar: histórico e integração não têm a ação Mostrar. deCusto são chaves que, neste corpo,
// revelam o custo sem ter nome de custo (o total de uma compra).
func FiltrarJSON(modos map[string]string, b []byte, deCusto ...string) ([]byte, error) {
	if len(modos) == 0 || len(b) == 0 {
		return b, nil
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, err
	}
	var limpar func(any)
	limpar = func(x any) {
		switch t := x.(type) {
		case []any:
			for _, v := range t {
				limpar(v)
			}
		case map[string]any:
			for k, v := range t {
				chave := strings.ToLower(k)
				classe := ClasseDaColuna(chave)
				switch {
				case chave == "para", chave == "destino", chave == "email_destino":
					classe = ClasseContato
				case strings.HasPrefix(chave, "custo"), chave == "margem", chave == "lucro", slices.Contains(deCusto, chave):
					classe = ClasseCusto
				case chave == "pix", chave == "chave_pix", chave == "agencia", chave == "conta_bancaria", chave == "dados_bancarios":
					classe = ClasseBancario
				case chave == "salario":
					classe = ClasseFuncionario
				case chave == "cnpj", chave == "cpf_cnpj":
					classe = ClassePessoal
				}
				if modo := modos[classe]; modo != "" && modo != CampoVer {
					delete(t, k)
				} else {
					limpar(v)
				}
			}
		}
	}
	limpar(v)
	return json.Marshal(v)
}
