package db

// Leitura dos filtros de lista, resumo, exportação e relatório que chegam como texto (HTTP e MCP usam o mesmo service). A regra
// (QUAL, pacote filtros-58): **valor inválido nunca alarga o resultado**. Antes, `pessoa_id=abc` era descartado em silêncio e a
// lista voltava sem o filtro: um agente perguntava «quanto o cliente X deve?», errava o id e respondia o total de todo mundo.
// Agora o que não dá para ler vira erro 422 no campo (apperr.Fields), e quem chama confere f.Err() antes de consultar.
// Vazio continua sendo «sem filtro».

import (
	"slices"
	"strconv"
	"strings"

	"github.com/google/uuid"

	"nitrous/api/internal/platform/apperr"
)

const (
	// MsgIDFiltro é a mensagem do filtro com um texto que não é um id.
	MsgIDFiltro = "Identificador inválido."
	// MsgNumeroFiltro é a mensagem do filtro de código/número com um texto que não é um número.
	MsgNumeroFiltro = "Informe um número."
	// TodasAsLojas é o texto que as telas mandam no lugar do id da loja para «todas».
	TodasAsLojas = "todas"
)

// IDFiltro lê o id de um filtro. Vazio não filtra, e também não filtram as «sentinelas»: textos que a tela manda no lugar de um id
// (loja_id=todas). O que sobra e não é um id vira erro em f[campo]. ok diz se há um id para filtrar.
func IDFiltro(f apperr.Fields, campo, s string, sentinelas ...string) (id uuid.UUID, ok bool) {
	s = strings.TrimSpace(s)
	if s == "" || slices.Contains(sentinelas, s) {
		return uuid.Nil, false
	}
	id, err := uuid.Parse(s)
	if err != nil {
		f.Add(campo, MsgIDFiltro)
		return uuid.Nil, false
	}
	return id, true
}

// IDPtrFiltro é o IDFiltro para quem passa o id como parâmetro opcional da consulta: sem id (vazio ou ilegível) devolve nil.
func IDPtrFiltro(f apperr.Fields, campo, s string) *uuid.UUID {
	if id, ok := IDFiltro(f, campo, s); ok {
		return &id
	}
	return nil
}

// Digitado trata o campo de busca que compara só parte do que se digita (os dígitos do telefone, o documento sem pontuação):
// «normalizado» é o que sobrou de «texto». Diz se há o que comparar. Texto preenchido sem nada que sirva não casa com nada (tirar o
// filtro devolveria a lista inteira); não é erro, porque o campo é digitado aos poucos.
func (c *Condicoes) Digitado(texto, normalizado string) bool {
	if normalizado == "" && strings.TrimSpace(texto) != "" {
		c.Raw("false")
	}
	return normalizado != ""
}

// IDsFiltro lê uma lista de ids separados por vírgula (pedaço vazio é ignorado). Um pedaço que não é id vira erro em f[campo]:
// descartá-lo mudaria o conjunto pedido, e descartar todos devolveria a lista inteira. Pelo mesmo motivo, texto preenchido só com
// separadores («,») devolve o id zero, que não casa com nada: quem filtra por `len > 0` recebe a lista vazia.
func IDsFiltro(f apperr.Fields, campo, s string) []uuid.UUID {
	var out []uuid.UUID
	for _, p := range strings.Split(s, ",") {
		if id, ok := IDFiltro(f, campo, p); ok {
			out = append(out, id)
		}
	}
	if len(out) == 0 && s != "" && f[campo] == "" {
		out = []uuid.UUID{uuid.Nil}
	}
	return out
}

// NumeroFiltro lê o código (número inteiro) digitado num filtro. Vazio não filtra; o que não é número vira erro em f[campo].
func NumeroFiltro(f apperr.Fields, campo, s string) (int64, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, false
	}
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		f.Add(campo, MsgNumeroFiltro)
		return 0, false
	}
	return n, true
}

// OpcaoFiltro confere o filtro de escolha: vazio (sem filtro) ou uma das «opcoes». Outro texto vira erro em f[campo], como o
// `enum` da API HTTP já faz (o esquema do MCP não leva o enum da tag, e o `switch` do service o ignorava).
func OpcaoFiltro(f apperr.Fields, campo, v string, opcoes ...string) {
	if v != "" && !slices.Contains(opcoes, v) {
		f.Add(campo, "Valor inválido. Use "+strings.Join(opcoes, ", ")+".")
	}
}

// ColID é uma coluna e o id (texto) do filtro que a restringe: `{"l.pessoa_id", fl.PessoaID}`. O nome do campo no erro é o da
// coluna sem o apelido (pessoa_id); quando o parâmetro tem outro nome (n.destinatario_id ← cliente_id), use IDFiltro direto.
type ColID struct{ Col, ID string }

// AddIDs acrescenta `coluna = ?` para cada par preenchido, **na ordem dada**: o texto do SQL e a ordem dos `$n` são sempre os
// mesmos, e o plano preparado também (ROB-78; um `range` sobre `map` os sorteava a cada chamada). Devolve os campos com texto que
// não é id; quem chama **precisa** recusar o pedido (`.Err()`), porque o par inválido não entra no WHERE.
func (c *Condicoes) AddIDs(pares ...ColID) apperr.Fields { return AddIDs(c.Add, pares...) }

// AddIDs é o mesmo para quem recebe só a função `add` (vendas.CondicoesPedido(fl, c.Add)).
func AddIDs(add func(string, any), pares ...ColID) apperr.Fields {
	f := apperr.Fields{}
	for _, p := range pares {
		if id, ok := IDFiltro(f, p.Col[strings.LastIndexByte(p.Col, '.')+1:], p.ID); ok {
			add(p.Col+" = ?", id)
		}
	}
	return f
}
