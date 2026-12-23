// Package rotuloslog é o dicionário único de «Logs do sistema» (LOGS-01): o nome em português de cada entidade e de cada ação que o
// código grava no `audit_log`. Vale para a tela, o arquivo exportado e o MCP; as chaves continuam disponíveis em colunas próprias.
// Os textos das telas de histórico vêm de `telas.json` (gerado de `apps/web/src/lib/auditoria-rotulos.ts`, ver
// `scripts/gerar-rotulos-logs.mjs`). Entidade ou ação nova sem rótulo reprova o teste deste pacote.
package rotuloslog

import (
	_ "embed"
	"encoding/json"
)

//go:embed telas.json
var telasJSON []byte

var (
	entidadesJSON, acoesJSON string
	// porAcao guarda a ação genérica ("criado") e a de uma entidade ("lancamento:criado"), que vale mais.
	porAcao = map[string]string{}
)

func init() {
	var telas struct {
		Entidades map[string]string            `json:"entidades"`
		Acoes     map[string]map[string]string `json:"acoes"`
	}
	if err := json.Unmarshal(telasJSON, &telas); err != nil {
		panic("rotuloslog: telas.json inválido: " + err.Error())
	}
	for k, v := range telas.Entidades {
		if _, ok := entidades[k]; !ok {
			entidades[k] = v
		}
	}
	for k, v := range acoes {
		porAcao[k] = v
	}
	for k, v := range porEntidade {
		porAcao[k] = v
	}
	// o que a tela de histórico da entidade já diz vale mais que o genérico
	for ent, m := range telas.Acoes {
		for acao, v := range m {
			porAcao[ent+":"+acao] = v
		}
	}
	e, _ := json.Marshal(entidades)
	a, _ := json.Marshal(porAcao)
	entidadesJSON, acoesJSON = string(e), string(a)
}

// JSON devolve o dicionário para a consulta traduzir no banco: `entidades->>entidade`; `acoes->>'entidade:acao'`, depois
// `acoes->>acao`; sem rótulo, a chave. Não há outro tratamento (nada de tirar prefixo): a chave gravada tem de estar no mapa.
func JSON() (entidadesJSONB, acoesJSONB string) { return entidadesJSON, acoesJSON }
