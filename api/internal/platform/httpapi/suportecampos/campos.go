// Package suportecampos enumera, a partir do OpenAPI, os campos que o acesso de suporte (CD-17) recebe em cada consulta aberta e
// diz se a limpeza os esconde. Só o teste de guarda o usa: o resultado é comparado com uma lista revisada campo a campo.
package suportecampos

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"sort"
	"strings"

	"nitrous/api/internal/platform/httpapi"
)

type esquema struct {
	Ref                  string              `json:"$ref"`
	Type                 any                 `json:"type"`
	Properties           map[string]*esquema `json:"properties"`
	Items                *esquema            `json:"items"`
	AdditionalProperties json.RawMessage     `json:"additionalProperties"`
	AllOf                []*esquema          `json:"allOf"`
	AnyOf                []*esquema          `json:"anyOf"`
	OneOf                []*esquema          `json:"oneOf"`
}

type passo struct {
	nome  string // "" = item de vetor
	irmas []string
}

// Listar devolve uma linha «operação caminho visível|oculto» por campo, em ordem.
func Listar(spec []byte) ([]string, error) {
	var doc struct {
		Paths      map[string]map[string]json.RawMessage `json:"paths"`
		Components struct {
			Schemas map[string]*esquema `json:"schemas"`
		} `json:"components"`
	}
	if err := json.Unmarshal(spec, &doc); err != nil {
		return nil, err
	}
	abertas := httpapi.LeiturasDeSuporte()
	saida := map[string]bool{}
	achadas := map[string]bool{}
	for _, caminho := range slices.Sorted(maps.Keys(doc.Paths)) {
		ops := doc.Paths[caminho]
		var op struct {
			OperationID string `json:"operationId"`
			Responses   map[string]struct {
				Content map[string]struct {
					Schema *esquema `json:"schema"`
				} `json:"content"`
			} `json:"responses"`
		}
		if ops["get"] == nil {
			continue
		}
		if err := json.Unmarshal(ops["get"], &op); err != nil {
			return nil, err
		}
		if !slices.Contains(abertas, op.OperationID) {
			continue
		}
		achadas[op.OperationID] = true
		raiz := op.Responses["200"].Content["application/json"].Schema
		if raiz == nil {
			saida[op.OperationID+" (sem JSON)"] = true
			continue
		}
		var andar func(s *esquema, trilha []passo, nome string, pilha []string) error
		andar = func(s *esquema, trilha []passo, nome string, pilha []string) error {
			if s == nil {
				return folha(saida, op.OperationID, trilha, "livre")
			}
			if s.Ref != "" {
				n := strings.TrimPrefix(s.Ref, "#/components/schemas/")
				if slices.Contains(pilha, n) {
					return nil
				}
				return andar(doc.Components.Schemas[n], trilha, n, append(pilha, n))
			}
			if juntos := slices.Concat(s.AllOf, s.AnyOf, s.OneOf); len(juntos) > 0 {
				for _, x := range juntos {
					if err := andar(x, trilha, nome, pilha); err != nil {
						return err
					}
				}
				return nil
			}
			tipos := fmt.Sprint(s.Type)
			switch {
			case s.Items != nil:
				return andar(s.Items, append(slices.Clone(trilha), passo{}), nome, pilha)
			case len(s.Properties) > 0:
				var nomes []string
				for k := range s.Properties {
					nomes = append(nomes, k)
				}
				sort.Strings(nomes)
				for _, k := range nomes {
					if k == "$schema" {
						continue
					}
					if err := andar(s.Properties[k], append(slices.Clone(trilha), passo{nome: k, irmas: nomes}), nome, pilha); err != nil {
						return err
					}
				}
				return nil
			case strings.Contains(tipos, "object"):
				var extra esquema
				if len(s.AdditionalProperties) > 0 && s.AdditionalProperties[0] == '{' {
					if err := json.Unmarshal(s.AdditionalProperties, &extra); err != nil {
						return err
					}
					return andar(&extra, append(slices.Clone(trilha), passo{nome: "*"}), nome, pilha)
				}
				return folha(saida, op.OperationID, trilha, "livre")
			case strings.Contains(tipos, "string"):
				return folha(saida, op.OperationID, trilha, "texto")
			case strings.Contains(tipos, "integer"), strings.Contains(tipos, "number"):
				return folha(saida, op.OperationID, trilha, "numero")
			case strings.Contains(tipos, "boolean"):
				return folha(saida, op.OperationID, trilha, "logico")
			}
			return folha(saida, op.OperationID, trilha, "livre")
		}
		if err := andar(raiz, nil, "", nil); err != nil {
			return nil, err
		}
	}
	for _, id := range abertas {
		if !achadas[id] {
			return nil, fmt.Errorf("consulta aberta ao suporte sem rota GET no OpenAPI: %s", id)
		}
	}
	linhas := make([]string, 0, len(saida))
	for l := range saida {
		linhas = append(linhas, l)
	}
	sort.Strings(linhas)
	return linhas, nil
}

// folha monta uma resposta com um valor de prova no caminho e vê se a limpeza o muda.
func folha(saida map[string]bool, operacao string, trilha []passo, tipo string) error {
	var valor any = "Rua do Segredo 12"
	switch tipo {
	case "numero":
		valor = json.Number("7")
	case "logico":
		valor = true
	}
	var caminho strings.Builder
	for _, p := range trilha {
		if p.nome == "" {
			caminho.WriteString("[]")
			continue
		}
		if caminho.Len() > 0 {
			caminho.WriteByte('.')
		}
		caminho.WriteString(p.nome)
	}
	doc := valor
	for i := len(trilha) - 1; i >= 0; i-- {
		p := trilha[i]
		if p.nome == "" {
			doc = []any{doc}
			continue
		}
		m := map[string]any{p.nome: doc}
		for _, irma := range p.irmas { // o endereço (cep, logradouro) muda como o «numero» vizinho é tratado
			if (irma == "cep" || irma == "logradouro") && irma != p.nome {
				m[irma] = ""
			}
		}
		doc = m
	}
	antes, err := json.Marshal(doc)
	if err != nil {
		return err
	}
	limpo, err := httpapi.LimparParaSuporte(operacao, doc)
	if err != nil {
		return err
	}
	depois, err := json.Marshal(limpo)
	if err != nil {
		return err
	}
	estado := "visível"
	if string(antes) != string(depois) {
		estado = "oculto"
	}
	saida[fmt.Sprintf("%s %s %s %s", operacao, caminho.String(), tipo, estado)] = true
	return nil
}
