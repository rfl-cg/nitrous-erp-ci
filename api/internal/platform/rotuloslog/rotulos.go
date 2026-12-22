// Package rotuloslog é o dicionário único de «Logs do sistema» (LOGS-01): o nome em português de cada entidade e de cada ação que o
// código grava no `audit_log`. Vale para a tela, o arquivo exportado e o MCP; as chaves continuam disponíveis em colunas próprias.
// Os textos das telas de histórico vêm de `telas.json` (gerado de `apps/web/src/lib/auditoria-rotulos.ts`, ver
// `scripts/gerar-rotulos-logs.mjs`). Entidade ou ação nova sem rótulo reprova o teste deste pacote.
package rotuloslog

import (
	_ "embed"
	"encoding/json"
	"strings"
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

// Entidade é o nome em português da entidade; a desconhecida volta como veio.
func Entidade(e string) string {
	if v := entidades[e]; v != "" {
		return v
	}
	return e
}

// Acao é o nome em português da ação gravada para a entidade; a desconhecida volta como veio.
func Acao(entidade, acao string) string {
	if v := porAcao[entidade+":"+acao]; v != "" {
		return v
	}
	if v := porAcao[acao]; v != "" {
		return v
	}
	if base, ok := strings.CutPrefix(acao, "em_massa:"); ok {
		return Acao(entidade, base)
	}
	return acao
}

// JSON devolve o dicionário para uma consulta traduzir no banco (`entidades->>chave`; `acoes->>'entidade:acao'` e `acoes->>acao`).
func JSON() (entidadesJSONB, acoesJSONB string) { return entidadesJSON, acoesJSON }
