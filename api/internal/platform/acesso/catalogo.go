package acesso

import (
	"strings"
	"sync/atomic"
)

// Acao é uma chave do catálogo de permissões («vendas.vendas.criar»).
type Acao string

// Dominio é o recurso a que a ação se aplica («vendas.vendas»): tudo da chave menos o último trecho (o verbo).
type Dominio string

// AcaoInfo é uma ação do catálogo com os metadados que o motor usa.
type AcaoInfo struct {
	Chave   Acao
	Nome    string
	Modulo  string
	Dominio Dominio
	Verbo   string
}

// Modulo agrupa as ações do catálogo na ordem em que a tela de grupos as mostra.
type Modulo struct {
	Nome  string
	Acoes []AcaoInfo
}

type catalogo struct {
	modulos  []Modulo
	porChave map[Acao]AcaoInfo
}

var cat atomic.Pointer[catalogo]

// DefinirCatalogo registra o catálogo (o pacote perms chama no init; os dados continuam em perms.Catalogo para que as tarefas
// que acrescentam permissões não mexam num arquivo novo). Uma chave repetida (config.empresa tem duas descrições) vale pela primeira.
func DefinirCatalogo(modulos []Modulo) {
	c := &catalogo{modulos: modulos, porChave: map[Acao]AcaoInfo{}}
	for _, m := range modulos {
		for _, a := range m.Acoes {
			if _, ok := c.porChave[a.Chave]; !ok {
				c.porChave[a.Chave] = a
			}
		}
	}
	cat.Store(c)
}

// NovaAcao monta a AcaoInfo de uma chave, derivando domínio e verbo.
func NovaAcao(chave, nome, modulo string) AcaoInfo {
	dom, verbo := chave, ""
	if i := strings.LastIndexByte(chave, '.'); i >= 0 {
		dom, verbo = chave[:i], chave[i+1:]
	}
	return AcaoInfo{Chave: Acao(chave), Nome: nome, Modulo: modulo, Dominio: Dominio(dom), Verbo: verbo}
}

// Catalogo devolve os módulos registrados.
func Catalogo() []Modulo {
	if c := cat.Load(); c != nil {
		return c.modulos
	}
	return nil
}

// Info devolve os metadados de uma ação do catálogo.
func Info(a Acao) (AcaoInfo, bool) {
	if c := cat.Load(); c != nil {
		i, ok := c.porChave[a]
		return i, ok
	}
	return AcaoInfo{}, false
}
