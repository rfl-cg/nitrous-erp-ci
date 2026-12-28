package frete

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
)

// ItemConfig é um serviço (Correios) ou uma modalidade (Jadlog) que a empresa quer cotar: o código no provedor e o nome da tela.
type ItemConfig struct {
	Codigo string `json:"codigo"`
	Nome   string `json:"nome"`
}

// ListaConfig lê e valida a lista de serviços de uma conexão de frete (integracoes_conexoes.config): um só código para todos os
// provedores que deixam a empresa escolher o que cotar. Cada provedor informa a chave, o formato do código, os padrões e as mensagens.
type ListaConfig struct {
	Chave     string         // «servicos» (Correios), «modalidades» (Jadlog)
	Codigo    *regexp.Regexp // formato do código no provedor
	Max       int
	Padrao    []ItemConfig
	Plural    string // «serviços», «modalidades»: para «no máximo N …»
	MsgVazio  string // nenhuma escolha
	MsgCodigo string // código fora do formato
	NomeMax   int    // letras do nome (padrão 40)
	// NomeFallback dá o nome quando a pessoa não informa e o código não é de um padrão (ex.: «Serviço 03050»).
	NomeFallback func(cod string) string
}

// NomeDe: o nome informado, senão o do padrão, senão o do fallback.
func (l ListaConfig) NomeDe(cod, nome string) string {
	if n := strings.TrimSpace(nome); n != "" {
		return n
	}
	for _, s := range l.Padrao {
		if s.Codigo == cod {
			return s.Nome
		}
	}
	if l.NomeFallback != nil {
		return l.NomeFallback(cod)
	}
	return cod
}

// Ler devolve a lista salva na configuração; sem nenhuma válida, os padrões.
func (l ListaConfig) Ler(cfg map[string]any) []ItemConfig {
	var out []ItemConfig
	if lista, ok := cfg[l.Chave].([]any); ok {
		for _, x := range lista {
			m, _ := x.(map[string]any)
			cod, _ := m["codigo"].(string)
			nome, _ := m["nome"].(string)
			if l.Codigo.MatchString(cod) {
				out = append(out, ItemConfig{Codigo: cod, Nome: l.NomeDe(cod, nome)})
			}
		}
	}
	if len(out) == 0 {
		return l.Padrao
	}
	return out
}

// Validar confere e normaliza a configuração que a Central guarda: {Chave: [{codigo, nome}]}.
func (l ListaConfig) Validar(in map[string]any) (map[string]any, error) {
	lista, ok := in[l.Chave].([]any)
	if !ok || len(lista) == 0 {
		return nil, errors.New(l.MsgVazio)
	}
	if len(lista) > l.Max {
		return nil, fmt.Errorf("no máximo %d %s", l.Max, l.Plural)
	}
	nomeMax := l.NomeMax
	if nomeMax == 0 {
		nomeMax = 40
	}
	vistos := map[string]bool{}
	out := make([]any, 0, len(lista))
	for _, x := range lista {
		m, _ := x.(map[string]any)
		cod, _ := m["codigo"].(string)
		cod = strings.TrimSpace(cod)
		if !l.Codigo.MatchString(cod) {
			return nil, errors.New(l.MsgCodigo)
		}
		if vistos[cod] {
			continue
		}
		vistos[cod] = true
		nome, _ := m["nome"].(string)
		nome = strings.TrimSpace(nome)
		if len([]rune(nome)) > nomeMax {
			return nil, fmt.Errorf("o nome tem no máximo %d caracteres", nomeMax)
		}
		out = append(out, map[string]any{"codigo": cod, "nome": l.NomeDe(cod, nome)})
	}
	return map[string]any{l.Chave: out}, nil
}
